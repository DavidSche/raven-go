package events

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"sync"
)

type SubscriberParamDescriptor struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	Default  any      `json:"default,omitempty"`
	Options  []string `json:"options,omitempty"`
	Strict   bool     `json:"strict,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
}

type SubscriberTypeDescriptor struct {
	Type        string                      `json:"type"`
	Label       string                      `json:"label"`
	Category    string                      `json:"category"`
	Icon        string                      `json:"icon"`
	Description string                      `json:"description"`
	Params      []SubscriberParamDescriptor `json:"params"`
	Factory     SubscriberFactory           `json:"-"`
}

type SubscriberFactory func(id string, name string, config map[string]any, eventTypes []string, channels []string) EventSubscriber

type EventSubscriber interface {
	Register(bus EventBus)
	Unregister(bus EventBus)
}

type SubscriberRegistry struct {
	types map[string]*SubscriberTypeDescriptor
	mu    sync.RWMutex
}

var globalSubscriberRegistry = &SubscriberRegistry{
	types: make(map[string]*SubscriberTypeDescriptor),
}

func GlobalSubscriberRegistry() *SubscriberRegistry {
	return globalSubscriberRegistry
}

func (r *SubscriberRegistry) Register(desc *SubscriberTypeDescriptor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.types[desc.Type] = desc
}

func (r *SubscriberRegistry) Get(subType string) (*SubscriberTypeDescriptor, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.types[subType]
	return d, ok
}

func (r *SubscriberRegistry) List() []*SubscriberTypeDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*SubscriberTypeDescriptor, 0, len(r.types))
	for _, d := range r.types {
		result = append(result, d)
	}
	return result
}

func (r *SubscriberRegistry) CreateSubscriber(subType string, id string, name string, config map[string]any, eventTypes []string, channels []string) (EventSubscriber, error) {
	r.mu.RLock()
	desc, ok := r.types[subType]
	r.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("unknown subscriber type: %s", subType)
	}

	if err := validateSubscriberParams(desc.Params, config); err != nil {
		return nil, err
	}
	if desc.Factory != nil {
		return desc.Factory(id, name, config, eventTypes, channels), nil
	}

	return nil, fmt.Errorf("no factory for subscriber type: %s", subType)
}

func (r *SubscriberRegistry) ValidateSubscriberConfig(subType string, config map[string]any) error {
	r.mu.RLock()
	desc, ok := r.types[subType]
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("unknown subscriber type: %s", subType)
	}
	return validateSubscriberParams(desc.Params, config)
}

func validateSubscriberParams(params []SubscriberParamDescriptor, values map[string]any) error {
	for _, param := range params {
		value, exists := values[param.Key]
		if !exists || value == nil {
			if param.Required {
				return fmt.Errorf("parameter %q is required", param.Key)
			}
			continue
		}

		text, isString := value.(string)
		if !isString {
			text = fmt.Sprintf("%v", value)
		}
		if param.Required && text == "" {
			return fmt.Errorf("parameter %q is required", param.Key)
		}

		switch param.Type {
		case "number":
			number, err := subscriberParamFloat(value)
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

func subscriberParamFloat(value any) (float64, error) {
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
