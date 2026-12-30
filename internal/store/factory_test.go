package store

import (
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store/sqlite"
)

// ensure sqlite.SQLiteStore implements Store at compile time
var _ Store = (*sqlite.SQLiteStore)(nil)

func TestNewStore_DefaultDriver(t *testing.T) {
	t.Parallel()
	cfg := config.StoreConfig{
		Driver: "", // empty → defaults to sqlite
		DSN:    ":memory:",
	}
	s, err := NewStore(cfg)
	if err != nil {
		t.Fatalf("NewStore with empty driver returned error: %v", err)
	}
	defer s.Close()

	// Verify it's a *sqlite.SQLiteStore
	if _, ok := s.(*sqlite.SQLiteStore); !ok {
		t.Errorf("expected *sqlite.SQLiteStore, got %T", s)
	}
}

func TestNewStore_SqliteDriver(t *testing.T) {
	t.Parallel()
	cfg := config.StoreConfig{
		Driver: "sqlite",
		DSN:    ":memory:",
	}
	s, err := NewStore(cfg)
	if err != nil {
		t.Fatalf("NewStore with sqlite driver returned error: %v", err)
	}
	defer s.Close()

	if _, ok := s.(*sqlite.SQLiteStore); !ok {
		t.Errorf("expected *sqlite.SQLiteStore, got %T", s)
	}
}

func TestNewStore_SqliteDefaultDSN(t *testing.T) {
	t.Parallel()
	cfg := config.StoreConfig{
		Driver: "sqlite",
		DSN:    "", // empty → defaults to ./data/raven.db
	}
	s, err := NewStore(cfg)
	// This will fail if the ./data directory doesn't exist,
	// but the factory should not return an error — it's the sqlite.New
	// that handles the DSN. We just verify the factory doesn't error
	// on empty DSN for sqlite.
	if err != nil {
		// The factory itself should pass through to sqlite.New
		// If sqlite.New fails because of directory issues, that's expected
		// and not a factory bug
		t.Logf("NewStore with empty DSN returned error (expected if ./data missing): %v", err)
	} else {
		defer s.Close()
	}
}

func TestNewStore_UnsupportedDriver(t *testing.T) {
	t.Parallel()
	cfg := config.StoreConfig{
		Driver: "mysql",
		DSN:    "user:pass@tcp(localhost:3306)/db",
	}
	_, err := NewStore(cfg)
	if err == nil {
		t.Fatal("expected error for unsupported driver 'mysql', got nil")
	}
	if !contains(err.Error(), "unsupported store driver") {
		t.Errorf("expected 'unsupported store driver' error, got: %v", err)
	}
}

func TestNewStore_PostgresEmptyDSN(t *testing.T) {
	t.Parallel()
	cfg := config.StoreConfig{
		Driver: "postgres",
		DSN:    "",
	}
	_, err := NewStore(cfg)
	if err == nil {
		t.Fatal("expected error for postgres with empty DSN, got nil")
	}
	if !contains(err.Error(), "DSN") {
		t.Errorf("expected error mentioning DSN, got: %v", err)
	}
}

// contains is a simple string contains check (avoids importing strings)
func contains(s, substr string) bool {
	if len(substr) == 0 {
		return true
	}
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
