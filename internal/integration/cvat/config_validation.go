package cvat

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

func ValidateConfig(raw map[string]any) error {
	parsedURL, err := url.Parse(getString(raw, "cvat_url", "http://localhost:8080"))
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" {
		return fmt.Errorf("cvat_url must be an absolute HTTP(S) URL")
	}

	mode := "token"
	if rawMode, exists := raw["auth_mode"]; exists && rawMode != nil {
		mode = getString(raw, "auth_mode", "")
	}
	if !slices.Contains([]string{"basic", "login", "pat", "token"}, mode) {
		return fmt.Errorf("auth_mode must be one of [basic login pat token]")
	}
	switch mode {
	case "basic":
		if getString(raw, "basic_user", "") == "" || getString(raw, "basic_pass", "") == "" {
			return fmt.Errorf("cvat driver: basic_user and basic_pass are required")
		}
	case "login":
		if getString(raw, "username", "") == "" || getString(raw, "password", "") == "" {
			return fmt.Errorf("cvat driver: username and password are required")
		}
	default:
		if getString(raw, "token", "") == "" {
			return fmt.Errorf("cvat driver: token is required")
		}
	}

	if cleanup := getString(raw, "cleanup", "replace_auto"); cleanup != "" && !slices.Contains([]CleanupPolicy{CleanupAppend, CleanupReplaceAuto, CleanupReplaceAll}, CleanupPolicy(cleanup)) {
		return fmt.Errorf("cleanup must be one of [append replace_auto replace_all]")
	}
	if err := validateRange(raw, "threshold", 0, 1); err != nil {
		return err
	}
	if err := validateMin(raw, "max_concurrent_jobs", 1); err != nil {
		return err
	}
	return validateMin(raw, "frame_batch_size", 1)
}

func validateRange(raw map[string]any, key string, minimum, maximum float64) error {
	value, exists := raw[key]
	if !exists || value == nil {
		return nil
	}
	number, err := parseFloatValue(value)
	if err != nil {
		return fmt.Errorf("%s must be numeric", key)
	}
	if number < minimum || number > maximum {
		return fmt.Errorf("%s must be between %g and %g", key, minimum, maximum)
	}
	return nil
}

func validateMin(raw map[string]any, key string, minimum int) error {
	value, exists := raw[key]
	if !exists || value == nil {
		return nil
	}
	number, err := parseFloatValue(value)
	if err != nil || number != float64(int(number)) {
		return fmt.Errorf("%s must be an integer", key)
	}
	if int(number) < minimum {
		return fmt.Errorf("%s must be >= %d", key, minimum)
	}
	return nil
}

func parseFloatValue(value any) (float64, error) {
	switch typedValue := value.(type) {
	case float64:
		return typedValue, nil
	case float32:
		return float64(typedValue), nil
	case int:
		return float64(typedValue), nil
	case int64:
		return float64(typedValue), nil
	case string:
		return strconv.ParseFloat(strings.TrimSpace(typedValue), 64)
	default:
		return 0, strconv.ErrSyntax
	}
}
