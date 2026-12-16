# Deployment

TideMargin is one Go binary with an embedded frontend and SQLite metadata. The minimum deployment is a binary, a writable data directory and a TLS reverse proxy.

## Production checklist

- [ ] Complete first-admin setup with the setup token (`TIDEMARGIN_SETUP_TOKEN` or the random token in the startup log); the endpoint closes afterwards.
- [ ] Put HTTPS in front and pass `X-Forwarded-Proto: https`.
- [ ] Keep the data directory writable only by the service user; back it up.
- [ ] Inject LDAP and source credentials through environment variables or secrets.
- [ ] Use read-only accounts for Prometheus and Kubernetes.
- [ ] Monitor `/api/health` and `/metrics`.
- [ ] Validate upgrades on one instance before replacing the rest.

## Binary

```bash
make build
install -m 0755 bin/tidemargin /usr/local/bin/tidemargin
install -d -m 0750 /var/lib/tidemargin
```

```bash
TIDEMARGIN_DB=/var/lib/tidemargin/tidemargin.db \
  /usr/local/bin/tidemargin -addr 127.0.0.1:8787
```

Listen on loopback and let the proxy terminate TLS.

### systemd

```ini
[Unit]
Description=TideMargin capacity review
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=tidemargin
Group=tidemargin
Environment=TIDEMARGIN_DB=/var/lib/tidemargin/tidemargin.db
ExecStart=/usr/local/bin/tidemargin -addr 127.0.0.1:8787
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/tidemargin

[Install]
WantedBy=multi-user.target
```

```bash
useradd --system --home /var/lib/tidemargin --shell /usr/sbin/nologin tidemargin
chown -R tidemargin:tidemargin /var/lib/tidemargin
systemctl daemon-reload
systemctl enable --now tidemargin
```

## Docker

```bash
docker build -t tidemargin .
docker run -d --name tidemargin \
  -p 127.0.0.1:8787:8787 \
  -v tidemargin-data:/data \
  -e TZ=Asia/Shanghai \
  -e TIDEMARGIN_LDAP_URL='ldaps://ldap.example.com:636' \
  -e TIDEMARGIN_LDAP_BIND_DN='cn=tidemargin,ou=services,dc=example,dc=com' \
  -e TIDEMARGIN_LDAP_BIND_PASSWORD='***' \
  -e TIDEMARGIN_LDAP_BASE_DN='ou=people,dc=example,dc=com' \
  tidemargin
```

You can also use the published image `ghcr.io/fadewalk/tidemargin:<tag>` (multi-arch amd64 / arm64) or the minimal `docker-compose.yml` in the repository root. The database path inside the image is `/data/tidemargin.db`; the image runs as uid/gid `10001`, ships an `/api/health` health check and works with a read-only root filesystem (writes go to `/data` and `/tmp`).

### One-command demo

```bash
docker compose -f docker-compose.demo.yml up -d --build
# open http://127.0.0.1:8787, setup token: tidemargin-demo
```

This starts Prometheus (seeded with 30 days of synthetic metrics), a seed container that backfills it, and TideMargin with `deploy/demo/capacity.demo.yaml`. Ports bind to `127.0.0.1` only. Reset with `docker compose -f docker-compose.demo.yml down -v`.

The build passes a `GOPROXY` build arg (defaults to `proxy.golang.org`); prefix the command with `GOPROXY=https://goproxy.cn,direct` if that proxy is slow or unreachable.

The image defaults to `TZ=Asia/Shanghai`. **Set `TZ` explicitly if you deploy elsewhere**: the 02:00 snapshot and the weekly report hour run on the container clock, and a container without `TZ` runs in UTC, shifting every schedule by the offset. `GET /api/health` returns `timezone`, `timezoneOffsetMinutes` and `timezoneId` (the `TZ` value) so you can verify what the process actually uses.

## Kubernetes (Helm)

```bash
helm install tidemargin ./deploy/helm/tidemargin \
  --namespace tidemargin --create-namespace
kubectl -n tidemargin port-forward svc/tidemargin 8787:8787
```

The chart defaults to a single instance: `replicaCount: 1`, `strategy: Recreate`, a 1Gi PVC mounted at `/data`, image `ghcr.io/fadewalk/tidemargin:<appVersion>`, non-root uid/gid/fsGroup `10001`, read-only root filesystem, `/api/health` liveness and readiness probes, and `TZ=Asia/Shanghai`. SQLite has a single writer; do not raise replicas unless you have verified SQLite locking on a shared volume.

- **Setup token**: read it from the pod log with `kubectl -n tidemargin logs deploy/tidemargin | grep -i "setup token"`, or pin it via `env.TIDEMARGIN_SETUP_TOKEN` in values.
- **Credentials**: inject Prometheus / LDAP passwords through `extraEnv` (`valueFrom.secretKeyRef`) or `extraEnvFrom` (`secretRef`); do not put secrets in values as plain text.
- **Ingress**: enable with `ingress.enabled=true` and configure `ingress.className`, `annotations`, `hosts` and `tls` as needed.
- Use `persistence.existingClaim` to reuse a PVC, or `persistence.enabled=false` to use an emptyDir (data is lost with the pod). See `deploy/helm/tidemargin/README.md` and `values.yaml` for every value.

## Environment

| Variable | Default | Purpose |
|---|---|---|
| `TZ` | `Asia/Shanghai` (in image) | schedule timezone; always set it in containers |
| `TIDEMARGIN_DB` | `tidemargin.db` | SQLite path; `:memory:` for tests only |
| `TIDEMARGIN_CONFIG` | empty | optional YAML import path, empty DB only |
| `TIDEMARGIN_SETUP_TOKEN` | empty | first-run setup token; when empty a random token is generated and logged at startup |
| `TIDEMARGIN_PROMETHEUS` | empty | deprecated; configure sources in the console |
| `TIDEMARGIN_LDAP_URL` | empty | e.g. `ldaps://ldap.example.com:636` |
| `TIDEMARGIN_LDAP_BIND_DN` | empty | service account DN |
| `TIDEMARGIN_LDAP_BIND_PASSWORD` | empty | service account password; inject as a secret |
| `TIDEMARGIN_LDAP_BASE_DN` | empty | user search base |
| `TIDEMARGIN_LDAP_USER_FILTER` | `(uid={username})` | `{username}` is escaped |
| `TIDEMARGIN_LDAP_DISPLAY_ATTR` | `cn` | display name attribute |
| `TIDEMARGIN_LDAP_EMAIL_ATTR` | `mail` | email attribute |
| `TIDEMARGIN_LDAP_ADMIN_USERS` | empty | comma-separated admin usernames |
| `TIDEMARGIN_LDAP_START_TLS` | `false` | StartTLS for `ldap://` |
| `TIDEMARGIN_LDAP_INSECURE_SKIP_VERIFY` | `false` | labs only |
| `TIDEMARGIN_LDAP_TIMEOUT` | `8s` | LDAP timeout |

CLI flags: `-addr` (default `:8787`), `-db`, `-config`, `-refresh`, `-setup-token` (defaults to `TIDEMARGIN_SETUP_TOKEN`; random and logged when empty), `-web` (development only).

## LDAP / AD

```bash
export TIDEMARGIN_LDAP_URL='ldaps://ldap.example.com:636'
export TIDEMARGIN_LDAP_BIND_DN='cn=tidemargin,ou=services,dc=example,dc=com'
export TIDEMARGIN_LDAP_BIND_PASSWORD='***'
export TIDEMARGIN_LDAP_BASE_DN='ou=people,dc=example,dc=com'
export TIDEMARGIN_LDAP_USER_FILTER='(sAMAccountName={username})'
export TIDEMARGIN_LDAP_DISPLAY_ATTR='displayName'
export TIDEMARGIN_LDAP_EMAIL_ATTR='mail'
export TIDEMARGIN_LDAP_ADMIN_USERS='alice,bob'
```

Flow: service bind → unique user search → user bind. First login creates a local mapping (`viewer` by default; admin-list users become `admin`).

## Reverse proxy

Caddy:

```caddyfile
capacity.example.com {
    encode zstd gzip
    reverse_proxy 127.0.0.1:8787 {
        header_up X-Forwarded-Proto {scheme}
    }
}
```

Nginx:

```nginx
server {
    listen 443 ssl http2;
    server_name capacity.example.com;

    ssl_certificate     /etc/letsencrypt/live/capacity.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/capacity.example.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_http_version 1.1;
    }
}
```

## Backup

SQLite uses WAL. Use the online backup command instead of copying only the main file while the process is running:

```bash
sqlite3 /var/lib/tidemargin/tidemargin.db \
  ".backup '/var/backups/tidemargin-$(date +%F).db'"
```

Or stop the service and copy `tidemargin.db`. Restore the database before starting the old binary.

## Upgrade

1. Back up the database.
2. Replace the binary or image.
3. Restart; schema migrations run at startup.
4. Check `/api/health`, login, source health and one review.

```bash
curl -fsS http://127.0.0.1:8787/api/health | jq
```

Roll back both the binary and the database backup; do not pair an old binary with a newer schema.

## Observability

- `/api/health` for process, storage, source count and version.
- `/metrics` for TideMargin's own Prometheus metrics.
- stdout logs; keep access logs at the reverse proxy.
- The audit page for login, user and review changes.
