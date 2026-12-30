package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store"
)

type scenarioRestoreStore struct {
	store.Store
	getChannelCalls chan string
}

func (s *scenarioRestoreStore) GetChannel(_ context.Context, id string) (*store.ChannelRecord, error) {
	s.getChannelCalls <- id
	return &store.ChannelRecord{
		ID:  id,
		ROI: json.RawMessage(`[{"id":"roi-1","name":"zone","type":"polygon","points":[[0,0],[10,0],[10,10]]}]`),
	}, nil
}

func TestEnableChannelScenariosDelayed_RunsAfterRequestContextCancellation(t *testing.T) {
	restorer := &scenarioRestoreStore{getChannelCalls: make(chan string, 1)}
	handler := NewHandler(&config.Config{}, nil, nil, nil, restorer, nil, nil)
	handler.SetScenarioManager(scenario.NewManager(restorer, nil, &config.Config{}))
	handler.scenarioRestoreDelay = 0

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		handler.enableChannelScenariosDelayed(ctx, "camera-restore")
		close(done)
	}()

	select {
	case id := <-restorer.getChannelCalls:
		if id != "camera-restore" {
			t.Fatalf("restored channel id = %q, want camera-restore", id)
		}
	case <-time.After(time.Second):
		t.Fatal("delayed scenario restore stopped when the request context was canceled")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("delayed scenario restore did not complete")
	}
}
