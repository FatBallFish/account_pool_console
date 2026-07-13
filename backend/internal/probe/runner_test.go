package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRunnerExecutesOpenAICompatibleProbe(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("path = %s, want /v1/chat/completions", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test" {
			t.Fatalf("authorization = %q, want bearer key", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"pong"}}]}`))
	}))
	t.Cleanup(server.Close)

	runner := NewRunner(http.DefaultClient, 2*time.Second)
	result, err := runner.RunOpenAICompatible(context.Background(), Target{
		BaseURL: server.URL,
		APIKey:  "sk-test",
		Model:   "gpt-4.1-mini",
	})
	if err != nil {
		t.Fatalf("RunOpenAICompatible returned error: %v", err)
	}
	if result.Status != StatusOperational || result.StatusCode != http.StatusOK || result.LatencyMS <= 0 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestRunnerExecutesPlatformAdapterProbe(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Fatalf("path = %s, want /v1/messages", r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "sk-ant-test" {
			t.Fatalf("x-api-key = %q, want key", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"pong"}]}`))
	}))
	t.Cleanup(server.Close)

	runner := NewRunner(http.DefaultClient, 2*time.Second)
	result, err := runner.Run(context.Background(), AnthropicAdapter{}, Target{
		BaseURL: server.URL,
		APIKey:  "sk-ant-test",
		Model:   "claude-3-5-sonnet-latest",
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if result.Status != StatusOperational || result.StatusCode != http.StatusOK {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestRunnerReturnsFailedProbeOnHTTPError(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"message":"temporarily unavailable"}}`))
	}))
	t.Cleanup(server.Close)

	runner := NewRunner(http.DefaultClient, 2*time.Second)
	result, err := runner.RunOpenAICompatible(context.Background(), Target{
		BaseURL: server.URL,
		APIKey:  "sk-test",
		Model:   "gpt-4.1-mini",
	})
	if err != nil {
		t.Fatalf("RunOpenAICompatible returned transport error: %v", err)
	}
	if result.Status != StatusFailed || result.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("unexpected failure result: %+v", result)
	}
}
