package sub2api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/actuator"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

const defaultPageSize = 200

var errOptionalSourceUnavailable = errors.New("optional source unavailable")

type Client struct {
	baseURL    string
	adminToken string
	pageSize   int
	httpClient *http.Client
}

type SchedulingState = actuator.SchedulingState

func NewClient(cfg Config) *Client {
	pageSize := cfg.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	return &Client{
		baseURL:    strings.TrimRight(cfg.BaseURL, "/"),
		adminToken: cfg.AdminToken,
		pageSize:   pageSize,
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *Client) FetchAssetSnapshot(ctx context.Context) (AssetSnapshot, error) {
	accounts, err := c.fetchAccounts(ctx)
	if err != nil {
		return AssetSnapshot{}, err
	}
	groups, err := c.fetchGroups(ctx)
	if err != nil {
		return AssetSnapshot{}, err
	}

	out := AssetSnapshot{
		Accounts: make([]AccountAsset, 0, len(accounts)),
		Groups:   make([]GroupAsset, 0, len(groups)),
	}
	for _, group := range groups {
		out.Groups = append(out.Groups, groupDTOToAsset(group))
	}
	for _, account := range accounts {
		asset := accountDTOToAsset(account)
		models, modelErr := c.fetchAccountModels(ctx, account.ID)
		if modelErr == nil {
			asset.AvailableModels = models
		}
		out.Accounts = append(out.Accounts, asset)
	}
	return out, nil
}

func (c *Client) FetchPassiveSignals(ctx context.Context, query PassiveSignalQuery) (PassiveSignals, error) {
	out := PassiveSignals{}
	for _, accountID := range query.AccountIDs {
		if accountID <= 0 {
			continue
		}
		signal := out[accountID]
		usageItems, err := c.fetchUsageLogs(ctx, accountID, query)
		if err != nil {
			return nil, fmt.Errorf("fetch usage logs for account %d: %w", accountID, err)
		}
		latencies := make([]int, 0, len(usageItems))
		ttfts := make([]int, 0, len(usageItems))
		for _, item := range usageItems {
			signal.SuccessCount++
			if item.DurationMS != nil && *item.DurationMS > 0 {
				latencies = append(latencies, *item.DurationMS)
			}
			if item.FirstTokenMS != nil && *item.FirstTokenMS > 0 {
				ttfts = append(ttfts, *item.FirstTokenMS)
			}
			if item.CreatedAt != nil {
				signal.LastSeenAt = laterTime(signal.LastSeenAt, *item.CreatedAt)
			}
		}
		signal.P95LatencyMS = percentile95(latencies)
		signal.P95TTFTMS = percentile95(ttfts)

		errorItems, err := c.fetchOpsErrors(ctx, accountID, query)
		if err != nil && !errors.Is(err, errOptionalSourceUnavailable) {
			return nil, fmt.Errorf("fetch ops errors for account %d: %w", accountID, err)
		}
		signal.ErrorCount += len(errorItems)
		for _, item := range errorItems {
			if item.CreatedAt != nil {
				signal.LastSeenAt = laterTime(signal.LastSeenAt, *item.CreatedAt)
			}
		}
		out[accountID] = signal
	}
	return out, nil
}

func (c *Client) fetchAccounts(ctx context.Context) ([]accountDTO, error) {
	var all []accountDTO
	for page := 1; ; page++ {
		var data paginatedRaw
		if err := c.get(ctx, "/api/v1/admin/accounts", pageQuery(page, c.pageSize), &data); err != nil {
			return nil, fmt.Errorf("fetch accounts page %d: %w", page, err)
		}
		var items []accountDTO
		if err := json.Unmarshal(data.Items, &items); err != nil {
			return nil, fmt.Errorf("decode accounts page %d: %w", page, err)
		}
		all = append(all, items...)
		if page >= data.Pages || len(items) == 0 {
			break
		}
	}
	return all, nil
}

func (c *Client) fetchGroups(ctx context.Context) ([]groupDTO, error) {
	var all []groupDTO
	for page := 1; ; page++ {
		var data paginatedRaw
		if err := c.get(ctx, "/api/v1/admin/groups", pageQuery(page, c.pageSize), &data); err != nil {
			return nil, fmt.Errorf("fetch groups page %d: %w", page, err)
		}
		var items []groupDTO
		if err := json.Unmarshal(data.Items, &items); err != nil {
			return nil, fmt.Errorf("decode groups page %d: %w", page, err)
		}
		all = append(all, items...)
		if page >= data.Pages || len(items) == 0 {
			break
		}
	}
	return all, nil
}

func (c *Client) fetchAccountModels(ctx context.Context, accountID int64) ([]string, error) {
	var raw map[string]json.RawMessage
	path := "/api/v1/admin/accounts/" + strconv.FormatInt(accountID, 10) + "/models"
	if err := c.get(ctx, path, nil, &raw); err != nil {
		return nil, err
	}
	for _, key := range []string{"models", "items", "data"} {
		value, ok := raw[key]
		if !ok {
			continue
		}
		var models []string
		if err := json.Unmarshal(value, &models); err == nil {
			return models, nil
		}
	}
	return nil, fmt.Errorf("models response did not include a string list")
}

func (c *Client) fetchUsageLogs(ctx context.Context, accountID int64, query PassiveSignalQuery) ([]usageLogDTO, error) {
	var all []usageLogDTO
	for page := 1; ; page++ {
		q := signalQuery(page, c.pageSize, accountID, query)
		var data paginatedRaw
		if err := c.get(ctx, "/api/v1/admin/usage", q, &data); err != nil {
			return nil, err
		}
		items, err := decodeItems[usageLogDTO](data.Items)
		if err != nil {
			return nil, fmt.Errorf("decode usage page %d: %w", page, err)
		}
		all = append(all, items...)
		if page >= data.Pages || len(items) == 0 {
			break
		}
	}
	return all, nil
}

func (c *Client) fetchOpsErrors(ctx context.Context, accountID int64, query PassiveSignalQuery) ([]opsErrorDTO, error) {
	var all []opsErrorDTO
	for page := 1; ; page++ {
		q := signalQuery(page, c.pageSize, accountID, query)
		var data paginatedRaw
		if err := c.get(ctx, "/api/v1/admin/ops/errors", q, &data); err != nil {
			if isOptionalSourceUnavailable(err) {
				return nil, errOptionalSourceUnavailable
			}
			return nil, err
		}
		items, err := decodeItems[opsErrorDTO](data.Items)
		if err != nil {
			return nil, fmt.Errorf("decode ops errors page %d: %w", page, err)
		}
		all = append(all, items...)
		if page >= data.Pages || len(items) == 0 {
			break
		}
	}
	return all, nil
}

func (c *Client) UpdateAccountPriority(ctx context.Context, accountID int64, priority int) error {
	if accountID <= 0 {
		return fmt.Errorf("account ID is required")
	}
	path := "/api/v1/admin/accounts/" + strconv.FormatInt(accountID, 10)
	return c.requestJSON(ctx, http.MethodPut, path, nil, map[string]int{
		"priority": priority,
	}, nil)
}

func (c *Client) UpdateAccountSchedulingState(ctx context.Context, accountID int64, state SchedulingState) error {
	if accountID <= 0 {
		return fmt.Errorf("account ID is required")
	}
	body := map[string]any{}
	if state.Priority != nil {
		body["priority"] = *state.Priority
	}
	if state.Status != nil {
		body["status"] = *state.Status
	}
	if state.Schedulable != nil {
		body["schedulable"] = *state.Schedulable
	}
	if len(body) == 0 {
		return fmt.Errorf("scheduling state is required")
	}
	path := "/api/v1/admin/accounts/" + strconv.FormatInt(accountID, 10)
	return c.requestJSON(ctx, http.MethodPut, path, nil, body, nil)
}

func (c *Client) CurrentAccountSnapshot(ctx context.Context, accountID int64) (storage.ActuatorAccountSnapshot, bool, error) {
	if accountID <= 0 {
		return storage.ActuatorAccountSnapshot{}, false, fmt.Errorf("account ID is required")
	}
	var dto accountDTO
	path := "/api/v1/admin/accounts/" + strconv.FormatInt(accountID, 10)
	if err := c.get(ctx, path, nil, &dto); err != nil {
		if isOptionalSourceUnavailable(err) {
			return storage.ActuatorAccountSnapshot{}, false, nil
		}
		return storage.ActuatorAccountSnapshot{}, false, err
	}
	status := dto.Status
	schedulable := dto.Schedulable
	return storage.ActuatorAccountSnapshot{
		Priority:    dto.Priority,
		Status:      &status,
		Schedulable: &schedulable,
	}, true, nil
}

func (c *Client) UpdateAccountCredentials(ctx context.Context, accountID int64, credentials map[string]any) error {
	if accountID <= 0 {
		return fmt.Errorf("account ID is required")
	}
	if len(credentials) == 0 {
		return fmt.Errorf("credentials are required")
	}
	path := "/api/v1/admin/accounts/" + strconv.FormatInt(accountID, 10)
	return c.requestJSON(ctx, http.MethodPut, path, nil, map[string]any{
		"credentials": credentials,
	}, nil)
}

func (c *Client) RecoverAccountState(ctx context.Context, accountID int64) error {
	if accountID <= 0 {
		return fmt.Errorf("account ID is required")
	}
	basePath := "/api/v1/admin/accounts/" + strconv.FormatInt(accountID, 10)
	for _, action := range []string{"recover-state", "clear-error", "clear-rate-limit"} {
		if err := c.requestJSON(ctx, http.MethodPost, basePath+"/"+action, nil, nil, nil); err != nil {
			return fmt.Errorf("%s: %w", action, err)
		}
	}
	return nil
}

func (c *Client) FetchBalanceSample(ctx context.Context) (BalanceSample, error) {
	var stats usageStatsDTO
	q := url.Values{}
	q.Set("period", "today")
	if err := c.get(ctx, "/api/v1/admin/usage/stats", q, &stats); err != nil {
		return BalanceSample{}, err
	}
	if stats.RemainingBalanceCredits == nil && stats.RemainingSubscriptionCredits == nil {
		return BalanceSample{}, fmt.Errorf("remaining credit fields are unavailable")
	}
	available := 0.0
	if stats.RemainingBalanceCredits != nil {
		available += *stats.RemainingBalanceCredits
	}
	if stats.RemainingSubscriptionCredits != nil {
		available += *stats.RemainingSubscriptionCredits
	}
	burnRate := stats.TodayActualCost
	if burnRate <= 0 {
		burnRate = stats.TotalActualCost
	}
	return BalanceSample{
		AvailableCredit: available,
		Source:          "api",
		BurnRate1H:      burnRate,
		BurnRate6H:      burnRate,
		BurnRate24H:     burnRate,
	}, nil
}

func isOptionalSourceUnavailable(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "ops monitoring is disabled") ||
		strings.Contains(msg, "ops service not available") ||
		strings.Contains(msg, "status 404")
}

type paginatedRaw struct {
	Items    json.RawMessage `json:"items"`
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
	Pages    int             `json:"pages"`
}

type responseCode struct {
	Numeric int
	Text    string
}

func (c *responseCode) UnmarshalJSON(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*c = responseCode{}
		return nil
	}
	var numeric int
	if err := json.Unmarshal(trimmed, &numeric); err == nil {
		*c = responseCode{Numeric: numeric, Text: strconv.Itoa(numeric)}
		return nil
	}
	var text string
	if err := json.Unmarshal(trimmed, &text); err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		*c = responseCode{}
		return nil
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(text))
	if err == nil {
		*c = responseCode{Numeric: parsed, Text: text}
		return nil
	}
	*c = responseCode{Numeric: 1, Text: text}
	return nil
}

func (c responseCode) OK() bool {
	return c.Numeric == 0
}

func (c responseCode) String() string {
	if c.Text != "" {
		return c.Text
	}
	return strconv.Itoa(c.Numeric)
}

func decodeItems[T any](raw json.RawMessage) ([]T, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var items []T
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	return c.requestJSON(ctx, http.MethodGet, path, query, nil, out)
}

func (c *Client) requestJSON(ctx context.Context, method string, path string, query url.Values, body any, out any) error {
	if c.baseURL == "" {
		return fmt.Errorf("base URL is required")
	}
	u, err := url.Parse(c.baseURL + path)
	if err != nil {
		return err
	}
	if query != nil {
		u.RawQuery = query.Encode()
	}

	var reqBody *bytes.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reqBody = bytes.NewReader(payload)
	} else {
		reqBody = bytes.NewReader(nil)
	}

	req, err := http.NewRequestWithContext(ctx, method, u.String(), reqBody)
	if err != nil {
		return err
	}
	if c.adminToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.adminToken)
		req.Header.Set("X-API-Key", c.adminToken)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	var env struct {
		Code    responseCode    `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	decoder := json.NewDecoder(resp.Body)
	if err := decoder.Decode(&env); err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("sub2api status %d: %s", resp.StatusCode, env.Message)
	}
	if !env.Code.OK() {
		return fmt.Errorf("sub2api code %s: %s", env.Code.String(), env.Message)
	}
	if out == nil || len(bytes.TrimSpace(env.Data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return err
	}
	return nil
}

func pageQuery(page, pageSize int) url.Values {
	q := url.Values{}
	q.Set("page", strconv.Itoa(page))
	q.Set("page_size", strconv.Itoa(pageSize))
	return q
}

func signalQuery(page, pageSize int, accountID int64, query PassiveSignalQuery) url.Values {
	q := pageQuery(page, pageSize)
	q.Set("account_id", strconv.FormatInt(accountID, 10))
	if !query.StartTime.IsZero() {
		q.Set("start_date", query.StartTime.Format("2006-01-02"))
	}
	if !query.EndTime.IsZero() {
		q.Set("end_date", query.EndTime.Format("2006-01-02"))
	}
	return q
}

func laterTime(current *time.Time, candidate time.Time) *time.Time {
	if current == nil || candidate.After(*current) {
		next := candidate
		return &next
	}
	return current
}

func percentile95(values []int) int {
	if len(values) == 0 {
		return 0
	}
	sort.Ints(values)
	index := int(math.Ceil(float64(len(values))*0.95)) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(values) {
		index = len(values) - 1
	}
	return values[index]
}

func accountDTOToAsset(dto accountDTO) AccountAsset {
	return AccountAsset{
		RemoteID:                dto.ID,
		Name:                    dto.Name,
		Email:                   dto.Email,
		Platform:                dto.Platform,
		Type:                    dto.Type,
		Status:                  dto.Status,
		Schedulable:             dto.Schedulable,
		Priority:                dto.Priority,
		RateMultiplier:          dto.RateMultiplier,
		GroupIDs:                append([]int64(nil), dto.GroupIDs...),
		TempUnschedulableUntil:  dto.TempUnschedulableUntil,
		TempUnschedulableReason: dto.TempUnschedulableReason,
	}
}

func groupDTOToAsset(dto groupDTO) GroupAsset {
	return GroupAsset{
		RemoteID:       dto.ID,
		Name:           dto.Name,
		Platform:       dto.Platform,
		RateMultiplier: dto.RateMultiplier,
		Status:         dto.Status,
	}
}
