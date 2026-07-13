package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/actuator"
	"github.com/FatBallFish/account_pool_console/backend/internal/api"
	"github.com/FatBallFish/account_pool_console/backend/internal/collector"
	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/monitor"
	"github.com/FatBallFish/account_pool_console/backend/internal/scheduler"
	"github.com/FatBallFish/account_pool_console/backend/internal/secret"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
	"github.com/FatBallFish/account_pool_console/backend/internal/sub2api"
	"github.com/FatBallFish/account_pool_console/backend/internal/upstream"
)

func main() {
	addr := flag.String("addr", envOrDefault("MIKIKO_POOL_ADDR", ":8090"), "listen address")
	dbPath := flag.String("db", envOrDefault("MIKIKO_POOL_DB", "data/mikiko-pool.db"), "SQLite database path")
	statePath := flag.String("state", envOrDefault("MIKIKO_POOL_STATE", ""), "deprecated JSON state file path; when set, FileStore is used for compatibility")
	adminPassword := envOrDefault("MIKIKO_POOL_ADMIN_PASSWORD", "")
	secretKey := flag.String("secret-key", envOrDefault("MIKIKO_POOL_SECRET_KEY", ""), "optional 16/24/32 byte key for encrypting stored API key plaintext")
	flag.Parse()

	store, err := openStore(*dbPath, *statePath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	var secretSealer api.SecretSealer
	if *secretKey != "" {
		sealer, err := secret.NewAESGCMSealerFromString(*secretKey)
		if err != nil {
			log.Fatalf("configure secret sealer: %v", err)
		}
		secretSealer = sealer
	}
	upstreamUserClient := upstream.NewUserClient(upstream.UserClientConfig{})
	upstreamSyncService := upstream.NewSyncService(upstream.SyncConfig{
		Store:      store,
		UserClient: upstreamUserClient,
	})
	server := api.NewServer(api.Config{
		Store:               store,
		AdminPassword:       adminPassword,
		SecretSealer:        secretSealer,
		UpstreamUserClient:  upstreamUserClient,
		UpstreamSyncService: upstreamSyncService,
		HealthSignalTimeout: time.Duration(storage.DefaultSchedulerSettings().HealthSignalTimeoutMilliseconds) * time.Millisecond,
		SourceFactory: func(site domain.Site) api.InventorySource {
			return sub2api.NewClient(sub2api.Config{
				BaseURL:    site.BaseURL,
				AdminToken: site.AdminToken,
			})
		},
		SignalSourceFactory: func(site domain.Site) api.PassiveSignalSource {
			return sub2api.NewClient(sub2api.Config{
				BaseURL:    site.BaseURL,
				AdminToken: site.AdminToken,
			})
		},
		ActuatorTargetFactory: func(site domain.Site) actuator.Target {
			return sub2api.NewClient(sub2api.Config{
				BaseURL:    site.BaseURL,
				AdminToken: site.AdminToken,
			})
		},
		BalanceSourceFactory: func(site domain.Site) api.BalanceSource {
			return sub2api.NewClient(sub2api.Config{
				BaseURL:    site.BaseURL,
				AdminToken: site.AdminToken,
			})
		},
	})
	restoreScheduler := scheduler.NewRestoreScheduler(scheduler.Config{
		Store:    store,
		RunStore: store,
		TargetFactory: func(site domain.Site) actuator.Target {
			return sub2api.NewClient(sub2api.Config{
				BaseURL:    site.BaseURL,
				AdminToken: site.AdminToken,
			})
		},
	})
	stopRestore := restoreScheduler.Start(context.Background(), func(err error) {
		log.Printf("restore scheduler error: %v", err)
	})
	defer stopRestore()

	monitorService := monitor.NewService(monitor.Config{
		Store: store,
		InventorySourceFactory: func(site domain.Site) monitor.InventorySource {
			return sub2api.NewClient(sub2api.Config{
				BaseURL:    site.BaseURL,
				AdminToken: site.AdminToken,
			})
		},
		PassiveSignalSourceFactory: func(site domain.Site) monitor.PassiveSignalSource {
			return sub2api.NewClient(sub2api.Config{
				BaseURL:    site.BaseURL,
				AdminToken: site.AdminToken,
			})
		},
		ActuatorTargetFactory: func(site domain.Site) actuator.Target {
			return sub2api.NewClient(sub2api.Config{
				BaseURL:    site.BaseURL,
				AdminToken: site.AdminToken,
			})
		},
	})
	monitorScheduler := scheduler.NewMonitorScheduler(scheduler.MonitorSchedulerConfig{
		Store:         store,
		Runner:        monitorService,
		SyncInventory: true,
	})
	stopMonitor := monitorScheduler.Start(context.Background(), func(err error) {
		log.Printf("monitor scheduler error: %v", err)
	})
	defer stopMonitor()

	localCollector := &collector.LocalCollector{
		Store: store,
		InventorySourceFactory: func(site domain.Site) collector.InventorySource {
			return sub2api.NewClient(sub2api.Config{
				BaseURL:    site.BaseURL,
				AdminToken: site.AdminToken,
			})
		},
		PassiveSignalSourceFactory: func(site domain.Site) collector.PassiveSignalSource {
			return sub2api.NewClient(sub2api.Config{
				BaseURL:    site.BaseURL,
				AdminToken: site.AdminToken,
			})
		},
	}
	localCollectorScheduler := scheduler.NewLocalCollectorScheduler(scheduler.LocalCollectorSchedulerConfig{
		Store:  store,
		Runner: localCollector,
	})
	stopLocalCollector := localCollectorScheduler.Start(context.Background(), func(err error) {
		log.Printf("local collector scheduler error: %v", err)
	})
	defer stopLocalCollector()

	upstreamScheduler := scheduler.NewUpstreamSyncScheduler(scheduler.UpstreamSyncSchedulerConfig{
		Store:  store,
		Runner: upstreamSyncService,
	})
	stopUpstream := upstreamScheduler.Start(context.Background(), func(err error) {
		log.Printf("upstream sync scheduler error: %v", err)
	})
	defer stopUpstream()

	fmt.Printf("Mikiko Pool server listening on %s\n", *addr)
	if err := http.ListenAndServe(*addr, server); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}

func openStore(dbPath, statePath string) (api.Store, error) {
	if statePath != "" {
		return storage.NewFileStore(statePath)
	}
	return storage.NewSQLiteStore(dbPath)
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
