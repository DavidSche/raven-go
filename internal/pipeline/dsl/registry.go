package dsl

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"sync"
)

type ParamDescriptor struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	Default  any      `json:"default,omitempty"`
	Options  []string `json:"options,omitempty"`
	Strict   bool     `json:"strict,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	Step     *float64 `json:"step,omitempty"`
}

type ActionDescriptor struct {
	Type     string            `json:"type"`
	Label    string            `json:"label"`
	Category string            `json:"category"`
	Icon     string            `json:"icon"`
	Params   []ParamDescriptor `json:"params"`
	Factory  ActionFactory     `json:"-"`
}

type ActionFactory func(params map[string]any) (ActionExecutor, error)

type ActionRegistry struct {
	descriptors map[string]*ActionDescriptor
	mu          sync.RWMutex
}

var globalRegistry = &ActionRegistry{
	descriptors: make(map[string]*ActionDescriptor),
}

func GlobalRegistry() *ActionRegistry {
	return globalRegistry
}

func (r *ActionRegistry) Register(desc *ActionDescriptor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.descriptors[desc.Type] = desc
}

func (r *ActionRegistry) List() []*ActionDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*ActionDescriptor, 0, len(r.descriptors))
	for _, d := range r.descriptors {
		result = append(result, d)
	}
	return result
}

func (r *ActionRegistry) CreateExecutor(actionType string, params map[string]any) (ActionExecutor, error) {
	r.mu.RLock()
	desc, ok := r.descriptors[actionType]
	r.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("unknown action: %s", actionType)
	}

	if err := validateActionParams(desc.Params, params); err != nil {
		return nil, err
	}
	if desc.Factory != nil {
		return desc.Factory(params)
	}

	return nil, fmt.Errorf("no factory for action: %s", actionType)
}

func validateActionParams(params []ParamDescriptor, values map[string]any) error {
	for _, param := range params {
		value, exists := values[param.Key]
		if !exists || value == nil {
			if param.Required {
				return fmt.Errorf("parameter %q is required", param.Key)
			}
			continue
		}

		text := toString(value)
		if param.Required && text == "" {
			return fmt.Errorf("parameter %q is required", param.Key)
		}

		switch param.Type {
		case "number":
			number, err := actionParamFloat(value)
			if err != nil {
				return fmt.Errorf("parameter %q must be numeric: %w", param.Key, err)
			}
			if param.Min != nil && number < *param.Min {
				return fmt.Errorf("parameter %q must be >= %g", param.Key, *param.Min)
			}
			if param.Max != nil && number > *param.Max {
				return fmt.Errorf("parameter %q must be <= %g", param.Key, *param.Max)
			}
		case "select":
			if param.Strict && len(param.Options) > 0 && !slices.Contains(param.Options, text) {
				return fmt.Errorf("parameter %q must be one of %v", param.Key, param.Options)
			}
		case "url":
			parsedURL, err := url.Parse(text)
			if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" {
				return fmt.Errorf("parameter %q must be an absolute HTTP(S) URL", param.Key)
			}
		}
	}

	return nil
}

func actionParamFloat(value any) (float64, error) {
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
		parsed, err := strconv.ParseFloat(typedValue, 64)
		if err != nil {
			return 0, fmt.Errorf("%q is not a number", typedValue)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("%v is not a number", value)
	}
}

func floatPtr(v float64) *float64 {
	return &v
}
