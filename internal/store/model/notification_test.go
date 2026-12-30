package model

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDefaultSeverityForType(t *testing.T) {
	tests := []struct {
		notifType string
		want      string
	}{
		// Critical severity
		{NotifTypeChannelDisconnected, NotificationSeverityCritical},
		{NotifTypeChannelPermanentErr, NotificationSeverityCritical},
		{NotifTypeEncoderSuspended, NotificationSeverityCritical},
		{NotifTypeStoreConnError, NotificationSeverityCritical},
		// Warning severity
		{NotifTypeChannelReconnecting, NotificationSeverityWarning},
		{NotifTypeChannelDegraded, NotificationSeverityWarning},
		{NotifTypeInferenceTimeout, NotificationSeverityWarning},
		{NotifTypeEncoderRestart, NotificationSeverityWarning},
		{NotifTypeSystemShutdown, NotificationSeverityWarning},
		// Error severity
		{NotifTypeInferenceWorkerPanic, NotificationSeverityError},
		{NotifTypeInferenceEngineError, NotificationSeverityError},
		{NotifTypeScenarioStartFailed, NotificationSeverityError},
		{NotifTypeScenarioPipelineErr, NotificationSeverityError},
		// Info severity
		{NotifTypeChannelRecovered, NotificationSeverityInfo},
		{NotifTypeSystemStartup, NotificationSeverityInfo},
		{NotifTypeConfigChanged, NotificationSeverityInfo},
		// Unknown type falls back to info
		{"unknown_event_type", NotificationSeverityInfo},
		{"", NotificationSeverityInfo},
	}

	for _, tt := range tests {
		got := DefaultSeverityForType(tt.notifType)
		if got != tt.want {
			t.Errorf("DefaultSeverityForType(%q) = %q; want %q", tt.notifType, got, tt.want)
		}
	}
}

func TestNotificationJSONRoundTrip(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	n := &Notification{
		ID:             "notif_001",
		Type:           NotifTypeChannelDisconnected,
		Severity:       NotificationSeverityCritical,
		Title:          "Channel Disconnected",
		Message:        "Channel 1001 disconnected",
		Source:         "channel",
		ChannelID:      "1001",
		Acknowledged:   false,
		CreatedAt:      now,
		AcknowledgedAt: nil,
	}

	data, err := json.Marshal(n)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded Notification
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if decoded.ID != n.ID {
		t.Errorf("ID = %q; want %q", decoded.ID, n.ID)
	}
	if decoded.Type != n.Type {
		t.Errorf("Type = %q; want %q", decoded.Type, n.Type)
	}
	if decoded.Severity != n.Severity {
		t.Errorf("Severity = %q; want %q", decoded.Severity, n.Severity)
	}
	if !decoded.CreatedAt.Equal(n.CreatedAt) {
		t.Errorf("CreatedAt = %v; want %v", decoded.CreatedAt, n.CreatedAt)
	}
	if decoded.AcknowledgedAt != nil {
		t.Errorf("AcknowledgedAt should be nil, got %v", decoded.AcknowledgedAt)
	}
}

func TestNotificationAcknowledgedAtMarshal(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	n := &Notification{
		ID:             "notif_002",
		Type:           NotifTypeChannelRecovered,
		Severity:       NotificationSeverityInfo,
		Title:          "Channel Recovered",
		Message:        "Channel 1001 recovered",
		Source:         "channel",
		ChannelID:      "1001",
		Acknowledged:   true,
		CreatedAt:      now,
		AcknowledgedAt: &now,
	}

	data, err := json.Marshal(n)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded Notification
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if decoded.AcknowledgedAt == nil {
		t.Fatal("AcknowledgedAt should not be nil")
	}
	if !decoded.AcknowledgedAt.Equal(now) {
		t.Errorf("AcknowledgedAt = %v; want %v", decoded.AcknowledgedAt, now)
	}
}

func TestNotificationListOptsDefaults(t *testing.T) {
	opts := NotificationListOpts{
		UnreadOnly: true,
		Limit:      50,
		Offset:     0,
	}
	if !opts.UnreadOnly {
		t.Error("UnreadOnly should be true")
	}
	if opts.Limit != 50 {
		t.Errorf("Limit = %d; want 50", opts.Limit)
	}
}
