package bot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	urlPkg "net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func TestBuildWishAddedMessagesEscapesUserText(t *testing.T) {
	title := "Товар _100%_ * [x] <b>"
	description := "Описание с _звёздочками_ и [скобками](url) & <tag> \"кавычки\" `код`"
	link := "https://example.com/?startapp=-abc"

	messages := s().buildWishAddedMessages("ru", title, description, link, true)
	if len(messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(messages))
	}
	msg := messages[0]
	if !strings.Contains(msg, html.EscapeString(title)) {
		t.Errorf("escaped title missing from message: %q", msg)
	}
	if !strings.Contains(msg, html.EscapeString(description)) {
		t.Errorf("escaped description missing from message: %q", msg)
	}
	if strings.Contains(msg, "<tag>") {
		t.Errorf("raw HTML from description leaked into message: %q", msg)
	}
	if !strings.Contains(msg, "&lt;tag&gt;") || !strings.Contains(msg, "&amp;") {
		t.Errorf("description was not HTML-escaped: %q", msg)
	}
	if !strings.Contains(msg, "⚠️") {
		t.Errorf("degraded confirmation must contain a warning: %q", msg)
	}
	if !strings.Contains(msg, "<b>Описание:</b>") || !strings.Contains(msg, "<a href=") {
		t.Errorf("expected HTML labels and link in message: %q", msg)
	}
	if utf16Len(msg) > telegramMaxMessageLength {
		t.Errorf("message length %d exceeds limit", utf16Len(msg))
	}

	normal := s().buildWishAddedMessages("ru", title, description, link, false)
	if len(normal) != 1 {
		t.Fatalf("expected 1 normal message, got %d", len(normal))
	}
	if strings.Contains(normal[0], "⚠️") {
		t.Errorf("normal confirmation must not contain a warning: %q", normal[0])
	}
}

func TestBuildWishAddedMessagesSplitsLongDescription(t *testing.T) {
	description := strings.Repeat("Товар _со скидкой_ & <акция> 😀 ", 400)
	if utf16Len(description) <= telegramMaxMessageLength {
		t.Fatalf("test description is not long enough: %d", utf16Len(description))
	}

	messages := s().buildWishAddedMessages("ru", "Заголовок", description, "https://example.com/?startapp=-abc", false)
	if len(messages) < 2 {
		t.Fatalf("expected multiple messages, got %d", len(messages))
	}

	const descMarker = "<b>Описание:</b>\n"
	const footerMarker = "\n\nОткройте свое новое"
	var rebuilt strings.Builder
	for i, msg := range messages {
		if l := utf16Len(msg); l > telegramMaxMessageLength {
			t.Errorf("message %d length %d exceeds %d", i, l, telegramMaxMessageLength)
		}
		if i == 0 && !strings.Contains(msg, "<b>Название:</b>") {
			t.Errorf("first message is missing the title: %q", msg)
		}
		if i == len(messages)-1 && !strings.Contains(msg, footerMarker) {
			t.Errorf("last message is missing the link footer: %q", msg)
		}
		part := msg
		if idx := strings.Index(part, descMarker); idx >= 0 {
			part = part[idx+len(descMarker):]
		}
		if idx := strings.Index(part, footerMarker); idx >= 0 {
			part = part[:idx]
		}
		rebuilt.WriteString(html.UnescapeString(part))
	}
	if rebuilt.String() != description {
		t.Errorf("description was not preserved across chunks: got %d chars, want %d",
			utf16Len(rebuilt.String()), utf16Len(description))
	}
}

func TestStartAcknowledgesAfterProcessing(t *testing.T) {
	var calls int32
	var secondOffset string
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"Test","username":"test_bot"}}`))
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			_ = r.ParseForm()
			n := atomic.AddInt32(&calls, 1)
			if n == 1 {
				if got := r.Form.Get("offset"); got != "0" && got != "" {
					t.Errorf("first getUpdates offset = %q, want 0/empty", got)
				}
				_, _ = w.Write([]byte(`{"ok":true,"result":[{"update_id":41}]}`))
				return
			}
			secondOffset = r.Form.Get("offset")
			cancel()
			_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	api, err := tgbotapi.NewBotAPIWithClient("TOKEN", srv.URL+"/bot%s/%s", srv.Client())
	if err != nil {
		t.Fatalf("NewBotAPIWithClient: %v", err)
	}
	b := &TelegramBot{telegramBot: api}

	done := make(chan error, 1)
	go func() { done <- b.Start(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Start returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Start did not stop after context cancellation")
	}
	if secondOffset != "42" {
		t.Errorf("getUpdates offset after processing update 41 = %q, want 42", secondOffset)
	}
}

func TestProcessUpdateSafeRecoversPanic(t *testing.T) {
	update := tgbotapi.Update{
		UpdateID:    7,
		InlineQuery: &tgbotapi.InlineQuery{ID: "1", Query: "wishlist"},
	}
	// s().container is nil, so handling this inline query panics; the wrapper
	// must convert the panic into an error instead of crashing the loop.
	err := s().processUpdateSafe(context.Background(), update)
	if err == nil {
		t.Fatal("expected an error from the recovered panic")
	}
}

func TestPollErrorDelay(t *testing.T) {
	if got := pollErrorDelay(&tgbotapi.Error{Code: 429, ResponseParameters: tgbotapi.ResponseParameters{RetryAfter: 5}}, time.Second); got != 6*time.Second {
		t.Errorf("429 delay = %s, want 6s", got)
	}
	if got := pollErrorDelay(&tgbotapi.Error{Code: 409}, time.Second); got != 30*time.Second {
		t.Errorf("409 delay = %s, want 30s", got)
	}
	if got := pollErrorDelay(errors.New("boom"), 2*time.Second); got != 2*time.Second {
		t.Errorf("generic delay = %s, want 2s", got)
	}
}

func s() *TelegramBot { return &TelegramBot{} }

func TestCommandNameHandlesBotUsername(t *testing.T) {
	cases := []struct {
		name string
		msg  *tgbotapi.Message
		want string
	}{
		{"plain start", &tgbotapi.Message{Text: "/start"}, "start"},
		{"start at bot", &tgbotapi.Message{Text: "/start@some_bot"}, "start"},
		{"start at bot with entity", &tgbotapi.Message{
			Text:     "/START@some_bot",
			Entities: []tgbotapi.MessageEntity{{Type: "bot_command", Offset: 0, Length: len("/START@some_bot")}},
		}, "start"},
		{"start with payload", &tgbotapi.Message{Text: "/start abc"}, "start"},
		{"stats_week at bot", &tgbotapi.Message{Text: "/stats_week@bot"}, "stats_week"},
		{"not a command", &tgbotapi.Message{Text: "hello"}, ""},
		{"url", &tgbotapi.Message{Text: "https://example.com/item"}, ""},
		{"slash only", &tgbotapi.Message{Text: "/"}, ""},
	}
	for _, tc := range cases {
		if got := commandName(tc.msg); got != tc.want {
			t.Errorf("%s: commandName(%q) = %q, want %q", tc.name, tc.msg.Text, got, tc.want)
		}
	}
	if got := commandName(nil); got != "" {
		t.Errorf("commandName(nil) = %q, want empty", got)
	}
}

func TestProcessUpdateSkipsMessageWithoutFrom(t *testing.T) {
	// Channel posts and anonymous admin messages can arrive without From.
	update := tgbotapi.Update{
		UpdateID: 9,
		Message: &tgbotapi.Message{
			Chat: &tgbotapi.Chat{ID: 55},
			Text: "https://example.com/item",
		},
	}
	if err := s().processUpdateSafe(context.Background(), update); err != nil {
		t.Fatalf("message without From must be skipped without panic/error, got: %v", err)
	}
}

func TestSendWithRetryRetries429ThenSucceeds(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"Test","username":"test_bot"}}`))
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			n := atomic.AddInt32(&calls, 1)
			if n == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 1"}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1,"chat":{"id":1},"text":"ok"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	api, err := tgbotapi.NewBotAPIWithClient("TOKEN", srv.URL+"/bot%s/%s", srv.Client())
	if err != nil {
		t.Fatalf("NewBotAPIWithClient: %v", err)
	}
	b := &TelegramBot{telegramBot: api}

	start := time.Now()
	if err := b.sendWithRetry(context.Background(), tgbotapi.NewMessage(1, "hi"), "test"); err != nil {
		t.Fatalf("sendWithRetry returned error: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Errorf("sendMessage calls = %d, want 2 (one 429 retry)", got)
	}
	if elapsed := time.Since(start); elapsed < 500*time.Millisecond {
		t.Errorf("retry happened too fast (%s), expected backoff", elapsed)
	}
}

func TestSendWithRetryDoesNotRetry400(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"Test","username":"test_bot"}}`))
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			atomic.AddInt32(&calls, 1)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: message is too long"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	api, err := tgbotapi.NewBotAPIWithClient("TOKEN", srv.URL+"/bot%s/%s", srv.Client())
	if err != nil {
		t.Fatalf("NewBotAPIWithClient: %v", err)
	}
	b := &TelegramBot{telegramBot: api}
	if err := b.sendWithRetry(context.Background(), tgbotapi.NewMessage(1, "hi"), "test"); err == nil {
		t.Fatal("expected error for 400 response")
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Errorf("sendMessage calls = %d, want 1 (400 must not be retried)", got)
	}
}

func TestSendRetryDelayAndRetryable(t *testing.T) {
	if d := sendRetryDelay(&tgbotapi.Error{Code: 429, ResponseParameters: tgbotapi.ResponseParameters{RetryAfter: 4}}, time.Second); d != 5*time.Second {
		t.Errorf("429 retry delay = %s, want 5s", d)
	}
	if d := sendRetryDelay(&tgbotapi.Error{Code: 429, ResponseParameters: tgbotapi.ResponseParameters{RetryAfter: 120}}, time.Second); d != sendMaxRetryAfter {
		t.Errorf("429 retry delay cap = %s, want %s", d, sendMaxRetryAfter)
	}
	if d := sendRetryDelay(&tgbotapi.Error{Code: 500}, 2*time.Second); d != 2*time.Second {
		t.Errorf("generic retry delay = %s, want 2s", d)
	}
	if isRetryableSendError(&tgbotapi.Error{Code: 400}) || isRetryableSendError(&tgbotapi.Error{Code: 403}) {
		t.Error("4xx errors other than 429 must not be retryable")
	}
	if !isRetryableSendError(&tgbotapi.Error{Code: 429}) || !isRetryableSendError(&tgbotapi.Error{Code: 502}) {
		t.Error("429 and 5xx must be retryable")
	}
	if !isRetryableSendError(&urlPkg.Error{Op: "Post", URL: "http://example.com", Err: errors.New("connection refused")}) {
		t.Error("network errors must be retryable")
	}
}

func TestWishQueuePerChatOrderAndBoundedWorkers(t *testing.T) {
	const jobsPerChat = 3
	var mu sync.Mutex
	running, maxRunning := 0, 0
	var order []string
	handler := func(ctx context.Context, job wishJob) {
		mu.Lock()
		running++
		if running > maxRunning {
			maxRunning = running
		}
		mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		mu.Lock()
		order = append(order, fmt.Sprintf("%d:%s", job.chatID, job.urls[0]))
		running--
		mu.Unlock()
	}

	q := newWishQueue(2, 16, handler)
	ctx, cancel := context.WithCancel(context.Background())
	q.start(ctx)
	for i := 0; i < jobsPerChat; i++ {
		label := fmt.Sprintf("%c", 'a'+i)
		for _, chatID := range []int64{1, 2} {
			if err := q.enqueue(ctx, wishJob{chatID: chatID, urls: []string{label}}); err != nil {
				t.Fatalf("enqueue: %v", err)
			}
		}
	}
	waitFor(t, 5*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(order) == 2*jobsPerChat
	})
	cancel()
	q.stop()

	mu.Lock()
	defer mu.Unlock()
	if maxRunning > 2 {
		t.Errorf("max concurrent jobs = %d, want <= 2", maxRunning)
	}
	if maxRunning != 2 {
		t.Errorf("max concurrent jobs = %d, want 2 (chats should run in parallel)", maxRunning)
	}
	for _, chatID := range []int64{1, 2} {
		prefix := fmt.Sprintf("%d:", chatID)
		var got []string
		for _, entry := range order {
			if strings.HasPrefix(entry, prefix) {
				got = append(got, strings.TrimPrefix(entry, prefix))
			}
		}
		if strings.Join(got, ",") != "a,b,c" {
			t.Errorf("chat %d order = %v, want [a b c]", chatID, got)
		}
	}
}

func TestWishQueueRejectsWhenFull(t *testing.T) {
	block := make(chan struct{})
	started := make(chan struct{}, 1)
	handler := func(ctx context.Context, job wishJob) {
		started <- struct{}{}
		<-block
	}
	q := newWishQueue(1, 2, handler)
	ctx, cancel := context.WithCancel(context.Background())
	q.start(ctx)

	if err := q.enqueue(ctx, wishJob{chatID: 1, urls: []string{"a"}}); err != nil {
		t.Fatalf("first enqueue: %v", err)
	}
	<-started
	if err := q.enqueue(ctx, wishJob{chatID: 1, urls: []string{"b"}}); err != nil {
		t.Fatalf("second enqueue: %v", err)
	}
	shortCtx, cancelShort := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancelShort()
	if err := q.enqueue(shortCtx, wishJob{chatID: 1, urls: []string{"c"}}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("third enqueue error = %v, want context.DeadlineExceeded for a full queue", err)
	}
	close(block)
	cancel()
	q.stop()
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}
