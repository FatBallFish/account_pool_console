package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
)

type UserClientConfig struct {
	HTTPClient *http.Client
}

type UserClient struct {
	httpClient *http.Client
}

type UserTokenResult struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

type BillingSnapshot struct {
	AvailableCredit float64
	Currency        string
	RechargeRatio   float64
	Raw             map[string]any
}

type UserGroup struct {
	RemoteGroupID  string
	Name           string
	Platform       string
	RateMultiplier float64
	Status         string
}

type UserAPIKey struct {
	RemoteKeyID   string
	Name          string
	Key           string
	RemoteGroupID string
	GroupName     string
	Platform      string
	Status        string
}

func NewUserClient(cfg UserClientConfig) *UserClient {
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &UserClient{httpClient: client}
}

func (c *UserClient) EnsureToken(ctx context.Context, site domain.UpstreamSite) (domain.UpstreamSite, error) {
	if tokenLooksFresh(site) {
		return site, nil
	}
	if strings.TrimSpace(site.RefreshToken) != "" {
		updated, err := c.refresh(ctx, site)
		if err == nil {
			return updated, nil
		}
	}
	return c.login(ctx, site)
}

func (c *UserClient) FetchBilling(ctx context.Context, site domain.UpstreamSite) (BillingSnapshot, domain.UpstreamSite, error) {
	var out map[string]any
	updated, err := c.requestUser(ctx, site, http.MethodGet, "/api/v1/console/billing", nil, nil, &out)
	if err != nil {
		return BillingSnapshot{}, updated, err
	}
	return parseBillingSnapshot(out), updated, nil
}

func (c *UserClient) FetchProfile(ctx context.Context, site domain.UpstreamSite) (BillingSnapshot, domain.UpstreamSite, error) {
	var out map[string]any
	updated, err := c.requestUser(ctx, site, http.MethodGet, "/api/v1/auth/me", nil, nil, &out)
	if err != nil {
		return BillingSnapshot{}, updated, err
	}
	return BillingSnapshot{
		AvailableCredit: firstNumber(out, "balance", "available_credit", "credit", "wallet_balance", "available_balance"),
		Currency:        stringDefault(firstString(out, "currency", "balance_currency"), "USD"),
		RechargeRatio:   firstNumber(out, "ratio_hint", "recharge_ratio_cny_per_usd", "recharge_ratio", "usd_cny_rate"),
		Raw:             out,
	}, updated, nil
}

func (c *UserClient) FetchGroups(ctx context.Context, site domain.UpstreamSite) ([]UserGroup, domain.UpstreamSite, error) {
	var groupItems []map[string]any
	updated, err := c.requestUser(ctx, site, http.MethodGet, "/api/v1/groups/available", nil, nil, &groupItems)
	if err != nil {
		return nil, updated, err
	}
	rates := map[string]float64{}
	var rawRates map[string]any
	updated, err = c.requestUser(ctx, updated, http.MethodGet, "/api/v1/groups/rates", nil, nil, &rawRates)
	if err == nil {
		for key, value := range rawRates {
			rates[key] = numberFromAny(value)
		}
	}
	out := make([]UserGroup, 0, len(groupItems))
	for _, item := range groupItems {
		id := idString(item["id"])
		rate := numberFromAny(item["rate_multiplier"])
		if override, ok := rates[id]; ok && override > 0 {
			rate = override
		}
		out = append(out, UserGroup{
			RemoteGroupID:  id,
			Name:           stringFromAny(item["name"]),
			Platform:       stringFromAny(item["platform"]),
			RateMultiplier: rate,
			Status:         stringDefault(stringFromAny(item["status"]), "active"),
		})
	}
	return out, updated, nil
}

func (c *UserClient) FetchAPIKeys(ctx context.Context, site domain.UpstreamSite) ([]UserAPIKey, domain.UpstreamSite, error) {
	query := url.Values{}
	query.Set("page", "1")
	query.Set("page_size", "200")
	var raw map[string]any
	updated, err := c.requestUser(ctx, site, http.MethodGet, "/api/v1/keys", query, nil, &raw)
	if err != nil {
		return nil, updated, err
	}
	items := itemsFromAny(raw)
	out := make([]UserAPIKey, 0, len(items))
	for _, item := range items {
		out = append(out, apiKeyFromMap(item))
	}
	return out, updated, nil
}

func (c *UserClient) CreateAPIKey(ctx context.Context, site domain.UpstreamSite, payload map[string]any) (UserAPIKey, domain.UpstreamSite, error) {
	var raw map[string]any
	updated, err := c.requestUser(ctx, site, http.MethodPost, "/api/v1/keys", nil, payload, &raw)
	if err != nil {
		return UserAPIKey{}, updated, err
	}
	return apiKeyFromMap(raw), updated, nil
}

func (c *UserClient) UpdateAPIKeyGroup(ctx context.Context, site domain.UpstreamSite, keyID string, groupID int64) (UserAPIKey, domain.UpstreamSite, error) {
	var raw map[string]any
	updated, err := c.requestUser(ctx, site, http.MethodPut, "/api/v1/keys/"+url.PathEscape(keyID), nil, map[string]any{
		"group_id": groupID,
	}, &raw)
	if err != nil {
		return UserAPIKey{}, updated, err
	}
	return apiKeyFromMap(raw), updated, nil
}

func apiKeyFromMap(item map[string]any) UserAPIKey {
	group := mapFromAny(item["group"])
	return UserAPIKey{
		RemoteKeyID:   idString(item["id"]),
		Name:          stringFromAny(item["name"]),
		Key:           stringFromAny(item["key"]),
		RemoteGroupID: idString(firstNonNil(item["group_id"], group["id"])),
		GroupName:     stringFromAny(group["name"]),
		Platform:      stringFromAny(group["platform"]),
		Status:        stringDefault(stringFromAny(item["status"]), "active"),
	}
}

func (c *UserClient) requestUser(ctx context.Context, site domain.UpstreamSite, method, path string, query url.Values, body any, out any) (domain.UpstreamSite, error) {
	updated, err := c.EnsureToken(ctx, site)
	if err != nil {
		return updated, err
	}
	err = c.requestJSON(ctx, updated, method, path, query, body, out)
	if isAuthError(err) {
		refreshed, refreshErr := c.login(ctx, updated)
		if refreshErr != nil {
			return updated, err
		}
		updated = refreshed
		err = c.requestJSON(ctx, updated, method, path, query, body, out)
	}
	return updated, err
}

func (c *UserClient) login(ctx context.Context, site domain.UpstreamSite) (domain.UpstreamSite, error) {
	var result UserTokenResult
	err := c.requestPublic(ctx, site, http.MethodPost, "/api/v1/auth/login", nil, map[string]string{
		"email":    site.Username,
		"password": site.Password,
	}, &result)
	if err != nil {
		return site, err
	}
	return applyToken(site, result), nil
}

func (c *UserClient) refresh(ctx context.Context, site domain.UpstreamSite) (domain.UpstreamSite, error) {
	var result UserTokenResult
	err := c.requestPublic(ctx, site, http.MethodPost, "/api/v1/auth/refresh", nil, map[string]string{
		"refresh_token": site.RefreshToken,
	}, &result)
	if err != nil {
		return site, err
	}
	return applyToken(site, result), nil
}

func (c *UserClient) requestPublic(ctx context.Context, site domain.UpstreamSite, method, path string, query url.Values, body any, out any) error {
	return c.doJSON(ctx, site.BaseURL, "", method, path, query, body, out)
}

func (c *UserClient) requestJSON(ctx context.Context, site domain.UpstreamSite, method, path string, query url.Values, body any, out any) error {
	return c.doJSON(ctx, site.BaseURL, site.AccessToken, method, path, query, body, out)
}

func (c *UserClient) doJSON(ctx context.Context, baseURL, accessToken, method, path string, query url.Values, body any, out any) error {
	u, err := url.Parse(strings.TrimRight(baseURL, "/") + path)
	if err != nil {
		return err
	}
	if query != nil {
		u.RawQuery = query.Encode()
	}
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	content, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return httpStatusError{StatusCode: resp.StatusCode, Message: errorMessageFromBody(content)}
	}
	var env struct {
		Code    flexibleCode    `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(content, &env); err != nil {
		return err
	}
	if !env.Code.OK() {
		return fmt.Errorf("sub2api code %s: %s", env.Code.String(), env.Message)
	}
	if out == nil || len(bytes.TrimSpace(env.Data)) == 0 {
		return nil
	}
	return json.Unmarshal(env.Data, out)
}

func errorMessageFromBody(content []byte) string {
	var env struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(content, &env); err == nil && strings.TrimSpace(env.Message) != "" {
		return strings.TrimSpace(env.Message)
	}
	return strings.TrimSpace(string(content))
}

func applyToken(site domain.UpstreamSite, token UserTokenResult) domain.UpstreamSite {
	site.AccessToken = strings.TrimSpace(token.AccessToken)
	if strings.TrimSpace(token.RefreshToken) != "" {
		site.RefreshToken = strings.TrimSpace(token.RefreshToken)
	}
	if token.ExpiresIn > 0 {
		expiresAt := time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
		site.TokenExpiresAt = &expiresAt
	}
	now := time.Now()
	site.LastLoginAt = &now
	site.Status = "active"
	return site
}

func tokenLooksFresh(site domain.UpstreamSite) bool {
	if strings.TrimSpace(site.AccessToken) == "" {
		return false
	}
	if site.TokenExpiresAt == nil {
		return true
	}
	return site.TokenExpiresAt.After(time.Now().Add(2 * time.Minute))
}

type httpStatusError struct {
	StatusCode int
	Message    string
}

func (e httpStatusError) Error() string {
	return fmt.Sprintf("sub2api status %d: %s", e.StatusCode, e.Message)
}

func isAuthError(err error) bool {
	if err == nil {
		return false
	}
	statusErr, ok := err.(httpStatusError)
	return ok && (statusErr.StatusCode == http.StatusUnauthorized || statusErr.StatusCode == http.StatusForbidden)
}

type flexibleCode struct {
	value string
}

func (c *flexibleCode) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		c.value = "0"
		return nil
	}
	if len(trimmed) >= 2 && trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		c.value = strings.TrimSpace(text)
		return nil
	}
	c.value = trimmed
	return nil
}

func (c flexibleCode) OK() bool {
	value := strings.TrimSpace(c.value)
	return value == "" || value == "0" || strings.EqualFold(value, "success")
}

func (c flexibleCode) String() string {
	return c.value
}

func parseBillingSnapshot(raw map[string]any) BillingSnapshot {
	balance := firstNumber(raw, "balance", "available_credit", "credit", "wallet_balance", "available_balance")
	ratio := firstNumber(raw, "ratio_hint", "recharge_ratio_cny_per_usd", "recharge_ratio", "usd_cny_rate")
	return BillingSnapshot{
		AvailableCredit: balance,
		Currency:        stringDefault(firstString(raw, "currency", "balance_currency"), "USD"),
		RechargeRatio:   ratio,
		Raw:             raw,
	}
}

func firstNumber(raw map[string]any, keys ...string) float64 {
	for _, key := range keys {
		if value := numberFromAny(raw[key]); value > 0 {
			return value
		}
	}
	return 0
}

func firstString(raw map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(stringFromAny(raw[key])); value != "" {
			return value
		}
	}
	return ""
}

func numberFromAny(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case float32:
		return float64(typed)
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case json.Number:
		out, _ := typed.Float64()
		return out
	case string:
		out, _ := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return out
	default:
		return 0
	}
}

func stringFromAny(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return ""
	}
}

func idString(value any) string {
	return strings.TrimSpace(stringFromAny(value))
}

func stringDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func mapFromAny(value any) map[string]any {
	if out, ok := value.(map[string]any); ok {
		return out
	}
	return map[string]any{}
}

func firstNonNil(values ...any) any {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func itemsFromAny(raw map[string]any) []map[string]any {
	for _, key := range []string{"items", "list", "data"} {
		value, ok := raw[key]
		if !ok {
			continue
		}
		if items := sliceMapsFromAny(value); len(items) > 0 {
			return items
		}
	}
	return sliceMapsFromAny(raw)
}

func sliceMapsFromAny(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if mapped, ok := item.(map[string]any); ok {
			out = append(out, mapped)
		}
	}
	return out
}

func keyPrefixSuffix(value string) (string, string) {
	value = strings.TrimSpace(value)
	if len(value) <= 8 {
		return value, ""
	}
	return value[:4], value[len(value)-4:]
}
