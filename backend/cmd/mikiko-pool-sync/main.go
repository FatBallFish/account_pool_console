package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/inventory"
	"github.com/FatBallFish/account_pool_console/backend/internal/sub2api"
)

func main() {
	baseURL := flag.String("base-url", os.Getenv("MIKIKO_POOL_SUB2API_URL"), "sub2api base URL")
	adminToken := flag.String("admin-token", os.Getenv("MIKIKO_POOL_SUB2API_ADMIN_TOKEN"), "sub2api admin token")
	timeout := flag.Duration("timeout", 20*time.Second, "sync timeout")
	flag.Parse()

	if *baseURL == "" {
		_, _ = fmt.Fprintln(os.Stderr, "base-url is required")
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	client := sub2api.NewClient(sub2api.Config{
		BaseURL:    *baseURL,
		AdminToken: *adminToken,
	})
	service := inventory.NewService(client)

	result, err := service.Sync(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "sync failed: %v\n", err)
		os.Exit(1)
	}

	out := struct {
		SyncedAt  time.Time                         `json:"synced_at"`
		Platforms map[string]domain.PlatformSummary `json:"platforms"`
		Accounts  int                               `json:"accounts"`
		Groups    int                               `json:"groups"`
	}{
		SyncedAt:  result.SyncedAt,
		Platforms: result.Inventory.Platforms,
		Accounts:  len(result.Inventory.Accounts),
		Groups:    len(result.Inventory.Groups),
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "encode output failed: %v\n", err)
		os.Exit(1)
	}
}
