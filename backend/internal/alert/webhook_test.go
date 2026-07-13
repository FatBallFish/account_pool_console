package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

func TestDispatcherDeliversWebhookAlert(t *testing.T) {
	t.Parallel()

	var got alertWebhookPayload
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("content type = %q, want application/json", r.Header.Get("Content-Type"))
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("decode webhook body: %v", err)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(server.Close)

	dispatcher := NewDispatcher()
	result := dispatcher.Deliver(context.Background(), storage.AlertChannelRecord{
		SiteID:      "site_1",
		Name:        "Ops",
		Type:        ChannelTypeWebhook,
		EndpointURL: server.URL,
		Status:      "active",
	}, storage.EventRecord{
		ID:        "event_1",
		SiteID:    "site_1",
		AccountID: 10,
		Level:     "warning",
		EventType: "account_failure_detected",
		Title:     "Account failed",
		Message:   "probe failed",
		Payload: map[string]any{
			"status_code": float64(503),
		},
		CreatedAt: time.Date(2026, 6, 26, 10, 0, 0, 0, time.UTC),
	})

	if !result.Success || result.StatusCode != http.StatusAccepted || result.Error != "" {
		t.Fatalf("delivery result = %+v, want success 202", result)
	}
	if got.Event.ID != "event_1" || got.Event.EventType != "account_failure_detected" || got.Event.Payload["status_code"] != float64(503) {
		t.Fatalf("webhook payload = %+v, want event details", got)
	}
	if got.Channel.Name != "Ops" || got.Channel.Type != ChannelTypeWebhook {
		t.Fatalf("webhook channel metadata = %+v", got.Channel)
	}
}

func TestDispatcherRejectsInactiveOrUnsupportedChannels(t *testing.T) {
	t.Parallel()

	dispatcher := NewDispatcher()
	event := storage.EventRecord{ID: "event_1", SiteID: "site_1", EventType: "balance_low"}

	inactive := dispatcher.Deliver(context.Background(), storage.AlertChannelRecord{
		SiteID: "site_1",
		Name:   "Off",
		Type:   ChannelTypeWebhook,
		Status: "inactive",
	}, event)
	if inactive.Success || inactive.Error == "" {
		t.Fatalf("inactive delivery result = %+v, want failure with error", inactive)
	}

	unsupported := dispatcher.Deliver(context.Background(), storage.AlertChannelRecord{
		SiteID: "site_1",
		Name:   "Email later",
		Type:   "email",
		Status: "active",
	}, event)
	if unsupported.Success || unsupported.Error == "" {
		t.Fatalf("unsupported delivery result = %+v, want failure with error", unsupported)
	}
}
