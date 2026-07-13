package alert

import (
	"context"
	"fmt"
	"net/smtp"
	"strconv"
	"strings"

	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

const ChannelTypeSMTP = "smtp"

type SMTPConfig struct {
	Host        string
	Port        int
	Security    string
	Username    string
	Password    string
	From        string
	To          []string
	CC          []string
	EventLevels []string
}

type EmailMessage struct {
	Subject string
	Body    string
}

type SMTPSender interface {
	Send(ctx context.Context, cfg SMTPConfig, msg EmailMessage) error
}

type NetSMTPSender struct{}

func (NetSMTPSender) Send(_ context.Context, cfg SMTPConfig, msg EmailMessage) error {
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		return fmt.Errorf("smtp host is required")
	}
	port := cfg.Port
	if port <= 0 {
		port = 587
	}
	from := strings.TrimSpace(cfg.From)
	if from == "" {
		return fmt.Errorf("smtp from is required")
	}
	recipients := append([]string{}, cfg.To...)
	recipients = append(recipients, cfg.CC...)
	if len(recipients) == 0 {
		return fmt.Errorf("smtp recipients are required")
	}
	addr := host + ":" + strconv.Itoa(port)
	var auth smtp.Auth
	if cfg.Username != "" || cfg.Password != "" {
		auth = smtp.PlainAuth("", cfg.Username, cfg.Password, host)
	}
	body := "Subject: " + msg.Subject + "\r\n\r\n" + msg.Body
	return smtp.SendMail(addr, auth, from, recipients, []byte(body))
}

func SMTPConfigFromChannel(channel storage.AlertChannelRecord) SMTPConfig {
	cfg := channel.Config
	return SMTPConfig{
		Host:        stringConfig(cfg, "host"),
		Port:        intConfig(cfg, "port"),
		Security:    stringConfig(cfg, "security"),
		Username:    stringConfig(cfg, "username"),
		Password:    stringConfig(cfg, "password"),
		From:        stringConfig(cfg, "from"),
		To:          stringListConfig(cfg, "to"),
		CC:          stringListConfig(cfg, "cc"),
		EventLevels: stringListConfig(cfg, "event_levels"),
	}
}

func EmailMessageFromEvent(event storage.EventRecord) EmailMessage {
	subject := "[" + strings.TrimSpace(event.Level) + "] " + strings.TrimSpace(event.Title)
	if strings.TrimSpace(event.Level) == "" {
		subject = strings.TrimSpace(event.Title)
	}
	body := strings.TrimSpace(event.Message)
	if body == "" {
		body = event.EventType
	}
	return EmailMessage{Subject: subject, Body: body}
}

func stringConfig(cfg map[string]any, key string) string {
	if cfg == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(cfg[key]))
}

func intConfig(cfg map[string]any, key string) int {
	if cfg == nil {
		return 0
	}
	switch value := cfg[key].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	case jsonNumber:
		parsed, _ := strconv.Atoi(string(value))
		return parsed
	default:
		parsed, _ := strconv.Atoi(strings.TrimSpace(fmt.Sprint(value)))
		return parsed
	}
}

type jsonNumber string

func stringListConfig(cfg map[string]any, key string) []string {
	if cfg == nil {
		return nil
	}
	switch values := cfg[key].(type) {
	case []string:
		return cleanStrings(values)
	case []any:
		out := make([]string, 0, len(values))
		for _, value := range values {
			out = append(out, fmt.Sprint(value))
		}
		return cleanStrings(out)
	case string:
		return cleanStrings(strings.Split(values, ","))
	default:
		return nil
	}
}

func cleanStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
