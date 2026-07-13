package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

const ChannelTypeWebhook = "webhook"

type Dispatcher struct {
	httpClient *http.Client
	smtpSender SMTPSender
}

type DeliveryResult struct {
	Success    bool   `json:"success"`
	StatusCode int    `json:"status_code,omitempty"`
	Error      string `json:"error,omitempty"`
}

type alertWebhookPayload struct {
	Channel webhookChannelPayload `json:"channel"`
	Event   storage.EventRecord   `json:"event"`
	SentAt  time.Time             `json:"sent_at"`
}

type webhookChannelPayload struct {
	ID     string `json:"id,omitempty"`
	SiteID string `json:"site_id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
}

func NewDispatcher() *Dispatcher {
	return &Dispatcher{
		httpClient: &http.Client{Timeout: 10 * time.Second},
		smtpSender: NetSMTPSender{},
	}
}

func (d *Dispatcher) Deliver(ctx context.Context, channel storage.AlertChannelRecord, event storage.EventRecord) DeliveryResult {
	if d == nil {
		d = NewDispatcher()
	}
	if channel.Status != "" && channel.Status != "active" {
		return DeliveryResult{Error: "alert channel is inactive"}
	}
	switch channel.Type {
	case ChannelTypeWebhook:
		return d.deliverWebhook(ctx, channel, event)
	case ChannelTypeSMTP:
		return d.deliverSMTP(ctx, channel, event)
	default:
		return DeliveryResult{Error: fmt.Sprintf("unsupported alert channel type: %s", channel.Type)}
	}
}

func (d *Dispatcher) deliverSMTP(ctx context.Context, channel storage.AlertChannelRecord, event storage.EventRecord) DeliveryResult {
	sender := d.smtpSender
	if sender == nil {
		sender = NetSMTPSender{}
	}
	if err := sender.Send(ctx, SMTPConfigFromChannel(channel), EmailMessageFromEvent(event)); err != nil {
		return DeliveryResult{Error: err.Error()}
	}
	return DeliveryResult{Success: true}
}

func (d *Dispatcher) deliverWebhook(ctx context.Context, channel storage.AlertChannelRecord, event storage.EventRecord) DeliveryResult {
	endpoint := strings.TrimSpace(channel.EndpointURL)
	if endpoint == "" {
		return DeliveryResult{Error: "webhook endpoint URL is required"}
	}
	payload := alertWebhookPayload{
		Channel: webhookChannelPayload{
			ID:     channel.ID,
			SiteID: channel.SiteID,
			Name:   channel.Name,
			Type:   channel.Type,
		},
		Event:  event,
		SentAt: time.Now(),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return DeliveryResult{Error: err.Error()}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return DeliveryResult{Error: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.httpClient.Do(req)
	if err != nil {
		return DeliveryResult{Error: err.Error()}
	}
	defer resp.Body.Close()
	return DeliveryResult{
		Success:    resp.StatusCode >= 200 && resp.StatusCode < 300,
		StatusCode: resp.StatusCode,
	}
}
