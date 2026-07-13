package probe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type AnthropicAdapter struct{}

func (AnthropicAdapter) BuildRequest(target Target) (*http.Request, error) {
	base := strings.TrimRight(strings.TrimSpace(target.BaseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("base URL is required")
	}
	model := strings.TrimSpace(target.Model)
	if model == "" {
		return nil, fmt.Errorf("model is required")
	}
	endpoint, err := url.Parse(base + "/v1/messages")
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{
		"model":      model,
		"max_tokens": 4,
		"stream":     false,
		"messages": []map[string]string{
			{"role": "user", "content": "Reply with pong."},
		},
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
	req.Header.Set("anthropic-version", "2023-06-01")
	if target.APIKey != "" {
		req.Header.Set("x-api-key", target.APIKey)
	}
	return req, nil
}

func (AnthropicAdapter) ParseResponse(result HTTPResult) Result {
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
	message := extractAnthropicMessage(result.Body)
	if strings.TrimSpace(message) == "" {
		out.Status = StatusFailed
		out.Message = "empty response text"
		return out
	}
	out.Status = StatusOperational
	out.Message = message
	return out
}

type GeminiAdapter struct{}

func (GeminiAdapter) BuildRequest(target Target) (*http.Request, error) {
	base := strings.TrimRight(strings.TrimSpace(target.BaseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("base URL is required")
	}
	model := strings.TrimSpace(target.Model)
	if model == "" {
		return nil, fmt.Errorf("model is required")
	}
	endpoint, err := url.Parse(base + "/v1beta/models/" + url.PathEscape(model) + ":generateContent")
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{
		"contents": []map[string]any{{
			"role": "user",
			"parts": []map[string]string{
				{"text": "Reply with pong."},
			},
		}},
		"generationConfig": map[string]any{
			"maxOutputTokens": 4,
		},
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
		req.Header.Set("x-goog-api-key", target.APIKey)
	}
	return req, nil
}

func (GeminiAdapter) ParseResponse(result HTTPResult) Result {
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
	message := extractGeminiMessage(result.Body)
	if strings.TrimSpace(message) == "" {
		out.Status = StatusFailed
		out.Message = "empty response text"
		return out
	}
	out.Status = StatusOperational
	out.Message = message
	return out
}

func extractAnthropicMessage(body []byte) string {
	var payload struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	for _, part := range payload.Content {
		if part.Text != "" {
			return part.Text
		}
	}
	return ""
}

func extractGeminiMessage(body []byte) string {
	var payload struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	if len(payload.Candidates) == 0 {
		return ""
	}
	for _, part := range payload.Candidates[0].Content.Parts {
		if part.Text != "" {
			return part.Text
		}
	}
	return ""
}
