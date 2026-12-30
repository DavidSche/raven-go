package logger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDailyLogPattern(t *testing.T) {
	got := dailyLogPattern(filepath.Join("logs", "raven-go.log"))
	wantSuffix := filepath.Join("logs", "raven-go-%Y%m%d.log")
	if !strings.HasSuffix(got, wantSuffix) {
		t.Fatalf("pattern mismatch: got %q want suffix %q", got, wantSuffix)
	}
}

func TestInitFileLoggingCreatesDailyFile(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "raven-go.log")

	if err := Init(&Config{
		Level:            "info",
		Format:           "json",
		OutputPath:       logPath,
		RotateDaily:      true,
		RetentionDays:    2,
		SamplingEnabled:  false,
		SampleInitial:    1,
		SampleThereafter: 1,
	}); err != nil {
		t.Fatalf("init logger failed: %v", err)
	}
	t.Cleanup(Close)

	Infow("logger test message", "path", logPath)
	Sync()
	Close()

	matches, err := filepath.Glob(filepath.Join(dir, "raven-go-*.log"))
	if err != nil {
		t.Fatalf("glob failed: %v", err)
	}
	if len(matches) == 0 {
		t.Fatalf("expected rotated log file in %s", dir)
	}

	if _, err := os.Stat(matches[0]); err != nil {
		t.Fatalf("log file not found: %v", err)
	}
}
