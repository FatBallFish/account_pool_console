package probe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	StatusOperational = "operational"
	StatusFailed      = "failed"
	StatusError       = "error"
)

type Target struct {
	BaseURL string
	APIKey  string
	Model   string
}

type HTTPResult struct {
	StatusCode int
	Body       []byte
	LatencyMS  int
	TTFTMS     int
}

type Result struct {
	Status     string `json:"status"`
	StatusCode int    `json:"status_code"`
	Message    string `json:"message"`
	LatencyMS  int    `json:"latency_ms"`
	TTFTMS     int    `json:"ttft_ms"`
}

type Adapter interface {
	BuildRequest(target Target) (*http.Request, error)
	ParseResponse(result HTTPResult) Result
}

type OpenAICompatibleAdapter struct{}

func (OpenAICompatibleAdapter) BuildRequest(target Target) (*http.Request, error) {
	base := strings.TrimRight(strings.TrimSpace(target.BaseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("base URL is required")
	}
	model := strings.TrimSpace(target.Model)
	if model == "" {
		return nil, fmt.Errorf("model is required")
	}
	endpoint, err := url.Parse(base + "/v1/chat/completions")
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "user", "content": "Reply with pong."},
		},
		"max_tokens": 4,
		"stream":     false,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if target.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+target.APIKey)
	}
	return req, nil
}

func (OpenAICompatibleAdapter) ParseResponse(result HTTPResult) Result {
	out := Result{
		StatusCode: result.StatusCode,
		LatencyMS:  result.LatencyMS,
		TTFTMS:     result.TTFTMS,
	}
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		out.Status = StatusFailed
		out.Message = extractErrorMessage(result.Body)
		return out
	}
	message := extractChoiceMessage(result.Body)
	if strings.TrimSpace(message) == "" {
		out.Status = StatusFailed
		out.Message = "empty response text"
		return out
	}
	out.Status = StatusOperational
	out.Message = message
	return out
}

func extractChoiceMessage(body []byte) string {
	var payload struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Text string `json:"text"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	if len(payload.Choices) == 0 {
		return ""
	}
	if payload.Choices[0].Message.Content != "" {
		return payload.Choices[0].Message.Content
	}
	return payload.Choices[0].Text
}

func extractErrorMessage(body []byte) string {
	var payload struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err == nil {
		if payload.Error.Message != "" {
			return payload.Error.Message
		}
		if payload.Message != "" {
			return payload.Message
		}
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return "upstream returned error"
	}
	return truncate(text, 300)
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max]
}

func readAndRestoreBody(req *http.Request) ([]byte, error) {
	if req == nil || req.Body == nil {
		return nil, nil
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	return body, nil
}
