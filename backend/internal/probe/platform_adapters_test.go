package probe

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestAnthropicAdapterBuildsMessagesProbeRequest(t *testing.T) {
	t.Parallel()

	adapter := AnthropicAdapter{}
	req, err := adapter.BuildRequest(Target{
		BaseURL: "https://claude.example.com/",
		APIKey:  "sk-ant-test",
		Model:   "claude-3-5-sonnet-latest",
	})
	if err != nil {
		t.Fatalf("BuildRequest returned error: %v", err)
	}

	if req.Method != http.MethodPost {
		t.Fatalf("method = %s, want POST", req.Method)
	}
	if req.URL.String() != "https://claude.example.com/v1/messages" {
		t.Fatalf("url = %s", req.URL.String())
	}
	if got := req.Header.Get("x-api-key"); got != "sk-ant-test" {
		t.Fatalf("x-api-key = %q", got)
	}
	if got := req.Header.Get("anthropic-version"); got == "" {
		t.Fatal("anthropic-version header is empty")
	}

	var body map[string]any
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["model"] != "claude-3-5-sonnet-latest" || body["stream"] != false {
		t.Fatalf("unexpected body: %#v", body)
	}
}

func TestAnthropicAdapterParsesSuccessResponse(t *testing.T) {
	t.Parallel()

	adapter := AnthropicAdapter{}
	result := adapter.ParseResponse(HTTPResult{
		StatusCode: 200,
		Body:       []byte(`{"content":[{"type":"text","text":"pong"}]}`),
		LatencyMS:  123,
	})

	if result.Status != StatusOperational || result.Message != "pong" || result.LatencyMS != 123 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestGeminiAdapterBuildsGenerateContentProbeRequest(t *testing.T) {
	t.Parallel()

	adapter := GeminiAdapter{}
	req, err := adapter.BuildRequest(Target{
		BaseURL: "https://generativelanguage.googleapis.com/",
		APIKey:  "gemini-test",
		Model:   "gemini-2.5-flash",
	})
	if err != nil {
		t.Fatalf("BuildRequest returned error: %v", err)
	}

	if req.Method != http.MethodPost {
		t.Fatalf("method = %s, want POST", req.Method)
	}
	if req.URL.String() != "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash:generateContent" {
		t.Fatalf("url = %s", req.URL.String())
	}
	if got := req.Header.Get("x-goog-api-key"); got != "gemini-test" {
		t.Fatalf("x-goog-api-key = %q", got)
	}

	var body map[string]any
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if _, ok := body["contents"]; !ok {
		t.Fatalf("body contents missing: %#v", body)
	}
}

func TestGeminiAdapterParsesSuccessResponse(t *testing.T) {
	t.Parallel()

	adapter := GeminiAdapter{}
	result := adapter.ParseResponse(HTTPResult{
		StatusCode: 200,
		Body: []byte(`{
			"candidates": [
				{"content": {"parts": [{"text": "pong"}]}}
			]
		}`),
		LatencyMS: 123,
	})

	if result.Status != StatusOperational || result.Message != "pong" || result.LatencyMS != 123 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestPlatformAdaptersParseFailureResponse(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		adapter Adapter
		body    string
	}{
		{name: "anthropic", adapter: AnthropicAdapter{}, body: `{"error":{"message":"overloaded"}}`},
		{name: "gemini", adapter: GeminiAdapter{}, body: `{"error":{"message":"quota exceeded"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := tc.adapter.ParseResponse(HTTPResult{
				StatusCode: 429,
				Body:       []byte(tc.body),
			})
			if result.Status != StatusFailed || result.Message == "" {
				t.Fatalf("unexpected failure result: %+v", result)
			}
		})
	}
}
