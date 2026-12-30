package utils

import (
	"net/url"
	"strings"
)

func SanitizeURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.User == nil {
		return rawURL
	}
	withoutCredentials := *parsed
	withoutCredentials.User = nil
	return withoutCredentials.Scheme + "://***@" + strings.TrimPrefix(withoutCredentials.String(), withoutCredentials.Scheme+"://")
}
