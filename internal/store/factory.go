package store

import (
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store/postgres"
	"github.com/DavidSche/raven-go/internal/store/sqlite"
)

func NewStore(cfg config.StoreConfig) (Store, error) {
	switch cfg.Driver {
	case "sqlite", "":
		dsn := cfg.DSN
		if dsn == "" {
			dsn = "./data/raven.db"
		}
		return sqlite.New(dsn, cfg.WALMode)
	case "postgres":
		if cfg.DSN == "" {
			return nil, fmt.Errorf("postgres driver requires a DSN (e.g. postgres://user:pass@localhost:5432/dbname)")
		}
		var connMaxLifetime, connMaxIdleTime time.Duration
		if cfg.ConnMaxLifetimeMs > 0 {
			connMaxLifetime = time.Duration(cfg.ConnMaxLifetimeMs) * time.Millisecond
		}
		if cfg.ConnMaxIdleTimeMs > 0 {
			connMaxIdleTime = time.Duration(cfg.ConnMaxIdleTimeMs) * time.Millisecond
		}
		return postgres.New(cfg.DSN, cfg.MaxOpenConns, cfg.MaxIdleConns, connMaxLifetime, connMaxIdleTime)
	default:
		return nil, fmt.Errorf("unsupported store driver: %s", cfg.Driver)
	}
}
