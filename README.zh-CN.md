# NetConfigHub

中文 | [English](README.md)

NetConfigHub 是面向中小型网络运维团队的网络设备配置备份与管理平台。它包含 Go 后端、内嵌 React + TypeScript 控制台、REST API、手动/定时备份任务、Git 配置版本管理、基线比对、告警、Hook、审计日志和 API Token 访问能力。

## 功能

- 设备新增、编辑、删除、启用/禁用、分组、导入和导出。
- 支持 Cisco IOS、华为 VRP、H3C Comware、锐捷 RG-OS 的 SSH/Telnet 拉取和设备主动 SFTP 上传。
- 手动和定时备份任务，支持重试。
- Git 存储设备配置，提供历史和 Diff API。
- 基线管理和偏差报告。
- 告警、Webhook、失败设备、审计日志和系统配置 API。
- Go 单二进制内嵌 Web UI。
- 默认 SQLite，支持 MySQL 配置。
- 提供 Docker Compose 和 systemd 部署示例。

[技术架构、备份流程、时间口径与升级说明](docs/architecture.zh-CN.md)

## 控制台截图（演示数据）

### 登录页

![NetConfigHub 登录页](docs/images/demo-login.png)

### 运维总览

![NetConfigHub 运维总览](docs/images/demo-dashboard.png)

### 设备管理

![NetConfigHub 设备管理](docs/images/demo-devices.png)

## 快速开始

使用 Go 1.25+、Node.js 22.13+ 和 npm 从源码启动本地实例。

```bash
make build-web
go build -buildvcs=false -o netconfighub ./cmd/api
NCH_SERVER_HOST=127.0.0.1 ./netconfighub
```

打开 [本地控制台](http://127.0.0.1:8080)。首次初始化的用户名默认为 `admin`，可用 `NCH_ADMIN_USERNAME` 和 `NCH_ADMIN_PASSWORD` 指定。开发环境未提供口令时，首次启动会生成随机口令，仅在启动日志打印一次。重启不会重置已有账号。

默认使用 `configs/config.yaml` 和 `./data`。指定 `NCH_CONFIG_PATH` 时该文件必须存在。示例配置仅用于本地开发。请勿在有真实凭据的环境使用示例密钥。

## Linux 单文件部署

**升级前请先备份数据和密钥。** 旧版启用 git-crypt 后仍可能留有明文历史。请先查看[升级指南](docs/architecture.zh-CN.md)，核对历史保留策略、加密和迁移设置。

从 [GitHub Releases](https://github.com/jincaiw/Netconfighub/releases/tag/v0.1.11) 下载 Linux amd64 压缩包和校验文件，或在源码根目录构建。

```bash
make release-bundle VERSION=v0.1.11
cd dist
```
在压缩包所在目录校验并解压。

```bash
sha256sum -c netconfighub-v0.1.11-linux-amd64.tar.gz.sha256
tar -xzf netconfighub-v0.1.11-linux-amd64.tar.gz
cd netconfighub-v0.1.11-linux-amd64
./netconfighub -version
```

生产首次安装时，下面的命令生成独立密钥。请在受保护的主机上保存 `nch.env` 和管理员初始口令。升级已有实例时，沿用原数据目录及原密钥，尤其是 `NCH_ENCRYPTION_KEY`。通过反向代理访问时将允许来源改成实际 HTTPS 地址。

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

生产环境要求管理员初始口令至少 12 字节，JWT 和设备加密密钥各至少 32 字节，并拒绝通配 CORS 来源与跳过 SSH 主机密钥校验。使用 SSH 采集前，设置 `NCH_SSH_KNOWN_HOSTS` 指向经独立核验的设备主机密钥文件。

## systemd 服务

下列命令用于首次安装，使用解压目录附带的服务文件。升级时保留已有配置并替换可执行文件，然后执行 `sudo systemctl restart netconfighub`。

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

从源码根目录运行。首次创建 `.env` 后按部署地址修改允许来源。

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

默认使用持久卷中的 SQLite。SSH 主机密钥文件应挂载到 `/app/data/known_hosts`。若使用 Compose 的 MySQL 服务，在 `.env` 设置 `MYSQL_ROOT_PASSWORD`、`MYSQL_PASSWORD`、`NCH_DATABASE_DRIVER=mysql` 和 `NCH_MYSQL_DSN`，先启动 `docker compose --profile mysql up -d mysql`，等数据库就绪后启动应用。示例 DSN 为 `netconfighub:<密码>@tcp(mysql:3306)/netconfighub?charset=utf8mb4&loc=UTC`。

## SFTP 设备主动上传

部分设备无法通过 SSH/Telnet 被平台拉取，只能自行把配置推送到平台。
NetConfigHub 可以作为这类设备的 SFTP 服务端。

该监听**默认关闭**，启用方式：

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

或使用环境变量：`NCH_SFTP_ENABLED`、`NCH_SFTP_HOST`、`NCH_SFTP_PORT`、
`NCH_SFTP_HOST_KEY_PATH`、`NCH_SFTP_STAGING_DIR`、`NCH_SFTP_MAX_FILE_SIZE`、
`NCH_SFTP_MAX_CONNECTIONS`。

### 配置步骤

1. 启动服务，从日志或 `GET /api/v1/sftp/status` 获取主机密钥指纹。
2. 创建或编辑设备，把 `collection_mode` 设为 `sftp_push`。这类设备不会被
   定时调度、分组备份或手动备份拉取（API 返回 `409`）。
3. 在设备详情页创建上传账号。口令**只显示一次**，服务端仅保存 bcrypt 哈希。
4. 在设备上配置向 `host:2022` 上传配置，写入 `/upload/running-config.txt`。
5. 设备端务必先核对主机密钥指纹。

### 行为说明

- 仅开放 `sftp` 子系统：shell、exec、PTY 与端口转发全部拒绝；下载、删除、
  上传根之外的改名和目录列举同样被拒绝。
- 接收与归档分两阶段：传输完成只是 `received`，只有 Git 写入成功才变为
  `archived` 并更新设备状态、基线比对、告警、Hook 与审计。
- 内容相同不会产生第二个 Git 提交。
- 归档失败会保留暂存文件，可在界面或通过
  `POST /api/v1/sftp-uploads/:id/retry` 重试。
- 尚未针对真实设备型号验证兼容性。上线前请确认具体客户端的写入方式
  （直接写 vs 临时文件重命名）、running/startup 语义与编码。

## 配置

`configs/config.yaml` 中的重要配置：

- `server.host`、`server.port`：HTTP 监听地址。
- `server.jwt_secret`：JWT 签名密钥，生产环境必须替换。
- `server.encryption_key`：设备凭据加密密钥，生产环境必须替换。
- `server.cors.allowed_origins`：允许访问 API 的浏览器来源。生产环境建议使用明确的 HTTPS 来源，不要使用 `*`。
- `database.driver`：`sqlite` 或 `mysql`。
- `database.sqlite_path`：SQLite 数据库路径。
- `database.mysql_dsn`：MySQL DSN。
- `git.repo_path`：保存设备配置的本地 Git 仓库路径。
- `scheduler.*`：备份周期、并发 worker、重试和超时设置。
- `sanitize.*`：采集配置中的敏感信息脱敏规则。
- `notify.*`：Webhook 通知设置。

SSH 主机密钥校验通过环境变量配置（非 YAML 字段）：默认必须设置
`NCH_SSH_KNOWN_HOSTS=<known_hosts 文件路径>` 才能进行 SSH 采集；仅在本地
开发环境可显式设置 `NCH_SSH_ALLOW_INSECURE=true` 跳过校验，生产环境禁止使用。

## 开发和测试

安装 Chromium 后运行单元测试、静态检查、前端构建和嵌入式控制台的端到端测试。

```bash
make web-deps
(cd web && npx playwright install chromium)
make verify
```

`bash test_all_api.sh` 和 `bash test_api_v2.sh` 运行同一套隔离测试并核对所有已注册路由的成功响应。测试使用随机初始口令、临时 SQLite 数据库和本地模拟设备。需要空闲的 `18080`、`18022` 端口，Vite 模式还使用 `13100`。

`web/dist` 由构建生成，Go 编译时内嵌。仅执行 `go test` 无需先构建界面。开发联调可用 `cd web && npm run dev`，默认代理到 `127.0.0.1:8080`。

## 发布

[v0.1.11 发布记录](RELEASE_NOTES.md)

## 许可证

本项目采用 MIT License，详见 [LICENSE](LICENSE)。
