package probe

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestOpenAICompatibleAdapterBuildsChatCompletionProbeRequest(t *testing.T) {
	t.Parallel()

	adapter := OpenAICompatibleAdapter{}
	req, err := adapter.BuildRequest(Target{
		BaseURL: "https://upstream.example.com/",
		APIKey:  "sk-test",
		Model:   "gpt-4.1-mini",
	})
	if err != nil {
		t.Fatalf("BuildRequest returned error: %v", err)
	}

	if req.Method != http.MethodPost {
		t.Fatalf("method = %s, want POST", req.Method)
	}
	if req.URL.String() != "https://upstream.example.com/v1/chat/completions" {
		t.Fatalf("url = %s", req.URL.String())
	}
	if got := req.Header.Get("Authorization"); got != "Bearer sk-test" {
		t.Fatalf("authorization = %q", got)
	}

	var body map[string]any
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["model"] != "gpt-4.1-mini" || body["stream"] != false {
		t.Fatalf("unexpected body: %#v", body)
	}
}

func TestOpenAICompatibleAdapterParsesSuccessResponse(t *testing.T) {
	t.Parallel()

	adapter := OpenAICompatibleAdapter{}
	result := adapter.ParseResponse(HTTPResult{
		StatusCode: 200,
		Body: []byte(`{
			"choices": [
				{"message": {"content": "pong"}}
			]
		}`),
		LatencyMS: 123,
	})

	if result.Status != StatusOperational || result.Message != "pong" || result.LatencyMS != 123 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestOpenAICompatibleAdapterParsesFailureResponse(t *testing.T) {
	t.Parallel()

	adapter := OpenAICompatibleAdapter{}
	result := adapter.ParseResponse(HTTPResult{
		StatusCode: 503,
		Body:       []byte(`{"error":{"message":"upstream overloaded"}}`),
	})

	if result.Status != StatusFailed || !strings.Contains(result.Message, "upstream overloaded") {
		t.Fatalf("unexpected failure result: %+v", result)
	}
}
