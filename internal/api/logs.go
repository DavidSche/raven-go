package api

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
)

type logFileInfo struct {
	Path string
	Date string
	Mod  time.Time
}

type logView struct {
	Lines          []string `json:"lines"`
	Total          int      `json:"total"`
	Source         string   `json:"source"`
	SelectedDate   string   `json:"selected_date,omitempty"`
	ActiveFile     string   `json:"active_file,omitempty"`
	AvailableDates []string `json:"available_dates,omitempty"`
	HasMore        bool     `json:"has_more"`
	Warning        string   `json:"warning,omitempty"`
}

func clampLogTail(raw string) int {
	tail, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || tail <= 0 {
		return 200
	}
	if tail > 5000 {
		return 5000
	}
	return tail
}

func resolveLogView(cfg *config.LoggingConfig, requestedDate string) (*logView, error) {
	view := &logView{}
	logPath := strings.TrimSpace(cfg.Output)
	if logPath == "" || logPath == "stdout" {
		view.Source = "stdout"
		view.Warning = "logging output is stdout"
		return view, nil
	}

	absPath, err := filepath.Abs(logPath)
	if err != nil {
		return nil, fmt.Errorf("resolve log path failed: %w", err)
	}

	if cfg.RotateDaily {
		files, err := discoverRotatedLogFiles(absPath)
		if err != nil {
			return nil, err
		}
		view.AvailableDates = datesFromLogFiles(files)

		var chosen *logFileInfo
		if requestedDate != "" {
			chosen = findLogFileByDate(files, requestedDate)
			if chosen == nil {
				view.Source = filepath.Base(absPath)
				view.SelectedDate = requestedDate
				view.Warning = fmt.Sprintf("log file for %s was not found", requestedDate)
				return view, nil
			}
		} else {
			chosen = latestLogFile(files)
			if chosen == nil {
				view.Source = filepath.Base(absPath)
				view.Warning = "no rotated log files found"
				return view, nil
			}
		}

		view.Source = filepath.Base(chosen.Path)
		view.SelectedDate = chosen.Date
		view.ActiveFile = chosen.Path
		return view, nil
	}

	if requestedDate != "" {
		view.Warning = "date filtering is unavailable when daily rotation is disabled"
	}
	view.Source = filepath.Base(absPath)
	view.ActiveFile = absPath
	return view, nil
}

func discoverRotatedLogFiles(activePath string) ([]logFileInfo, error) {
	dir := filepath.Dir(activePath)
	base := filepath.Base(activePath)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	if ext == "" {
		ext = ".log"
	}

	pattern := filepath.Join(dir, fmt.Sprintf("%s-????????%s", name, ext))
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, fmt.Errorf("glob log files failed: %w", err)
	}

	files := make([]logFileInfo, 0, len(matches))
	for _, match := range matches {
		date, ok := parseLogDateFromName(filepath.Base(match), name, ext)
		if !ok {
			continue
		}
		stat, err := os.Stat(match)
		if err != nil {
			continue
		}
		files = append(files, logFileInfo{Path: match, Date: date, Mod: stat.ModTime()})
	}

	sort.Slice(files, func(i, j int) bool {
		if files[i].Date == files[j].Date {
			return files[i].Mod.After(files[j].Mod)
		}
		return files[i].Date > files[j].Date
	})
	return files, nil
}

func parseLogDateFromName(filename, prefix, ext string) (string, bool) {
	if !strings.HasPrefix(filename, prefix+"-") || !strings.HasSuffix(filename, ext) {
		return "", false
	}
	rawDate := strings.TrimSuffix(strings.TrimPrefix(filename, prefix+"-"), ext)
	if len(rawDate) != 8 {
		return "", false
	}
	if _, err := time.Parse("20060102", rawDate); err != nil {
		return "", false
	}
	return fmt.Sprintf("%s-%s-%s", rawDate[:4], rawDate[4:6], rawDate[6:8]), true
}

func latestLogFile(files []logFileInfo) *logFileInfo {
	if len(files) == 0 {
		return nil
	}
	return &files[0]
}

func findLogFileByDate(files []logFileInfo, requestedDate string) *logFileInfo {
	want := strings.TrimSpace(requestedDate)
	for i := range files {
		if files[i].Date == want {
			return &files[i]
		}
	}
	return nil
}

func datesFromLogFiles(files []logFileInfo) []string {
	if len(files) == 0 {
		return nil
	}
	dates := make([]string, 0, len(files))
	seen := make(map[string]struct{}, len(files))
	for _, file := range files {
		if _, ok := seen[file.Date]; ok {
			continue
		}
		seen[file.Date] = struct{}{}
		dates = append(dates, file.Date)
	}
	return dates
}

func readAndFilterLogs(path, search, level string, tail int) ([]string, int, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, false, err
	}

	lines := strings.Split(string(data), "\n")
	filtered := make([]string, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(line), strings.ToLower(search)) {
			continue
		}
		if level != "" && !matchesLogLevel(line, level) {
			continue
		}
		filtered = append(filtered, line)
	}

	total := len(filtered)
	hasMore := total > tail
	start := 0
	if hasMore {
		start = total - tail
	}
	return filtered[start:], total, hasMore, nil
}

func matchesLogLevel(line, level string) bool {
	want := strings.ToUpper(strings.TrimSpace(level))
	if want == "" {
		return true
	}
	upperLine := strings.ToUpper(line)
	return strings.Contains(upperLine, `"LEVEL":"`+want+`"`) ||
		strings.Contains(upperLine, "\t"+want+"\t") ||
		strings.Contains(upperLine, " "+want+" ")
}
