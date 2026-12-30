package integration

import (
	"context"
	"fmt"
	"image"
	"sync"

	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/types"
)

type Driver interface {
	Type() string
	Start() error
	Stop() error
}

type PredictionProvider interface {
	Predict(ctx context.Context, tasks []any, labelConfig string, modelVersion string) (any, error)
}

type EventPublisher interface {
	Publish(ctx context.Context, eventType string, data map[string]any) error
}

type WebhookConsumer interface {
	HandleWebhook(ctx context.Context, action string, project any) error
}

type SetupProvider interface {
	Setup(project, schema string) (string, error)
}

type InferenceService struct {
	Detect func(ctx context.Context, img image.Image, modelKey string) ([]*types.Detection, error)
}

type EventSource interface {
	SubscribeWithFilter(handler events.EventHandler, filter events.EventFilter) uint64
	Unsubscribe(id uint64)
}

type DriverFactory func(config map[string]any, service *InferenceService) (Driver, error)

type ConfigValidator func(config map[string]any) error

type DriverRegistry struct {
	factories  map[string]DriverFactory
	validators map[string]ConfigValidator
	mu         sync.RWMutex
}

func NewDriverRegistry() *DriverRegistry {
	return &DriverRegistry{
		factories:  make(map[string]DriverFactory),
		validators: make(map[string]ConfigValidator),
	}
}

func (r *DriverRegistry) Register(intType string, factory DriverFactory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.factories[intType] = factory
}

func (r *DriverRegistry) RegisterConfigValidator(intType string, validator ConfigValidator) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.validators[intType] = validator
}

func (r *DriverRegistry) ValidateConfig(intType string, config map[string]any) error {
	r.mu.RLock()
	validator, ok := r.validators[intType]
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("unknown integration type: %s", intType)
	}
	if err := validator(config); err != nil {
		return err
	}
	return nil
}

func (r *DriverRegistry) Create(intType string, config map[string]any, service *InferenceService) (Driver, error) {
	r.mu.RLock()
	factory, ok := r.factories[intType]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown integration type: %s", intType)
	}
	return factory(config, service)
}

func (r *DriverRegistry) ListTypes() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]string, 0, len(r.factories))
	for t := range r.factories {
		result = append(result, t)
	}
	return result
}
