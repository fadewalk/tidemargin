# Getting started

Goal: run TideMargin locally, create the first administrator, and connect a Prometheus source.

## Requirements

- Go 1.22+
- Node.js 20+
- Optional: Docker, Prometheus

## Run from source

```bash
git clone https://github.com/fadewalk/tidemargin.git
cd tidemargin
make build
./bin/tidemargin
```

Open `http://localhost:8787`.

On first start TideMargin:

1. imports `capacity.example.yaml` into the empty database, so the first screen has eight sample resources;
2. asks you to create the first administrator.

::: warning Finish setup before exposing the port
`/api/auth/setup` works only while the user table is empty. Anyone who can reach the instance could claim the first admin account. Complete setup locally or on a trusted network first.
:::

## Where data lives

SQLite is the runtime source of truth, defaulting to `./tidemargin.db`. The example YAML is imported once into an empty database; editing it later does not overwrite the database.

```bash
./bin/tidemargin -addr :8787 -db ./data/tidemargin.db
```

Explicit import into an empty database:

```bash
cp capacity.example.yaml capacity.yaml
# edit sources[].url and resources[].query
./bin/tidemargin -addr :8787 -db ./tidemargin.db -config capacity.yaml
```

## First administrator

Use the browser setup flow. Passwords are at least 10 characters and stored as bcrypt hashes (cost 12).

After setup:

- local accounts are checked with bcrypt and never fall back to LDAP;
- every write request validates the same-origin `Origin`;
- sessions use HttpOnly cookies, 12 hours by default or 7 days with “remember me”.

## Connect Prometheus

Open **Sources → Add source** and fill in:

| Field | Example |
|---|---|
| Name | `prod-prometheus` |
| Type | Prometheus / VictoriaMetrics |
| URL | `http://127.0.0.1:9090` |
| Timeout | `10s` |
| Username / password | referenced by environment variable name, never stored |

Use “Test connection” before saving. Resources bind the source by `sourceId`; the runtime rebuilds its snapshot on the configured refresh interval.

## Local demo data

The repository includes a 30-day backfill script and Prometheus config:

```bash
python3 deploy/prometheus/gen_seed.py > /tmp/tidemargin-seed.om
promtool tsdb create-blocks-from openmetrics /tmp/tidemargin-seed.om /tmp/tidemargin-prom-data

prometheus \
  --config.file=deploy/prometheus/prometheus.yml \
  --storage.tsdb.path=/tmp/tidemargin-prom-data \
  --web.listen-address=127.0.0.1:9090
```

If Prometheus runs in Docker, point TideMargin at `http://host.docker.internal:9090` on macOS / Windows, or the host address on Linux.

## Frontend / backend development

```bash
# terminal 1
go run ./cmd/tidemargin -addr :8787 -web ./web/dist

# terminal 2
cd web
npm install
npm run dev
# open http://localhost:5173
```

## Docker

```bash
docker build -t tidemargin .
docker run --rm -p 8787:8787 -v tidemargin-data:/data tidemargin
```

The database path inside the image is `/data/tidemargin.db`. See [deployment](./deployment.md) for production.

## Next

- [Deployment](./deployment.md): reverse proxy, LDAP, backups and upgrades.
- [Architecture](./architecture.md): the control plane and connector boundary.
- [API](./api.md): create a review from a script.
