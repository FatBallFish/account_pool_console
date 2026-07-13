package probe

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Runner struct {
	client  *http.Client
	timeout time.Duration
}

func NewRunner(client *http.Client, timeout time.Duration) *Runner {
	if client == nil {
		client = http.DefaultClient
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Runner{
		client:  client,
		timeout: timeout,
	}
}

func (r *Runner) RunOpenAICompatible(ctx context.Context, target Target) (Result, error) {
	return r.Run(ctx, OpenAICompatibleAdapter{}, target)
}

func (r *Runner) Run(ctx context.Context, adapter Adapter, target Target) (Result, error) {
	if adapter == nil {
		return Result{}, fmt.Errorf("probe adapter is required")
	}
	req, err := adapter.BuildRequest(target)
	if err != nil {
		return Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	req = req.WithContext(ctx)

	start := time.Now()
	resp, err := r.client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("execute probe request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return Result{}, fmt.Errorf("read probe response: %w", err)
	}
	latencyMS := int(time.Since(start).Milliseconds())
	if latencyMS <= 0 {
		latencyMS = 1
	}
	return adapter.ParseResponse(HTTPResult{
		StatusCode: resp.StatusCode,
		Body:       body,
		LatencyMS:  latencyMS,
	}), nil
}
