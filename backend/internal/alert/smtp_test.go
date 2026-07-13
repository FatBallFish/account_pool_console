package alert

import (
	"context"
	"strings"
	"testing"

	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

func TestDispatcherDeliversSMTPAlertWithEventSubject(t *testing.T) {
	t.Parallel()

	sender := &fakeSMTPSender{}
	dispatcher := &Dispatcher{smtpSender: sender}
	result := dispatcher.Deliver(context.Background(), storage.AlertChannelRecord{
		SiteID: "local",
		Name:   "Mail",
		Type:   ChannelTypeSMTP,
		Config: map[string]any{
			"host":     "smtp.example.com",
			"port":     float64(587),
			"security": "starttls",
			"username": "ops",
			"password": "secret",
			"from":     "ops@example.com",
			"to":       []any{"dev@example.com"},
		},
	}, storage.EventRecord{Level: "warning", Title: "账号异常", Message: "probe failed"})

	if !result.Success || result.Error != "" {
		t.Fatalf("unexpected SMTP delivery result: %+v", result)
	}
	if sender.config.Host != "smtp.example.com" || sender.config.Password != "secret" {
		t.Fatalf("unexpected SMTP config: %+v", sender.config)
	}
	if !strings.Contains(sender.message.Subject, "[warning] 账号异常") || !strings.Contains(sender.message.Body, "probe failed") {
		t.Fatalf("unexpected email message: %+v", sender.message)
	}
}

func TestDispatcherReportsSMTPFailure(t *testing.T) {
	t.Parallel()

	sender := &fakeSMTPSender{err: context.Canceled}
	dispatcher := &Dispatcher{smtpSender: sender}
	result := dispatcher.Deliver(context.Background(), storage.AlertChannelRecord{
		SiteID: "local",
		Name:   "Mail",
		Type:   ChannelTypeSMTP,
		Config: map[string]any{
			"host": "smtp.example.com",
			"from": "ops@example.com",
			"to":   []any{"dev@example.com"},
		},
	}, storage.EventRecord{Level: "warning", Title: "账号异常"})

	if result.Success || result.Error == "" {
		t.Fatalf("unexpected SMTP failure result: %+v", result)
	}
}

type fakeSMTPSender struct {
	config  SMTPConfig
	message EmailMessage
	err     error
}

func (s *fakeSMTPSender) Send(_ context.Context, cfg SMTPConfig, msg EmailMessage) error {
	s.config = cfg
	s.message = msg
	return s.err
}
