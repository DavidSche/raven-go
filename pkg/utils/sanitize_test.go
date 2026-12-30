package utils

import (
	"strings"
	"testing"
)

func TestSanitizeURL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "no credentials", raw: "rtsp://stream.example/media", want: "rtsp://stream.example/media"},
		{name: "basic credentials", raw: "rtsp://user:password@stream.example/media", want: "rtsp://***@stream.example/media"},
		{name: "at sign in password", raw: "rtsp://user:p@ss@stream.example/media", want: "rtsp://***@stream.example/media"},
		{name: "local path", raw: "./videos/sample.mp4", want: "./videos/sample.mp4"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SanitizeURL(tt.raw)
			if got != tt.want {
				t.Fatalf("SanitizeURL(%q) = %q, want %q", tt.raw, got, tt.want)
			}
			if strings.Contains(got, "password") || strings.Contains(got, "p@ss") {
				t.Fatalf("SanitizeURL(%q) = %q, leaked credentials", tt.raw, got)
			}
		})
	}
}
