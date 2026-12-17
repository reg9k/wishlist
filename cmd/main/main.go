package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/grulex/go-wishlist/bot"
	configPkg "github.com/grulex/go-wishlist/config"
	"github.com/grulex/go-wishlist/container"
	"github.com/grulex/go-wishlist/db"
	"github.com/grulex/go-wishlist/http"
	notifysubscriber "github.com/grulex/go-wishlist/pkg/notify/subscriber"
	"github.com/jmoiron/sqlx"
	"log"
	stdhttp "net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"
)

func main() {
	config := configPkg.InitFromEnv()
	if config.TelegramBotToken == "" {
		log.Fatal("env TELEGRAM_BOT_TOKEN is not set")
	}

	var serviceContainer *container.ServiceContainer
	if config.IsPgEnabled {
		dbConfig := db.Config{
			Host:     config.PgHost,
			Port:     config.PgPort,
			Database: config.PgDatabase,
			User:     config.PgUser,
			Password: config.PgPassword,
		}
		dbConnect, err := db.CreateDBConnection(dbConfig)
		if err != nil {
			log.Fatal(err)
		}
		defer func(dbConnect *sqlx.DB) {
			_ = dbConnect.Close()
		}(dbConnect)
		serviceContainer = container.NewServiceContainer(dbConnect, config)
	} else {
		serviceContainer = container.NewInMemoryServiceContainer()
	}

	server := http.NewServer(":8080", serviceContainer, config)

	serverErr := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				serverErr <- fmt.Errorf("http server panic: %v", r)
			}
		}()
		if err := server.Run(); err != nil {
			serverErr <- err
			return
		}
		serverErr <- stdhttp.ErrServerClosed
	}()

	// The bot runs under a supervisor: init/polling failures are retried with
	// capped exponential backoff instead of leaving the bot silently dead while
	// the HTTP API stays up. DISABLE_TELEGRAM_BOT keeps working for dev.
	botCtx, stopBot := context.WithCancel(context.Background())
	defer stopBot()
	botDone := make(chan struct{})
	if os.Getenv("DISABLE_TELEGRAM_BOT") == "1" {
		log.Println("telegram bot disabled by DISABLE_TELEGRAM_BOT")
		close(botDone)
	} else {
		go func() {
			defer close(botDone)
			runTelegramBot(botCtx, config.TelegramBotToken, config.TelegramMiniAppUrl, serviceContainer)
		}()
	}

	if err := initEventSubscribers(serviceContainer); err != nil {
		log.Fatal(err)
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				fmt.Println("Event manager recovered. Panic:\n", r)
			}
		}()
		if err := serviceContainer.EventManager.StartHandling(context.Background()); err != nil {
			log.Println(err)
		}
	}()

	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)

	exitCode := 0
	select {
	case sig := <-c:
		log.Printf("shutdown: signal %s received", sig)
	case err := <-serverErr:
		// ListenAndServe only returns before a shutdown signal when the server
		// could not start (e.g. port in use). Do not keep running without an
		// API: fail loudly and exit non-zero so the supervisor restarts us.
		if err != nil && !errors.Is(err, stdhttp.ErrServerClosed) {
			log.Printf("http server failed: %v", err)
			exitCode = 1
		}
	}
	stopBot()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second*15)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Printf("http server: graceful shutdown error: %v", err)
		exitCode = 1
	}
	if err := serviceContainer.EventManager.Stop(ctx); err != nil {
		log.Printf("event manager: stop error: %v", err)
	}
	select {
	case <-botDone:
	case <-ctx.Done():
		log.Println("telegram bot: shutdown timed out waiting for the polling loop")
	}
	log.Println("shutting down")
	os.Exit(exitCode)
}

// runTelegramBot supervises the bot: it (re)creates the API client and runs the
// polling loop, restarting with capped exponential backoff after any init
// failure, polling exit or recovered panic.
func runTelegramBot(ctx context.Context, token, miniAppUrl string, serviceContainer *container.ServiceContainer) {
	const (
		minBackoff = time.Second
		maxBackoff = time.Minute
	)
	backoff := minBackoff
	for ctx.Err() == nil {
		err := runTelegramBotOnce(ctx, token, miniAppUrl, serviceContainer)
		if ctx.Err() != nil {
			log.Println("telegram bot: stopped")
			return
		}
		log.Printf("telegram bot: stopped: %v (restarting in %s)", err, backoff)
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func runTelegramBotOnce(ctx context.Context, token, miniAppUrl string, serviceContainer *container.ServiceContainer) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("telegram bot: recovered panic: %v\n%s", r, debug.Stack())
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	b, err := bot.NewTelegramBot(token, miniAppUrl, serviceContainer)
	if err != nil {
		return fmt.Errorf("init: %w", err)
	}
	return b.Start(ctx)
}

func initEventSubscribers(container *container.ServiceContainer) error {
	notifySubscriber := notifysubscriber.NewSubscriberForNotify()

	notifySubscriber.Subscribe(container.EventManager)
	return nil
}
