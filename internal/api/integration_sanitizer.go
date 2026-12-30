package api

import (
	"maps"
	"strings"

	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/utils"
)

func sanitizeIntegration(item *model.Integration) *model.Integration {
	if item == nil {
		return nil
	}

	sanitized := *item
	sanitized.Config = sanitizeIntegrationConfig(item.Config)
	return &sanitized
}

func sanitizeIntegrations(items []*model.Integration) []*model.Integration {
	if items == nil {
		return nil
	}

	sanitized := make([]*model.Integration, len(items))
	for index, item := range items {
		sanitized[index] = sanitizeIntegration(item)
	}
	return sanitized
}

func sanitizeIntegrationConfig(config map[string]any) map[string]any {
	if config == nil {
		return nil
	}

	sanitized := make(map[string]any, len(config))
	maps.Copy(sanitized, config)
	for key, value := range sanitized {
		text, isString := value.(string)
		if !isString || text == "" {
			continue
		}
		if isSensitiveConfigKey(key) {
			sanitized[key] = redactedSecret
			continue
		}
		if isURLConfigKey(key) {
			sanitized[key] = utils.SanitizeURL(text)
		}
	}
	return sanitized
}

func isSensitiveConfigKey(key string) bool {
	lowerKey := strings.ToLower(key)
	switch lowerKey {
	case "password", "passwd", "pass", "secret", "token", "api_key", "apikey", "credential", "credentials", "authorization":
		return true
	default:
		return strings.HasSuffix(lowerKey, "password") ||
			strings.HasSuffix(lowerKey, "_passwd") ||
			strings.HasSuffix(lowerKey, "_pass") ||
			strings.HasSuffix(lowerKey, "secret") ||
			strings.HasSuffix(lowerKey, "token") ||
			strings.HasSuffix(lowerKey, "api_key") ||
			strings.HasSuffix(lowerKey, "_apikey") ||
			strings.HasSuffix(lowerKey, "_credential") ||
			strings.HasSuffix(lowerKey, "_credentials")
	}
}

func isURLConfigKey(key string) bool {
	lowerKey := strings.ToLower(key)
	return lowerKey == "url" || strings.HasSuffix(lowerKey, "_url")
}

func mergeIntegrationCredentialConfig(existing, submitted map[string]any) map[string]any {
	merged := make(map[string]any, len(existing)+len(submitted))
	maps.Copy(merged, existing)

	for key, value := range submitted {
		if isUnchangedCredential(key, value, existing[key]) {
			continue
		}
		merged[key] = value
	}
	return merged
}

func isUnchangedCredential(key string, submitted, existing any) bool {
	submittedText, submittedIsString := submitted.(string)
	if !submittedIsString {
		return false
	}

	existingText, existingIsString := existing.(string)
	if !existingIsString {
		return false
	}

	if isSensitiveConfigKey(key) && submittedText == redactedSecret {
		return true
	}
	return isURLConfigKey(key) && submittedText == utils.SanitizeURL(existingText)
}
