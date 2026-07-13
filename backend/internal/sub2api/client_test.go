package sub2api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientFetchAssetSnapshotUsesExistingAdminAPI(t *testing.T) {
	t.Parallel()

	var seenAuthHeaders []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuthHeaders = append(seenAuthHeaders, r.Header.Get("Authorization"))
		if got := r.Header.Get("X-API-Key"); got != "test-admin-token" {
			t.Fatalf("x-api-key header = %q, want admin token", got)
		}
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/api/v1/admin/accounts":
			if r.URL.Query().Get("page") != "1" || r.URL.Query().Get("page_size") != "200" {
				t.Fatalf("unexpected accounts pagination query: %s", r.URL.RawQuery)
			}
			writeJSON(t, w, envelope{
				Code:    0,
				Message: "success",
				Data: paginatedData{
					Items: []accountDTO{{
						ID:             10,
						Name:           "openai-01",
						Platform:       "openai",
						Type:           "apikey",
						Status:         "active",
						Schedulable:    true,
						Priority:       20,
						RateMultiplier: 1.25,
						GroupIDs:       []int64{1},
					}},
					Total:    1,
					Page:     1,
					PageSize: 200,
					Pages:    1,
				},
			})
		case "/api/v1/admin/groups":
			writeJSON(t, w, envelope{
				Code:    0,
				Message: "success",
				Data: paginatedData{
					Items: []groupDTO{{
						ID:             1,
						Name:           "OpenAI Fast",
						Platform:       "openai",
						RateMultiplier: 0.18,
						Status:         "active",
					}},
					Total:    1,
					Page:     1,
					PageSize: 200,
					Pages:    1,
				},
			})
		case "/api/v1/admin/accounts/10/models":
			writeJSON(t, w, envelope{
				Code:    0,
				Message: "success",
				Data: map[string]any{
					"models": []string{"gpt-4.1-mini", "gpt-5.5"},
				},
			})
		default:
			t.Fatalf("unexpected request path: %s", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{
		BaseURL:    server.URL,
		AdminToken: "test-admin-token",
		PageSize:   200,
	})

	snapshot, err := client.FetchAssetSnapshot(context.Background())
	if err != nil {
		t.Fatalf("FetchAssetSnapshot returned error: %v", err)
	}

	if len(snapshot.Accounts) != 1 {
		t.Fatalf("accounts length = %d, want 1", len(snapshot.Accounts))
	}
	account := snapshot.Accounts[0]
	if account.RemoteID != 10 || account.Name != "openai-01" || account.Platform != "openai" {
		t.Fatalf("unexpected account: %+v", account)
	}
	if len(account.GroupIDs) != 1 || account.GroupIDs[0] != 1 {
		t.Fatalf("account group ids = %#v, want [1]", account.GroupIDs)
	}
	if len(account.AvailableModels) != 2 || account.AvailableModels[1] != "gpt-5.5" {
		t.Fatalf("available models = %#v, want populated model list", account.AvailableModels)
	}

	if len(snapshot.Groups) != 1 {
		t.Fatalf("groups length = %d, want 1", len(snapshot.Groups))
	}
	group := snapshot.Groups[0]
	if group.RemoteID != 1 || group.Name != "OpenAI Fast" || group.RateMultiplier != 0.18 {
		t.Fatalf("unexpected group: %+v", group)
	}

	for _, header := range seenAuthHeaders {
		if header != "Bearer test-admin-token" {
			t.Fatalf("authorization header = %q, want bearer token", header)
		}
	}
}

func TestClientFetchAssetSnapshotRejectsErrorEnvelope(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		writeJSON(t, w, envelope{Code: 400, Message: "bad request"})
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{BaseURL: server.URL, AdminToken: "token"})

	_, err := client.FetchAssetSnapshot(context.Background())
	if err == nil {
		t.Fatal("FetchAssetSnapshot error = nil, want error for non-zero envelope code")
	}
}

func TestClientFetchAssetSnapshotReportsStringErrorCode(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		writeJSON(t, w, map[string]any{
			"code":    "INVALID_TOKEN",
			"message": "invalid admin token",
		})
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{BaseURL: server.URL, AdminToken: "token"})
	_, err := client.FetchAssetSnapshot(context.Background())
	if err == nil {
		t.Fatal("FetchAssetSnapshot error = nil, want error for string error code")
	}
	if got := err.Error(); got != "fetch accounts page 1: sub2api code INVALID_TOKEN: invalid admin token" {
		t.Fatalf("error = %q", got)
	}
}

func TestClientFetchAssetSnapshotAcceptsStringEnvelopeCode(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/admin/accounts":
			writeJSON(t, w, map[string]any{
				"code":    "0",
				"message": "success",
				"data": paginatedData{
					Items: []accountDTO{{
						ID:          10,
						Name:        "openai-01",
						Platform:    "openai",
						Status:      "active",
						Schedulable: true,
					}},
					Total:    1,
					Page:     1,
					PageSize: 200,
					Pages:    1,
				},
			})
		case "/api/v1/admin/groups":
			writeJSON(t, w, map[string]any{
				"code":    "0",
				"message": "success",
				"data":    paginatedData{Items: []groupDTO{}, Page: 1, PageSize: 200, Pages: 1},
			})
		case "/api/v1/admin/accounts/10/models":
			writeJSON(t, w, map[string]any{
				"code":    "0",
				"message": "success",
				"data":    map[string]any{"models": []string{"gpt-4.1-mini"}},
			})
		default:
			t.Fatalf("unexpected request path: %s", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{BaseURL: server.URL, AdminToken: "token"})
	snapshot, err := client.FetchAssetSnapshot(context.Background())
	if err != nil {
		t.Fatalf("FetchAssetSnapshot returned error: %v", err)
	}
	if len(snapshot.Accounts) != 1 || snapshot.Accounts[0].RemoteID != 10 {
		t.Fatalf("accounts = %+v, want synced account", snapshot.Accounts)
	}
}

func TestClientFetchPassiveSignalsAggregatesUsageAndOpsByAccount(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 6, 26, 10, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/admin/usage":
			if r.URL.Query().Get("account_id") == "" {
				t.Fatalf("usage request missing account_id query: %s", r.URL.RawQuery)
			}
			writeJSON(t, w, envelope{
				Code:    0,
				Message: "success",
				Data: paginatedData{
					Items: []map[string]any{
						{
							"id":             1,
							"account_id":     10,
							"duration_ms":    1200,
							"first_token_ms": 300,
							"created_at":     now.Add(-2 * time.Minute),
						},
						{
							"id":          2,
							"account_id":  10,
							"duration_ms": 800,
							"created_at":  now.Add(-1 * time.Minute),
						},
					},
					Total:    2,
					Page:     1,
					PageSize: 200,
					Pages:    1,
				},
			})
		case "/api/v1/admin/ops/errors":
			if got := r.URL.Query().Get("account_id"); got != "10" {
				t.Fatalf("ops request account_id = %q, want 10", got)
			}
			writeJSON(t, w, envelope{
				Code:    0,
				Message: "success",
				Data: map[string]any{
					"items": []map[string]any{
						{
							"id":          11,
							"account_id":  10,
							"status_code": 502,
							"created_at":  now.Add(-30 * time.Second),
						},
					},
					"total":     1,
					"page":      1,
					"page_size": 200,
					"pages":     1,
				},
			})
		default:
			t.Fatalf("unexpected request path: %s", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{BaseURL: server.URL, AdminToken: "token"})
	signals, err := client.FetchPassiveSignals(context.Background(), PassiveSignalQuery{
		AccountIDs: []int64{10},
		StartTime:  now.Add(-5 * time.Minute),
		EndTime:    now,
	})
	if err != nil {
		t.Fatalf("FetchPassiveSignals returned error: %v", err)
	}

	signal := signals[10]
	if signal.SuccessCount != 2 || signal.ErrorCount != 1 {
		t.Fatalf("signal counts = success %d error %d, want 2/1", signal.SuccessCount, signal.ErrorCount)
	}
	if signal.P95LatencyMS != 1200 {
		t.Fatalf("P95LatencyMS = %d, want 1200", signal.P95LatencyMS)
	}
	if signal.P95TTFTMS != 300 {
		t.Fatalf("P95TTFTMS = %d, want 300", signal.P95TTFTMS)
	}
	if signal.LastSeenAt == nil || !signal.LastSeenAt.Equal(now.Add(-30*time.Second)) {
		t.Fatalf("LastSeenAt = %v, want latest usage/error timestamp", signal.LastSeenAt)
	}
}

func TestClientFetchPassiveSignalsToleratesOpsErrorsUnavailable(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/admin/usage":
			writeJSON(t, w, envelope{
				Code:    0,
				Message: "success",
				Data: paginatedData{
					Items: []map[string]any{{
						"id":          1,
						"account_id":  10,
						"duration_ms": 500,
						"created_at":  time.Now().UTC(),
					}},
					Total:    1,
					Page:     1,
					PageSize: 200,
					Pages:    1,
				},
			})
		case "/api/v1/admin/ops/errors":
			w.WriteHeader(http.StatusNotFound)
			writeJSON(t, w, envelope{Code: 404, Message: "Ops monitoring is disabled"})
		default:
			t.Fatalf("unexpected request path: %s", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{BaseURL: server.URL, AdminToken: "token"})
	signals, err := client.FetchPassiveSignals(context.Background(), PassiveSignalQuery{
		AccountIDs: []int64{10},
		StartTime:  time.Now().Add(-5 * time.Minute),
		EndTime:    time.Now(),
	})
	if err != nil {
		t.Fatalf("FetchPassiveSignals returned error when ops unavailable: %v", err)
	}
	if signals[10].SuccessCount != 1 || signals[10].ErrorCount != 0 {
		t.Fatalf("signal = %+v, want usage-only signal", signals[10])
	}
}

func TestClientUpdateAccountPriorityUsesExistingAdminAPI(t *testing.T) {
	t.Parallel()

	var seenMethod string
	var seenPath string
	var seenBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&seenBody); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		writeJSON(t, w, envelope{Code: 0, Message: "success", Data: map[string]any{"id": 10}})
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{BaseURL: server.URL, AdminToken: "token"})
	if err := client.UpdateAccountPriority(context.Background(), 10, 80); err != nil {
		t.Fatalf("UpdateAccountPriority returned error: %v", err)
	}
	if seenMethod != http.MethodPut || seenPath != "/api/v1/admin/accounts/10" {
		t.Fatalf("request = %s %s, want PUT /api/v1/admin/accounts/10", seenMethod, seenPath)
	}
	if seenBody["priority"] != float64(80) {
		t.Fatalf("body priority = %#v, want 80", seenBody["priority"])
	}
}

func TestClientUpdateAccountCredentialsUsesExistingAdminAPI(t *testing.T) {
	t.Parallel()

	var seenMethod string
	var seenPath string
	var seenBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&seenBody); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		writeJSON(t, w, envelope{Code: 0, Message: "success", Data: map[string]any{"id": 10}})
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{BaseURL: server.URL, AdminToken: "token"})
	if err := client.UpdateAccountCredentials(context.Background(), 10, map[string]any{"api_key": "sk-test"}); err != nil {
		t.Fatalf("UpdateAccountCredentials returned error: %v", err)
	}
	if seenMethod != http.MethodPut || seenPath != "/api/v1/admin/accounts/10" {
		t.Fatalf("request = %s %s, want PUT /api/v1/admin/accounts/10", seenMethod, seenPath)
	}
	credentials, ok := seenBody["credentials"].(map[string]any)
	if !ok || credentials["api_key"] != "sk-test" {
		t.Fatalf("body credentials = %#v, want api key", seenBody["credentials"])
	}
	if _, ok := seenBody["priority"]; ok {
		t.Fatalf("body unexpectedly contains priority: %#v", seenBody)
	}
}

func TestClientUpdateAccountSchedulingStateUsesExistingAdminAPI(t *testing.T) {
	t.Parallel()

	var seenMethod string
	var seenPath string
	var seenBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&seenBody); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		writeJSON(t, w, envelope{Code: 0, Message: "success", Data: map[string]any{"id": 10}})
	}))
	t.Cleanup(server.Close)

	priority := 90
	status := "active"
	schedulable := false
	client := NewClient(Config{BaseURL: server.URL, AdminToken: "token"})
	if err := client.UpdateAccountSchedulingState(context.Background(), 10, SchedulingState{
		Priority:    &priority,
		Status:      &status,
		Schedulable: &schedulable,
	}); err != nil {
		t.Fatalf("UpdateAccountSchedulingState returned error: %v", err)
	}
	if seenMethod != http.MethodPut || seenPath != "/api/v1/admin/accounts/10" {
		t.Fatalf("request = %s %s, want PUT /api/v1/admin/accounts/10", seenMethod, seenPath)
	}
	if seenBody["priority"] != float64(90) || seenBody["status"] != "active" || seenBody["schedulable"] != false {
		t.Fatalf("body = %#v, want priority/status/schedulable", seenBody)
	}
	if _, ok := seenBody["credentials"]; ok {
		t.Fatalf("body unexpectedly contains credentials: %#v", seenBody)
	}
}

func TestClientCurrentAccountSnapshotUsesExistingAdminAPIWhenAvailable(t *testing.T) {
	t.Parallel()

	var seenMethod string
	var seenPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		writeJSON(t, w, envelope{
			Code:    0,
			Message: "success",
			Data: accountDTO{
				ID:          10,
				Priority:    80,
				Status:      "active",
				Schedulable: false,
			},
		})
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{BaseURL: server.URL, AdminToken: "token"})
	snapshot, ok, err := client.CurrentAccountSnapshot(context.Background(), 10)
	if err != nil {
		t.Fatalf("CurrentAccountSnapshot returned error: %v", err)
	}
	if !ok {
		t.Fatalf("CurrentAccountSnapshot ok=false, want true")
	}
	if seenMethod != http.MethodGet || seenPath != "/api/v1/admin/accounts/10" {
		t.Fatalf("request = %s %s, want GET /api/v1/admin/accounts/10", seenMethod, seenPath)
	}
	if snapshot.Priority != 80 || snapshot.Status == nil || *snapshot.Status != "active" || snapshot.Schedulable == nil || *snapshot.Schedulable {
		t.Fatalf("snapshot = %+v, want priority/status/schedulable", snapshot)
	}
}

func TestClientRecoverAccountStateUsesExistingAdminAPIs(t *testing.T) {
	t.Parallel()

	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		writeJSON(t, w, envelope{Code: 0, Message: "success", Data: map[string]any{"id": 10}})
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{BaseURL: server.URL, AdminToken: "token"})
	if err := client.RecoverAccountState(context.Background(), 10); err != nil {
		t.Fatalf("RecoverAccountState returned error: %v", err)
	}

	want := []string{
		"POST /api/v1/admin/accounts/10/recover-state",
		"POST /api/v1/admin/accounts/10/clear-error",
		"POST /api/v1/admin/accounts/10/clear-rate-limit",
	}
	if len(seen) != len(want) {
		t.Fatalf("seen requests = %+v, want %+v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("seen[%d] = %q, want %q; all=%+v", i, seen[i], want[i], seen)
		}
	}
}

func TestClientFetchBalanceSampleUsesExistingAdminUsageStats(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/admin/usage/stats" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("period") != "today" {
			t.Fatalf("period query = %q, want today", r.URL.Query().Get("period"))
		}
		w.Header().Set("Content-Type", "application/json")
		writeJSON(t, w, envelope{
			Code:    0,
			Message: "success",
			Data: map[string]any{
				"remaining_balance_credits":      80.0,
				"remaining_subscription_credits": 20.0,
				"total_actual_cost":              12.5,
			},
		})
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{BaseURL: server.URL, AdminToken: "token"})
	sample, err := client.FetchBalanceSample(context.Background())
	if err != nil {
		t.Fatalf("FetchBalanceSample returned error: %v", err)
	}
	if sample.AvailableCredit != 100 || sample.BurnRate1H != 12.5 || sample.Source != "api" {
		t.Fatalf("sample = %+v, want available 100, burn 12.5, api source", sample)
	}
}

func TestClientFetchBalanceSampleRequiresRemainingCreditFields(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		writeJSON(t, w, envelope{
			Code:    0,
			Message: "success",
			Data: map[string]any{
				"total_actual_cost": 12.5,
			},
		})
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{BaseURL: server.URL, AdminToken: "token"})
	_, err := client.FetchBalanceSample(context.Background())
	if err == nil {
		t.Fatal("FetchBalanceSample error = nil, want error when remaining credit fields are unavailable")
	}
}

func writeJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Fatalf("encode json: %v", err)
	}
}
