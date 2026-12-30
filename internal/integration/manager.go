package integration

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/logger"

	"go.uber.org/zap"
)

type Manager struct {
	store       store.Store
	registry    *DriverRegistry
	service     *InferenceService
	eventSource EventSource

	runtimes map[string]*IntegrationRuntime
	mu       sync.RWMutex
	log      *zap.SugaredLogger

	reconnectCancel context.CancelFunc
	reconnectWg     sync.WaitGroup
}

var ErrInvalidIntegrationConfig = errors.New("invalid integration config")

func NewManager(dataStore store.Store, registry *DriverRegistry, service *InferenceService, eventSource EventSource) *Manager {
	return &Manager{
		store:       dataStore,
		registry:    registry,
		service:     service,
		eventSource: eventSource,
		runtimes:    make(map[string]*IntegrationRuntime),
		log:         logger.With(zap.String("component", "integration_manager")),
	}
}

func (m *Manager) Create(ctx context.Context, i *model.Integration) error {
	if err := m.validateIntegrationConfig(i); err != nil {
		return err
	}
	if i.Status == "" {
		i.Status = "inactive"
	}
	if err := m.store.CreateIntegration(ctx, i); err != nil {
		return fmt.Errorf("create integration: %w", err)
	}
	m.log.Infow("integration created", "id", i.ID, "type", i.Type, "name", i.Name)
	return nil
}

func (m *Manager) Get(ctx context.Context, id string) (*model.Integration, error) {
	return m.store.GetIntegration(ctx, id)
}

func (m *Manager) List(ctx context.Context) ([]*model.Integration, error) {
	return m.store.ListIntegrations(ctx)
}

func (m *Manager) Update(ctx context.Context, i *model.Integration) error {
	if err := m.validateIntegrationConfig(i); err != nil {
		return err
	}
	m.mu.RLock()
	rt, exists := m.runtimes[i.ID]
	m.mu.RUnlock()

	if exists && rt.Status() == RuntimeActive {
		rt.RefreshSubscriptions(i)
	}

	if err := m.store.UpdateIntegration(ctx, i); err != nil {
		return fmt.Errorf("update integration: %w", err)
	}
	m.log.Infow("integration updated", "id", i.ID)
	return nil
}

func (m *Manager) validateIntegrationConfig(i *model.Integration) error {
	err := m.registry.ValidateConfig(i.Type, i.Config)
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrInvalidIntegrationConfig, err)
}

func (m *Manager) Delete(ctx context.Context, id string) error {
	m.mu.RLock()
	rt, exists := m.runtimes[id]
	m.mu.RUnlock()

	if exists && rt.Status() == RuntimeActive {
		return fmt.Errorf("cannot delete active integration %s, stop it first", id)
	}

	if err := m.store.DeleteIntegration(ctx, id); err != nil {
		return fmt.Errorf("delete integration: %w", err)
	}

	m.mu.Lock()
	delete(m.runtimes, id)
	m.mu.Unlock()

	m.log.Infow("integration deleted", "id", id)
	return nil
}

func (m *Manager) Start(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if rt, exists := m.runtimes[id]; exists && rt.Status() == RuntimeActive {
		return fmt.Errorf("integration %s already active", id)
	}

	i, err := m.store.GetIntegration(ctx, id)
	if err != nil {
		return fmt.Errorf("get integration: %w", err)
	}

	if err := m.validateIntegrationConfig(i); err != nil {
		return err
	}

	driver, err := m.registry.Create(i.Type, i.Config, m.service)
	if err != nil {
		return fmt.Errorf("create driver for type %s: %w", i.Type, err)
	}

	rt := NewRuntime(i, driver, m.service)
	if err := rt.Start(); err != nil {
		return fmt.Errorf("start runtime: %w", err)
	}

	if m.eventSource != nil {
		rt.SetEventSource(m.eventSource)
	}

	m.runtimes[id] = rt

	if err := m.store.PatchIntegrationStatus(ctx, i.ID, "active"); err != nil {
		m.log.Warnw("failed to mark integration active", "id", i.ID, "error", err)
	}

	m.log.Infow("integration started", "id", id, "type", i.Type)
	return nil
}

func (m *Manager) Stop(ctx context.Context, id string) error {
	m.mu.Lock()
	rt, exists := m.runtimes[id]
	if !exists {
		m.mu.Unlock()
		return fmt.Errorf("integration %s not running", id)
	}
	delete(m.runtimes, id)
	m.mu.Unlock()

	if err := rt.Stop(); err != nil {
		return fmt.Errorf("stop runtime: %w", err)
	}

	if _, err := m.store.GetIntegration(ctx, id); err == nil {
		if err := m.store.PatchIntegrationStatus(ctx, id, "inactive"); err != nil {
			m.log.Warnw("failed to mark integration inactive", "id", id, "error", err)
		}
	}

	m.log.Infow("integration stopped", "id", id)
	return nil
}

func (m *Manager) Restart(ctx context.Context, id string) error {
	m.mu.RLock()
	_, exists := m.runtimes[id]
	m.mu.RUnlock()

	if exists {
		if err := m.Stop(ctx, id); err != nil {
			return fmt.Errorf("stop for restart: %w", err)
		}
	}

	return m.Start(ctx, id)
}

func (m *Manager) GetRuntime(id string) (*IntegrationRuntime, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rt, ok := m.runtimes[id]
	return rt, ok
}

func (m *Manager) ListRuntimes() map[string]RuntimeStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make(map[string]RuntimeStatus, len(m.runtimes))
	for id, rt := range m.runtimes {
		result[id] = rt.Status()
	}
	return result
}

func (m *Manager) AllMetrics() map[string]RuntimeMetrics {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make(map[string]RuntimeMetrics, len(m.runtimes))
	for id, rt := range m.runtimes {
		result[id] = rt.Metrics()
	}
	return result
}

func (m *Manager) StopAll() {
	if m.reconnectCancel != nil {
		m.reconnectCancel()
	}
	m.reconnectWg.Wait()

	m.mu.Lock()
	runtimes := make(map[string]*IntegrationRuntime)
	for k, v := range m.runtimes {
		runtimes[k] = v
	}
	m.runtimes = make(map[string]*IntegrationRuntime)
	m.mu.Unlock()

	for id, rt := range runtimes {
		if err := rt.Stop(); err != nil {
			m.log.Warnw("failed to stop integration runtime", "id", id, "error", err)
		}
	}
	m.log.Infow("all integration runtimes stopped")
}

func (m *Manager) LoadFromStore(ctx context.Context) {
	integrations, err := m.store.ListIntegrations(ctx)
	if err != nil {
		m.log.Warnw("failed to load integrations from store", "error", err)
		return
	}

	for _, i := range integrations {
		if i.Status != "active" {
			continue
		}
		if err := m.Start(ctx, i.ID); err != nil {
			m.log.Warnw("failed to auto-start integration", "id", i.ID, "type", i.Type, "error", err)
			if err := m.store.PatchIntegrationStatus(ctx, i.ID, "error"); err != nil {
				m.log.Warnw("failed to mark integration error", "id", i.ID, "error", err)
			}
		}
	}

	m.startReconnectLoop()
}

func (m *Manager) Registry() *DriverRegistry {
	return m.registry
}

func (m *Manager) startReconnectLoop() {
	ctx, cancel := context.WithCancel(context.Background())
	m.reconnectCancel = cancel
	m.reconnectWg.Add(1)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorw("panic recovered in goroutine", "error", r)
			}
		}()
		defer m.reconnectWg.Done()
		ticker := time.NewTicker(defaultReconnectDelay)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.checkAndReconnect(ctx)
			}
		}
	}()
}

func (m *Manager) checkAndReconnect(ctx context.Context) {
	m.mu.RLock()
	runtimes := make(map[string]*IntegrationRuntime)
	for k, v := range m.runtimes {
		runtimes[k] = v
	}
	m.mu.RUnlock()

	for id, rt := range runtimes {
		status := rt.Status()
		if status != RuntimeError {
			continue
		}

		metrics := rt.Metrics()
		if metrics.ReconnectCount >= uint64(defaultMaxReconnect) {
			m.log.Warnw("max reconnect attempts reached, giving up", "id", id, "attempts", metrics.ReconnectCount)
			continue
		}

		m.log.Infow("attempting reconnect", "id", id, "attempt", metrics.ReconnectCount+1)

		m.mu.Lock()
		delete(m.runtimes, id)
		m.mu.Unlock()

		_ = rt.Stop()

		if err := m.Start(ctx, id); err != nil {
			m.log.Warnw("reconnect failed", "id", id, "error", err)
			m.mu.Lock()
			newRt, exists := m.runtimes[id]
			m.mu.Unlock()
			if exists {
				// m8: 通过公开方法设置，避免直接访问 runtime 内部 mu+metrics
				newRt.SetReconnectCount(metrics.ReconnectCount + 1)
			}
		} else {
			m.mu.RLock()
			newRt, exists := m.runtimes[id]
			m.mu.RUnlock()
			if exists {
				newRt.SetReconnectCount(metrics.ReconnectCount + 1)
			}
			m.log.Infow("reconnect succeeded", "id", id)
		}
	}
}
