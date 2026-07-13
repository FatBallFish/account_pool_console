package upstream_test

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
	"github.com/FatBallFish/account_pool_console/backend/internal/upstream"
)

func writeEnvelope(t *testing.T, w http.ResponseWriter, data any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{
		"code":    0,
		"message": "success",
		"data":    data,
	}); err != nil {
		t.Fatalf("encode response: %v", err)
	}
}

func TestSyncServiceStoresBalanceGroupsKeysAndCosts(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			writeEnvelope(t, w, map[string]any{
				"access_token":  "access-token",
				"refresh_token": "refresh-token",
				"expires_in":    3600,
			})
		case "/api/v1/console/billing":
			writeEnvelope(t, w, map[string]any{
				"balance":    88.5,
				"currency":   "USD",
				"add_ons":    []map[string]any{{"price": 10, "credits": 72}},
				"ratio_hint": 7.2,
			})
		case "/api/v1/auth/me":
			writeEnvelope(t, w, map[string]any{
				"id":      363,
				"email":   "user@example.com",
				"balance": 896.67205882,
			})
		case "/api/v1/groups/available":
			writeEnvelope(t, w, []map[string]any{{
				"id":              12,
				"name":            "OpenAI Fast",
				"platform":        "openai",
				"rate_multiplier": 0.18,
				"status":          "active",
			}})
		case "/api/v1/groups/rates":
			writeEnvelope(t, w, map[string]any{"12": 0.2})
		case "/api/v1/keys":
			writeEnvelope(t, w, map[string]any{
				"items": []map[string]any{{
					"id":       100,
					"name":     "Vendor Key",
					"key":      "sk-abcdef123456",
					"group_id": 12,
					"group": map[string]any{
						"id":       12,
						"name":     "OpenAI Fast",
						"platform": "openai",
					},
					"status": "active",
				}},
				"page":  1,
				"pages": 1,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	store, err := storage.NewSQLiteStore(t.TempDir() + "/pool.db")
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	site, err := domain.NewUpstreamSite(domain.UpstreamSiteInput{
		Name:        "Vendor",
		BaseURL:     server.URL,
		Username:    "user@example.com",
		Password:    "password",
		ManualRatio: 7.2,
	})
	if err != nil {
		t.Fatalf("NewUpstreamSite returned error: %v", err)
	}
	site, err = store.CreateUpstreamSite(context.Background(), site)
	if err != nil {
		t.Fatalf("CreateUpstreamSite returned error: %v", err)
	}

	service := upstream.NewSyncService(upstream.SyncConfig{
		Store:      store,
		UserClient: upstream.NewUserClient(upstream.UserClientConfig{HTTPClient: server.Client()}),
	})
	result, err := service.SyncSite(context.Background(), site.ID)
	if err != nil {
		t.Fatalf("SyncSite returned error: %v", err)
	}
	if result.GroupCount != 1 || result.APIKeyCount != 1 || result.AvailableCredit != 88.5 {
		t.Fatalf("sync result = %+v", result)
	}

	groups, err := store.ListUpstreamGroups(context.Background(), site.ID)
	if err != nil {
		t.Fatalf("ListUpstreamGroups returned error: %v", err)
	}
	if len(groups) != 1 || groups[0].RateMultiplier != 0.2 || math.Abs(groups[0].UnitCostCNYPerUSD-1.44) > 0.000001 {
		t.Fatalf("groups = %+v", groups)
	}
	keys, err := store.ListUpstreamAPIKeys(context.Background(), site.ID)
	if err != nil {
		t.Fatalf("ListUpstreamAPIKeys returned error: %v", err)
	}
	if len(keys) != 1 || keys[0].RemoteGroupID != "12" || keys[0].KeyPrefix != "sk-a" {
		t.Fatalf("keys = %+v", keys)
	}
	events, err := store.ListEvents(context.Background(), site.ID, 20)
	if err != nil {
		t.Fatalf("ListEvents returned error: %v", err)
	}
	foundCompleted := false
	for _, event := range events {
		if event.EventType == "upstream_sync_completed" {
			foundCompleted = true
			if event.Title != "上游同步完成" {
				t.Fatalf("sync completed title = %q, want Chinese title", event.Title)
			}
			if event.Message != "已同步 1 个分组、1 个 API Key" {
				t.Fatalf("sync completed message = %q, want Chinese message", event.Message)
			}
		}
	}
	if !foundCompleted {
		t.Fatalf("events = %+v, want upstream_sync_completed event", events)
	}
}

func TestSyncServiceContinuesWhenBillingEndpointIsMissing(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			writeEnvelope(t, w, map[string]any{
				"access_token": "access-token",
				"expires_in":   3600,
			})
		case "/api/v1/console/billing":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("404 page not found"))
		case "/api/v1/auth/me":
			writeEnvelope(t, w, map[string]any{
				"id":      363,
				"email":   "user@example.com",
				"balance": 896.67205882,
			})
		case "/api/v1/groups/available":
			writeEnvelope(t, w, []map[string]any{{
				"id":              18,
				"name":            "OpenAI Fast",
				"platform":        "openai",
				"rate_multiplier": 0.06,
				"status":          "active",
			}})
		case "/api/v1/groups/rates":
			writeEnvelope(t, w, map[string]any{})
		case "/api/v1/keys":
			writeEnvelope(t, w, map[string]any{
				"items": []map[string]any{{
					"id":       398,
					"name":     "Codex",
					"key":      "sk-abcdef123456",
					"group_id": 18,
					"group": map[string]any{
						"id":       18,
						"name":     "OpenAI Fast",
						"platform": "openai",
					},
					"status": "active",
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	store, err := storage.NewSQLiteStore(t.TempDir() + "/pool.db")
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	site, err := domain.NewUpstreamSite(domain.UpstreamSiteInput{
		Name:        "Vendor",
		BaseURL:     server.URL,
		Username:    "user@example.com",
		Password:    "password",
		ManualRatio: 7.2,
	})
	if err != nil {
		t.Fatalf("NewUpstreamSite returned error: %v", err)
	}
	site, err = store.CreateUpstreamSite(context.Background(), site)
	if err != nil {
		t.Fatalf("CreateUpstreamSite returned error: %v", err)
	}

	service := upstream.NewSyncService(upstream.SyncConfig{
		Store:      store,
		UserClient: upstream.NewUserClient(upstream.UserClientConfig{HTTPClient: server.Client()}),
	})
	result, err := service.SyncSite(context.Background(), site.ID)
	if err != nil {
		t.Fatalf("SyncSite returned error: %v", err)
	}
	if result.GroupCount != 1 || result.APIKeyCount != 1 || math.Abs(result.AvailableCredit-896.67205882) > 0.000001 {
		t.Fatalf("sync result = %+v, want groups, api keys, and profile balance despite missing billing", result)
	}
	groups, err := store.ListUpstreamGroups(context.Background(), site.ID)
	if err != nil {
		t.Fatalf("ListUpstreamGroups returned error: %v", err)
	}
	if len(groups) != 1 || math.Abs(groups[0].UnitCostCNYPerUSD-0.432) > 0.000001 {
		t.Fatalf("groups = %+v, want cost from manual ratio", groups)
	}
	keys, err := store.ListUpstreamAPIKeys(context.Background(), site.ID)
	if err != nil {
		t.Fatalf("ListUpstreamAPIKeys returned error: %v", err)
	}
	if len(keys) != 1 || keys[0].RemoteGroupID != "18" {
		t.Fatalf("keys = %+v", keys)
	}
	balance, ok, err := store.GetLatestUpstreamBalance(context.Background(), site.ID)
	if err != nil || !ok {
		t.Fatalf("balance snapshot ok=%v err=%v, want profile balance snapshot", ok, err)
	}
	if math.Abs(balance.AvailableCredit-896.67205882) > 0.000001 || balance.Source != "auth_me" {
		t.Fatalf("balance snapshot = %+v, want auth_me balance", balance)
	}
}
