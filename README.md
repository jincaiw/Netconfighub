# NetConfigHub

English | [中文文档](README.zh-CN.md)

NetConfigHub is a network device configuration backup and management platform for
small and mid-sized network operations teams. It provides a Go backend, embedded
Vue web UI, REST APIs, scheduled/manual backup jobs, Git-backed configuration
history, baseline comparison, alerts, hooks, audit logs, and API-token access.

## Features

- Device CRUD with enable/disable, grouping, import, and export.
- SSH/Telnet collectors for Cisco, Huawei, H3C, and Ruijie style devices.
- Manual and scheduled backup jobs with retry handling.
- Git-backed configuration storage and diff/history APIs.
- Baseline management and deviation reporting.
- Alert, webhook, failed-device, audit-log, and system-config APIs.
- Embedded web UI served by the Go binary.
- SQLite by default, with MySQL configuration support.
- Docker Compose and systemd deployment examples.

## Demo

### Login

![NetConfigHub login](docs/images/demo-login.png)

### Operations dashboard

![NetConfigHub dashboard](docs/images/demo-dashboard.png)

### Device management

![NetConfigHub device management](docs/images/demo-devices.png)

## Quick Start

Build and run locally:

```bash
make build-web
go build -o netconfighub ./cmd/api
./netconfighub
```

The binary embeds the web UI. It loads `configs/config.yaml` when present and
otherwise starts with development defaults under `./data`.

Open:

```text
http://localhost:8080
```

Default admin account:

```text
username: admin
password: admin
```

Do not use the development credentials in production.

## Linux Single-File Deployment

Download the `v0.1.10` Linux archive from GitHub Releases, or build it:

```bash
make release-bundle VERSION=v0.1.10
```

Only the executable is required at runtime because the web UI and default
configuration are embedded:

```bash
tar -xzf netconfighub-v0.1.10-linux-amd64.tar.gz
cd netconfighub-v0.1.10-linux-amd64

export NCH_ENV=production
export NCH_DATA_DIR="$PWD/data"
export NCH_ADMIN_PASSWORD='replace-with-a-strong-password'
export NCH_JWT_SECRET="$(openssl rand -hex 32)"
export NCH_ENCRYPTION_KEY="$(openssl rand -hex 32)"
export NCH_CORS_ALLOWED_ORIGINS='https://nch.example.com'
./netconfighub
```

In production mode startup fails when secrets are weak, the initial admin
password is missing, or CORS uses `*`.

## systemd Service

Install and enable it with:

```bash
sudo useradd --system --home /var/lib/netconfighub --shell /usr/sbin/nologin nch || true
sudo install -d -o nch -g nch /opt/netconfighub /etc/netconfighub /var/lib/netconfighub
sudo install -m 0755 netconfighub /opt/netconfighub/netconfighub

sudo tee /etc/netconfighub/netconfighub.env >/dev/null <<'EOF'
NCH_ADMIN_USERNAME=admin
NCH_ADMIN_PASSWORD=replace-with-a-strong-password
NCH_JWT_SECRET=replace-with-at-least-32-random-characters
NCH_ENCRYPTION_KEY=replace-with-at-least-32-random-characters
NCH_CORS_ALLOWED_ORIGINS=https://nch.example.com
EOF
sudo chmod 0600 /etc/netconfighub/netconfighub.env

sudo cp deploy/netconfighub.service /etc/systemd/system/netconfighub.service
sudo systemctl daemon-reload
sudo systemctl enable --now netconfighub
sudo systemctl status netconfighub
journalctl -u netconfighub -f
```

## Docker

Create `.env`:

```bash
cat > .env <<'EOF'
NCH_ADMIN_PASSWORD=replace-with-a-strong-password
NCH_JWT_SECRET=replace-with-at-least-32-random-characters
NCH_ENCRYPTION_KEY=replace-with-at-least-32-random-characters
NCH_CORS_ALLOWED_ORIGINS=http://localhost:8080
EOF
```

Run the Docker Hub image:

```bash
docker run -d --name netconfighub \
  --restart unless-stopped \
  -p 8080:8080 \
  -v netconfighub_data:/app/data \
  --env-file .env \
  -e NCH_ENV=production \
  qing1205/netconfighub:0.1.2
```

Or use Compose:

```bash
docker compose up -d
docker compose ps
```

Docker Hub: <https://hub.docker.com/r/qing1205/netconfighub>

## SFTP Device Upload

Some devices cannot be polled over SSH/Telnet and instead push their own
configuration to the platform. NetConfigHub can act as the SFTP server for
those devices.

The listener is **disabled by default**. Enable it with:

```yaml
sftp:
  enabled: true
  host: "0.0.0.0"
  port: 2022
  host_key_path: "./data/sftp/host_key"
  staging_dir: "./data/sftp"
  max_file_size_bytes: 10485760
  max_connections: 16
  idle_timeout: "60s"
  session_timeout: "10m"
  archive_workers: 2
  max_retries: 3
```

or through the environment: `NCH_SFTP_ENABLED`, `NCH_SFTP_HOST`,
`NCH_SFTP_PORT`, `NCH_SFTP_HOST_KEY_PATH`, `NCH_SFTP_STAGING_DIR`,
`NCH_SFTP_MAX_FILE_SIZE`, `NCH_SFTP_MAX_CONNECTIONS`.

### Setup

1. Start the service and check the log for the host key fingerprint, or call
   `GET /api/v1/sftp/status`.
2. Create or edit a device and set `collection_mode` to `sftp_push`. Such
   devices are never polled by the scheduler, group backup or manual backup
   (the API returns `409`).
3. Create an upload account from the device detail page. The password is shown
   **once** and stored only as a bcrypt hash.
4. Configure the device to upload its configuration to `host:2022` with that
   account, writing to `/upload/running-config.txt`.
5. Verify the fingerprint on the device side before trusting the connection.

### Behaviour

- Only the `sftp` subsystem is served: shell, exec, PTY and port forwarding are
  refused. Downloads, deletes, renames outside the upload root, and directory
  listings are denied.
- Reception and archiving are tracked separately. A completed transfer is
  `received`; only a successful Git write marks it `archived` and updates the
  device state, baseline comparison, alerts, hooks and audit trail.
- Identical content does not create a second Git commit.
- Failed archives keep the staged file and can be retried from the UI or
  `POST /api/v1/sftp-uploads/:id/retry`.
- Device-side compatibility has not been verified against real hardware. Verify
  the exact client behaviour (direct write vs. rename, running vs. startup
  config, encoding) for your model before rollout.

## Configuration

Important settings in `configs/config.yaml`:

- `server.host`, `server.port`: HTTP bind address.
- `server.jwt_secret`: JWT signing secret. Replace the default value.
- `server.encryption_key`: encryption key for stored device credentials.
- `server.cors.allowed_origins`: browser origins allowed to call the API. Use a
  concrete HTTPS origin in production instead of `*`.
- `database.driver`: `sqlite` or `mysql`.
- `database.sqlite_path`: SQLite database path.
- `database.mysql_dsn`: MySQL DSN when using MySQL.
- `git.repo_path`: local Git repository used for stored device configs.
- `scheduler.*`: backup interval, worker pool, retry, and timeout settings.
- `sanitize.*`: masking rules for collected secrets.
- `notify.*`: webhook notification settings.

SSH host-key verification is configured with environment variables (not YAML
fields): set `NCH_SSH_KNOWN_HOSTS=/path/to/known_hosts` so SSH collectors verify
the device host key (required by default). Only for local development you may
set `NCH_SSH_ALLOW_INSECURE=true` to skip verification; never use it in
production.

For automated e2e tests, use `configs/config.e2e.yaml`, which writes isolated
runtime state to `/tmp`.

## Development

Backend tests:

```bash
go test ./...
go vet ./...
```

Frontend build:

```bash
cd web
npm ci
npm run build
```

Frontend tooling requires Node.js 20.19 or newer.

Playwright e2e tests:

```bash
cd web
npm ci
npx playwright test
```

Comprehensive API smoke test:

```bash
rm -f /tmp/netconfighub-e2e.db
rm -rf /tmp/netconfighub-e2e-configs
NCH_CONFIG_PATH=configs/config.e2e.yaml go run cmd/api/main.go
bash test_api_v2.sh
```

`web/dist` is intentionally committed because `web/embed.go` embeds it into the
Go binary.

Build a versioned Linux release bundle:

```bash
make release-bundle VERSION=v0.1.10
```

## Release

Current release tag:

```text
v0.1.10
```

See `RELEASE_NOTES.md` for release contents and verification notes.

## License

This project is licensed under the MIT License. See [LICENSE](LICENSE).
