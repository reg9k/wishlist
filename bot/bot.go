package bot

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/bojanz/currency"
	"github.com/corona10/goimagehash"
	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/grulex/go-wishlist/container"
	"github.com/grulex/go-wishlist/marketparse"
	authPkg "github.com/grulex/go-wishlist/pkg/auth"
	imagePkg "github.com/grulex/go-wishlist/pkg/image"
	"github.com/grulex/go-wishlist/pkg/notify"
	productPkg "github.com/grulex/go-wishlist/pkg/product"
	userPkg "github.com/grulex/go-wishlist/pkg/user"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
	"github.com/grulex/go-wishlist/scrapper"
	"github.com/grulex/go-wishlist/translate"
	"github.com/mvdan/xurls"
	_ "golang.org/x/image/webp"
	"gopkg.in/guregu/null.v4"
	"html"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net"
	"net/http"
	urlPkg "net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

const defaultAvatarImageID = imagePkg.ID("0fc13627-7e95-4bde-ac63-e962969b921a")

type TelegramBot struct {
	telegramBot *tgbotapi.BotAPI
	miniAppUrl  string
	container   *container.ServiceContainer
	translator  *translate.Translator
	// wishQueue is created by Start and runs a bounded worker pool that
	// processes link messages without blocking the polling loop.
	wishQueue *wishQueue
}

// NewTelegramBot creates the Telegram API client. It returns an error instead
// of panicking so callers can supervise and retry startup with backoff.
func NewTelegramBot(token, miniAppUrl string, container *container.ServiceContainer) (*TelegramBot, error) {
	telegramBot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		if err.Error() == "Not Found" {
			return nil, fmt.Errorf("bot not found, token is invalid: %w", err)
		}
		return nil, err
	}
	// Bound every Telegram API request so a stalled connection cannot hang
	// the supervisor's getMe call or the polling loop forever. The long-poll
	// getUpdates timeout is 30s, so 45s leaves headroom.
	if httpClient, ok := telegramBot.Client.(*http.Client); ok {
		httpClient.Timeout = 45 * time.Second
	}
	translator := translate.NewTranslator("en")

	return &TelegramBot{
		telegramBot: telegramBot,
		miniAppUrl:  miniAppUrl,
		container:   container,
		translator:  translator,
	}, nil
}

func getButton(text, link string) tgbotapi.InlineKeyboardMarkup {
	kb := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonURL(text, link),
		),
	)
	return kb
}

// Start polls Telegram for updates and processes them one by one. For fast
// updates (commands, plain text, chat member changes) the polling offset is
// advanced, and thereby acknowledged on the next getUpdates call, only after
// the update has been processed. Messages containing links are handed to a
// bounded, per-chat ordered worker queue and are acknowledged once they are
// enqueued; this keeps the bot responsive while a slow link is parsed (up to
// ~80s in the degraded case) at the cost of a small at-least-once window for
// queued (not yet started) jobs on a hard crash. It blocks until ctx is
// cancelled and then waits for in-flight queue workers to return.
func (s *TelegramBot) Start(ctx context.Context) error {
	offset := 0
	retryDelay := time.Second
	q := newWishQueue(wishWorkers, wishQueueCapacity, s.runWishJob)
	s.wishQueue = q
	q.start(ctx)
	defer q.stop()
	for {
		if ctx.Err() != nil {
			return nil
		}
		updates, err := s.telegramBot.GetUpdates(tgbotapi.UpdateConfig{
			Offset:  offset,
			Limit:   1,
			Timeout: 30,
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			delay := pollErrorDelay(err, retryDelay)
			if isConflictError(err) {
				// 409 means another poller or a webhook is consuming updates for
				// this token. Retry, but make the cause unmistakable in the logs.
				log.Printf("telegram bot: getUpdates conflict (409): another poller or webhook is active for this token; only one poller per token is allowed (retry in %s)", delay)
			} else {
				log.Printf("telegram bot: getUpdates failed: %v (retry in %s)", err, delay)
			}
			if !sleepCtx(ctx, delay) {
				return nil
			}
			if retryDelay < 30*time.Second {
				retryDelay *= 2
			}
			continue
		}
		retryDelay = time.Second

		for _, update := range updates {
			if ctx.Err() != nil {
				// Do not acknowledge this or the remaining updates: they were
				// not processed and Telegram will deliver them again.
				return nil
			}
			if err := s.processUpdateSafe(ctx, update); err != nil {
				log.Printf("telegram bot: update %d failed: %v", update.UpdateID, err)
			}
			// Confirm the update only now: fast updates are acknowledged after
			// they have been handled, link updates after their job was enqueued.
			// The new offset is sent to Telegram with the next getUpdates call.
			if update.UpdateID >= offset {
				offset = update.UpdateID + 1
			}
		}
	}
}

// pollErrorDelay picks the delay before retrying getUpdates. Telegram 429
// responses carry retry_after; conflicts (another poller or a webhook) back off
// more aggressively to avoid log spam.
func pollErrorDelay(err error, fallback time.Duration) time.Duration {
	var apiErr *tgbotapi.Error
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case http.StatusTooManyRequests:
			if apiErr.RetryAfter > 0 {
				return time.Duration(apiErr.RetryAfter+1) * time.Second
			}
		case http.StatusConflict:
			return 30 * time.Second
		}
	}
	return fallback
}

// isConflictError reports a Telegram 409, which means another poller (second
// bot instance) or a configured webhook is consuming updates for this token.
func isConflictError(err error) bool {
	var apiErr *tgbotapi.Error
	return errors.As(err, &apiErr) && apiErr.Code == http.StatusConflict
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// processUpdateSafe turns a panic in an update handler into an error so a
// single malformed update cannot kill the polling loop.
func (s *TelegramBot) processUpdateSafe(ctx context.Context, update tgbotapi.Update) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("telegram bot: panic while processing update %d: %v\n%s", update.UpdateID, r, debug.Stack())
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return s.processUpdate(ctx, update)
}

func (s *TelegramBot) processUpdate(ctx context.Context, update tgbotapi.Update) error {
	if update.InlineQuery != nil {
		lang := update.InlineQuery.From.LanguageCode

		inlineMessage := update.InlineQuery.Query
		inlineMessage = strings.Trim(inlineMessage, " @")
		if inlineMessage == "" {
			return nil
		}
		wishlist, err := s.container.Wishlist.Get(ctx, wishlistPkg.ID(inlineMessage))
		if err != nil {
			return nil
		}

		postText := wishlist.Title + "\n\n" + wishlist.Description
		article := tgbotapi.NewInlineQueryResultArticle(update.InlineQuery.ID, wishlist.Title, postText)
		button := getButton(s.translator.Translate(lang, "open_wishlist")+"!", s.miniAppUrl+"?startapp="+string(wishlist.ID))
		article.ReplyMarkup = &button
		article.Description = wishlist.Description
		article.ThumbURL = "https://png.pngtree.com/png-vector/20221121/ourmid/pngtree-comicstyle-wishlist-icon-with-splash-effect-health-sign-add-vector-png-image_41870708.jpg"

		answer := tgbotapi.InlineConfig{
			InlineQueryID: update.InlineQuery.ID,
			IsPersonal:    true,
			Results:       []interface{}{article},
		}
		_, err = s.telegramBot.Send(answer)
		if err != nil && err.Error() != "json: cannot unmarshal bool into Go value of type tgbotapi.Message" {
			log.Println(err)
		}
		fmt.Println("Call InlineQuery")
	}

	if update.MyChatMember != nil {
		if update.MyChatMember.NewChatMember.Status == "member" {
			// waiting for render "/start" message
			time.Sleep(time.Millisecond * 200)

			err := s.checkAndRegisterUser(ctx, update.MyChatMember.From, update.MyChatMember.Chat)
			if err != nil {
				return err
			}

			tgUserID := update.MyChatMember.From.ID
			tgChatID := update.MyChatMember.Chat.ID
			if err := s.checkUpdates(ctx, tgUserID, tgChatID); err != nil {
				log.Println(err)
			}
		} else if update.MyChatMember.NewChatMember.Status == "kicked" {
			// TODO: remove notify channel
		}
	}

	if update.Message != nil {
		if update.Message.From == nil || update.Message.Chat == nil {
			log.Printf("telegram bot: skipping message without from/chat in update %d", update.UpdateID)
			return nil
		}
		cmd := commandName(update.Message)
		if cmd == "stats_week" && update.Message.Chat.ID == 39439763 {
			stats, err := s.container.User.GetDailyStats(ctx, time.Hour*24*7)
			if err != nil {
				log.Println(err)
			}
			msgStr := ""
			for _, stat := range stats {
				msgStr += stat.String() + "\n"
			}
			msg := tgbotapi.NewMessage(update.Message.Chat.ID, "```\n"+msgStr+"\n```")
			msg.ParseMode = tgbotapi.ModeMarkdown
			if err := s.sendWithRetry(ctx, msg, "stats_week"); err != nil {
				log.Println(err)
			}
			return nil
		}
		lang := update.Message.From.LanguageCode
		err := s.checkAndRegisterUser(ctx, *update.Message.From, *update.Message.Chat)
		if err != nil {
			return err
		}
		if cmd == "start" {
			msg := tgbotapi.NewMessage(update.Message.Chat.ID, s.translator.Translate(lang, "tip_1"))
			msg.ParseMode = tgbotapi.ModeMarkdown
			msg.DisableNotification = true
			if err := s.sendWithRetry(ctx, msg, "start tips"); err != nil {
				log.Println(err)
			}
			return nil
		}
		urlsParser := xurls.Relaxed
		urls := urlsParser.FindAllString(update.Message.Text, -1)
		if len(urls) == 0 {
			msg := tgbotapi.NewMessage(update.Message.Chat.ID, s.translator.Translate(lang, "tip_2"))
			msg.ParseMode = tgbotapi.ModeMarkdown
			msg.DisableNotification = true
			if err := s.sendWithRetry(ctx, msg, "text tips"); err != nil {
				log.Println(err)
			}
			return nil
		}

		// Hand the links to the bounded per-chat queue: parsing can take tens
		// of seconds and must not block the polling loop. The update is
		// acknowledged after the job is enqueued (see Start).
		s.dispatchWishJob(ctx, update.UpdateID, *update.Message.From, *update.Message.Chat, lang, urls)
	}

	return nil
}

// commandName returns the lower-cased bot command of a message. It accepts
// both "/start" and the group form "/start@botusername" (with or without the
// bot_command entity).
func commandName(msg *tgbotapi.Message) string {
	if msg == nil {
		return ""
	}
	if msg.IsCommand() {
		return strings.ToLower(msg.Command())
	}
	text := strings.TrimSpace(msg.Text)
	if !strings.HasPrefix(text, "/") {
		return ""
	}
	if i := strings.IndexAny(text, " \t\n"); i >= 0 {
		text = text[:i]
	}
	text = strings.TrimPrefix(text, "/")
	if i := strings.Index(text, "@"); i >= 0 {
		text = text[:i]
	}
	return strings.ToLower(text)
}

// dispatchWishJob sends an immediate processing acknowledgement and enqueues
// the link(s) for ordered background processing. If the queue stays full the
// user is told explicitly instead of the link being dropped silently.
func (s *TelegramBot) dispatchWishJob(ctx context.Context, updateID int, from tgbotapi.User, chat tgbotapi.Chat, lang string, urls []string) {
	texts := processingTexts(lang)
	ack := tgbotapi.NewMessage(chat.ID, texts.processing)
	ack.DisableNotification = true
	if err := s.sendWithRetry(ctx, ack, "processing ack"); err != nil {
		log.Printf("telegram bot: processing ack not delivered chat_id=%d: %v", chat.ID, err)
	}
	if s.wishQueue == nil {
		// Not started through Start: process synchronously so no link is lost.
		s.createWishItemsFromUrls(ctx, urls, from.ID, chat.ID)
		return
	}
	enqueueCtx, cancel := context.WithTimeout(ctx, wishQueueEnqueueTimeout)
	defer cancel()
	err := s.wishQueue.enqueue(enqueueCtx, wishJob{
		updateID: updateID,
		chatID:   chat.ID,
		userID:   from.ID,
		urls:     urls,
	})
	if err == nil {
		return
	}
	if ctx.Err() != nil {
		// Shutting down: the update was not acknowledged, Telegram will resend
		// it after restart.
		return
	}
	log.Printf("telegram bot: wish queue rejected update %d: %v", updateID, err)
	busy := tgbotapi.NewMessage(chat.ID, texts.busy)
	busy.DisableNotification = true
	if sendErr := s.sendWithRetry(ctx, busy, "queue busy notice"); sendErr != nil {
		log.Printf("telegram bot: busy notice not delivered chat_id=%d: %v", chat.ID, sendErr)
	}
}

type processingLabels struct {
	processing string
	busy       string
}

func processingTexts(lang string) processingLabels {
	if strings.HasPrefix(strings.ToLower(lang), "ru") {
		return processingLabels{
			processing: "⏳ Обрабатываю ссылку…",
			busy:       "Сейчас обрабатываю слишком много ссылок. Пожалуйста, отправьте ссылку ещё раз через минуту.",
		}
	}
	return processingLabels{
		processing: "⏳ Processing the link…",
		busy:       "Too many links are being processed right now. Please send the link again in a minute.",
	}
}

func (s *TelegramBot) checkAndRegisterUser(ctx context.Context, tgUser tgbotapi.User, tgChat tgbotapi.Chat) error {
	userSocialID := authPkg.SocialID(null.NewString(strconv.Itoa(int(tgUser.ID)), true))

	auth, err := s.container.Auth.Get(ctx, authPkg.MethodTelegram, userSocialID)
	if err != nil {
		if !errors.Is(err, authPkg.ErrNotFound) {
			return err
		}
	}
	if auth == nil {
		err = s.register(ctx, tgUser, tgChat)
		if err != nil {
			return err
		}

		button := getButton(" 🎁"+s.translator.Translate(tgUser.LanguageCode, "open_wishlist")+"!", s.miniAppUrl)
		msg := tgbotapi.NewMessage(tgChat.ID, s.translator.Translate(tgUser.LanguageCode, "welcome_message"))
		msg.ReplyMarkup = &button
		msg.DisableNotification = true
		if err := s.sendWithRetry(ctx, msg, "welcome message"); err != nil {
			log.Println(err)
		}

	}

	return nil
}

func (s *TelegramBot) checkUpdates(ctx context.Context, tgUserID, tgChatID int64) error {
	userSocialID := authPkg.SocialID(null.NewString(strconv.Itoa(int(tgUserID)), true))
	auth, err := s.container.Auth.Get(ctx, authPkg.MethodTelegram, userSocialID)
	if err != nil {
		return err
	}

	avatar, err := s.createAvatarImage(ctx, tgUserID)
	if err != nil {
		return err
	}
	if avatar == nil {
		return nil
	}

	user, err := s.container.User.Get(ctx, auth.UserID)
	if err != nil {
		return err
	}
	if user.NotifyType == nil {
		tgType := notify.TypeTelegram
		channelID := strconv.Itoa(int(tgChatID))
		user.NotifyType = &tgType
		user.NotifyChannelID = &channelID
		err = s.container.User.Update(ctx, user)
		if err != nil {
			return err
		}
	}
	wishlists, err := s.container.Wishlist.GetByUserID(ctx, user.ID)
	if err != nil {
		return err
	}
	wishlist := wishlists.GetDefault()
	if wishlist.Avatar == nil || (wishlist.Avatar != nil && *wishlist.Avatar == defaultAvatarImageID) {
		wishlist.Avatar = &avatar.ID
		err = s.container.Wishlist.Update(ctx, wishlist)
		if err != nil {
			return err
		}
	}

	return nil
}

func (s *TelegramBot) register(ctx context.Context, tgUser tgbotapi.User, tgChat tgbotapi.Chat) error {
	method := authPkg.MethodTelegram
	userSocialID := authPkg.SocialID(null.NewString(strconv.Itoa(int(tgUser.ID)), true))
	createAuthTransaction, err := s.container.Auth.MakeCreateTransaction(ctx, method, userSocialID)
	if err != nil {
		return err
	}

	defer func() {
		if createAuthTransaction != nil {
			_ = createAuthTransaction.Rollback()
		}
	}()

	// Re-check under the per-user advisory lock: a concurrent first request
	// (miniapp or bot update) may have registered this user already.
	existing, err := s.container.Auth.GetByTransaction(ctx, createAuthTransaction, method, userSocialID)
	if err == nil && existing != nil {
		return nil
	}
	if err != nil && !errors.Is(err, authPkg.ErrNotFound) {
		return err
	}

	notifyTg := notify.TypeTelegram
	notifyChannel := strconv.Itoa(int(tgChat.ID))
	user := &userPkg.User{
		FullName:        tgUser.FirstName + " " + tgUser.LastName,
		Language:        userPkg.Language(tgUser.LanguageCode),
		NotifyType:      &notifyTg,
		NotifyChannelID: &notifyChannel,
	}

	err = s.container.User.CreateByTransaction(ctx, createAuthTransaction, user)
	if err != nil {
		return err
	}

	wishlistId := strconv.Itoa(int(tgUser.ID))
	if tgUser.UserName != "" {
		wishlistId = tgUser.UserName
	}

	name := tgUser.UserName
	if name == "" {
		name = tgUser.FirstName
	}
	avatarID := defaultAvatarImageID
	newWishlist := &wishlistPkg.Wishlist{
		ID:          wishlistPkg.ID(wishlistId),
		UserID:      user.ID,
		IsDefault:   true,
		Title:       s.translator.Translate(string(user.Language), "wishlist_title") + " — " + name,
		Description: s.translator.Translate(string(user.Language), "init_description"),
		IsArchived:  false,
		Avatar:      &avatarID,
	}

	err = s.container.Wishlist.CreateByTransaction(ctx, createAuthTransaction, newWishlist)
	if err != nil {
		return err
	}

	auth := &authPkg.Auth{
		Method:   method,
		SocialID: userSocialID,
		UserID:   user.ID,
	}
	err = s.container.Auth.CreateByTransaction(ctx, createAuthTransaction, auth)
	if err != nil {
		return err
	}
	if createAuthTransaction != nil {
		if err = createAuthTransaction.Commit(); err != nil {
			return err
		}
		createAuthTransaction = nil
	}

	return nil
}

func (s *TelegramBot) createAvatarImage(ctx context.Context, tgUserId int64) (*imagePkg.Image, error) {
	resp, err := s.telegramBot.GetUserProfilePhotos(tgbotapi.UserProfilePhotosConfig{
		UserID: tgUserId,
		Offset: 0,
		Limit:  1,
	})
	if err != nil {
		return nil, err
	}
	if resp.TotalCount <= 0 {
		return nil, nil
	}

	maxSizeFile := resp.Photos[0][len(resp.Photos[0])-1]
	fileUrl, err := s.telegramBot.GetFileDirectURL(maxSizeFile.FileID)
	if err != nil {
		return nil, err
	}

	return s.createImageFromUrl(ctx, fileUrl)
}

func (s *TelegramBot) createImageFromUrl(ctx context.Context, fileUrl string) (*imagePkg.Image, error) {
	httpClient := http.Client{Timeout: 60 * time.Second}
	httpResp, err := httpClient.Get(fileUrl)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = httpResp.Body.Close()
	}()

	return s.createImage(ctx, httpResp.Body)
}

func (s *TelegramBot) createImageFromBytes(ctx context.Context, data []byte) (*imagePkg.Image, error) {
	return s.createImage(ctx, bytes.NewReader(data))
}

func (s *TelegramBot) createImage(ctx context.Context, reader io.Reader) (*imagePkg.Image, error) {
	var body bytes.Buffer
	copyBody := io.TeeReader(reader, &body)
	httpImage, _, err := image.Decode(copyBody)
	if err != nil {
		return nil, err
	}

	aHash, err := goimagehash.AverageHash(httpImage)
	if err != nil {
		return nil, err
	}
	dHash, err := goimagehash.DifferenceHash(httpImage)
	if err != nil {
		return nil, err
	}
	pHash, err := goimagehash.PerceptionHash(httpImage)
	if err != nil {
		return nil, err
	}

	imgSizes, err := s.container.File.UploadPhoto(ctx, &body)
	if err != nil {
		return nil, err
	}
	sizes := make([]imagePkg.Size, len(imgSizes))
	for i, imgSize := range imgSizes {
		sizes[i] = imagePkg.Size{
			Width:    imgSize.Width,
			Height:   imgSize.Height,
			FileLink: imgSize.Link,
		}
	}

	image := &imagePkg.Image{
		FileLink: imgSizes[len(imgSizes)-1].Link,
		Width:    uint(httpImage.Bounds().Dx()),
		Height:   uint(httpImage.Bounds().Dy()),
		Hash: imagePkg.Hash{
			AHash: aHash.ToString(),
			DHash: dHash.ToString(),
			PHash: pHash.ToString(),
		},
		Sizes: sizes,
	}
	err = s.container.Image.Create(ctx, image)
	if err != nil {
		return nil, err
	}
	return image, nil
}

// sendMaxAttempts bounds retries for a single outbound message so a long
// Telegram outage cannot block a worker or the polling loop indefinitely.
const (
	sendMaxAttempts   = 3
	sendBaseBackoff   = time.Second
	sendMaxBackoff    = 8 * time.Second
	sendMaxRetryAfter = 30 * time.Second
)

// sendWithRetry sends a message via sendMessage, retrying rate limits (429,
// honoring retry_after) and transient failures (5xx, network) with exponential
// backoff. Non-retryable API errors (400/401/403/409) fail immediately. Every
// failed attempt and the final failure are logged so lost confirmations are
// visible in the logs instead of disappearing silently.
func (s *TelegramBot) sendWithRetry(ctx context.Context, msg tgbotapi.MessageConfig, label string) error {
	delay := sendBaseBackoff
	attempts := 0
	var lastErr error
	for attempts < sendMaxAttempts {
		attempts++
		_, err := s.telegramBot.Send(msg)
		if err == nil {
			return nil
		}
		lastErr = err
		if attempts >= sendMaxAttempts || !isRetryableSendError(err) {
			break
		}
		wait := sendRetryDelay(err, delay)
		log.Printf("telegram bot: send %s failed (attempt %d/%d): %v; retrying in %s", label, attempts, sendMaxAttempts, err, wait)
		if !sleepCtx(ctx, wait) {
			log.Printf("telegram bot: send %s aborted after %d attempt(s): %v", label, attempts, lastErr)
			return fmt.Errorf("send %s aborted: %w (last error: %v)", label, ctx.Err(), lastErr)
		}
		delay *= 2
		if delay > sendMaxBackoff {
			delay = sendMaxBackoff
		}
	}
	log.Printf("telegram bot: send %s failed permanently after %d attempt(s): %v", label, attempts, lastErr)
	return lastErr
}

// isRetryableSendError reports whether a sendMessage error is worth retrying:
// 429 rate limits, 5xx server errors and network-level failures.
func isRetryableSendError(err error) bool {
	var apiErr *tgbotapi.Error
	if errors.As(err, &apiErr) {
		return apiErr.Code == http.StatusTooManyRequests || apiErr.Code >= 500
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

// sendRetryDelay returns the wait before the next send attempt. Telegram 429
// responses carry retry_after (capped to keep the total retry time bounded).
func sendRetryDelay(err error, fallback time.Duration) time.Duration {
	var apiErr *tgbotapi.Error
	if errors.As(err, &apiErr) && apiErr.Code == http.StatusTooManyRequests && apiErr.RetryAfter > 0 {
		d := time.Duration(apiErr.RetryAfter+1) * time.Second
		if d > sendMaxRetryAfter {
			return sendMaxRetryAfter
		}
		return d
	}
	return fallback
}

func (s *TelegramBot) sendErrorToChat(ctx context.Context, err error, chatID int64) {
	log.Println(err)
	msg := tgbotapi.NewMessage(chatID,
		"Sorry, I can't do that now. Please, try again later")
	if sendErr := s.sendWithRetry(ctx, msg, fmt.Sprintf("error notice chat_id=%d", chatID)); sendErr != nil {
		log.Println(sendErr)
	}
}

func (s *TelegramBot) createWishItemsFromUrls(ctx context.Context, urls []string, tgUserID, chatID int64) {
	userSocialID := authPkg.SocialID(null.NewString(strconv.Itoa(int(tgUserID)), true))
	auth, err := s.container.Auth.Get(ctx, authPkg.MethodTelegram, userSocialID)
	if err != nil {
		s.sendErrorToChat(ctx, err, chatID)
		return
	}
	var wID *wishlistPkg.ID
	if auth != nil {
		user, err := s.container.User.Get(ctx, auth.UserID)
		if err != nil {
			s.sendErrorToChat(ctx, err, chatID)
			return
		}
		wishlists, err := s.container.Wishlist.GetByUserID(ctx, user.ID)
		if err != nil {
			s.sendErrorToChat(ctx, err, chatID)
			return
		}
		wishlist := wishlists.GetDefault()
		wID = &wishlist.ID
	}

	if wID == nil {
		s.sendErrorToChat(ctx, errors.New("wishlist not found"), chatID)
		return
	}

	user, err := s.container.User.Get(ctx, auth.UserID)
	if err != nil {
		s.sendErrorToChat(ctx, err, chatID)
		return
	}
	lang := string(user.Language)

	resultProductByUrl := make(map[string]*productPkg.Product)
	degradedByUrl := make(map[string]bool)
	for _, url := range urls {
		urlObj, err := urlPkg.Parse(url)
		if err != nil {
			resultProductByUrl[url] = nil
			continue
		}
		if urlObj.Scheme == "" {
			urlObj.Scheme = "https"
		}

		title := ""
		description := ""
		var imageID *imagePkg.ID
		var price *currency.Amount
		degraded := false

		// Marketplaces block server-side requests, so first try marketparse,
		// which routes WB/Ozon/Yandex Market through the browser-based parser
		// when it is configured. Fall back to the plain scrapper otherwise, but
		// remember that the result is degraded so the user can be warned.
		if parsed, err := marketparse.Parse(urlObj.String()); err == nil && parsed != nil && parsed.Title != "" {
			if parsed.BrowserErr != nil {
				degraded = true
				log.Printf("bot: degraded parse host=%s: %v", urlObj.Hostname(), parsed.BrowserErr)
			} else if parsed.Source == "browser-fallback" {
				degraded = true
				log.Printf("bot: degraded parse host=%s: parser used its own fallback", urlObj.Hostname())
			}
			title = parsed.Title
			description = parsed.Description
			if parsed.PriceAmount != "" {
				if amount, err := currency.NewAmount(parsed.PriceAmount, parsed.PriceCurrency); err == nil {
					price = &amount
				} else {
					log.Println("parse price:", err)
				}
			}
			if len(parsed.ImageBytes) > 0 {
				image, err := s.createImageFromBytes(ctx, parsed.ImageBytes)
				if err != nil {
					log.Println("parse image:", err)
				} else {
					imageID = &image.ID
				}
			}
		} else {
			degraded = true
			if err != nil {
				log.Printf("bot: marketparse failed host=%s: %v", urlObj.Hostname(), err)
			} else if parsed == nil {
				log.Printf("bot: marketparse returned no result host=%s", urlObj.Hostname())
			} else {
				log.Printf("bot: marketparse returned empty title host=%s source=%s", urlObj.Hostname(), parsed.Source)
			}
			linkResult, scrapeErr := scrapper.Scrape(urlObj.String(), 5)
			if scrapeErr != nil {
				log.Printf("bot: scrapper fallback failed host=%s: %v", urlObj.Hostname(), scrapeErr)
			}
			if linkResult != nil {
				title = linkResult.Preview.Title
				description = linkResult.Preview.Description
				if len(linkResult.Preview.Images) != 0 {
					image, err := s.createImageFromUrl(ctx, linkResult.Preview.Images[0])
					if err != nil {
						// Keep the wish even if the preview image cannot be fetched.
						log.Printf("bot: scrapper image failed host=%s: %v", urlObj.Hostname(), err)
					} else {
						imageID = &image.ID
					}
				}
			}
		}

		if title == "" {
			title = s.translator.Translate(lang, "wish_by_link")
		}

		titleRunes := []rune(title)
		if len(titleRunes) > productPkg.MaxTitleLength {
			title = string(titleRunes[:productPkg.MaxTitleLength-3]) + "..."
		}

		product := &productPkg.Product{
			Title:       title,
			Description: null.NewString(description, true),
			Url:         null.NewString(urlObj.String(), true),
			ImageID:     imageID,
			Price:       price,
		}

		err = s.container.Product.Create(ctx, product)
		if err != nil {
			log.Printf("bot: create product failed host=%s: %v", urlObj.Hostname(), err)
			resultProductByUrl[url] = nil
			continue
		}
		item := &wishlistPkg.Item{
			ID: wishlistPkg.ItemID{
				WishlistID: *wID,
				ProductID:  product.ID,
			},
			IsBookingAvailable: true,
		}
		err = s.container.Wishlist.AddWishlistItem(ctx, item)
		if err != nil {
			log.Printf("bot: add wishlist item failed host=%s: %v", urlObj.Hostname(), err)
			resultProductByUrl[url] = nil
			continue
		}
		resultProductByUrl[url] = product
		degradedByUrl[url] = degraded
	}

	for url, prod := range resultProductByUrl {
		if prod == nil {
			continue
		}
		description := s.translator.Translate(lang, "empty")
		if prod.Description.String != "" {
			description = prod.Description.String
		}
		messages := s.buildWishAddedMessages(lang, prod.Title, description,
			s.makeLinkToItem(*wID, prod.ID), degradedByUrl[url])
		for _, text := range messages {
			msg := tgbotapi.NewMessage(chatID, text)
			msg.DisableNotification = true
			msg.ParseMode = tgbotapi.ModeHTML
			msg.DisableWebPagePreview = true
			if err := s.sendWithRetry(ctx, msg, fmt.Sprintf("wish confirmation chat_id=%d", chatID)); err != nil {
				log.Printf("telegram bot: send confirmation failed chat_id=%d: %v", chatID, err)
			}
		}
	}
}

const telegramMaxMessageLength = 4096

type wishAddedLabels struct {
	intro   string
	title   string
	desc    string
	footer  string
	warning string
}

func wishAddedTexts(lang string) wishAddedLabels {
	if strings.HasPrefix(strings.ToLower(lang), "ru") {
		return wishAddedLabels{
			intro:   "Желание добавлено в ваш список!",
			title:   "<b>Название:</b>",
			desc:    "<b>Описание:</b>",
			footer:  "Откройте свое новое <a href=\"%s\">Желание</a> чтобы посмотреть его.",
			warning: "⚠️ Не удалось получить полные данные о товаре — желание добавлено по ссылке, информация может быть неполной.",
		}
	}
	return wishAddedLabels{
		intro:   "Wish added to your List!",
		title:   "<b>Title:</b>",
		desc:    "<b>Description:</b>",
		footer:  "Open your new <a href=\"%s\">Wish</a> to see it.",
		warning: "⚠️ Could not fetch full product data — the wish was added by link, some details may be missing.",
	}
}

// buildWishAddedMessages builds one or more HTML-formatted Telegram messages
// for a wish confirmation. User-supplied text is escaped, and messages longer
// than Telegram's 4096-character limit are split into valid HTML chunks.
func (s *TelegramBot) buildWishAddedMessages(lang, title, description, link string, degraded bool) []string {
	labels := wishAddedTexts(lang)
	head := labels.intro + "\n\n"
	if degraded {
		head += labels.warning + "\n\n"
	}
	head += labels.title + "\n" + html.EscapeString(title) + "\n\n" + labels.desc + "\n"
	footer := "\n\n" + fmt.Sprintf(labels.footer, html.EscapeString(link))

	escapedDescription := html.EscapeString(description)
	if utf16Len(head)+utf16Len(escapedDescription)+utf16Len(footer) <= telegramMaxMessageLength {
		return []string{head + escapedDescription + footer}
	}

	chunkLimit := telegramMaxMessageLength - utf16Len(head) - utf16Len(footer) - 16
	if chunkLimit < 1 {
		chunkLimit = 1
	}
	var messages []string
	rest := description
	firstPart := true
	for rest != "" {
		rawChunk, remainder := takeEscapedChunk(rest, chunkLimit)
		escChunk := html.EscapeString(rawChunk)
		switch {
		case firstPart && remainder == "":
			messages = append(messages, head+escChunk+footer)
		case firstPart:
			messages = append(messages, head+escChunk)
		case remainder == "":
			messages = append(messages, escChunk+footer)
		default:
			messages = append(messages, escChunk)
		}
		rest = remainder
		firstPart = false
	}
	if len(messages) == 0 {
		messages = append(messages, head+footer)
	}
	return messages
}

// utf16Len returns the length of s in UTF-16 code units, which is how Telegram
// measures message length (emoji outside the BMP count as two).
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// takeEscapedChunk returns a prefix of raw whose HTML-escaped form fits into
// maxLen UTF-16 code units. When possible it breaks at a newline or space near
// the end of the chunk.
func takeEscapedChunk(raw string, maxLen int) (string, string) {
	used := 0
	lastBreak := -1
	for i, r := range raw {
		l := utf16Len(html.EscapeString(string(r)))
		if i > 0 && used+l > maxLen {
			if lastBreak > 0 {
				return raw[:lastBreak], raw[lastBreak:]
			}
			return raw[:i], raw[i:]
		}
		used += l
		if (r == '\n' || r == ' ') && used >= maxLen/2 {
			lastBreak = i + len(string(r))
		}
	}
	return raw, ""
}

func (s *TelegramBot) makeLinkToItem(wishlistID wishlistPkg.ID, productID productPkg.ID) string {
	miniAppInternalRoute := "/wishlists/" + string(wishlistID) + "/items/" + string(productID)

	queryBase64 := base64.StdEncoding.EncodeToString([]byte(miniAppInternalRoute))
	return s.miniAppUrl + "?startapp=-" + queryBase64
}
