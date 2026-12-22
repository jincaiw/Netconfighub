# Release Notes

## v0.1.11

本版统一使用 React 控制台，修复备份调度、历史版本读取、跨时区统计和设备上传归档问题。

### 主要更新

- 恢复设备详情、配置版本与差异下载、基线偏差、SFTP 账号和归档记录。修复“新增基线”无响应，移除侧栏重复分组标题，调整折叠、移动导航和全局搜索的键盘交互。
- 手动、分组和定时备份共用调度逻辑。设备间隔修改后重新计算到期时间，重试期限持久化，主机密钥和凭据配置错误会给出明确提示。
- 固定历史任务对应的 Git 版本，避免改名、同名设备和重复配置导致历史错读。SFTP 区分接收与归档，支持中断恢复并阻止旧上传覆盖新配置。
- 仪表盘按浏览器时区汇总最近 30 个自然日的成功率及 7 日趋势。修复跨日、夏令时、令牌到期、历史排序与清理边界。
- 完善设备 CSV 导入导出、运行时脱敏、禁用 Hook、通知投递、会话撤销和多标签退出。删除旧 Vue/TDesign 源码和依赖。
- 更新双语安装说明、控制台截图、隔离测试脚本及[技术架构和升级指南](https://github.com/jincaiw/Netconfighub/blob/v0.1.11/docs/architecture.zh-CN.md)。

### 升级前请阅读

- **启用过 git-crypt 的部署请检查历史配置。** 旧版本可能将明文写入工作目录和 Git 提交。新版使用 git-crypt 过滤器处理配置，下一次成功归档会写入受保护版本。过去的提交、克隆和副本仍可能包含明文。请限制访问，评估是否需要轮换凭据并单独处理旧历史。
- 先停止写入，备份数据库、Git 仓库、SFTP 暂存目录、配置及密钥。沿用原 `NCH_ENCRYPTION_KEY`。默认启动自动迁移，关闭自动迁移时请先按指南更新表结构。
- 默认清理超过 30 天且超出每台设备保留条数的未关联终态任务。需完整保留历史时，在首次启动前配置 `scheduler.history_retention_days: 0`。SSH 采集需通过 `NCH_SSH_KNOWN_HOSTS` 指定已核实的主机密钥文件。

### 回归验证

- Go 竞态检测、`go vet`、前端类型检查、构建和 lint 通过。可选 git-crypt 读写和提交签名在独立容器验证。
- Chromium + SQLite 与 Chrome + MySQL 分别通过 39 项端到端用例，两组均覆盖 89 条已注册 API 的成功响应，无意外 5xx。完成 v0.1.10 数据升级演练。
- 使用本机模拟的 Cisco IOS、华为 VRP、H3C Comware、锐捷 RG-OS 终端及本地 SFTP、Webhook、SMTP 测试服务。具体设备型号和生产通知目标仍需现场验证。

### Linux amd64

下载 `netconfighub-v0.1.11-linux-amd64.tar.gz` 及同名 `.sha256` 文件，在同一目录运行以下命令。

```bash
sha256sum -c netconfighub-v0.1.11-linux-amd64.tar.gz.sha256
tar -xzf netconfighub-v0.1.11-linux-amd64.tar.gz
./netconfighub-v0.1.11-linux-amd64/netconfighub -version
```

## v0.1.10

Sidebar border alignment fix.

### Fixes

- The sidebar menu no longer overflows and hides the sidebar's right border. TDesign's
  default menu width (232px) overrode the component's `width: 100%`, so in the 220px
  sidebar it spilled 12px to the right with the same background colour, covering the
  1px border and intruding into the content area. The right edge of the sidebar looked
  misaligned above and below the header. The menu is now forced to the sidebar width.

### Verification

```bash
go vet ./...
go test ./...
cd web && npm run build && npx eslint src --ext .vue,.ts
cd web && npx playwright test
```

Observed results: `go vet` and `go test ./...` pass; the frontend build and lint pass;
Playwright reports 106 passed. A 3x zoomed capture of the sidebar edge confirms the
border line is continuous from the top of the window to the bottom.

### Assets

- `netconfighub-v0.1.10-linux-amd64.tar.gz`
- `netconfighub-v0.1.10-linux-amd64.tar.gz.sha256`


## v0.1.9

Commercial-grade UI/UX polish across the whole console, plus three layout fixes.

### Highlights

- Unified design system on the shadcn-admin neutral palette: semantic chart colours
  (success / failure / in-progress), a shared empty-state component, text row actions,
  and consistent muted text tokens.
- Dashboard: success/failure trend lines, semantic KPI icon tiles, ranking tables
  without the always-empty trend column, 2x2 KPI grid on narrow screens.
- Devices: sectioned two-column add/edit dialog, card list on narrow screens,
  sticky action column, full timestamps.
- Alerts: two-line content cell (title + message), plain-text type, text actions.
- Settings: section title/description beside each card, with container-query stacking.
- Audit logs: Chinese labels for actions and target types.
- Accessibility: an automated contrast audit over 8 routes x light/dark themes went
  from 330 failing text nodes to 0; table headers, description labels, badges, tags and
  tooltips were corrected.

### Fixes

- Settings page no longer squeezes cards at half-screen widths (about 960px): sections
  stack by content width and the token table no longer scrolls horizontally.
- The "backup volume trend" card keeps the standard header padding (its title and date
  picker no longer sit flush in the top-left corner).
- The sidebar logo row keeps its 64px height and its bottom border lines up with the
  header (TDesign menu height:100% used to shrink it to 56px).

### Verification

```bash
go vet ./...
go test ./...
cd web && npm run build && npx eslint src --ext .vue,.ts
cd web && npx playwright test
```

Observed results: `go vet` and `go test ./...` pass; the frontend build and lint pass;
Playwright reports 106 passed on the design branch, and the settings / dashboard /
layout regression specs (25 + 17 + 22) pass after the fixes. The deployed image was
additionally exercised with Computer Use (login, dashboard tabs, device CRUD and
backup trigger, alerts, baselines, audit logs, settings, dark theme, 200% zoom,
logout) with no defects found.

### Assets

- `netconfighub-v0.1.9-linux-amd64.tar.gz`
- `netconfighub-v0.1.9-linux-amd64.tar.gz.sha256`


## v0.1.8

Device credential validation, alert panel consistency, and button/typography fixes.

### Fixes

- Device creation no longer requires a password unconditionally: pull devices need
  either a password or an SSH private key, and SFTP push devices need no pull
  credentials. The UI validates accordingly and surfaces server error messages.
- The alert panel refreshes its list when opened, so the unread badge and the list
  can no longer disagree.
- The alert management time column uses the shared `formatDateTime` formatter, and
  marking read / marking all read / deleting keeps the header badge in sync.
- Primary-colour text/outline buttons are no longer white-on-white in the light
  theme (for example the panel's "全部已读" and "重试").
- Form validation messages are no longer hidden behind the next input row, and the
  stale password hint clears as soon as an SSH key is filled in.
- The device list refreshes by itself after a backup is triggered.

### Verification

```bash
go vet ./...
go test ./...
cd web && npm run build && npx eslint .
cd web && npx playwright test
```

Observed results: `go vet` and `go test ./...` pass (3 new handler tests); the
frontend build and lint pass; Playwright reports 106 passed (6 new regression tests).

### Assets

- `netconfighub-v0.1.8-linux-amd64.tar.gz`
- `netconfighub-v0.1.8-linux-amd64.tar.gz.sha256`

## v0.1.2

Production hardening, UI refinement, and reproducible deployment release.

### Highlights

- Refined the login, dashboard, navigation, desktop, and mobile layouts.
- Split the frontend bundle with on-demand TDesign registration and
  `manualChunks`: the application entry chunk `index-*.js` measured 8,303 bytes
  (8.1 KiB, down from ~1.2 MB), with vendor code isolated into separate
  `tdesign-*.js` (1,024,267 bytes), `echarts-*.js` (511,799 bytes), and
  `vue-vendor-*.js` chunks. The previous "largest chunk ~165 KB" figure was not
  reproducible from the shipped `dist` artifacts and has been corrected.
- Added production startup validation for JWT, encryption, administrator
  password, and CORS settings.
- Added environment-only configuration for single-file and container
  deployments.
- Isolated Playwright and API test ports from local development services.
- Added a non-root, health-checked Docker image and hardened systemd unit.
- Published amd64/arm64 images as `qing1205/netconfighub:0.1.2` and `latest`.
- Added reproducible Linux amd64 release packaging and checksums.
- Added bilingual deployment guides and three current application screenshots.

### Verification

The release is verified with:

```bash
go test ./...
go vet ./...
cd web && npm audit --json
cd web && npm run build
cd web && npx playwright test
bash test_api_v2.sh
make release-bundle VERSION=v0.1.2
```

Observed verification results:

- Go unit/integration tests: passed.
- Go vet: passed.
- npm audit: 48 findings（11 moderate / 37 high），直接依赖 `fixAvailable:false`，需破坏性主版本升级，本任务不升级依赖。
- Frontend production build: passed.
- Playwright e2e tests: 39 passed.
- Comprehensive API smoke test: 83 passed, 0 failed.
- Linux amd64 static binary and Docker runtime smoke checks: passed.

### Assets

- `netconfighub-v0.1.2-linux-amd64.tar.gz`
  - SHA256:
    `7484a5862ea7b2d389e53dfe85e2914aa67ff8ce6bb3529e8eb2ccda272515db`

## v0.1.1

Production-readiness and Linux binary release.

### Highlights

- Added configurable CORS policy via `server.cors.*`.
- Hardened embedded frontend routing with explicit path normalization.
- Rejected path-like device and group names before they can be used in Git
  storage paths.
- Added Git storage path-component validation as a defensive second layer.
- Added first-run admin bootstrap environment variables:
  `NCH_ADMIN_USERNAME` and `NCH_ADMIN_PASSWORD`.
- Updated Docker build images to match current Go/Node toolchain requirements
  and use `CGO_ENABLED=0` for the Go binary.
- Added bilingual documentation: English README by default and
  `README.zh-CN.md` for Chinese.
- Published a direct Linux amd64 binary asset.

### Verification

The release was verified with:

```bash
go test ./...
go vet ./...
cd web && npm audit --package-lock-only --json
cd web && npm run build
cd web && npx playwright test
bash test_api_v2.sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/netconfighub-v0.1.1-linux-amd64 ./cmd/api
```

Observed verification results:

- Go unit/integration tests: passed.
- Go vet: passed.
- npm audit: 48 findings（11 moderate / 37 high），直接依赖 `fixAvailable:false`，需破坏性主版本升级，本任务不升级依赖。
- Frontend production build: passed.
- Playwright e2e tests: 39 passed.
- Comprehensive API smoke test: 83 passed, 0 failed.
- Linux amd64 binary build: passed.

### Assets

- `netconfighub-v0.1.1-linux-amd64.tar.gz`
  - SHA256:
    `89a40e6569d5dfc8356be2f5c50933b49d4b97561dc0872ade69396481275589`

## v0.1.0

Initial NetConfigHub release.

### Highlights

- Go API server with embedded Vue web UI.
- Admin login, JWT auth, and API-token auth.
- Device, group, backup, baseline, deviation, alert, hook, config, failed-device,
  and audit-log APIs.
- Device import/export and password-safe API responses.
- SSH/Telnet collection framework with model-specific commands and sanitization.
- Git-backed configuration storage and diff/history endpoints.
- Scheduler and retry worker flow for backup tasks.
- SQLite default configuration and MySQL configuration support.
- Docker, Docker Compose, and systemd deployment artifacts.
- Playwright e2e suite and comprehensive API smoke script.

### Fixes Included Before Release

- Missing device configuration and version history now return `404` instead of a
  successful empty response.
- Empty group backup requests now return `400`.
- Device create requests accept both current `ip`/`protocol` fields and legacy
  `ip_address`/`conn_protocol` aliases.
- Device list UI renders a stable semantic table and supports arbitrary model
  strings.
- E2E tests use isolated runtime state and a fixed frontend port to avoid stale
  local services.
- Frontend build tooling was upgraded to Vite 8 and `@vitejs/plugin-vue` 6,
  resolving the Vite/esbuild moderate-severity audit findings.

### Verification

The release was verified with:

```bash
go test ./...
go vet ./...
cd web && npm audit --json
cd web && npm run build
go build -o netconfighub-api ./cmd/api
cd web && npx playwright test
bash test_api_v2.sh
```

Observed verification results:

- Go unit/integration tests: passed.
- Go vet: passed.
- npm audit: 48 findings（11 moderate / 37 high），直接依赖 `fixAvailable:false`，需破坏性主版本升级，本任务不升级依赖。
- Frontend production build: passed.
- Backend binary build: passed.
- Playwright e2e tests: 39 passed.
- Comprehensive API smoke test: 83 passed, 0 failed.
- Browser verification: login and device list page rendered correctly.
