# NetConfigHub

English | [中文文档](README.zh-CN.md)

NetConfigHub is a network device configuration backup and management platform for
small and mid-sized network operations teams. It provides a Go backend, embedded
React + TypeScript web UI, REST APIs, scheduled/manual backup jobs, Git-backed configuration
history, baseline comparison, alerts, hooks, audit logs, and API-token access.

## Features

- Device CRUD with enable/disable, grouping, import, and export.
- SSH/Telnet collection for Cisco IOS, Huawei VRP, H3C Comware and Ruijie RG-OS, plus inbound SFTP.
- Manual and scheduled backup jobs with retry handling.
- Git-backed configuration storage and diff/history APIs.
- Baseline management and deviation reporting.
- Alert, webhook, failed-device, audit-log, and system-config APIs.
- Embedded web UI served by the Go binary.
- SQLite by default, with MySQL configuration support.
- Docker Compose and systemd deployment examples.

[Architecture, scheduling and upgrade guide (Chinese)](docs/architecture.zh-CN.md)

## Demo with sample data

### Login

![NetConfigHub login](docs/images/demo-login.png)

### Operations dashboard

![NetConfigHub dashboard](docs/images/demo-dashboard.png)

### Device management

![NetConfigHub device management](docs/images/demo-devices.png)

## Quick Start

Use Go 1.25+, Node.js 22.13+ and npm to run a local checkout.

```bash
make build-web
go build -buildvcs=false -o netconfighub ./cmd/api
NCH_SERVER_HOST=127.0.0.1 ./netconfighub
```

Open the [local console](http://127.0.0.1:8080). The initial username defaults to `admin`. Set `NCH_ADMIN_USERNAME` and `NCH_ADMIN_PASSWORD` before first launch to choose credentials. In development an unset password is generated randomly and printed once on first initialization. Restarting preserves existing accounts.

The checkout uses `configs/config.yaml` and `./data` by default. An explicit `NCH_CONFIG_PATH` must exist. The sample keys are for local development only.

## Linux Single-File Deployment

**Upgrading from v0.1.10**  Back up the database, Git repository, SFTP staging directory, configuration and keys before starting the new binary. If you used git-crypt, earlier commits and working copies may contain plaintext. A successful backup writes a protected revision when encryption is enabled. Old history is preserved. Review access to copies and rotate exposed credentials as needed. To keep all task records, set `scheduler.history_retention_days` to `0` before startup. See the [upgrade guide](docs/architecture.zh-CN.md) for schema changes.

Download the Linux amd64 archive and checksum from [GitHub Releases](https://github.com/jincaiw/Netconfighub/releases/tag/v0.1.11), or build them from source.

```bash
make release-bundle VERSION=v0.1.11
cd dist
```
Verify and extract the archive from its download directory.

```bash
sha256sum -c netconfighub-v0.1.11-linux-amd64.tar.gz.sha256
tar -xzf netconfighub-v0.1.11-linux-amd64.tar.gz
cd netconfighub-v0.1.11-linux-amd64
./netconfighub -version
```

For a new production installation, create the following environment file once. Protect and back up `nch.env` along with the initial administrator password. On upgrade, reuse the existing data directory and secrets, especially `NCH_ENCRYPTION_KEY`. Set the allowed origin to your HTTPS address when using a reverse proxy.

```bash
umask 077
test -e nch.env || cat > nch.env <<EOF
NCH_ADMIN_USERNAME=admin
NCH_ADMIN_PASSWORD=$(openssl rand -hex 18)
NCH_JWT_SECRET=$(openssl rand -hex 32)
NCH_ENCRYPTION_KEY=$(openssl rand -hex 32)
NCH_CORS_ALLOWED_ORIGINS=http://127.0.0.1:8080
NCH_SERVER_HOST=127.0.0.1
EOF
set -a
. ./nch.env
set +a
NCH_ENV=production NCH_DATA_DIR="$PWD/data" ./netconfighub
```

Production requires an initial password of at least 12 bytes, JWT and encryption secrets of at least 32 bytes each, explicit CORS origins and SSH host key verification. Set `NCH_SSH_KNOWN_HOSTS` to a verified device host key file before collecting over SSH.

## systemd Service

For a new installation use the service file from the archive. On upgrades, preserve the existing configuration, replace the executable and run `sudo systemctl restart netconfighub`.

```bash
id nch >/dev/null 2>&1 || sudo useradd --system --home /var/lib/netconfighub --shell /usr/sbin/nologin nch
sudo install -d /opt/netconfighub /etc/netconfighub
sudo install -d -o nch -g nch -m 0700 /var/lib/netconfighub
sudo install -m 0755 netconfighub /opt/netconfighub/netconfighub
sudo install -m 0600 nch.env /etc/netconfighub/netconfighub.env
sudo install -m 0644 netconfighub.service /etc/systemd/system/netconfighub.service
sudo systemctl daemon-reload
sudo systemctl enable --now netconfighub
sudo systemctl status netconfighub
```

## Docker

Build from the source checkout. Set the allowed origin in `.env` to the URL you use.

```bash
umask 077
test -e .env || cat > .env <<EOF
NCH_ADMIN_PASSWORD=$(openssl rand -hex 18)
NCH_JWT_SECRET=$(openssl rand -hex 32)
NCH_ENCRYPTION_KEY=$(openssl rand -hex 32)
NCH_CORS_ALLOWED_ORIGINS=http://localhost:8080
EOF
docker compose up -d --build
docker compose ps
```

The default deployment keeps SQLite in a persistent volume. Mount verified SSH host keys at `/app/data/known_hosts`. To use the MySQL profile, set `MYSQL_ROOT_PASSWORD`, `MYSQL_PASSWORD`, `NCH_DATABASE_DRIVER=mysql` and `NCH_MYSQL_DSN` in `.env`. Start `docker compose --profile mysql up -d mysql` and wait for it to become ready before starting the app. Example DSN `netconfighub:<password>@tcp(mysql:3306)/netconfighub?charset=utf8mb4&loc=UTC`.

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

## Development

Install Chromium and run the Go tests, vet, lint, frontend build and embedded console tests.

```bash
make web-deps
(cd web && npx playwright install chromium)
make verify
```

`bash test_all_api.sh` and `bash test_api_v2.sh` use the same isolated suite and check for a successful response from each registered route. Tests use a random initial password, temporary SQLite storage and local device simulators. Ports `18080` and `18022` must be free. Vite mode also uses `13100`.

`web/dist` is generated before Go embeds the UI. Go tests can also run before building the UI. For development run `cd web && npm run dev` to proxy API requests to `127.0.0.1:8080`.

## Release

[v0.1.11 release notes](RELEASE_NOTES.md)

## License

This project is licensed under the MIT License. See [LICENSE](LICENSE).
