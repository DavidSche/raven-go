package api

import (
	"maps"

	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/utils"
)

const redactedSecret = "[REDACTED]"

func sanitizeSubscriber(sub *model.SubscriberConfig) *model.SubscriberConfig {
	if sub == nil {
		return nil
	}

	sanitized := *sub
	sanitized.Config = sanitizeSubscriberConfig(sub.Type, sub.Config)
	return &sanitized
}

func sanitizeSubscribers(subs []*model.SubscriberConfig) []*model.SubscriberConfig {
	if subs == nil {
		return nil
	}

	sanitized := make([]*model.SubscriberConfig, len(subs))
	for index, sub := range subs {
		sanitized[index] = sanitizeSubscriber(sub)
	}
	return sanitized
}

func sanitizeSubscriberConfig(subType string, config map[string]any) map[string]any {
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
	descriptor, ok := events.GlobalSubscriberRegistry().Get(subType)
	if !ok {
		return sanitized
	}

	for _, param := range descriptor.Params {
		value, exists := sanitized[param.Key]
		if !exists {
			continue
		}

		switch param.Type {
		case "secret":
			if text, isString := value.(string); isString && text != "" {
				sanitized[param.Key] = redactedSecret
			}
		case "url":
			if text, isString := value.(string); isString && text != "" {
				sanitized[param.Key] = utils.SanitizeURL(text)
			}
		}
	}
	return sanitized
}

func preserveSubscriberSensitiveValues(existingType string, existingConfig map[string]any, submittedType string, submittedConfig map[string]any) {
	if existingConfig == nil || submittedConfig == nil || existingType != submittedType {
		return
	}

	descriptor, ok := events.GlobalSubscriberRegistry().Get(submittedType)
	if !ok {
		return
	}

	for _, param := range descriptor.Params {
		submitted, exists := submittedConfig[param.Key]
		if !exists {
			continue
		}
		existing, exists := existingConfig[param.Key]
		if !exists {
			continue
		}

		submittedText, submittedIsString := submitted.(string)
		existingText, existingIsString := existing.(string)
		if !submittedIsString || !existingIsString {
			continue
		}

		switch param.Type {
		case "secret":
			if submittedText == redactedSecret {
				submittedConfig[param.Key] = existing
			}
		case "url":
			if submittedText == utils.SanitizeURL(existingText) {
				submittedConfig[param.Key] = existing
			}
		}
	}

	for key, submitted := range submittedConfig {
		existing, exists := existingConfig[key]
		if !exists {
			continue
		}
		if isUnchangedCredential(key, submitted, existing) {
			submittedConfig[key] = existing
		}
	}
}
