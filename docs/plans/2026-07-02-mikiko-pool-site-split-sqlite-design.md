# Mikiko Pool 站点拆分、SQLite 持久化与上游供应商同步设计

> 日期：2026-07-02
> 关联原方案：`docs/plans/2026-06-26-mikiko-pool-design.md`
> 方案性质：对原 Mikiko Pool 初设的产品边界修订与技术补充
> 目标项目：`mikiko-pool/` 独立旁路控制面

## 1. 结论摘要

Mikiko Pool 的系统定位需要从“多 sub2api 站点统一管理”收敛为：

> Mikiko Pool 是服务于唯一一个本地 sub2api 站点的旁路监控与调度控制面。它通过监控本地站点账号池稳定性、成本、余额与上游供应商资源变化，基于预设策略动态调整本地站点账号池，确保中转站服务可用、成本可控、异常可追溯。

因此，本次设计对原方案做三项关键修订：

1. **本地站点唯一化**
   整个平台只监控和调度一个本地站点。本地站点使用站点地址和管理员令牌访问 Admin API。所有页面右上角不再需要全局站点切换器。

2. **上游站点供应商化**
   上游站点不是调度目标，而是给本地站点提供 API 服务的供应商。Mikiko Pool 使用上游用户侧账号登录上游站点，获取余额、充值比例、可选分组、分组倍率、API Key 信息，并支持创建新密钥、调整历史密钥分组等快捷操作。

3. **后端 SQLite 持久化**
   所有业务数据、站点配置、上游账号凭据、token、同步快照、策略、事件和告警都必须由后端保存到 SQLite。前端浏览器缓存只保留 UI 偏好或短期登录态，不保存站点业务配置。

## 2. 与原设计的关系

原方案 `2026-06-26-mikiko-pool-design.md` 中关于“独立旁路控制面、不嵌入 sub2api 请求热路径、不修改 sub2api 自身”的原则继续保留。

需要修订的部分是站点模型：

| 原设计表达 | 本次修订 |
| --- | --- |
| 支持多个 sub2api 站点或上游站点统一管理 | 只允许一个本地站点；上游站点允许多个，但它们是供应商资源源，不是调度目标 |
| 站点统一使用 Site 模型和 role 区分 | 拆成 LocalSite 与 UpstreamSite 两种模型 |
| 本站/上游都偏 Admin API 语义 | 本地站点用 Admin API；上游站点用用户侧登录 token |
| UI 全局站点切换 | 删除全局站点切换，所有核心页面默认围绕唯一本地站点 |

原方案中的账号健康、被动日志优先、低频探针、成本优先、稳定优先、事件告警、可回滚 actuator 等能力仍然成立。

## 3. 产品定位

### 3.1 本地站点

本地站点是 Mikiko Pool 需要保障稳定运行的唯一 sub2api 实例。

本地站点用途：

1. 同步本地账号池、分组、模型、优先级、调度状态。
2. 同步本地使用记录和 Ops 错误记录，用于被动稳定性评分。
3. 接受 Mikiko Pool actuator 回写，例如调整优先级、临时不可调度、恢复账号、同步密钥。
4. 承载最终对外用户流量。

本地站点认证方式：

```http
X-API-Key: <local_admin_token>
```

兼容性说明：

- 当前 sub2api admin 适配器已有 `Authorization: Bearer <token>` 与 `X-API-Key: <token>` 双头兼容。后续本地站点语义以 `X-API-Key` 为主。
- 管理员令牌只保存在 Mikiko Pool 后端 SQLite，列表接口只返回“是否已配置”。

### 3.2 上游站点

上游站点是本地站点的 API 服务供应商。运营方会在上游 sub2api 平台注册用户、充值余额、创建 API Key，再将上游 Key 接入本地站点账号池。

上游站点用途：

1. 获取平台充值比例，自动获取失败时允许人工填写。
2. 获取用户余额，支持余额低告警和预计耗尽告警。
3. 获取用户可选分组列表、分组倍率，并计算每个分组成本单价。
4. 获取用户 API Key 列表及每个 Key 关联的分组。
5. 通过 Mikiko Pool 创建上游新 API Key。
6. 通过 Mikiko Pool 修改历史 API Key 的关联分组。
7. 为本地账号成本计算、密钥绑定、成本优先调度提供数据。

上游站点认证方式：

```http
POST /api/v1/auth/login
Content-Type: application/json

{
  "email": "<upstream_user_email>",
  "password": "<upstream_user_password>"
}
```

后续用户态接口请求：

```http
Authorization: Bearer <access_token>
```

## 4. 使用流程

### 4.1 首次接入

```text
1. 登录 Mikiko Pool
2. 配置本地站点
   - 站点地址
   - 管理员令牌
3. 测试本地站点连接
4. 同步本地账号池、分组、使用记录和错误记录
5. 添加一个或多个上游站点
   - 站点地址
   - 用户邮箱
   - 用户密码
   - 充值比例，自动获取失败时人工填写
6. 测试上游登录
7. 同步上游余额、分组、倍率、API Keys
8. 将上游 API Key 绑定或推送到本地账号
9. 配置稳定优先或成本优先策略
10. dry_run 运行调度决策
11. canary 或 auto 应用调度动作
```

### 4.2 日常运维

```text
1. 查看总览
   - 本地账号池健康
   - 当前可调度账号数
   - 异常账号数
   - 上游余额告警
   - 成本变化事件
2. 查看本地账号健康
   - 稳定性分数
   - 被动错误聚类
   - 探针需求
   - 当前优先级和调度状态
3. 查看上游供应商
   - 余额
   - 充值比例
   - 分组倍率
   - 分组成本单价
   - API Key 与分组绑定
4. 查看策略和决策
   - 成本优先或稳定优先
   - dry_run 预览
   - actuator 执行与回滚
5. 查看事件和告警
   - 账号摘除/恢复
   - 上游余额变化
   - 分组倍率变化
   - API Key 变化
   - 上游同步失败
```

## 5. 数据模型

### 5.1 LocalSite

只允许一条记录。

```text
local_sites
  id TEXT PRIMARY KEY
  name TEXT NOT NULL
  base_url TEXT NOT NULL
  admin_token_encrypted TEXT NOT NULL
  status TEXT NOT NULL
  last_connection_test_at DATETIME
  last_sync_at DATETIME
  last_sync_status TEXT
  last_sync_error TEXT
  created_at DATETIME NOT NULL
  updated_at DATETIME NOT NULL
```

约束：

1. `local_sites` 表只能有一条 active 配置。
2. 新建本地站点时，如果已存在则返回冲突错误，前端应引导用户编辑现有配置。
3. 删除本地站点需要二次确认，并清理本地库存、健康、决策、actuator 结果等依赖数据。

### 5.2 UpstreamSite

允许多条记录。

```text
upstream_sites
  id TEXT PRIMARY KEY
  name TEXT NOT NULL
  base_url TEXT NOT NULL
  username TEXT NOT NULL
  password_encrypted TEXT NOT NULL
  access_token_encrypted TEXT
  refresh_token_encrypted TEXT
  token_expires_at DATETIME
  recharge_ratio_cny_per_usd REAL
  recharge_ratio_source TEXT NOT NULL -- auto/manual/unknown
  sync_enabled BOOLEAN NOT NULL
  sync_interval_seconds INTEGER NOT NULL
  balance_low_threshold REAL
  eta_low_threshold_hours REAL
  notify_group_changes BOOLEAN NOT NULL
  notify_key_changes BOOLEAN NOT NULL
  status TEXT NOT NULL
  last_login_at DATETIME
  last_sync_at DATETIME
  next_sync_at DATETIME
  last_sync_status TEXT
  last_sync_error TEXT
  created_at DATETIME NOT NULL
  updated_at DATETIME NOT NULL
```

默认值建议：

| 字段 | 默认值 |
| --- | --- |
| `sync_enabled` | `true` |
| `sync_interval_seconds` | `600` |
| `balance_low_threshold` | 空，表示不启用余额阈值 |
| `eta_low_threshold_hours` | 空，表示不启用 ETA 阈值 |
| `notify_group_changes` | `true` |
| `notify_key_changes` | `true` |

### 5.3 UpstreamGroup

保存上游用户可选分组、倍率和成本单价。

```text
upstream_groups
  id TEXT PRIMARY KEY
  upstream_site_id TEXT NOT NULL
  remote_group_id TEXT NOT NULL
  name TEXT NOT NULL
  platform TEXT NOT NULL
  rate_multiplier REAL NOT NULL
  recharge_ratio_cny_per_usd REAL
  unit_cost_cny_per_usd REAL
  status TEXT NOT NULL
  first_seen_at DATETIME NOT NULL
  last_seen_at DATETIME NOT NULL
  updated_at DATETIME NOT NULL
```

成本计算：

```text
unit_cost_cny_per_usd = recharge_ratio_cny_per_usd * rate_multiplier
```

示例：

```text
充值比例 = 7.20 CNY/USD
分组倍率 = 0.18
分组成本 = 7.20 * 0.18 = 1.296 CNY/USD
```

### 5.4 UpstreamAPIKey

保存上游用户 API Key 信息。由于历史 Key 通常无法再次 reveal 明文，列表主要保存脱敏信息。

```text
upstream_api_keys
  id TEXT PRIMARY KEY
  upstream_site_id TEXT NOT NULL
  remote_key_id TEXT NOT NULL
  name TEXT NOT NULL
  key_prefix TEXT
  key_suffix TEXT
  key_plaintext_encrypted TEXT
  remote_group_id TEXT
  group_name TEXT
  platform TEXT
  status TEXT NOT NULL
  first_seen_at DATETIME NOT NULL
  last_seen_at DATETIME NOT NULL
  created_at DATETIME
  updated_at DATETIME NOT NULL
```

说明：

1. 新建 Key 时，如果上游接口返回明文，Mikiko Pool 可加密保存明文，用于后续推送到本地站点账号。
2. 历史 Key 若上游不支持 reveal，则只保存前后缀、分组和状态。
3. 更换分组需要调用上游用户态 API；如果上游用户态 API 不支持，则前端展示为不可用动作。

### 5.5 UpstreamBalanceSnapshot

保存余额采样，用于趋势和 ETA。

```text
upstream_balance_snapshots
  id TEXT PRIMARY KEY
  upstream_site_id TEXT NOT NULL
  available_credit REAL NOT NULL
  currency TEXT
  source TEXT NOT NULL -- api/derived/manual
  burn_rate_1h REAL
  burn_rate_6h REAL
  burn_rate_24h REAL
  eta_hours REAL
  captured_at DATETIME NOT NULL
```

### 5.6 Existing Pool Records

以下现有 JSON file store 中的记录需要迁移到 SQLite：

1. inventory records
2. probe records
3. decision plans
4. events
5. actuator runs
6. restore schedules
7. upstream key records
8. upstream key account links
9. cost snapshots
10. balance samples
11. monitoring policies
12. alert channels
13. alert deliveries

迁移时可以先完成 SQLite store 的完整接口实现，再提供一次性 JSON import 工具；如果当前本地数据可以丢弃，import 工具可作为后续增强。

## 6. 后端架构

### 6.1 存储层

新增 SQLite store 替代 FileStore：

```text
backend/internal/storage/sqlitestore.go
backend/internal/storage/sqlite_migrations.go
```

启动参数：

```text
-db data/mikiko-pool.db
```

环境变量：

```text
MIKIKO_POOL_DB=data/mikiko-pool.db
```

兼容策略：

1. 新版本默认使用 SQLite。
2. `-state` JSON 参数标记为 deprecated。
3. 初期可以保留 FileStore 仅供测试或导入，但生产入口使用 SQLite。

### 6.2 站点服务

新增服务层：

```text
backend/internal/site/service.go
```

核心接口：

```go
type SiteService struct {
    store Store
    sealer SecretSealer
}

func (s *SiteService) UpsertLocalSite(ctx context.Context, input LocalSiteInput) (domain.LocalSite, error)
func (s *SiteService) GetLocalSite(ctx context.Context) (domain.LocalSite, bool, error)
func (s *SiteService) CreateUpstreamSite(ctx context.Context, input UpstreamSiteInput) (domain.UpstreamSite, error)
func (s *SiteService) UpdateUpstreamSite(ctx context.Context, id string, input UpstreamSiteInput) (domain.UpstreamSite, error)
func (s *SiteService) DeleteUpstreamSite(ctx context.Context, id string) error
func (s *SiteService) ListUpstreamSites(ctx context.Context) ([]domain.UpstreamSite, error)
```

### 6.3 本地站点 Client

本地站点继续复用现有 `sub2api.Client`，但配置语义改成：

```go
type LocalAdminConfig struct {
    BaseURL string
    APIKey  string
}
```

请求头：

```http
X-API-Key: <api_key>
```

为了兼容当前线上，也可继续附加：

```http
Authorization: Bearer <api_key>
```

但代码命名和 UI 文案统一叫“管理员令牌”或“Admin API Key”。

### 6.4 上游站点 Client

新增用户态 client：

```text
backend/internal/sub2api/user_client.go
```

职责：

1. 登录上游用户账号。
2. 刷新 token。
3. 在 token 失效时自动重试。
4. 获取用户余额。
5. 获取用户 API Keys。
6. 获取用户可选分组和倍率。
7. 尝试获取平台充值比例。
8. 创建上游 API Key。
9. 修改上游 API Key 分组。

Token 管理伪代码：

```go
func (c *UserClient) DoAuthenticated(ctx context.Context, req *http.Request) (*http.Response, error) {
    if c.session.ShouldRefresh(time.Now()) {
        if err := c.refreshOrLogin(ctx); err != nil {
            return nil, err
        }
    }

    attachBearer(req, c.session.AccessToken)
    resp, err := c.http.Do(req)
    if err != nil {
        return nil, err
    }

    if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
        return resp, nil
    }

    drainAndClose(resp.Body)
    if err := c.refreshOrLogin(ctx); err != nil {
        return nil, err
    }

    retryReq := cloneRequest(req)
    attachBearer(retryReq, c.session.AccessToken)
    return c.http.Do(retryReq)
}

func (c *UserClient) refreshOrLogin(ctx context.Context) error {
    if c.session.RefreshToken != "" {
        if err := c.refresh(ctx); err == nil {
            return nil
        }
    }
    return c.login(ctx)
}
```

Token 持久化：

```text
登录/刷新成功
→ 加密 access_token / refresh_token
→ 更新 token_expires_at / last_login_at
→ 更新 upstream_sites
```

### 6.5 上游同步服务

新增服务：

```text
backend/internal/upstreamsync/service.go
```

同步过程：

```mermaid
flowchart TD
    A["开始同步上游站点"] --> B["确保用户 token 可用"]
    B --> C["获取余额"]
    B --> D["获取可选分组和倍率"]
    B --> E["获取 API Keys 与关联分组"]
    B --> F["尝试获取充值比例"]
    F --> G["自动比例可用?"]
    G -->|是| H["保存自动充值比例"]
    G -->|否| I["保留人工比例"]
    C --> J["保存余额快照"]
    D --> K["upsert 分组并计算单价"]
    E --> L["upsert API Keys"]
    H --> M["变化检测"]
    I --> M
    J --> M
    K --> M
    L --> M
    M --> N["生成事件和告警"]
    N --> O["更新 last_sync_at / next_sync_at"]
```

同步内容：

1. 用户余额。
2. 用户 API Keys，包含每个 Key 关联分组。
3. 用户可选分组、分组倍率。
4. 平台充值比例，自动获取失败时保留人工填写值。

### 6.6 上游同步调度器

新增调度器：

```text
backend/internal/scheduler/upstream_sync_scheduler.go
```

配置：

```text
MIKIKO_POOL_UPSTREAM_SYNC_SCHEDULER=true
MIKIKO_POOL_UPSTREAM_SYNC_SCAN_INTERVAL=30s
```

每个上游站点独立配置：

```text
sync_enabled
sync_interval_seconds
next_sync_at
```

调度伪代码：

```go
func (s *UpstreamSyncScheduler) tick(ctx context.Context) {
    dueSites := store.ListDueUpstreamSites(ctx, time.Now())
    for _, site := range dueSites {
        if !s.locker.TryLock("upstream-sync:" + site.ID) {
            continue
        }
        go func(site domain.UpstreamSite) {
            defer s.locker.Unlock("upstream-sync:" + site.ID)

            err := s.syncService.Sync(ctx, site.ID)
            next := calculateNextSyncAt(site.SyncIntervalSeconds, err)
            store.MarkUpstreamSyncFinished(ctx, site.ID, err, next)
        }(site)
    }
}
```

失败退避：

```text
首次失败：next_sync_at = now + sync_interval
连续失败：next_sync_at = now + min(sync_interval * 2^failure_count, 1h)
认证失败：标记 auth_failed，并生成 upstream_auth_failed 事件
认证恢复：生成 upstream_auth_recovered 事件
```

## 7. 变化检测与事件

上游同步不是简单覆盖数据，必须保存快照并生成变化事件。

### 7.1 余额事件

| 事件 | 触发条件 |
| --- | --- |
| `upstream_balance_low` | 余额低于站点阈值 |
| `upstream_balance_eta_low` | ETA 低于站点阈值 |
| `upstream_balance_changed` | 余额变化超过展示阈值，默认只记录事件不告警 |

### 7.2 分组事件

| 事件 | 触发条件 |
| --- | --- |
| `upstream_group_added` | 发现新分组 |
| `upstream_group_removed` | 上次存在、本次不存在 |
| `upstream_group_rate_changed` | 分组倍率变化 |
| `upstream_group_unit_cost_changed` | 充值比例或倍率导致单价变化 |

### 7.3 API Key 事件

| 事件 | 触发条件 |
| --- | --- |
| `upstream_api_key_added` | 发现新 Key |
| `upstream_api_key_removed` | 上次存在、本次不存在 |
| `upstream_api_key_group_changed` | Key 关联分组变化 |
| `upstream_api_key_status_changed` | Key 状态变化 |

### 7.4 同步事件

| 事件 | 触发条件 |
| --- | --- |
| `upstream_sync_failed` | 同步失败 |
| `upstream_sync_recovered` | 从失败恢复为成功 |
| `upstream_auth_failed` | 登录、刷新或重登失败 |
| `upstream_auth_recovered` | 认证恢复 |

### 7.5 告警抑制

复用现有事件和告警通道，增加抑制规则：

1. 同一上游站点同一余额等级 10 分钟内只播报一次。
2. 同一分组倍率变化如果值相同，不重复告警。
3. 同一 API Key 分组变化只记录最新变化，避免同步抖动刷屏。
4. `auth_failed` 到 `auth_recovered` 必须成对可追踪。

## 8. API 设计

### 8.1 本地站点

| Method | Path | 用途 |
| --- | --- | --- |
| `GET` | `/api/local-site` | 获取唯一一本地站点配置 |
| `PUT` | `/api/local-site` | 创建或更新本地站点 |
| `DELETE` | `/api/local-site` | 删除本地站点 |
| `POST` | `/api/local-site/test-connection` | 测试本地站点 Admin API |
| `POST` | `/api/local-site/sync` | 同步本地账号池 |
| `GET` | `/api/local-site/inventory` | 获取本地库存 |
| `GET` | `/api/local-site/health` | 获取本地账号健康 |

### 8.2 上游站点

| Method | Path | 用途 |
| --- | --- | --- |
| `GET` | `/api/upstream-sites` | 上游站点列表 |
| `POST` | `/api/upstream-sites` | 创建上游站点 |
| `PUT` | `/api/upstream-sites/:id` | 编辑上游站点 |
| `DELETE` | `/api/upstream-sites/:id` | 删除上游站点 |
| `POST` | `/api/upstream-sites/:id/test-login` | 测试用户登录 |
| `POST` | `/api/upstream-sites/:id/sync` | 手动同步上游资源 |
| `GET` | `/api/upstream-sites/:id/groups` | 获取上游分组成本 |
| `GET` | `/api/upstream-sites/:id/api-keys` | 获取上游 API Keys |
| `GET` | `/api/upstream-sites/:id/balance` | 获取上游最新余额 |
| `POST` | `/api/upstream-sites/:id/api-keys` | 创建上游 API Key |
| `PUT` | `/api/upstream-sites/:id/api-keys/:key_id/group` | 修改上游 API Key 分组 |

### 8.3 调度与现有接口兼容

现有 `/api/sites/:id/*` 接口需要逐步迁移为本地站点语义：

| 旧接口 | 新接口 |
| --- | --- |
| `/api/sites/:id/health` | `/api/local-site/health` |
| `/api/sites/:id/decisions/run` | `/api/local-site/decisions/run` |
| `/api/sites/:id/actuator/apply` | `/api/local-site/actuator/apply` |
| `/api/sites/:id/events` | `/api/events?scope=local` 或 `/api/local-site/events` |

迁移阶段可以保留旧接口，但前端新页面不再使用全局站点 ID。

## 9. 前端设计

### 9.1 删除全局站点切换

所有页面右上角的站点切换器删除。

替代展示：

```text
本地站点名称 / 状态 / 最近同步时间
```

如果未配置本地站点，首页展示接入引导。

### 9.2 页面结构

建议导航：

```text
总览
本地站点
本地账号池
上游供应商
策略
决策
余额与成本
告警
事件
系统设置
```

### 9.3 本地站点页面

功能：

1. 配置唯一一本地站点。
2. 编辑站点地址和管理员令牌。
3. 测试连接。
4. 同步本地账号池。
5. 展示同步结果和最近错误。

### 9.4 上游供应商页面

功能：

1. 添加多个上游站点。
2. 编辑上游站点地址、用户名、密码、充值比例。
3. 开启或关闭自动同步。
4. 配置同步频率。
5. 配置余额低阈值和 ETA 阈值。
6. 测试登录。
7. 手动同步。
8. 删除站点。
9. 查看余额、分组成本、API Keys。
10. 创建上游 API Key。
11. 修改上游 API Key 分组。

列表列建议：

```text
名称
站点地址
账号
余额
充值比例
分组数
API Key 数
自动同步
最近同步
状态
操作
```

### 9.5 余额与成本页面

聚合展示：

1. 上游余额排行。
2. 即将耗尽上游。
3. 分组成本单价排行。
4. 成本变化事件。
5. 本地账号绑定的上游 Key 成本。

## 10. 安全设计

1. 本地管理员令牌、上游用户密码、access token、refresh token、API Key 明文都必须加密存储。
2. 列表接口不返回敏感明文，只返回是否配置、前缀、后缀、更新时间。
3. 需要 reveal 明文的动作必须单独接口、单独审计。
4. 上游登录失败次数需要限流，避免打爆供应商登录接口。
5. 自动同步应设置最小间隔，建议不低于 60 秒。
6. 对上游 base_url 做 SSRF 防护，不允许内网 IP、localhost、link-local、metadata 地址。
7. 前端不保存站点配置、上游密码、token、Key 明文。

## 11. SQLite 迁移策略

### 11.1 新安装

新安装直接创建 SQLite 数据库：

```text
data/mikiko-pool.db
```

### 11.2 已有 JSON 数据

可选迁移命令：

```bash
mikiko-pool-server migrate-json \
  -state data/mikiko-pool-state.json \
  -db data/mikiko-pool.db
```

迁移规则：

1. 原 `role=local` 或 `role=both` 的第一个站点迁移为 LocalSite。
2. 其他站点若只有 admin token，迁移为 legacy site 并提示人工转换；不自动当成上游用户站点。
3. 原 upstream key、event、policy、actuator 等记录按 site_id 尽量迁移。
4. 无法确定归属的数据保留为 archived records 或输出迁移报告。

## 12. 测试计划

### 12.1 后端单测

1. LocalSite 只能保存一个。
2. LocalSite 列表响应不暴露 admin token。
3. UpstreamSite CRUD 不暴露密码和 token。
4. Upstream user client 登录成功后保存 token。
5. access token 临近过期时优先 refresh。
6. refresh 失败时回退 username/password 登录。
7. 401/403 时只重试一次，避免死循环。
8. 上游同步保存余额快照。
9. 上游同步计算分组单价。
10. 分组倍率变化生成事件。
11. API Key 分组变化生成事件。
12. 余额低于阈值生成告警事件。
13. SQLite store 覆盖现有 Store 接口。

### 12.2 前端测试

1. 页面不再存在全局站点切换器。
2. 本地站点页面只能展示单个配置。
3. 上游站点列表支持新增、编辑、删除。
4. 上游站点表单包含自动同步和同步频率。
5. 上游分组成本展示 `CNY/USD` 单价。
6. 前端不使用 localStorage 保存站点业务配置。

### 12.3 E2E

1. 启动 mock 本地 sub2api Admin API。
2. 启动 mock 上游 sub2api 用户 API。
3. 配置本地站点并同步本地账号池。
4. 配置上游站点并登录。
5. 同步上游余额、分组、API Keys。
6. 修改 mock 上游分组倍率后再次同步，验证事件生成。
7. 修改 mock 上游 API Key 分组后再次同步，验证事件生成。
8. 设置余额阈值，验证余额低告警。

## 13. 分阶段实施

### Phase 1：SQLite 与站点模型

1. 新增 SQLite store。
2. 创建 LocalSite / UpstreamSite domain。
3. 新增本地站点 API。
4. 新增上游站点 CRUD API。
5. 前端站点页面拆成本地站点和上游供应商。
6. 删除全局站点切换器。

### Phase 2：上游用户认证

1. 新增 sub2api 用户态 client。
2. 实现 login / refresh / fallback login。
3. token 加密保存。
4. 上游测试登录。
5. 上游认证失败和恢复事件。

### Phase 3：上游资源同步

1. 同步余额。
2. 同步分组与倍率。
3. 同步 API Keys 与关联分组。
4. 尝试自动获取充值比例。
5. 人工充值比例兜底。
6. 分组成本单价计算。

### Phase 4：定时同步与告警

1. 上游同步调度器。
2. 每站点同步频率配置。
3. 失败退避。
4. 余额阈值告警。
5. 分组变化告警。
6. API Key 变化告警。

### Phase 5：本地成本绑定与调度融合

1. 将上游 API Key 绑定到本地账号。
2. 本地账号成本从绑定上游分组单价继承。
3. 成本快照持久化。
4. 成本优先决策使用最新可用成本。
5. 上游 Key 创建和分组修改结果可直接用于本地账号推送。

## 14. 风险与约束

1. 上游用户态接口是否完整存在，需要以当前 sub2api 前端实际调用为准。若无法获取某字段，必须显示为“需人工配置”或“上游不支持”，不能假装自动同步成功。
2. 历史 API Key 明文通常不可再次获取，只有新建 Key 时才可能保存明文。
3. 上游登录可能启用 2FA、验证码或登录协议确认。第一版仅支持邮箱密码直登；遇到 2FA 返回明确错误，不做绕过。
4. 自动同步频率过高会对上游造成压力，必须有最低间隔和失败退避。
5. SQLite 单机足够初版使用；如果未来多实例部署，需要引入外部锁或迁移到 PostgreSQL。
6. 删除全局站点切换后，所有旧接口和前端状态都要避免隐式依赖 selectedSiteID。

## 15. 最终目标

完成本设计后，Mikiko Pool 的产品心智应从“零散的多站点工具台”变成：

> 一个围绕唯一一本地 sub2api 中转站运行的智能运维控制台。它持续观察本地账号池稳定性和上游供应商成本/余额变化，把供应商资源转换为可解释的账号成本和告警事件，并通过可预览、可回滚的策略动作保障本地站点可用性。
