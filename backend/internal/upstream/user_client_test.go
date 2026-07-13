package upstream

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
)

func TestUserClientRefreshFailureFallsBackToPasswordLogin(t *testing.T) {
	t.Parallel()

	loginCalls := 0
	refreshCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/refresh":
			refreshCalls++
			http.Error(w, `{"code":401,"message":"expired"}`, http.StatusUnauthorized)
		case "/api/v1/auth/login":
			loginCalls++
			writeEnvelope(t, w, map[string]any{
				"access_token":  "access-after-login",
				"refresh_token": "refresh-after-login",
				"expires_in":    3600,
			})
		case "/api/v1/console/billing":
			if r.Header.Get("Authorization") != "Bearer access-after-login" {
				t.Fatalf("authorization header = %q", r.Header.Get("Authorization"))
			}
			writeEnvelope(t, w, map[string]any{"balance": 42})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	expiresAt := time.Now().Add(-time.Minute)
	site := domain.UpstreamSite{
		BaseURL:        server.URL,
		Username:       "user@example.com",
		Password:       "password",
		AccessToken:    "expired-access",
		RefreshToken:   "expired-refresh",
		TokenExpiresAt: &expiresAt,
	}
	client := NewUserClient(UserClientConfig{HTTPClient: server.Client()})
	updated, err := client.EnsureToken(context.Background(), site)
	if err != nil {
		t.Fatalf("EnsureToken returned error: %v", err)
	}
	if updated.AccessToken != "access-after-login" || updated.RefreshToken != "refresh-after-login" {
		t.Fatalf("updated tokens = %+v", updated)
	}
	if refreshCalls != 1 || loginCalls != 1 {
		t.Fatalf("refreshCalls=%d loginCalls=%d, want 1 and 1", refreshCalls, loginCalls)
	}
}

func TestUserClientRetriesOnceOnUnauthorized(t *testing.T) {
	t.Parallel()

	billingCalls := 0
	loginCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			loginCalls++
			writeEnvelope(t, w, map[string]any{
				"access_token":  "fresh-access",
				"refresh_token": "fresh-refresh",
				"expires_in":    3600,
			})
		case "/api/v1/console/billing":
			billingCalls++
			if billingCalls == 1 {
				http.Error(w, `{"code":401,"message":"expired"}`, http.StatusUnauthorized)
				return
			}
			if r.Header.Get("Authorization") != "Bearer fresh-access" {
				t.Fatalf("authorization header = %q", r.Header.Get("Authorization"))
			}
			writeEnvelope(t, w, map[string]any{"balance": 66})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewUserClient(UserClientConfig{HTTPClient: server.Client()})
	site := domain.UpstreamSite{
		BaseURL:      server.URL,
		Username:     "user@example.com",
		Password:     "password",
		AccessToken:  "stale-access",
		RefreshToken: "",
	}
	_, _, err := client.FetchBilling(context.Background(), site)
	if err != nil {
		t.Fatalf("FetchBilling returned error: %v", err)
	}
	if billingCalls != 2 || loginCalls != 1 {
		t.Fatalf("billingCalls=%d loginCalls=%d, want 2 and 1", billingCalls, loginCalls)
	}
}

func TestUserClientReturnsHTTPStatusForNonJSONError(t *testing.T) {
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
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewUserClient(UserClientConfig{HTTPClient: server.Client()})
	site := domain.UpstreamSite{
		BaseURL:  server.URL,
		Username: "user@example.com",
		Password: "password",
	}
	_, _, err := client.FetchBilling(context.Background(), site)
	if err == nil || !strings.Contains(err.Error(), "sub2api status 404") {
		t.Fatalf("FetchBilling error = %v, want HTTP status error", err)
	}
}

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
