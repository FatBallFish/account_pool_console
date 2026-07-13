# Mikiko Pool 智能号池监控调度系统初步方案

> 日期：2026-06-26
> 目标项目：sub2api
> 方案阶段：产品技术初设，不直接进入编码实现
> 设计方向：完全独立的旁路控制面，非嵌入式管理上游账号稳定性、成本、余额与调度动作；不改动 sub2api 自身

## 1. 背景与问题

当前 sub2api 已经具备基础账号调度能力、账号状态字段、临时不可调度、渠道监控、使用记录、Ops 错误日志等能力，但整体仍偏“请求路径内的即时调度”和“按已知错误码做状态处理”。实际使用中的主要问题是：

1. 异常账号无法被稳定摘除
   现有 `RateLimitService.HandleUpstreamError` 对 401、402、403、429、529 以及部分平台特定错误有明确处理，但对未特判的 5xx、超时、异常响应、模型级失败等场景，默认更多是记录 warning 或仅依赖账号自定义错误码。若异常账号仍保持高优先级，会持续被调度，导致整个分组近似不可用。

2. 缺少主动探针和被动异常的闭环
   项目已有 `channel_monitor` 模块，可对渠道/API Key 做主动探测并记录历史，但它主要是“观测渠道健康”，不直接形成账号池的自动摘除、恢复、降级、成本重排动作。

3. 成本与稳定性没有合成调度目标
   当前账号有 `priority`、`rate_multiplier`、`load_factor` 等字段，OpenAI 账号调度器中也有错误率 EWMA、TTFT EWMA、负载等评分，但这类能力集中在服务内部热路径，缺少跨上游、跨站点、跨分组的“成本优先/稳定优先”统一策略。

4. 余额、上游倍率、密钥成本缺少外部化管理
   用户希望管理多个标准 sub2api 上游，读取支付倍率、分组倍率、密钥明文、并发和余额，计算密钥成本，并将低成本高稳定密钥更智能地推送或关联到本地站点账号。

## 2. 当前代码现状

### 2.1 可复用能力

基于当前仓库代码，Mikiko Pool 可以复用以下能力：

| 能力 | 当前位置 | 可复用方式 |
| --- | --- | --- |
| 账号列表与状态 | `GET /api/v1/admin/accounts`，`backend/internal/handler/admin/account_handler.go` | 拉取账号、平台、类型、分组、优先级、状态、临时不可调度信息 |
| 账号更新 | `PUT /api/v1/admin/accounts/:id`，`POST /api/v1/admin/accounts/bulk-update` | 回写 `priority`、`status`、`schedulable`、`credentials`、`group_ids` 等 |
| 临时不可调度 | `GET/DELETE /api/v1/admin/accounts/:id/temp-unschedulable`，账号字段 `temp_unschedulable_until/reason` | 仅读取和清理已有临时不可调度状态；不会要求 sub2api 新增“设置临时不可调度”接口 |
| 恢复/清状态 | `POST /api/v1/admin/accounts/:id/recover-state`、`clear-error`、`clear-rate-limit` | 自动恢复后清理错误、限流和运行时阻断 |
| 账号测试 | `POST /api/v1/admin/accounts/:id/test` | 可作为主动探针的初期复用接口，但更推荐 Mikiko Pool 自己发标准模型请求 |
| 可用模型 | `GET /api/v1/admin/accounts/:id/models`、分组 `models_list_config` | 作为探测模型列表和账号能力展示来源 |
| 使用记录 | `GET /api/v1/admin/usage`、`GET /api/v1/admin/usage/stats` | 获取账号、分组、模型维度的成功请求成本、耗时、TTFT |
| Ops 错误日志 | `GET /api/v1/admin/ops/errors` | 被动异常聚类，支持 account_id、group_id、status_codes、platform、model、时间范围 |
| 渠道监控 | `backend/internal/service/channel_monitor_*` | 借鉴探针调度、抖动、历史记录、SSRFSafe HTTP Client、provider adapter 设计 |
| CRS 同步 | `backend/internal/service/crs_sync_service.go` | 借鉴“外部站点连接、导出账号、同步本地账号”的 connector 设计 |

### 2.2 当前调度相关逻辑

1. `Account.IsSchedulable()` 是核心准入判断
   账号会因为 `status != active`、`schedulable=false`、过期、rate limit、overload、temp unschedulable、quota exceeded 等被排除。

2. OpenAI 有较智能的内部调度
   `OpenAIAccountScheduler.Select` 中已有 sticky、load balance、priority、load、queue、error rate、TTFT、reset 等评分，但这是内嵌在 OpenAI 请求路径里的实现，不适合直接扩展为独立跨站点系统。

3. 普通调度仍以优先级、负载、LRU、模型/分组过滤为主
   `GatewayService.SelectAccountWithLoadAwareness` 主要围绕 priority、load、LRU、quota/window/RPM、group/account 关系等做选择。

4. 错误处理偏规则式
   `RateLimitService.HandleUpstreamError` 对部分错误有硬编码和自定义错误码规则，但“未特判错误码持续失败”的问题仍存在。

### 2.3 当前短板

1. 没有稳定性得分的持久化、解释和趋势。
2. 没有“主动探针 + 被动异常 + 自动摘除 + 恢复探针 + 回写动作”的闭环。
3. 没有跨分组的账号成本计算和优先级重排。
4. 没有账号级、账号-分组级的独立健康视角。
5. 没有上游站点密钥、倍率、余额的统一资产管理。

## 3. 业界做法与启发

可参考三类成熟实践：

1. Envoy Outlier Detection
   Envoy 将 outlier detection 定义为被动健康检查，可基于连续 5xx、gateway failure、local origin failure、success rate、failure percentage、latency 等维度判断离群 host，并将 host 从健康负载均衡集合中临时摘除。它还强调主动健康检查可与被动离群检测一起使用，并通过 ejection time、max ejection percent、恢复检查等机制避免抖动。参考：https://www.envoyproxy.io/docs/envoy/latest/intro/arch_overview/upstream/outlier

2. Kubernetes Probes
   Kubernetes 将 liveness、readiness、startup probes 拆分为不同语义：是否存活、是否可接流量、是否已启动。Mikiko Pool 也应拆分“账号可登录”“模型可调用”“账号可接生产流量”。参考：https://kubernetes.io/docs/concepts/workloads/pods/probes/

3. 负载均衡健康检查
   AWS ELB target health check 等负载均衡系统通常提供检查间隔、超时、健康阈值、不健康阈值和目标状态流转。Mikiko Pool 的探针检测时间、失败次数阈值、恢复次数阈值可以沿用这类模型。参考：https://docs.aws.amazon.com/elasticloadbalancing/latest/application/target-group-health-checks.html

本方案的核心原则是：不要把所有错误立即等同于禁用账号，而是用状态机、阈值、冷却、恢复探针和操作审计形成可解释、可回滚的自动控制面。

## 4. 目标与非目标

### 4.1 目标

1. 独立部署 Mikiko Pool，不嵌入 sub2api 请求热路径。
2. 支持多个 sub2api 站点或上游站点统一管理。
3. 对账号进行稳定性监控、成本监控、余额监控。
4. 支持“成本优先”和“稳定优先”两种调度策略。
5. 支持全局策略和账号单独策略。
6. 支持主动探针、使用记录聚类、Ops 错误聚类。
7. 支持失败后自动调低优先级、临时摘除、禁用；临时摘除只能通过现有账号更新能力模拟，不要求 sub2api 新增专用接口。
8. 支持恢复后清理账号错误、重新启用、恢复优先级。
9. 支持告警事件和操作审计。
10. 支持上游管理、密钥成本计算、分组密钥创建与同步。

### 4.2 非目标

1. 不改写 sub2api 请求热路径调度器。
2. 初版不替代 sub2api 管理后台的全部账号管理能力。
3. 初版不做任意第三方非标准网关适配，只适配标准 sub2api 站点。
4. 不做“请求级实时最优路由”，只通过既有 admin 能力回写 priority/status/schedulable 等运维状态近似影响调度。
5. 初版不直接触碰用户端计费逻辑，只读取使用记录与余额信息做监控和决策。
6. 不为 sub2api 增加外部调度快照、外部调度权重、热路径快照读取等新能力。
7. 不修改 sub2api 后端、老前端、新前端、数据库结构或部署脚本；Mikiko Pool 只作为独立项目存在。

## 5. 方案选型

### 5.1 方案 A：嵌入 sub2api 调度器

将稳定性评分、成本排序、探针结果直接写入 sub2api 调度器，使每次请求都实时读取最优账号。

优点：

1. 调度最实时。
2. 可以做到请求级成本/稳定性决策。
3. 对外部系统依赖少。

缺点：

1. 改动请求热路径，风险最高。
2. 需要兼容 OpenAI、Claude、Gemini、Antigravity 等多平台调度细节。
3. 独立部署和多站点统一管理较难。
4. 失败逻辑如果写错会直接影响生产请求。

结论：不推荐作为初版。

### 5.2 方案 B：Mikiko Pool 旁路控制面

Mikiko Pool 独立运行，通过 sub2api admin API 拉取账号、分组、使用记录、Ops 错误、支付倍率、密钥等信息。在自身数据库中计算得分、成本和动作，再通过 admin API 回写账号优先级、临时不可调度、状态、密钥同步等。

优点：

1. 不侵入请求热路径，风险可控。
2. 可以跨站点、跨上游统一管理。
3. 可先 shadow mode 只计算不执行，方便验证。
4. 失败时可以一键关闭自动动作，sub2api 原调度继续工作。
5. 与用户“非嵌入式”目标一致。

约束：

1. 调度不是请求级实时，只能周期性回写优先级和状态。
2. Mikiko Pool 必须适配现有 admin API；现有 API 不足时，只能人工录入、跳过该能力或仅生成建议，不直连 sub2api 数据库，也不要求 sub2api 增补接口。
3. priority 是粗粒度控制，不能表达复杂权重。

结论：推荐采用，并作为本次方案的唯一落地路径。

### 5.3 推荐路径

推荐采用单一路径：Mikiko Pool 完全独立部署，通过现有 sub2api admin API 完成监控、评分、告警和运维动作。它不会要求 sub2api 配合新增调度协议、外部调度快照接口、外部权重接口或任何数据库字段。

注意：`account_group` 在本文中仅作为 Mikiko Pool 内部分析和展示维度，用于避免误判多分组账号；它不会被写入 sub2api 热路径，也不会要求 sub2api 读取外部权重。

### 5.4 独立性硬边界

本次 Mikiko Pool 的设计必须遵守以下硬边界：

1. 不在 sub2api 中新增任何接口，包括但不限于 `/api/v1/admin/pool/*`、外部调度快照接口、外部调度权重接口、账号健康回调接口。
2. 不修改 sub2api 请求热路径，不让 sub2api 在请求处理中读取 Mikiko Pool 数据。
3. 不修改 sub2api 数据库表结构，不新增字段来承载 Mikiko Pool 的计算结果。
4. 不修改 sub2api 前端页面、管理后台页面或部署脚本。
5. Mikiko Pool 可调用 sub2api 已存在的 admin API 做资产同步、统计读取和允许范围内的账号运维回写。
6. 如果某项能力在现有 admin API 中不存在，Mikiko Pool 只能采用以下降级方式：人工录入、跳过该动作、仅生成建议，不要求 sub2api 配合开发，也不通过直连 sub2api 数据库绕过接口边界。
7. 所有 Mikiko Pool 自身状态、评分、策略、探针结果、事件、审计和成本快照都只保存在 Mikiko Pool 自己的数据库中。

## 6. 总体架构

```mermaid
flowchart LR
    subgraph MP["Mikiko Pool"]
        UI["Admin Console"]
        API["Pool API"]
        INV["Inventory Sync"]
        PROBE["Probe Engine"]
        PASSIVE["Passive Error Cluster"]
        SCORE["Stability Scoring Engine"]
        COST["Cost Engine"]
        DECIDE["Decision Engine"]
        ACT["Actuator"]
        BAL["Balance Monitor"]
        ALERT["Event & Alert Center"]
        DB[("Mikiko Pool PostgreSQL")]
        CACHE[("Redis Queue / Locks")]
    end

    subgraph LOCAL["本站 sub2api"]
        LAPI["Admin API"]
        LUSAGE["Usage Logs"]
        LOPS["Ops Error Logs"]
        LACC["Accounts / Groups / Keys"]
    end

    subgraph UP["上游 sub2api 站点"]
        UAPI["Admin API"]
        UKEY["API Keys"]
        UGROUP["Groups / Rate"]
        UBAL["Balance / Payment Ratio"]
    end

    UI --> API
    API --> DB
    INV --> LAPI
    INV --> UAPI
    PROBE --> LAPI
    PROBE --> UP
    PASSIVE --> LOPS
    PASSIVE --> LUSAGE
    COST --> UGROUP
    COST --> UBAL
    SCORE --> DB
    DECIDE --> DB
    DECIDE --> ACT
    ACT --> LAPI
    BAL --> UAPI
    ALERT --> DB
    CACHE --> PROBE
    CACHE --> DECIDE
```

核心链路：

1. Inventory Sync 周期拉取本地站点和上游站点资产。
2. Probe Engine 对账号/密钥/模型执行主动探针。
3. Passive Error Cluster 从 Ops 错误日志和使用记录识别异常。
4. Cost Engine 根据上游充值倍率、分组倍率、密钥关联关系计算成本。
5. Stability Scoring Engine 产出账号稳定性得分。
6. Decision Engine 根据策略输出建议动作。
7. Actuator 按模式执行动作：shadow、dry-run、canary、auto。
8. Event & Alert Center 记录并播报告警、操作和恢复事件。

## 7. 核心概念

### 7.1 站点 Site

一个标准 sub2api 实例，可以是：

1. 本站：需要被 Mikiko Pool 调度控制的站点。
2. 上游：提供账号、分组、倍率、密钥、余额来源的站点。

关键字段：

| 字段 | 说明 |
| --- | --- |
| `site_id` | Mikiko Pool 内部 ID |
| `name` | 站点名称 |
| `base_url` | 站点 URL |
| `admin_token_encrypted` | 加密存储的 admin token |
| `role` | local/upstream/both |
| `status` | active/inactive/error |
| `last_sync_at` | 最近同步时间 |

### 7.2 账号 Account Mirror

Mikiko Pool 内对 sub2api 账号的镜像，不替代 sub2api 真实账号。

关键字段：

| 字段 | 说明 |
| --- | --- |
| `site_id` | 来源站点 |
| `remote_account_id` | sub2api 账号 ID |
| `name/platform/type/status` | 账号基础字段 |
| `priority` | 当前优先级 |
| `schedulable` | 是否可调度 |
| `group_ids` | 所属分组 |
| `available_models` | 可用模型列表 |
| `hosted_state` | 平台托管状态 |
| `linked_upstream_key_id` | 关联的上游密钥 |
| `stability_score` | 当前稳定性得分 |
| `cost_cny_per_usd` | 成本，单位 元/刀 |
| `health_state` | healthy/suspect/degraded/ejected/disabled/recovering/manual_paused |

### 7.3 账号-分组健康 Account Group Health

建议从初版就建模，哪怕 V1 动作先账号级执行。

原因：一个账号可属于多个分组，而用户请求的分组倍率、模型路由、可用模型和实际错误可能只影响某个分组。如果只做账号级评分，可能因为 A 分组异常而误伤 B 分组。

关键字段：

| 字段 | 说明 |
| --- | --- |
| `account_id` | Mikiko Pool 账号镜像 ID |
| `group_id` | Mikiko Pool 分组镜像 ID |
| `score` | 该账号在该分组的稳定性得分 |
| `cost_cny_per_usd` | 该账号在该分组的成本 |
| `recent_error_count` | 最近窗口错误数 |
| `recent_success_count` | 最近窗口成功数 |
| `probe_success_rate` | 探针成功率 |
| `last_ejected_at` | 最近摘除时间 |

### 7.4 上游密钥 Upstream Key

表示从某个上游 sub2api 站点创建或读取的 API Key，可关联到本站多个账号。

| 字段 | 说明 |
| --- | --- |
| `upstream_site_id` | 上游站点 |
| `remote_key_id` | 上游 key ID |
| `key_plain_encrypted` | 加密存储的明文 key |
| `group_id` | 上游 key 所属分组 |
| `group_rate_multiplier` | 上游分组倍率 |
| `recharge_ratio_cny_per_usdt` | 人民币对 USDT/美元充值倍率 |
| `cost_cny_per_usd` | `recharge_ratio_cny_per_usdt * group_rate_multiplier` |
| `concurrency_limit` | 可用并发 |
| `linked_account_count` | 关联到本站账号数量 |

## 8. 稳定性监控设计

### 8.1 监控数据来源

监控数据源按“真实流量优先、主动探针兜底”的原则使用，核心目标是尽可能减少 Token 损耗。

1. 成功请求统计
   从 `usage_logs` 拉取成功请求，按账号、分组、模型统计请求数、平均延迟、P95 延迟、TTFT、成本。只要账号近期持续有真实请求，这部分数据就是最优先的健康依据。

2. 被动错误聚类
   从 `ops_error_logs` 拉取错误事件，按 `account_id + group_id + requested_model/upstream_model + status_code + window` 聚类。例如 X 秒内指定错误码超过 M 次。

3. 账号状态快照
   读取 sub2api 账号字段：`status`、`schedulable`、`rate_limited_at`、`rate_limit_reset_at`、`overload_until`、`temp_unschedulable_until`、`temp_unschedulable_reason`。

4. 主动探针
   Mikiko Pool 用账号或密钥模拟真实请求。优点是可主动发现空闲账号不可用，缺点是消耗 Token。因此主动探针不应作为默认高频主路径，而应作为以下场景的兜底：
   - 账号长时间没有真实使用记录，无法从 usage/ops 判断健康；
   - 账号进入 `suspect/degraded/ejected/recovering` 后，需要确认失败或恢复；
   - 管理员手动触发检测；
   - 新账号入池前的准入检测；
   - 平台/模型能力发生变化后的一次性校验。

### 8.2 平台分组与探针适配器

监控账号列表需要支持按平台类型分组展示和分组探测。原因是 OpenAI、Anthropic/Claude、Gemini、Antigravity、OpenAI-compatible 等平台的鉴权头、请求路径、请求体、响应结构、流式事件格式、错误结构都不一样，不能用同一套探针请求硬套。

建议 Mikiko Pool 内部抽象 `PlatformProbeAdapter`：

```pseudo
interface PlatformProbeAdapter:
    platform() string
    pickProbeModels(account, policy) []Model
    buildProbeRequest(account, model, policy) HTTPRequest
    parseProbeResponse(response) ProbeResult
    classifyError(status_code, body, headers) ProbeErrorClass
    supportsTTFT() bool
```

初版适配器建议：

| 平台 | 探针方式 | 成功判断 | 备注 |
| --- | --- | --- | --- |
| `openai` | `/v1/chat/completions` 或 `/v1/responses` | HTTP 2xx 且响应文本非空/挑战答案匹配 | 需区分 Responses API 和 Chat Completions |
| `anthropic` / `claude` | `/v1/messages` | HTTP 2xx 且 `content[0].text` 非空/挑战答案匹配 | 需要 `anthropic-version` 等 header |
| `gemini` | `/v1beta/models/{model}:generateContent` | HTTP 2xx 且 candidates 文本非空 | API Key 可放 header，避免日志泄露 query key |
| `antigravity` | 兼容其后端实际协议 | HTTP 2xx 且响应语义可解析 | 可复用项目内已有 antigravity adapter 思路 |
| `openai_compatible` | `/v1/chat/completions` | HTTP 2xx 且 choices 文本非空 | base_url 可能来自上游配置或手填 |

控制台账号列表应支持：

1. 按平台类型分组展示账号池。
2. 每个平台组展示账号数量、可调度账号数、异常账号数、平均稳定性、平均成本。
3. 对单个平台组执行批量探针。
4. 对某个平台组配置默认探针模型、探针协议、失败错误码。
5. 对平台组内账号使用同一个 adapter，但允许账号策略覆盖模型列表和 endpoint。

### 8.3 低 Token 损耗检测策略

探针分两类：

1. 轻探针
   用最低成本 prompt 请求一个短文本，只在缺少真实流量、入池准入、恢复确认或人工触发时执行。

2. 能力探针
   对策略配置的模型列表逐个探测，适合新账号入池、模型配置变更、长期空闲账号巡检、恢复前确认。

推荐检测决策顺序：

```pseudo
function decideHealthSignals(account, policy, now):
    recent_success = fetchUsageStats(account, policy.passive_window)
    recent_errors = fetchOpsErrors(account, policy.passive_window)

    if recent_success.total + recent_errors.total >= policy.min_passive_samples:
        return evaluateByPassiveTraffic(recent_success, recent_errors, policy)

    if account.health_state in ["suspect", "degraded", "ejected", "recovering"]:
        return runProbe(account, policy, reason="confirm_state_or_recovery")

    if now - account.last_seen_success_at > policy.idle_probe_after_seconds:
        return runProbe(account, policy, reason="idle_account_fallback")

    return keepPreviousScoreWithDecay(account)
```

这套逻辑的含义是：

1. 有真实流量时，优先看真实成功记录、错误记录、耗时和 TTFT，不额外消耗 Token。
2. 流量样本不足时，不立即探针，而是沿用历史得分并做轻微时间衰减。
3. 账号长时间无日志时，再做低频轻探针，避免长期空闲账号失真。
4. 账号要恢复时必须探针确认，因为错误消失不代表账号恢复，可能只是没流量。
5. 探针失败后可进入更密集的短期恢复探测，但要设置上限。

建议默认配置：

| 项 | 默认值 |
| --- | --- |
| 被动判断窗口 | 60 到 300 秒 |
| 最小被动样本数 | 10 |
| 空闲账号探针阈值 | 30 到 60 分钟无成功/失败日志 |
| 空闲账号探针间隔 | 30 到 60 分钟 |
| 异常恢复探针间隔 | 60 到 180 秒 |
| 抖动 | 0 到 20 秒 |
| 单账号并发 | 1 |
| 请求超时 | 10 秒 |
| 首 Token 超时 | 10 秒 |
| 默认探测模型 | 账号或分组第一个可用低成本模型 |
| 最大每轮模型数 | 3 |
| 失败错误码 | 401, 402, 403, 408, 409, 429, 500, 502, 503, 504, 529 |

探针请求伪代码：

```pseudo
function runProbe(account, policy, reason):
    adapter = platformProbeAdapter(account.platform)
    models = adapter.pickProbeModels(account, policy)
    results = []

    for model in models.limit(policy.max_models_per_round):
        start = now()
        request = adapter.buildProbeRequest(account, model, policy)
        response = httpClient.do(request, timeout=policy.timeout_ms)
        latency = now() - start
        ttft = response.first_token_ms

        result = adapter.parseProbeResponse(response)
        result = classifyProbeResult(result, latency, ttft, policy)
        result.reason = reason
        saveProbeResult(account, model, result)
        results.append(result)

    return aggregateProbeResults(results)
```

### 8.4 被动错误聚类策略

用户规划中的“X 秒内出现指定错误码列表 YList 的错误超过 M 次”建议按以下维度支持：

| 维度 | 说明 |
| --- | --- |
| `scope` | account 或 account_group |
| `window_seconds` | 聚类窗口 |
| `status_codes` | 错误码列表 |
| `min_count` | 触发数量 |
| `min_ratio` | 可选，错误率阈值，需要成功请求基数 |
| `model_match` | 全部模型或指定模型 |
| `owner/source` | provider/upstream_http/network/gateway 等 |

聚类伪代码：

```pseudo
function clusterPassiveErrors(site, policy, since):
    errors = fetchOpsErrors(site, since, status_codes=policy.error_codes)
    successes = fetchUsageStats(site, since)

    buckets = groupBy(errors, policy.scope_keys)

    for bucket in buckets:
        error_count = bucket.count
        success_count = successes.match(bucket.scope).count
        total = error_count + success_count
        error_ratio = error_count / max(total, 1)

        if error_count >= policy.min_count or error_ratio >= policy.min_ratio:
            emitSignal(scope=bucket.scope, type="passive_failure", severity=calcSeverity(error_count, error_ratio))
```

### 8.5 失败判断条件

用户提到失败条件可多选，若多选则 OR。建议统一抽象为 failure signals：

| Signal | 来源 | 触发示例 |
| --- | --- | --- |
| `probe_consecutive_failure` | 主动探针 | 连续 N 次探针失败 |
| `probe_model_failure_rate` | 主动探针 | 模型成功率低于阈值 |
| `passive_error_burst` | Ops 错误 | 60 秒内 502/503 超过 5 次 |
| `passive_error_ratio` | Ops + Usage | 5 分钟错误率超过 30% 且请求数超过 20 |
| `timeout_or_ttft` | Usage 或探针 | P95 延迟/TTFT 超过阈值 |
| `balance_exhausted` | 余额监控 | 上游余额低于阈值 |
| `manual_override` | 管理员 | 人工暂停或人工锁定 |

任一 signal 达到策略阈值即可触发状态流转。

失败检测优先级建议：

1. 若账号有足够真实流量样本，优先使用 `passive_error_burst`、`passive_error_ratio`、`timeout_or_ttft`。
2. 若账号真实流量不足，但近期有错误记录，允许用错误记录触发 `suspect`，再用轻探针确认是否摘除。
3. 若账号长期无日志，不直接判定失败，只低频探针维护健康状态。
4. 若账号处于 `ejected/recovering`，恢复前必须走探针确认。

### 8.6 恢复判断条件

建议恢复判断必须使用 AND，避免误恢复：

1. 连续恢复次数达到阈值。
2. 最少成功模型列表全部通过，若为空则使用策略探测模型。
3. 模型检查成功率不低于阈值，默认 100%。
4. 最大耗时不超过阈值，默认 10 秒。
5. 首 Token 时间不超过阈值，默认 10 秒。
6. 账号没有被人工暂停或手动锁定。

恢复伪代码：

```pseudo
function canRecover(account, policy):
    if account.manual_paused or account.manual_locked:
        return false

    probe_window = getRecentProbeResults(account, policy.recovery_window)
    if consecutiveSuccess(probe_window) < policy.recovery_success_threshold:
        return false

    required_models = policy.min_success_models
    if required_models.not_empty:
        if not allModelPassed(probe_window, required_models):
            return false

    if probe_window.success_rate < policy.min_model_success_rate:
        return false
    if probe_window.max_latency_ms > policy.max_latency_ms:
        return false
    if probe_window.max_ttft_ms > policy.max_ttft_ms:
        return false

    return true
```

## 9. 稳定性得分公式

### 9.1 得分范围

稳定性得分为 0 到 100，越高越稳定。

建议初始值：

| 场景 | 初始分 |
| --- | --- |
| 新账号，无历史 | 70 |
| 新账号，首次探针成功 | 85 |
| 无历史但账号状态 active 且 schedulable | 70 |
| 账号 error/inactive/schedulable=false | 0 |

### 9.2 推荐公式

```text
score = clamp(
  100
  - error_penalty
  - probe_penalty
  - latency_penalty
  - ttft_penalty
  - recent_ejection_penalty
  - balance_penalty,
  0,
  100
)
```

分项计算：

| 分项 | 计算建议 | 上限 |
| --- | --- | --- |
| `error_penalty` | `min(40, ewma_error_rate * 80 + recent_error_burst * 5)` | 40 |
| `probe_penalty` | `min(30, (1 - probe_success_rate) * 60)` | 30 |
| `latency_penalty` | P95 latency 超过阈值后线性扣分 | 15 |
| `ttft_penalty` | P95 TTFT 超过阈值后线性扣分 | 10 |
| `recent_ejection_penalty` | 最近被摘除次数越多扣分越多，随时间衰减 | 15 |
| `balance_penalty` | 上游余额低于阈值扣分 | 20 |

EWMA 计算：

```pseudo
ewma_new = alpha * current_value + (1 - alpha) * ewma_old
alpha = 0.3  // 默认让最新数据有较高影响
```

### 9.3 等级解释

| 分数 | 等级 | 建议行为 |
| --- | --- | --- |
| 90 到 100 | excellent | 可优先调度 |
| 75 到 89 | healthy | 正常调度 |
| 60 到 74 | degraded | 可调度但降优先级 |
| 40 到 59 | suspect | 进入观察，减少流量 |
| 1 到 39 | ejected | 临时不可调度 |
| 0 | disabled | 禁用或不可恢复错误 |

## 10. 调度策略设计

### 10.1 成本优先

用户定义：按成本升序排序后再按稳定性得分降序排序，错误、临时不可调度、暂停等不考虑在内。

排序伪代码：

```pseudo
eligible = accounts.filter(account =>
    account.health_state in ["healthy", "degraded"]
    and account.status == "active"
    and account.schedulable == true
    and not account.temp_unschedulable
    and account.cost_cny_per_usd != null
)

sorted = eligible.sortBy(
    account.cost_cny_per_usd ASC,
    account.stability_score DESC,
    account.current_load ASC,
    account.last_used_at ASC
)
```

### 10.2 稳定优先

用户定义：按稳定性得分降序排序后再按成本升序排序，错误、临时不可调度、暂停等不考虑在内。

排序伪代码：

```pseudo
sorted = eligible.sortBy(
    account.stability_score DESC,
    account.cost_cny_per_usd ASC,
    account.current_load ASC,
    account.last_used_at ASC
)
```

### 10.3 Priority 回写策略

因为初版不改请求热路径，只能通过 sub2api 的 `priority` 粗粒度影响调度。建议将排序结果映射到 priority 桶：

| 排名区间 | priority |
| --- | --- |
| 前 10% | 10 |
| 10% 到 30% | 20 |
| 30% 到 60% | 40 |
| 60% 到 100% | 60 |
| degraded | 80 |
| suspect | 90 |
| ejected | 临时摘除：优先降 priority；必要时通过现有账号更新接口设置 `schedulable=false`，由 Mikiko Pool 到期恢复 |
| disabled | `schedulable=false` 或 `status=error/inactive` |

避免频繁抖动：

1. 同一账号 priority 最小调整间隔默认 5 分钟。
2. 分数变化小于 5 分不调整。
3. 排名变化未跨桶不调整。
4. 同一分组每轮最多调整 30% 账号。
5. 保留最小健康账号数，避免全摘。

### 10.4 动作优先级

| 优先级 | 动作 | 说明 |
| --- | --- | --- |
| 1 | 人工锁定/人工暂停 | 自动系统不可覆盖 |
| 2 | disable | 确定不可恢复或余额耗尽 |
| 3 | temp_unschedulable | 临时摘除 |
| 4 | priority_down | 降低调度优先级 |
| 5 | priority_rebalance | 成本/稳定性重排 |
| 6 | recover | 恢复前需满足恢复条件 |

## 11. 状态机

```mermaid
stateDiagram-v2
    [*] --> healthy
    healthy --> suspect: passive error burst or probe warning
    suspect --> degraded: score below degraded threshold
    suspect --> healthy: observation window clean
    degraded --> ejected: failure threshold hit
    degraded --> healthy: recovery checks pass
    ejected --> recovering: ejection ttl expired
    recovering --> healthy: recovery threshold pass
    recovering --> ejected: recovery probe failed
    ejected --> disabled: hard failure or repeated ejection
    healthy --> manual_paused: admin pause
    suspect --> manual_paused: admin pause
    degraded --> manual_paused: admin pause
    ejected --> manual_paused: admin pause
    manual_paused --> healthy: admin resume
    disabled --> recovering: admin or policy allows recover
```

状态说明：

| 状态 | 含义 | 调度行为 |
| --- | --- | --- |
| `healthy` | 正常 | 参与排序 |
| `suspect` | 有异常信号但未达摘除阈值 | 可参与排序，轻微降权 |
| `degraded` | 质量下降 | 参与排序但 priority 降低 |
| `ejected` | 临时摘除 | 降低 priority 或通过现有账号更新接口设置不可调度，并由 Mikiko Pool 保存恢复计划 |
| `recovering` | 恢复探测中 | 不接生产流量或只接极少量 |
| `disabled` | 禁用 | 设置不可调度或状态错误 |
| `manual_paused` | 人工暂停 | 自动系统不恢复 |

## 12. 监控策略配置

### 12.1 策略作用域

1. 全局策略：站点默认策略。
2. 平台策略：OpenAI/Claude/Gemini 等平台差异化。
3. 分组策略：某些高价值分组更偏稳定。
4. 账号策略：单账号覆盖。

生效优先级：

```text
账号策略 > 分组策略 > 平台策略 > 全局策略
```

字段继承规则：子策略未配置字段继承上级，显式配置空数组代表“不限制”或“清空”，需要在 UI 上明确。

### 12.2 策略结构建议

```json
{
  "name": "default-openai-policy",
  "scope": "platform",
  "platform": "openai",
  "mode": "stability_first",
  "passive_detection": {
    "enabled": true,
    "window_seconds": 300,
    "min_samples": 10,
    "prefer_passive_when_samples_enough": true,
    "score_decay_when_no_samples": true
  },
  "probe": {
    "enabled": true,
    "strategy": "passive_first",
    "idle_probe_after_seconds": 3600,
    "idle_probe_interval_seconds": 3600,
    "recovery_probe_interval_seconds": 120,
    "jitter_seconds": 20,
    "adapter": "openai",
    "api_mode": "responses",
    "models": ["gpt-4.1-mini"],
    "timeout_ms": 10000,
    "ttft_timeout_ms": 10000,
    "max_models_per_round": 3
  },
  "failure_conditions": {
    "operator": "or",
    "probe_consecutive_failures": 3,
    "probe_failure_status_codes": [401, 402, 403, 429, 500, 502, 503, 504, 529],
    "passive_error_window_seconds": 60,
    "passive_error_status_codes": [500, 502, 503, 504],
    "passive_error_threshold": 5
  },
  "failure_action": {
    "type": "temp_unschedulable",
    "duration_seconds": 300,
    "priority_delta": 30,
    "max_repeated_ejections_before_disable": 5
  },
  "recovery_conditions": {
    "success_threshold": 3,
    "min_success_models": [],
    "min_model_success_rate": 1.0,
    "max_latency_ms": 10000,
    "max_ttft_ms": 10000
  },
  "recovery_action": {
    "clear_error": true,
    "clear_rate_limit": true,
    "set_schedulable": true,
    "restore_priority": true
  }
}
```

## 13. 余额监控设计

### 13.1 余额来源

对于标准 sub2api 上游，建议按优先级读取：

1. 上游 admin API 的余额/支付/账户概览接口，若存在。
2. 上游用户 API Key 的余额接口，若上游支持。
3. 上游订单/充值记录和 usage 记录推导。
4. 人工录入余额，作为兜底。

在不改 sub2api 的前提下，余额数据需要做“能力探测 + 兜底配置”：

1. 若上游现有接口能返回余额，则自动采集。
2. 若上游只能通过订单、充值记录、usage 推导，则标注为“估算余额”。
3. 若无法读取余额，则允许管理员在 Mikiko Pool 手动录入余额和充值比例。
4. 所有余额来源都需要展示 `source=api/derived/manual`，避免把估算值当作精确值。

### 13.2 耗尽时间 ETA

计算公式：

```text
burn_rate_1h = 最近 1 小时消耗 / 1h
burn_rate_6h = 最近 6 小时消耗 / 6h
burn_rate_24h = 最近 24 小时消耗 / 24h
ema_burn_rate = 0.5 * burn_rate_1h + 0.3 * burn_rate_6h + 0.2 * burn_rate_24h
eta_hours = available_credit / max(ema_burn_rate, epsilon)
```

展示规则：

1. 如果最近 24 小时消耗低于最小阈值，展示“暂无足够数据估算”。
2. 如果 ETA 低于 24 小时，触发 warning。
3. 如果 ETA 低于 6 小时，触发 critical。
4. 如果余额小于 0 或上游明确余额不足，触发 emergency。

## 14. 成本监控设计

### 14.1 密钥成本

用户定义：人民币对 USDT 充值倍率 * 分组倍率，单位 元/刀。

```text
key_cost_cny_per_usd = recharge_ratio_cny_per_usdt * upstream_group_rate_multiplier
```

示例：

```text
充值倍率 = 7.20 元 / USDT
上游分组倍率 = 0.18
密钥成本 = 7.20 * 0.18 = 1.296 元 / 刀
```

### 14.2 历史快照

成本配置会变化，必须保存成本快照：

1. 上游充值比例变化。
2. 上游分组倍率变化。
3. 本站账号关联的上游密钥变化。
4. 本站账号或分组倍率变化。

所有变化写入 `cost_snapshots` 和 `events`，避免历史利润/成本被当前倍率反算污染。

### 14.3 成本变化告警

触发条件建议：

1. 单密钥成本上升超过 10%。
2. 分组倍率变化导致某组所有密钥成本变化。
3. 最低成本密钥不可用，当前分组预计成本上升超过阈值。
4. 充值比例变化导致全站成本变化。

## 15. 告警事件设计

### 15.1 事件类型

| 事件类型 | 示例 |
| --- | --- |
| `account_failure_detected` | 账号连续探针失败 |
| `account_ejected` | 账号被摘除、降权或暂停调度 |
| `account_disabled` | 账号被禁用 |
| `account_recovering` | 账号进入恢复探测 |
| `account_recovered` | 账号恢复可调度 |
| `pool_rebalanced` | 调度优先级批量调整 |
| `cost_changed` | 密钥成本变化 |
| `balance_low` | 上游余额即将告罄 |
| `key_synced` | 分组密钥推送同步成功 |
| `actuator_failed` | 回写 sub2api 失败 |

### 15.2 告警通道

初版建议至少支持：

1. Webhook。
2. Email。
3. Telegram 或 DingTalk，二选一即可。
4. Mikiko Pool 控制台事件列表。

### 15.3 告警抑制

避免刷屏：

1. 同一账号同类事件 10 分钟内合并。
2. 同一上游余额告警按 warning/critical/emergency 升级播报。
3. 恢复事件总是播报，但可合并同一批恢复账号。

## 16. 上游管理设计

### 16.1 添加上游站点

流程：

```mermaid
sequenceDiagram
    actor Admin
    participant MP as Mikiko Pool
    participant UP as Upstream sub2api

    Admin->>MP: 输入 base_url + admin token
    MP->>UP: GET /api/v1/admin/settings or health
    UP-->>MP: 返回站点信息
    MP->>UP: 调用现有 admin API 获取账号/分组/支付配置
    UP-->>MP: 返回资产快照
    MP->>MP: 加密保存 token 和 key
    MP-->>Admin: 上游添加成功
```

### 16.2 获取上游配置

需要读取：

1. 支付倍率或充值比例。
2. 分组列表、分组倍率、平台类型。
3. 可选 baseurl 配置。
4. API Key 列表，必要时获取明文。
5. 上游账号可用并发。
6. 上游余额。

若现有 sub2api 接口无法直接返回上述字段，Mikiko Pool 不要求上游改造，也不直连上游数据库，而是通过以下方式兜底：

1. 对已有 admin API 做版本化适配。
2. 对敏感或无法读取的字段允许管理员手动录入。
3. 对无法通过现有 API 证明的数据，标记为 `manual`、`estimated` 或 `unavailable`。
4. 在界面上明确展示字段来源和可信度，例如 `api`、`manual`、`estimated`、`unavailable`。

### 16.3 创建分组密钥与同步

流程：

1. 管理员在 Mikiko Pool 选择上游站点、上游分组和密钥名称。
2. Mikiko Pool 调用上游标准 API 创建 API Key。
3. 上游返回 key 明文，Mikiko Pool 加密存储。
4. 管理员选择本站账号或新建本站账号。
5. Mikiko Pool 将 key 明文写入本站账号 credentials。
6. 记录 key 与 account 的多对多关联关系。

需要注意：

1. 一个上游密钥可关联多个本站账号。
2. 推送同步可重复执行，必须幂等。
3. key 明文只能在创建或显式 reveal 时短暂展示，后端必须加密存储。
4. 若上游不支持 reveal 已有 key 明文，只能同步新建 key 或要求管理员手填。

## 17. Mikiko Pool 数据模型建议

> 以下为 Mikiko Pool 自身数据库表，不是 sub2api 现有表。命名示例按 PostgreSQL 设计，实际可用 Ent、GORM 或 SQLC 实现。

### 17.1 sites

```sql
CREATE TABLE pool_sites (
  id BIGSERIAL PRIMARY KEY,
  name VARCHAR(100) NOT NULL,
  base_url TEXT NOT NULL,
  role VARCHAR(20) NOT NULL,
  admin_token_encrypted TEXT NOT NULL,
  status VARCHAR(20) NOT NULL DEFAULT 'active',
  last_sync_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  deleted_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX uk_pool_sites_base_url_active
  ON pool_sites(base_url)
  WHERE deleted_at IS NULL;
```

### 17.2 accounts mirror

```sql
CREATE TABLE pool_accounts (
  id BIGSERIAL PRIMARY KEY,
  site_id BIGINT NOT NULL REFERENCES pool_sites(id),
  remote_account_id BIGINT NOT NULL,
  name VARCHAR(100) NOT NULL,
  platform VARCHAR(50) NOT NULL,
  type VARCHAR(20) NOT NULL,
  status VARCHAR(20) NOT NULL,
  schedulable BOOLEAN NOT NULL DEFAULT true,
  priority INT NOT NULL DEFAULT 50,
  remote_group_ids JSONB NOT NULL DEFAULT '[]',
  available_models JSONB NOT NULL DEFAULT '[]',
  hosted_state VARCHAR(50),
  linked_upstream_key_id BIGINT,
  stability_score DECIMAL(6,2) NOT NULL DEFAULT 70,
  cost_cny_per_usd DECIMAL(20,8),
  health_state VARCHAR(30) NOT NULL DEFAULT 'healthy',
  last_seen_at TIMESTAMPTZ,
  last_action_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  deleted_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX uk_pool_accounts_site_remote_active
  ON pool_accounts(site_id, remote_account_id)
  WHERE deleted_at IS NULL;
CREATE INDEX idx_pool_accounts_health_state ON pool_accounts(health_state);
CREATE INDEX idx_pool_accounts_site_platform ON pool_accounts(site_id, platform);
```

### 17.3 policies

```sql
CREATE TABLE pool_policies (
  id BIGSERIAL PRIMARY KEY,
  site_id BIGINT REFERENCES pool_sites(id),
  name VARCHAR(100) NOT NULL,
  scope VARCHAR(30) NOT NULL,
  scope_ref VARCHAR(100),
  enabled BOOLEAN NOT NULL DEFAULT true,
  mode VARCHAR(30) NOT NULL DEFAULT 'stability_first',
  config JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  deleted_at TIMESTAMPTZ
);

CREATE INDEX idx_pool_policies_scope ON pool_policies(site_id, scope, scope_ref);
```

### 17.4 probe results

```sql
CREATE TABLE pool_probe_results (
  id BIGSERIAL PRIMARY KEY,
  account_id BIGINT NOT NULL REFERENCES pool_accounts(id),
  remote_group_id BIGINT,
  model VARCHAR(100) NOT NULL,
  status VARCHAR(30) NOT NULL,
  status_code INT,
  latency_ms INT,
  first_token_ms INT,
  error_message TEXT,
  checked_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_pool_probe_results_account_time
  ON pool_probe_results(account_id, checked_at DESC);
CREATE INDEX idx_pool_probe_results_group_time
  ON pool_probe_results(remote_group_id, checked_at DESC);
```

### 17.5 events

```sql
CREATE TABLE pool_events (
  id BIGSERIAL PRIMARY KEY,
  site_id BIGINT REFERENCES pool_sites(id),
  account_id BIGINT REFERENCES pool_accounts(id),
  level VARCHAR(20) NOT NULL,
  event_type VARCHAR(50) NOT NULL,
  title VARCHAR(200) NOT NULL,
  message TEXT,
  payload JSONB NOT NULL DEFAULT '{}',
  dedupe_key VARCHAR(200),
  resolved BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_pool_events_site_time ON pool_events(site_id, created_at DESC);
CREATE INDEX idx_pool_events_type ON pool_events(event_type);
CREATE INDEX idx_pool_events_dedupe ON pool_events(dedupe_key, created_at DESC);
```

### 17.6 upstream keys

```sql
CREATE TABLE pool_upstream_keys (
  id BIGSERIAL PRIMARY KEY,
  upstream_site_id BIGINT NOT NULL REFERENCES pool_sites(id),
  remote_key_id BIGINT,
  name VARCHAR(100) NOT NULL,
  key_plain_encrypted TEXT,
  remote_group_id BIGINT,
  remote_group_name VARCHAR(100),
  group_rate_multiplier DECIMAL(10,4) NOT NULL DEFAULT 1,
  recharge_ratio_cny_per_usdt DECIMAL(20,8),
  cost_cny_per_usd DECIMAL(20,8),
  concurrency_limit INT,
  status VARCHAR(20) NOT NULL DEFAULT 'active',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  deleted_at TIMESTAMPTZ
);
```

## 18. 接口与数据接入设计

### 18.1 sub2api 现有接口适配

本方案确定不改动 sub2api 自身，不新增 `/api/v1/admin/pool/*`、外部调度快照、热路径权重等接口。Mikiko Pool 只通过现有 admin API 完成接入；无法通过现有 API 获取或执行的能力，降级为人工配置、跳过或仅生成建议。

现有接口适配清单：

| 能力 | 优先使用的现有接口 | 不足时的兜底 |
| --- | --- | --- |
| 账号资产 | `GET /api/v1/admin/accounts`、`GET /api/v1/admin/accounts/:id` | 缺字段则展示为未知或人工补充 |
| 账号模型 | `GET /api/v1/admin/accounts/:id/models` | 读取 API 已返回字段、人工补充或平台默认模型表 |
| 账号更新 | `PUT /api/v1/admin/accounts/:id`、`POST /api/v1/admin/accounts/bulk-update` | 不兜底写库，写操作必须走 API |
| 清错误/恢复 | `POST /api/v1/admin/accounts/:id/recover-state`、`clear-error`、`clear-rate-limit` | 无兜底 |
| 临时不可调度读取/清理 | `GET/DELETE /api/v1/admin/accounts/:id/temp-unschedulable` | API 不支持则只使用 priority/schedulable/status 近似动作 |
| 使用记录 | `GET /api/v1/admin/usage`、`GET /api/v1/admin/usage/stats` | API 不支持则该站点只使用探针和人工事件 |
| 错误记录 | `GET /api/v1/admin/ops/errors` | API 不支持则跳过错误聚类，仅使用 usage 失败信号和探针 |
| 分组倍率 | `GET /api/v1/admin/groups` | API 不支持则人工录入或标记未知 |
| 上游密钥 | 复用上游已有用户/API Key 管理接口 | 无 reveal 能力时仅管理新建 key 或人工录入 |

#### 18.1.1 资产聚合

Mikiko Pool 自己实现 Asset Aggregator，将多个现有接口结果合并为内部统一结构：

```pseudo
function syncSiteAssets(site):
    accounts = callAdminAPI(site, "GET /api/v1/admin/accounts?page_size=...")
    groups = callAdminAPI(site, "GET /api/v1/admin/groups?page_size=...")

    for account in accounts:
        models = bestEffort(callAdminAPI(site, "GET /api/v1/admin/accounts/{id}/models"))
        mergeAccountMirror(account, groups, models)

    saveSyncSnapshot(site, accounts, groups)
```

#### 18.1.2 临时摘除语义

由于当前已有查询和清理临时不可调度接口，但没有明确的单独设置接口，Mikiko Pool 不把“设置临时不可调度”作为 sub2api 依赖能力。它只实现自身的“临时摘除语义”，并通过现有账号更新能力近似影响 sub2api 调度。执行动作优先级调整为：

1. 降低 priority。
2. 设置 `schedulable=false`。
3. 设置 `status=error/inactive`。
4. 清理错误和恢复时调用已有恢复接口。

如果确实需要“临时摘除 N 分钟”语义，在不改 sub2api 的前提下，只允许以下实现方式：

1. Mikiko Pool 降低 priority 或设 `schedulable=false`，到期后自动恢复原值。
2. 如果现有 `PUT /api/v1/admin/accounts/:id` 已经支持写入 `temp_unschedulable_until/reason`，可通过该通用更新接口写入；否则不使用该字段，也不要求 sub2api 增补接口。
3. 恢复计划、动作到期时间、before/after 快照都保存在 Mikiko Pool 自身数据库中，不能依赖 sub2api 为 Mikiko Pool 保存调度状态。

### 18.2 Mikiko Pool 自身 API

示例：

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/api/sites` | 站点列表 |
| POST | `/api/sites` | 添加站点 |
| POST | `/api/sites/:id/sync` | 手动同步 |
| GET | `/api/accounts` | 账号列表与得分 |
| GET | `/api/accounts/:id` | 账号详情 |
| POST | `/api/accounts/:id/probe` | 手动探针 |
| GET | `/api/policies` | 策略列表 |
| POST | `/api/policies` | 创建策略 |
| PUT | `/api/policies/:id` | 更新策略 |
| GET | `/api/events` | 事件列表 |
| POST | `/api/decisions/run` | 手动运行决策 |
| POST | `/api/actuator/apply` | 应用建议动作 |
| GET | `/api/balances` | 余额与 ETA |
| GET | `/api/upstream-keys` | 上游密钥列表 |
| POST | `/api/upstream-keys` | 创建上游分组密钥 |
| POST | `/api/upstream-keys/:id/push` | 推送同步到本站账号 |

## 19. 执行动作 Actuator 设计

### 19.1 执行模式

| 模式 | 行为 |
| --- | --- |
| `shadow` | 只计算得分和建议动作，不执行 |
| `dry_run` | 生成动作计划并展示 diff，需要人工确认 |
| `canary` | 只对指定站点/分组/账号执行 |
| `auto` | 自动执行 |

### 19.2 幂等性

所有动作必须有 `idempotency_key`，例如：

```text
site:{site_id}:account:{account_id}:action:{type}:window:{yyyyMMddHHmm}
```

同一 key 重复执行只返回已有结果，不重复调整。

### 19.3 回滚

每次执行前保存 before snapshot：

```json
{
  "account_id": 10,
  "before": {
    "priority": 20,
    "status": "active",
    "schedulable": true,
    "temp_unschedulable_until": null
  },
  "after": {
    "priority": 80,
    "status": "active",
    "schedulable": true,
    "temp_unschedulable_until": "2026-06-26T12:05:00Z"
  }
}
```

回滚动作根据 before snapshot 调用 sub2api API 还原。注意人工在中间修改过账号时，回滚前需要检测 `updated_at` 或当前字段是否仍等于 after，避免覆盖人工操作。

## 20. 控制台页面建议

### 20.1 Dashboard

展示：

1. 全站账号健康概览。
2. 当前可调度账号数、摘除账号数、恢复中账号数。
3. 成本最低可用账号 TOP N。
4. 稳定性最高账号 TOP N。
5. 余额即将耗尽上游。
6. 最近告警事件。

### 20.2 站点管理

展示：

1. 本站/上游站点列表。
2. admin token 状态，不展示明文。
3. 最近同步时间。
4. 连接测试结果。

### 20.3 当前站点账号列表

必须包含用户规划字段：

1. 可用模型列表。
2. 优先级。
3. 所属分组。
4. 关联上游与密钥。
5. 平台托管状态。
6. 账号稳定性得分。
7. 账号关联的密钥成本。

建议额外包含：

1. 当前状态机状态。
2. 最近失败原因。
3. 最近探针结果。
4. 最近 1h/24h 错误率。
5. 当前执行模式和是否人工锁定。
6. 平台分组汇总行：平台、账号数、可调度数、异常数、平均稳定性、平均成本。
7. 平台探针适配器状态：adapter、协议模式、默认探测模型、最近平台批量探针时间。
8. 检测来源标识：当前得分主要来自真实流量、错误聚类、空闲探针还是恢复探针。

交互能力：

1. 按平台类型折叠/展开账号列表。
2. 对单个平台执行批量轻探针。
3. 对单个账号执行手动探针。
4. 筛选“长时间无日志，需要低频探针兜底”的账号。
5. 筛选“真实流量样本充足，无需主动探针”的账号。

### 20.4 策略配置

支持：

1. 全局策略。
2. 平台策略。
3. 分组策略。
4. 账号策略。
5. 策略继承预览。
6. 变更 diff。
7. 策略模拟：选择账号后展示该策略会不会摘除。

### 20.5 决策中心

展示每轮 Decision Engine 结果：

1. 建议动作。
2. 触发信号。
3. 执行前后 diff。
4. 是否已执行。
5. 回滚按钮。

### 20.6 上游管理

展示：

1. 上游站点。
2. 上游余额与 ETA。
3. 支付倍率、分组倍率。
4. 上游 API Key。
5. 成本计算。
6. 创建分组密钥。
7. 推送同步密钥。
8. 关联本站账号。

## 21. 安全设计

1. admin token 和 API Key 明文必须加密存储
   建议使用 AES-256-GCM，主密钥来自环境变量或 KMS，不落库。

2. 最小权限
   为 Mikiko Pool 配置独立 admin token 或独立管理员账号，并在 Mikiko Pool 侧限制其用途，只允许读取资产、读取 usage/ops、调整账号状态、创建 key 等必要动作。由于本方案不改 sub2api，权限细分主要在 Mikiko Pool 自身做二次约束和审计。

3. 操作审计
   所有自动动作、人工动作、密钥 reveal、策略变更都必须写审计日志。

4. 敏感字段脱敏
   控制台默认只展示 key prefix/suffix，不展示完整 key。

5. SSRF 防护
   对上游 base_url 和探针 endpoint 做 URL allowlist、禁止内网地址、DNS rebinding 防护。可参考当前 channel monitor 的 `newSSRFSafeHTTPClient`。

6. 防止自动系统扩大事故
   提供全局 kill switch，关闭后只保留观测，不执行任何回写动作。

## 22. 性能与容量估算

假设初版规模：

| 指标 | 假设 |
| --- | --- |
| 站点数 | 1 到 20 |
| 每站账号数 | 100 到 5000 |
| 空闲账号探针间隔 | 30 到 60 分钟 |
| 恢复探针间隔 | 60 到 180 秒 |
| 每账号每轮模型数 | 1 到 3 |
| Ops 错误拉取窗口 | 60 到 300 秒 |
| 事件保留 | 180 天 |
| 探针结果保留 | 明细 30 天，聚合 180 天 |

风险控制：

1. 探针必须有限流，避免对上游造成额外成本和压力。
2. 大站点同步需要分页和增量同步。
3. `probe_results` 数据量较大，需要按时间分区或定期归档。
4. 被动聚类优先拉取增量，避免每轮扫全量 `ops_error_logs`。

## 23. 灰度方案

### 阶段 0：只读接入

目标：

1. 添加站点。
2. 拉取账号、分组、usage、ops。
3. 展示账号稳定性和成本。

不执行任何回写。

成功标准：

1. 资产同步成功率 > 99%。
2. 账号数量与 sub2api 后台一致。
3. usage/ops 统计与后台误差可解释。

### 阶段 1：Shadow Mode

目标：

1. 运行探针。
2. 计算得分。
3. 生成建议动作但不执行。

成功标准：

1. 建议摘除账号与人工判断基本一致。
2. 误判率低于人工可接受阈值。
3. 探针成本可控。

### 阶段 2：Canary Mode

目标：

1. 只对 1 个分组或少量账号执行。
2. 执行动作为优先级调整和临时不可调度，不做永久禁用。

成功标准：

1. 分组错误率下降。
2. 没有发生健康账号大面积摘除。
3. 可一键回滚。

### 阶段 3：Auto Mode

目标：

1. 对指定站点开启自动动作。
2. 支持 disable，但仅对明确不可恢复错误或连续摘除超阈值账号启用。

成功标准：

1. 整体请求错误率下降。
2. 成本符合策略预期。
3. 告警和审计完整。

## 24. 风险与应对

| 风险 | 影响 | 应对 |
| --- | --- | --- |
| 误摘健康账号 | 分组可用账号减少 | Shadow/Canary 先行、保留最小健康账号数、max ejection percent、快速回滚 |
| 探针成本过高 | 上游消耗增加 | 低成本模型、限制频率、按风险分层探测、失败后才加密集探测 |
| admin API 字段不稳定 | 集成脆弱 | Mikiko Pool 做接口适配层、版本探测和字段兼容；缺失字段降级为人工配置、未知状态或仅生成建议 |
| 多分组账号误伤 | 一个分组异常导致账号整体摘除 | 建模 account_group health 作为内部分析维度，执行动作仍谨慎落在账号级 |
| 自动恢复过早 | 异常账号重新进入流量 | 恢复条件使用 AND，连续成功阈值、冷却、恢复探针 |
| 上游 token/key 泄露 | 严重安全事故 | 加密存储、最小权限、审计、脱敏、密钥轮换 |
| 回写失败导致状态不一致 | 控制面与数据面偏差 | 动作幂等、执行结果核验、下一轮 reconcile |

## 25. 分阶段实施建议

### P0：基础可观测与只读资产

1. Mikiko Pool 项目骨架。
2. 站点管理。
3. 账号/分组/usage/ops 同步。
4. 账号列表展示。
5. 稳定性基础评分。
6. 成本基础计算。

### P1：主动探针与被动聚类

1. Probe Engine。
2. Passive Error Cluster。
3. 策略配置。
4. 状态机。
5. Shadow Mode 建议动作。

### P2：自动动作

1. Actuator。
2. priority 重排。
3. 临时不可调度。
4. 自动恢复。
5. 回滚。
6. 告警事件。

### P3：上游管理

1. 上游分组和倍率读取。
2. API Key 创建、加密存储、推送同步。
3. 可用并发读取。
4. 余额监控和 ETA。

## 26. 需要补充或确认的问题

1. 👤 哪些现有 sub2api Admin API 字段可以作为首批硬依赖？
   本方案确定不直连 sub2api 数据库；若字段无法通过现有 API 获取，只能人工配置、标记未知、跳过动作或仅生成建议。

2. 👤 标准 sub2api 上游是否都能提供 API Key 明文 reveal？
   如果不能，Mikiko Pool 只能管理新建 key 或要求管理员手填。

3. 👤 成本优先是否允许牺牲一定稳定性？
   建议加稳定性底线，例如 score < 75 不进入成本优先排序前列。

4. 👤 自动禁用账号是否默认开启？
   建议初版默认关闭，只允许临时不可调度和降 priority。禁用需管理员显式开启。

5. 👤 是否需要多租户隔离？
   如果 Mikiko Pool 未来服务多个客户，需要租户维度隔离站点、密钥和策略。

6. 👤 告警渠道优先级。
   初版建议 Webhook + Email，IM 通道后续补。

## 27. 初步结论

Mikiko Pool 最适合以独立旁路控制面起步：通过 sub2api admin API 读取资产、错误、使用记录和配置，在外部完成稳定性评分、成本计算、余额预测和动作决策，再将动作回写到 sub2api 的账号状态与优先级。这样可以最大程度避开请求热路径风险，同时补足当前平台最缺的“异常识别、自动摘除、恢复探测、成本排序、事件审计”闭环。

本方案明确不改动 sub2api 自身，不新增外部调度快照接口，也不让 sub2api 热路径读取 Mikiko Pool 权重。落地重点是把账号健康从“靠错误码硬编码”升级为“真实流量优先 + 低频探针兜底 + 被动聚类 + 状态机 + 可回滚运维动作”。account_group 只作为 Mikiko Pool 内部分析维度，用于解释和降低误判，不作为 sub2api 调度输入。
