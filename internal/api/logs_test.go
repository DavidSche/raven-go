package api

import (
	"testing"
	"time"
)

func TestClampLogTail(t *testing.T) {
	tests := []struct {
		input string
		want  int
	}{
		{"200", 200},
		{"100", 100},
		{"5000", 5000},
		{"5001", 5000}, // capped
		{"0", 200},     // default
		{"-1", 200},    // negative → default
		{"abc", 200},   // parse error → default
		{"", 200},      // empty → default
		{"  ", 200},    // whitespace → default
	}

	for _, tt := range tests {
		got := clampLogTail(tt.input)
		if got != tt.want {
			t.Errorf("clampLogTail(%q) = %d, want %d", tt.input, got, tt.want)
		}
	}
}

func TestParseLogDateFromName(t *testing.T) {
	tests := []struct {
		filename string
		prefix   string
		ext      string
		wantDate string
		wantOK   bool
	}{
		{"raven-20260724.log", "raven", ".log", "2026-07-24", true},
		{"raven-20260101.log", "raven", ".log", "2026-01-01", true},
		{"app-20251231.txt", "app", ".txt", "2025-12-31", true},
		// Invalid cases
		{"raven.log", "raven", ".log", "", false},           // no date
		{"raven-202607.log", "raven", ".log", "", false},    // short date
		{"raven-202607241.log", "raven", ".log", "", false}, // long date
		{"other-20260724.log", "raven", ".log", "", false},  // wrong prefix
		{"raven-20260724.txt", "raven", ".log", "", false},  // wrong ext
		{"raven-ABCDEFGH.log", "raven", ".log", "", false},  // non-numeric date
	}

	for _, tt := range tests {
		date, ok := parseLogDateFromName(tt.filename, tt.prefix, tt.ext)
		if ok != tt.wantOK || date != tt.wantDate {
			t.Errorf("parseLogDateFromName(%q, %q, %q) = (%q, %v), want (%q, %v)",
				tt.filename, tt.prefix, tt.ext, date, ok, tt.wantDate, tt.wantOK)
		}
	}
}

func TestLatestLogFile(t *testing.T) {
	t.Run("returns first (most recent) file", func(t *testing.T) {
		files := []logFileInfo{
			{Path: "/logs/app-20260725.log", Date: "2026-07-25", Mod: time.Now()},
			{Path: "/logs/app-20260724.log", Date: "2026-07-24", Mod: time.Now()},
		}
		latest := latestLogFile(files)
		if latest == nil {
			t.Fatal("latestLogFile returned nil")
		}
		if latest.Path != "/logs/app-20260725.log" {
			t.Errorf("path = %q, want %q", latest.Path, "/logs/app-20260725.log")
		}
	})

	t.Run("returns nil for empty slice", func(t *testing.T) {
		latest := latestLogFile(nil)
		if latest != nil {
			t.Error("latestLogFile should return nil for empty slice")
		}
	})

	t.Run("returns nil for empty slice (non-nil)", func(t *testing.T) {
		latest := latestLogFile([]logFileInfo{})
		if latest != nil {
			t.Error("latestLogFile should return nil for empty slice")
		}
	})

	t.Run("returns single file", func(t *testing.T) {
		files := []logFileInfo{
			{Path: "/logs/app-20260724.log", Date: "2026-07-24", Mod: time.Now()},
		}
		latest := latestLogFile(files)
		if latest == nil {
			t.Fatal("latestLogFile returned nil")
		}
		if latest.Path != "/logs/app-20260724.log" {
			t.Errorf("path = %q", latest.Path)
		}
	})
}

func TestFindLogFileByDate(t *testing.T) {
	files := []logFileInfo{
		{Path: "/logs/app-20260725.log", Date: "2026-07-25"},
		{Path: "/logs/app-20260724.log", Date: "2026-07-24"},
	}

	t.Run("finds existing date", func(t *testing.T) {
		found := findLogFileByDate(files, "2026-07-24")
		if found == nil {
			t.Fatal("findLogFileByDate returned nil for existing date")
		}
		if found.Path != "/logs/app-20260724.log" {
			t.Errorf("path = %q, want %q", found.Path, "/logs/app-20260724.log")
		}
	})

	t.Run("returns nil for non-existing date", func(t *testing.T) {
		found := findLogFileByDate(files, "2026-07-23")
		if found != nil {
			t.Errorf("findLogFileByDate should return nil for non-existing date, got %v", found)
		}
	})

	t.Run("handles whitespace in requested date", func(t *testing.T) {
		found := findLogFileByDate(files, "  2026-07-25  ")
		if found == nil {
			t.Fatal("findLogFileByDate should trim spaces")
		}
		if found.Path != "/logs/app-20260725.log" {
			t.Errorf("path = %q", found.Path)
		}
	})

	t.Run("handles empty files slice", func(t *testing.T) {
		found := findLogFileByDate(nil, "2026-07-24")
		if found != nil {
			t.Error("findLogFileByDate should return nil for empty slice")
		}
	})
}

func TestDatesFromLogFiles(t *testing.T) {
	now := time.Now()

	t.Run("returns unique dates sorted by time", func(t *testing.T) {
		files := []logFileInfo{
			{Path: "/logs/app-20260724.log", Date: "2026-07-24", Mod: now},
			{Path: "/logs/app-20260725.log", Date: "2026-07-25", Mod: now},
			{Path: "/logs/app-20260724-2.log", Date: "2026-07-24", Mod: now}, // duplicate date
		}
		dates := datesFromLogFiles(files)
		if len(dates) != 2 {
			t.Fatalf("len = %d, want 2", len(dates))
		}
		// Order should be as encountered (first unique wins)
		if dates[0] != "2026-07-24" {
			t.Errorf("dates[0] = %q, want %q", dates[0], "2026-07-24")
		}
		if dates[1] != "2026-07-25" {
			t.Errorf("dates[1] = %q, want %q", dates[1], "2026-07-25")
		}
	})

	t.Run("returns nil for empty input", func(t *testing.T) {
		dates := datesFromLogFiles(nil)
		if dates != nil {
			t.Errorf("should return nil for empty input, got %v", dates)
		}
	})

	t.Run("returns single date", func(t *testing.T) {
		files := []logFileInfo{
			{Path: "/logs/app-20260724.log", Date: "2026-07-24", Mod: now},
		}
		dates := datesFromLogFiles(files)
		if len(dates) != 1 {
			t.Fatalf("len = %d, want 1", len(dates))
		}
		if dates[0] != "2026-07-24" {
			t.Errorf("dates[0] = %q", dates[0])
		}
	})
}

func TestMatchesLogLevel(t *testing.T) {
	t.Run("empty level matches everything", func(t *testing.T) {
		if !matchesLogLevel("some log line", "") {
			t.Error("empty level should return true")
		}
	})

	t.Run("matches JSON format level", func(t *testing.T) {
		line := `{"level":"ERROR","msg":"something failed"}`
		if !matchesLogLevel(line, "ERROR") {
			t.Error("should match ERROR in JSON format")
		}
	})

	t.Run("matches tab-separated level", func(t *testing.T) {
		line := "2026/07/24\tERROR\tsomething failed"
		if !matchesLogLevel(line, "ERROR") {
			t.Error("should match ERROR in tab-separated format")
		}
	})

	t.Run("matches space-separated level", func(t *testing.T) {
		line := "2026/07/24 ERROR something failed"
		if !matchesLogLevel(line, "ERROR") {
			t.Error("should match ERROR in space-separated format")
		}
	})

	t.Run("case insensitive matching", func(t *testing.T) {
		line := `{"level":"error","msg":"failed"}`
		if !matchesLogLevel(line, "ERROR") {
			t.Error("should be case insensitive")
		}
	})

	t.Run("no match returns false", func(t *testing.T) {
		line := "everything is fine"
		if matchesLogLevel(line, "ERROR") {
			t.Error("should not match ERROR in info line")
		}
	})
}
