# Mikiko Pool Standalone Deployment

Mikiko Pool is kept under the sub2api repository during development, but it is structured as a standalone project. The runtime talks to sub2api only through existing Admin APIs.

## Build Release Artifacts

From the `mikiko-pool` directory:

```bash
npm test
npm run test:e2e
npm run package -- --component all --goos linux --goarch amd64
```

Component builds are also supported:

```bash
npm run package -- --component backend --goos linux --goarch amd64
npm run package -- --component console --goos linux --goarch amd64
```

Artifacts are written to `dist/release`:

- `mikiko-pool-backend_<version>_<target>.tar.gz`
- `mikiko-pool-console_<version>_<target>.tar.gz`

## Backend Layout

Recommended server paths:

```text
/opt/mikiko-pool/
  bin/
    mikiko-pool-server
    mikiko-pool-sync
  data/
    mikiko-pool.db
  logs/
```

Important runtime settings:

| Setting | Description |
| --- | --- |
| `MIKIKO_POOL_ADMIN_PASSWORD` | Admin password required by the Pool API. Requests must send it as `X-Admin-Password`. |
| `MIKIKO_POOL_SECRET_KEY` | 16, 24, or 32 byte key for encrypted upstream key plaintext. |
| `MIKIKO_POOL_DB` | SQLite database path. Defaults to `data/mikiko-pool.db`. |
| `MIKIKO_POOL_STATE` | Deprecated JSON file-backed state path. Set only for compatibility/testing. |
| `MIKIKO_POOL_ADDR` | API listen address, for example `127.0.0.1:8090`. |
| `MIKIKO_POOL_RESTORE_SCHEDULER` | Enable due temporary-ejection restore loop. |
| `MIKIKO_POOL_MONITOR_SCHEDULER` | Enable periodic monitor cycles. Keep disabled until shadow/canary behavior is verified. |
| `MIKIKO_POOL_MONITOR_APPLY_MODE` | Empty for plan/audit only, or `dry_run`, `canary`, `auto`. |
| `MIKIKO_POOL_UPSTREAM_SYNC_SCHEDULER` | Enable periodic upstream supplier sync. Defaults to `true`. |
| `MIKIKO_POOL_UPSTREAM_SYNC_SCAN_INTERVAL` | Due-site scan interval, for example `1m`. |

## systemd Unit

Example `/etc/systemd/system/mikiko-pool.service`:

```ini
[Unit]
Description=Mikiko Pool API
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=mikiko-pool
Group=mikiko-pool
WorkingDirectory=/opt/mikiko-pool
Environment=MIKIKO_POOL_ADDR=127.0.0.1:8090
Environment=MIKIKO_POOL_DB=/opt/mikiko-pool/data/mikiko-pool.db
Environment=MIKIKO_POOL_ADMIN_PASSWORD=change-me
Environment=MIKIKO_POOL_SECRET_KEY=1234567890abcdef1234567890abcdef
Environment=MIKIKO_POOL_RESTORE_SCHEDULER=true
Environment=MIKIKO_POOL_MONITOR_SCHEDULER=false
Environment=MIKIKO_POOL_UPSTREAM_SYNC_SCHEDULER=true
ExecStart=/opt/mikiko-pool/bin/mikiko-pool-server
Restart=always
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

Install and start:

```bash
sudo useradd --system --home /opt/mikiko-pool --shell /usr/sbin/nologin mikiko-pool
sudo mkdir -p /opt/mikiko-pool/bin /opt/mikiko-pool/data /opt/mikiko-pool/logs
sudo chown -R mikiko-pool:mikiko-pool /opt/mikiko-pool
sudo systemctl daemon-reload
sudo systemctl enable --now mikiko-pool
sudo systemctl status mikiko-pool
```

## Console Static Site

Extract the console archive to a static site directory, for example:

```text
/var/www/mikiko-pool-console/
  index.html
  src/
```

Example nginx site:

```nginx
server {
    listen 80;
    server_name pool.example.com;

    root /var/www/mikiko-pool-console;
    index index.html;

    location / {
        try_files $uri $uri/ /index.html;
    }

    location /api/ {
        proxy_pass http://127.0.0.1:8090;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

The console can also connect to a different Pool API base URL through the connection fields in the browser UI.

## Runtime Model

Mikiko Pool now has one local sub2api site and multiple upstream supplier sites:

- Configure the local site in the console with the local sub2api base URL and Admin API token. The backend calls it with `X-API-Key` / `Authorization` through existing Admin APIs.
- Configure upstream suppliers with sub2api user email/password. Mikiko Pool logs in through user APIs, refreshes tokens when possible, and syncs balance, groups/rates, API Keys, and cost snapshots.
- Site credentials, upstream passwords, upstream tokens, synced groups, synced API Keys, and balance snapshots are stored in SQLite. The browser only stores the Mikiko Pool login password and UI preferences.

## Upgrade Notes

1. Run `npm run test:e2e` before packaging.
2. Stop the service or deploy a new binary atomically.
3. Keep `data/mikiko-pool.db` during upgrades.
4. Restart `mikiko-pool`.
5. Open the console and verify site sync, health, decisions, alerts, and actuator run history.

## Migration Out Of sub2api

When moving to a separate repository, copy only `mikiko-pool/`. The project has its own Go module, frontend package, root package scripts, docs, and E2E harness.
