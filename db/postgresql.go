package db

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Host     string
	Port     uint16
	Database string
	User     string
	Password string
}

// Pool defaults. They are deliberately modest: PostgreSQL max_connections is
// 100 and the backend container has 256 MiB of memory.
const (
	defaultMaxOpenConns    = 20
	defaultMaxIdleConns    = 10
	defaultConnMaxLifetime = 30 * time.Minute
	defaultConnMaxIdleTime = 5 * time.Minute
	defaultConnectTimeout  = 120 * time.Second
	pingTimeout            = 3 * time.Second
	maxRetryBackoff        = 5 * time.Second
)

func envInt(name string, def int) int {
	if raw := strings.TrimSpace(os.Getenv(name)); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			return v
		}
	}
	return def
}

func envSeconds(name string, def time.Duration) time.Duration {
	if raw := strings.TrimSpace(os.Getenv(name)); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			return time.Duration(v) * time.Second
		}
	}
	return def
}

// CreateDBConnection connects to PostgreSQL, retrying with exponential
// backoff while the database is still starting (BE-08). The old behaviour was
// a single Ping followed by log.Fatal in main, which crashed the process when
// the backend started before Postgres (e.g. right after a reboot).
func CreateDBConnection(config Config) (*sqlx.DB, error) {
	return CreateDBConnectionContext(context.Background(), config)
}

func CreateDBConnectionContext(ctx context.Context, config Config) (*sqlx.DB, error) {
	connConfig := parseConfig(config)
	nativeDB := stdlib.OpenDB(*connConfig)
	nativeDB.SetMaxOpenConns(envInt("PG_MAX_OPEN_CONNS", defaultMaxOpenConns))
	nativeDB.SetMaxIdleConns(envInt("PG_MAX_IDLE_CONNS", defaultMaxIdleConns))
	nativeDB.SetConnMaxLifetime(envSeconds("PG_CONN_MAX_LIFETIME_SECONDS", defaultConnMaxLifetime))
	nativeDB.SetConnMaxIdleTime(envSeconds("PG_CONN_MAX_IDLE_SECONDS", defaultConnMaxIdleTime))

	timeout := envSeconds("DB_CONNECT_TIMEOUT_SECONDS", defaultConnectTimeout)
	deadline := time.Now().Add(timeout)
	backoff := time.Second
	attempt := 0
	var lastErr error
	for {
		attempt++
		pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
		err := nativeDB.PingContext(pingCtx)
		cancel()
		if err == nil {
			if attempt > 1 {
				log.Printf("db: connected after %d attempts", attempt)
			}
			return sqlx.NewDb(nativeDB, "pgx").Unsafe(), nil
		}
		lastErr = err
		remaining := time.Until(deadline)
		if remaining <= 0 || ctx.Err() != nil {
			_ = nativeDB.Close()
			if ctx.Err() != nil {
				return nil, fmt.Errorf("db: connection cancelled after %d attempts: %w", attempt, ctx.Err())
			}
			return nil, fmt.Errorf("db: not ready after %s (%d attempts): %w", timeout, attempt, lastErr)
		}
		log.Printf("db: connection attempt %d failed: %v (retrying in %s)", attempt, err, backoff)
		sleep := backoff
		if sleep > remaining {
			sleep = remaining
		}
		timer := time.NewTimer(sleep)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = nativeDB.Close()
			return nil, fmt.Errorf("db: connection cancelled after %d attempts: %w", attempt, ctx.Err())
		case <-timer.C:
		}
		backoff *= 2
		if backoff > maxRetryBackoff {
			backoff = maxRetryBackoff
		}
	}
}

func parseConfig(config Config) *pgx.ConnConfig {
	connConfig, err := pgx.ParseConfig("")
	if err != nil {
		log.Fatal(err)
	}

	connConfig.Host = config.Host
	connConfig.Port = config.Port
	connConfig.Database = config.Database
	connConfig.User = config.User
	connConfig.Password = config.Password
	connConfig.RuntimeParams = map[string]string{"standard_conforming_strings": "on"}

	return connConfig
}
