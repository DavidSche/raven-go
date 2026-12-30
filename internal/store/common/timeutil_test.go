package common

import (
	"testing"
	"time"
)

func TestParseSQLiteTime(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  time.Time
		zero  bool // 如果 true，期望 zero time
	}{
		{
			name:  "RFC3339 format",
			input: "2026-06-26T15:04:05Z",
			want:  time.Date(2026, 6, 26, 15, 4, 5, 0, time.UTC),
		},
		{
			name:  "RFC3339 with timezone",
			input: "2026-06-26T23:04:05+08:00",
			want:  time.Date(2026, 6, 26, 15, 4, 5, 0, time.UTC),
		},
		{
			name:  "SQLite datetime format",
			input: "2026-06-26 15:04:05",
			want:  time.Date(2026, 6, 26, 15, 4, 5, 0, time.UTC),
		},
		{
			name:  "SQLite datetime with milliseconds",
			input: "2026-06-26 15:04:05.123",
			want:  time.Date(2026, 6, 26, 15, 4, 5, 123000000, time.UTC),
		},
		{
			name:  "RFC3339 with milliseconds",
			input: "2026-06-26T15:04:05.123Z",
			want:  time.Date(2026, 6, 26, 15, 4, 5, 123000000, time.UTC),
		},
		{
			name:  "empty string",
			input: "",
			zero:  true,
		},
		{
			name:  "invalid format",
			input: "not-a-date",
			zero:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseSQLiteTime(tt.input)
			if tt.zero {
				if !got.IsZero() {
					t.Errorf("ParseSQLiteTime(%q) = %v, want zero time", tt.input, got)
				}
				return
			}
			if !got.Equal(tt.want) {
				t.Errorf("ParseSQLiteTime(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestParseSQLiteTimePtr(t *testing.T) {
	got := ParseSQLiteTimePtr("2026-06-26 15:04:05")
	if got == nil {
		t.Fatal("ParseSQLiteTimePtr returned nil for valid input")
	}
	if got.Year() != 2026 {
		t.Errorf("expected year 2026, got %d", got.Year())
	}

	gotNil := ParseSQLiteTimePtr("")
	if gotNil != nil {
		t.Errorf("ParseSQLiteTimePtr('') = %v, want nil", gotNil)
	}
}

func TestFormatSQLiteTime(t *testing.T) {
	tm := time.Date(2026, 6, 26, 15, 4, 5, 123456789, time.UTC)
	got := FormatSQLiteTime(tm)
	want := "2026-06-26 15:04:05.123456789"
	if got != want {
		t.Fatalf("FormatSQLiteTime(%v) = %q, want %q", tm, got, want)
	}
	if parsed := ParseSQLiteTime(got); !parsed.Equal(tm) {
		t.Fatalf("ParseSQLiteTime(%q) = %v, want %v", got, parsed, tm)
	}

	gotZero := FormatSQLiteTime(time.Time{})
	if gotZero != "" {
		t.Errorf("FormatSQLiteTime(zero) = %q, want empty string", gotZero)
	}
}

func TestFormatSQLiteTimePtr(t *testing.T) {
	tm := time.Date(2026, 6, 26, 15, 4, 5, 123456789, time.UTC)
	got := FormatSQLiteTimePtr(&tm)
	want := "2026-06-26 15:04:05.123456789"
	if got != want {
		t.Errorf("FormatSQLiteTimePtr(%v) = %q, want %q", tm, got, want)
	}

	gotNil := FormatSQLiteTimePtr(nil)
	if gotNil != "" {
		t.Errorf("FormatSQLiteTimePtr(nil) = %q, want empty string", gotNil)
	}
}
