package labelstudio

import (
	"fmt"
	"net/url"
	"strconv"
)

func ValidateConfig(raw map[string]any) error {
	config := DefaultConfig()
	if err := config.DecodeFromMap(raw); err != nil {
		return err
	}

	if config.LSApiToken == "" {
		return fmt.Errorf("ls_api_token is required")
	}
	if config.LSAuthMode != authModePAT {
		return fmt.Errorf(`ls_auth_mode must be "pat"`)
	}
	parsedURL, err := url.Parse(config.LSURL)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" {
		return fmt.Errorf("ls_url must be an absolute HTTP(S) URL")
	}

	if err := validateMinInt(raw, "push_queue_size", 1); err != nil {
		return err
	}
	if err := validateMinInt(raw, "push_workers", 1); err != nil {
		return err
	}
	return validateMinInt(raw, "mask_simplify_scale", 2)
}

func validateMinInt(raw map[string]any, key string, minimum int) error {
	value, exists := raw[key]
	if !exists || value == nil {
		return nil
	}
	number, err := parseIntValue(value)
	if err != nil {
		return fmt.Errorf("%s must be an integer", key)
	}
	if number < minimum {
		return fmt.Errorf("%s must be >= %d", key, minimum)
	}
	return nil
}

func parseIntValue(value any) (int, error) {
	switch typedValue := value.(type) {
	case int:
		return typedValue, nil
	case int64:
		return int(typedValue), nil
	case float64:
		return int(typedValue), nil
	case string:
		return strconv.Atoi(typedValue)
	default:
		return 0, strconv.ErrSyntax
	}
}
