# NetConfigHub 技术架构与备份流程

适用于 v0.1.11。安装命令和环境变量见 [部署说明](../README.zh-CN.md)。下文中的模块路径对应源码仓库。

## 组件与数据流

应用是一个 Go 进程。它提供控制台和 HTTP API，运行调度器，并可选监听 SFTP。部署时需持久化数据库、Git 仓库、SFTP 暂存文件和密钥。调度器与 Git 写入锁在进程内工作，同一份数据应由一个运行实例管理。

```mermaid
flowchart TD
  UI["React 控制台"] --> API["Gin /api/v1"]
  EXT["外部客户端"] --> TOK["/api/v1/ext"]
  TOK --> SVC["业务服务"]
  API --> SVC
  SVC --> DB[("SQLite 或 MySQL")]
  SVC --> JOB["手动、分组、定时任务"]
  JOB --> COL["SSH / Telnet 采集"]
  NET["设备主动上传"] --> SFTP["SFTP 暂存与归档队列"]
  COL --> ING["配置处理与入库"]
  SFTP --> ING
  ING --> GIT[("本地 Git 配置仓库")]
  ING --> BASE["基线比对与偏差"]
  ING --> DB
  BASE --> DB
  ING --> EVT["告警、通知、Hook 与审计"]
  BASE --> EVT
```

| 模块 | 主要职责 |
| --- | --- |
| `web/src`、`web/embed.go` | React 18、TypeScript、Vite 构建控制台。Go 内嵌静态资源，支持刷新设备详情等深层链接。 |
| `cmd/api`、`internal/config` | 加载配置、初始化数据与管理员、装配服务、管理监听和关闭顺序。 |
| `internal/handler`、`internal/middleware` | Gin 路由、参数校验、管理员会话、API 令牌、登录限流、跨域策略。 |
| `internal/service`、`internal/repository`、`internal/model` | 设备、分组、备份、基线、账号等业务规则。GORM 将状态、任务、偏差与审计等记录写入 SQLite 或 MySQL。 |
| `internal/scheduler`、`internal/collector`、`internal/devicemodel` | 计算到期时间，调度采集并依据厂商和系统选择命令、分页控制和提示符。 |
| `internal/sftpserver`、`internal/service` | 管理设备上传账号、接收配置、恢复待归档文件和执行重试。 |
| `internal/sanitizer`、`internal/gitstore`、`internal/baseline` | 应用脱敏策略、保存版本、生成差异和比对基线。 |
| `internal/notifier`、`internal/hook` | 按配置投递通知和事件。部署前用受控目标验证网络可达性与凭据。 |

管理员登录使用 JWT。默认有效期为 24 小时，退出会撤销本次登录及其刷新产生的会话。管理员改名、改密后，原会话失效。外部程序通过单独创建的 API 令牌访问 `/api/v1/ext` 下的接口。明文令牌仅在创建时返回，请单独保管并设置到期时间。

## 支持哪些设备

| 厂商与系统 | 设备表中的 vendor / model | 拉取协议 | 读取运行配置的命令 |
| --- | --- | --- | --- |
| Cisco IOS | `cisco` / `ios` | SSH、Telnet | `show running-config` |
| 华为 VRP | `huawei` / `vrp` | SSH、Telnet | `display current-configuration` |
| H3C Comware | `h3c` / `comware` | SSH、Telnet | `display current-configuration` |
| 锐捷 RG-OS | `ruijie` / `rg-os` | SSH、Telnet | `show running-config` |

四种组合均可选择设备主动上传。拉取测试使用本机 SSH 和 Telnet 模拟设备，上传测试使用实际 SFTP 客户端和本机服务。具体硬件、固件、权限、分页、编码和上传客户端行为仍需现场验证。优先使用 SSH，Telnet 会明文传输凭据和配置。

CSV 依次使用 `name,ip,vendor,model,protocol,port,username,password,group_name`。可再带 `collection_mode,backup_interval,enabled`。导出文件的密码列留空，重新导入拉取设备前需补充凭据。

## 一次备份如何完成

### 平台拉取

1. 为设备选择 `pull`。对 SSH 设备，先通过可信渠道核实主机密钥，再将服务账号可读的 known_hosts 文件路径配置到 `NCH_SSH_KNOWN_HOSTS`。非标准端口需匹配对应端口条目。
2. 手动、分组和定时操作共用调度队列。默认 10 个工作线程，同一设备避免重复执行。执行前重新确认设备状态和采集方式。
3. 采集器登录、关闭分页、读取运行配置并检查输出。登录失败、超时、命令报错和截断输出不会记作成功。主机密钥校验或凭据解密错误需先修正配置，避免无效重试。
4. 可重试故障在原任务上记录下次尝试时间。默认 `max_retries: 3` 表示含首次在内最多尝试三次，间隔 `30s`，单次任务超时 `5m`。重启后恢复待处理状态，已停用或切换为主动上传的设备不会继续被自动拉取。

### 设备主动上传

1. SFTP 默认关闭。启用后默认端口为 2022，设备模式选 `sftp_push`，为设备创建专属上传账号，并在设备端校验服务器主机密钥指纹。`GET /api/v1/sftp/status` 可检查配置与监听状态。
2. 向 `/upload/running-config.txt` 写入配置。默认单文件上限 10 MiB，最多 16 条连接，空闲超时 60 秒，会话最长 10 分钟。设备不参与拉取调度。
3. `received` 表示文件已收到。归档线程读取暂存文件，成功入库后置为 `archived`。失败记录可重试，服务重启可恢复待处理记录。已被更新上传取代的旧文件不会回写为最新配置。

### 共用归档流程

- 依据脱敏设置处理配置，写入 Git 并记录内容 SHA-256 和提交版本。相同内容复用已有版本，写入失败不能计作成功。查看历史任务时按其保存的版本读取。旧任务可按内容哈希查找。
- 初始路径通常为 `<厂商>/<设备名>/running-config.txt`。改名或更正厂商保留原归档路径。复用旧设备名称时，平台为新设备分配独立路径。
- 优先比对设备基线，缺少时回退到分组基线。按结果更新偏差、告警、设备状态和任务，执行相应 Hook 并记录审计。数据库与 Git 是两个独立存储，备份与恢复时要保持一致。
- 启用 `git.git_crypt_enabled` 时，需安装 `git-crypt` 并在 `git.git_crypt_key_file` 指定对称密钥。建议使用仓库外的绝对路径，只允许服务账号读取。签名可单独配置 `git.gpg_sign_key`。仓库保护范围只包括配置文件，数据库、暂存目录、日志和备份副本仍需单独保护。

## 时间与统计口径

| 场景 | 规则 |
| --- | --- |
| 计划备份 | 设备间隔优先，留空继承系统默认值 `1h`。接受 `30m`、`1h30m` 等时长，最短 1 秒，最长 16 个字符。首次按创建时刻计算，之后按最近备份时刻加间隔。修改间隔后重新计算到期时间。 |
| 重试与超时 | 拉取和 SFTP 归档保存 `retry_at`。等待时长按时间间隔计算，重启不会重新开始整段等待。 |
| 日期显示 | API 时间戳携带时区信息，控制台按浏览器本地时区显示。缺失、零值和无效时间显示为 `-`。设置令牌到期时间时校验本地日期和夏令时跳变，到期瞬间即失效。 |
| 仪表盘 | `GET /api/v1/backups/summary?time_zone=Asia%2FShanghai` 返回含今天的 30 个本地日历日，省略时区默认 UTC。趋势取最近 7 日，成功率取 30 日。按完成时间归属，旧记录缺失时使用创建时间。超时计入失败，未完成、跳过、取消和未来记录不计入。 |
| 历史清理 | 启动及服务器当地每日零点执行。默认保留 30 天，并为每台设备额外保护最近 200 条成功及 50 条其他终态记录。活动任务和仍被引用的记录受保护。设 `scheduler.history_retention_days: 0` 可关闭清理。此策略不会改写 Git 历史。 |

MySQL 建议沿用部署时的时间解释方式。新部署可显式指定 `loc=UTC`，应用自动启用驱动的时间解析。已有库的 `DATETIME` 不含时区，切换 `loc` 前要核对历史记录与实际时刻。校准服务器时钟，尤其要避免令牌提前过期或调度偏移。

## 从 v0.1.10 升级

1. 停止写入，备份数据库、完整 Git 仓库（含 `.git`）、SFTP 暂存目录及主机密钥、环境配置和原凭据加密密钥。保留旧二进制，先在隔离副本演练。SQLite 可用备份 API 或 `.backup` 获取一致副本。
2. 核对历史保留配置。如果必须完整保留旧任务，在首次启动前将 `scheduler.history_retention_days` 设为 `0`。原 `NCH_ENCRYPTION_KEY` 必须保持不变。
3. 默认启动时自动迁移。使用 `NCH_AUTO_MIGRATE=false` 的部署请先依据 `internal/model` 完成以下变更并验证，再启动新版。

| 位置 | 变更 |
| --- | --- |
| `admins`、`revoked_sessions` | 增加非空 `session_version`，默认 0。新增撤销表，字符串主键 `id` 长度 64，`expires_at` 存放 Unix 秒并建索引。 |
| `devices` | 增加 `config_vendor` 和 `config_device`，长度分别为 32 和 128。旧记录留空时沿用原路径。 |
| `backup_tasks` | 增加同样的两个归档路径字段、长度 40 的 `git_revision` 和可空时间 `retry_at`。为 `retry_at`、`finished_at` 建索引。 |
| `sftp_uploads`、`hooks` | 上传表增加可空 `retry_at` 及索引。`hooks.enabled` 改为非空并去掉自动启用默认值，先核对历史空值。 |

4. **曾启用 git-crypt 的部署请特别检查旧仓库。** 旧版本可能将明文配置写入工作目录和 Git 历史。升级后，下次成功归档会为该设备写入加密版本，即使内容未变。旧提交、旧克隆和已分发的副本不会自动清除。请限制访问，评估暴露范围，必要时轮换相关凭据，并单独安排历史治理。
5. 启动后检查 `/api/v1/health`、管理员登录、设备与历史任务数量、旧版本读取、计划时间、SFTP 状态和一次受控备份。若回滚，先停止新版，再恢复同一时间点的数据库、仓库、暂存文件和密钥，使用原二进制启动。

## 复测方法

- `go test -race -count=1 ./...` 和 `go vet ./...` 检查后端。安装 `git-crypt` 后可运行依赖它的可选回归用例。
- `make verify` 执行 Go 检查、前端静态检查、构建及浏览器测试。首次需按 [开发和测试](../README.zh-CN.md#开发和测试) 安装 Chromium。
- `./test_all_api.sh` 使用临时数据库和端口，核对实际 HTTP 成功响应是否覆盖全部已注册 API，并检查意外的 5xx。`NCH_E2E_SERVER_TZ` 可指定服务器时区。
- 在独立 MySQL 测试实例上将 `NCH_E2E_MYSQL_SOCKET` 设为本机测试套接字路径即可复测。脚本使用本机 root 套接字权限创建随机数据库，退出时删除本次创建的库。请勿指向生产实例。
