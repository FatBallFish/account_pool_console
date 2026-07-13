# Mikiko Pool 中转站账号智能调度平台重构对齐方案

> 日期：2026-07-04
> 来源：用户口述需求整理 + 当前 `mikiko-pool/` 代码与文档对照
> 目标：交给 AR/后续 AI 作为项目对比分析与改造输入，要求不要丢失策略、托管、恢复、审计、告警等关键语义
> 当前结论：现有项目已经有站点、上游供应商、探测、策略、决策、执行器、事件、Webhook 告警等雏形，但产品语义仍偏“旁路工具集合”。需要重构为“本地账号托管与智能清退控制台”，以账号维度的托管状态、连续失败/恢复阈值、模型探测策略、恢复检测、SMTP 告警和监控大盘为主线。

## 0. 给 AR / 后续 AI 的执行提示

请基于本文档和当前仓库内容做对比分析，并整理或执行一套新的改造方案。不要只看已有 README 的完成清单判断“已经完成”；本次目标是让 Mikiko Pool 从“站点与上游配置 + 若干监控能力”调整为“中转站账号智能调度平台”。

后续 AI 需要重点完成：

1. 逐项对照本文 §1 的需求清单和当前 `mikiko-pool/` 实现，输出差异清单。
2. 以“本地站点所有账号的托管、检测、降级、恢复”为主轴重构产品信息架构。
3. 明确区分“仅检测/观察”和“托管/允许平台回写控制”两种账号状态。
4. 策略配置必须支持全局默认策略和账号级覆盖策略，账号级策略用于低频探测高成本账号。
5. 失败判定必须使用连续失败阈值、探测模型列表、每轮最多模型数、最少成功模型数、单请求时延阈值等字段。
6. 恢复判定必须使用连续成功阈值，恢复后把账号状态改回正常或可调度。
7. 取消“最低成功率”字段，不要再设计“5 次测试 80% 成功率”这类与最少成功模型数冲突的配置。
8. 大盘必须展示账号总数、已托管账号数、正常账号数、平台降级账号数、平台停用账号数及账号明细。
9. 账号明细必须包含所属分组、平台分类、账号名称、优先级、余额、时延、倍率、托管状态等。
10. 所有平台动作和异常事件必须进入事件审计。
11. 告警渠道需要支持 SMTP 邮箱服务协议，向指定邮箱发送事件邮件；现有 Webhook 只能作为可保留能力，不满足本次口述需求。
12. 健康分数逻辑当前不优先处理，但文档需记录现有分数不可信、扣分规则不透明的问题，避免后续继续围绕旧分数做核心决策。

## 1. 需求整理

### 1.1 一句话目标

Mikiko Pool 要建设为一个中转站账号智能调度平台，用于监测本地 API 中转站全部账号的健康情况、连通性情况和账号下模型的可调度情况，并在账号异常时根据策略进行临时清退、降级、停用与恢复检测，保证本地分组整体稳定。

### 1.2 业务背景

本地 API 中转站会接入多个上游供应商的 API 密钥，并把这些密钥转化为本地站点账号供用户调用。上游供应商本身也是中转平台，具备分组能力。本地平台会根据上游分组在上游创建多个 API 密钥，再通过这些密钥在本地创建账号，并关联到本地分组。

账号和上游之间的关系：

1. 一个上游供应商站点可以有多个上游分组。
2. 一个上游分组可以对应多个 API 密钥。
3. 一个 API 密钥可以在本地平台关联多个账号。
4. 本地账号再关联到本地分组，供用户请求调度。
5. 上游 API 密钥、分组倍率、充值倍率和密钥成本用于成本分析，但不是本次调度策略的唯一目标。

核心问题是：如果某个本地分组中的高优先级账号突然不可调用或频繁报错，且平台没有及时把它从调度集合中移除，整个分组会持续命中异常账号，造成用户侧体验下降甚至分组不可用。因此需要 Mikiko Pool 在旁路监控并控制账号状态。

### 1.3 当前项目与预期的主要偏差

用户观察到当前项目更像站点配置工具：

1. 已能配置本地站点和上游供应商站点。
2. 已涉及上游 API 密钥、分组获取、充值倍率、分组倍率和 AM 密钥成本计算。
3. 但本地账号的健康监测、托管控制、策略化降级与恢复不是主体验。
4. 健康分数判定不准确且不可解释：长期未调度账号可能分数为 0，已调度账号可能莫名处于 60-85，具体扣分规则不清楚。此问题先记录，暂不作为本轮优先修复项。
5. 策略配置需要围绕账号监测、主动探测、失败清退、恢复检测重新设计。

### 1.4 功能清单

#### P0：账号托管与状态控制

1. 平台需要监控本地站点所有账号。
2. 每个账号默认不受平台控制，只做基础展示或检测。
3. 页面上需要有“监控/托管”开关；只有开启托管的账号才允许 Mikiko Pool 按策略执行降级、临时不可调度、停用、恢复等回写动作。
4. 部分账号不需要平台控制或监管，需要保留独立开关。
5. 托管状态必须进入账号明细、筛选条件、事件审计和策略执行判断。

#### P0：策略配置

策略用于设置调度台对本地站点账号的监测与降级逻辑。策略需要支持：

1. 默认全局策略。
2. 个别账号独立策略。
3. 后续可保留平台或分组策略，但本轮优先保证全局和账号维度。
4. 高成本、长期未调用但仍需要健康探测的账号，可以配置单独低频策略，避免高频全局探测增加成本。

失败监测配置字段：

1. 检测间隔，单位秒。
2. 失败阈值：连续测试失败几次后认为账号异常。
3. 每轮检测需要测试的模型数量。
4. 模型列表。
5. 每轮至少几个模型成功才视为本轮检测通过。
6. 单次请求时延阈值，单位毫秒；超过阈值视为失败。
7. 单次请求超时阈值，建议与时延阈值分开：超时是网络/请求控制，时延阈值是业务成功但太慢。

恢复配置字段：

1. 恢复阈值：连续成功达到指定次数后，判定账号已恢复。
2. 恢复动作：将账号状态改回正常、可调度，必要时清理错误状态和限流状态。
3. 恢复检测间隔可与失败检测间隔分开，便于临时不可调度期间低频探测。

明确取消字段：

1. 不再设计“最低成功率”字段。
2. 不使用“5 次测试成功率不低于 80%”作为策略字段，因为它与“每轮至少几个模型成功”存在语义冲突。

#### P0：监测逻辑

账号监测需要区分活跃账号和非活跃账号：

1. 有近期调度使用记录的账号，优先依据平台记录判断稳定性、错误率、近期使用情况。
2. 无本地调度记录的账号，需要主动探测。
3. 活跃账号如果有调度记录和错误记录，优先提取使用情况评估稳定性与错误率。
4. 如果账号处于暂停、禁用或错误状态，需要通过主动探测检查连通性是否仍报错。
5. 主动探测必须按策略约束模型数量、模型列表、成功模型数和时延阈值。
6. 连续多次探测失败后，标记为临时不可调度。
7. 连续失败超过设定次数后，临时停用，并在若干分钟后进入恢复检测。
8. 失败账号不能永久不恢复，必须有恢复检测机制。

#### P0：监控大盘

完成上游账号配置与策略配置后，需要监控大盘展示：

1. 平台当前所有账号总数。
2. 已托管账号数量。
3. 正常运行账号数量。
4. 被平台降级账号数量。
5. 被平台停用账号数量。
6. 其他状态分布。
7. 每个账号明细：所属分组、平台分类、账号名称、优先级、余额、时延、倍率、托管状态。
8. 支持从大盘进入账号详情、策略配置、托管开关、事件历史。

#### P0：事件审计

针对每个异常事件和平台操作，需要记录操作事件审计：

1. 账号突然不可用。
2. 探测失败。
3. 连续失败达到阈值。
4. 设置临时不可调度。
5. 临时停用。
6. 自动恢复检测开始。
7. 连续成功达到恢复阈值。
8. 恢复为正常或可调度。
9. 人工开启/关闭托管。
10. 人工调整策略。
11. 平台自动动作失败。
12. 告警发送成功或失败。

#### P0：SMTP 告警

需要告警渠道配置，支持 SMTP 邮箱服务协议：

1. 配置 SMTP 主机、端口、安全协议、用户名、密码、发件人、收件人列表。
2. 出现问题或平台执行关键操作时，通过 SMTP 向指定邮箱发送事件邮件。
3. 告警发送结果需要记录到审计或投递记录中。
4. 密码需要加密存储或至少不在列表接口中返回。
5. 现有 Webhook 可以保留，但不是本次需求的替代品。

#### P1：上游关系和成本

当前已有站点与上游供应商配置能力，应继续保留并服务于调度控制：

1. 本地站点配置。
2. 上游供应商站点配置。
3. 上游分组同步。
4. 上游 API 密钥同步或录入。
5. 充值倍率。
6. 分组倍率。
7. AM 密钥成本计算。
8. 上游密钥和本地账号的关联关系。

#### P2：健康分数

健康分数问题先记录，暂不优先处理：

1. 现有分数计算逻辑不清晰。
2. 扣分规则需要可解释。
3. 长期未调度账号不能简单变成 0 分。
4. 已调度账号 60-85 分的原因需要能在 UI 上展示。
5. 后续应把健康分数从“决策核心”调整为“解释性指标”，核心动作先由明确阈值和状态机驱动。

## 2. 当前代码现状

### 2.1 已有能力

当前 `mikiko-pool/` 是独立子项目，不直接修改主 `sub2api` 后端和前端。已存在以下能力：

1. 独立 Go 后端模块：`backend`。
2. 静态前端控制台：`frontend`。
3. 单一本地站点配置：`/api/local-site`。
4. 多个上游供应商站点配置：`/api/upstream-sites`。
5. 上游供应商登录、同步余额、分组、API Keys、倍率。
6. 本地账号和分组资产同步。
7. 被动健康评分：`backend/internal/health/scoring.go`。
8. 主动探测适配：OpenAI-compatible、Claude/Anthropic、Gemini。
9. 监控策略持久化和继承解析：global/platform/group/account。
10. 决策引擎：priority rebalance、priority down、temp unschedulable、disable、recover。
11. 执行器：dry-run、canary、auto、rollback、恢复调度。
12. 事件记录和 Webhook 告警。
13. 上游 key 成本、余额、链接本地账号、推送密钥。
14. 前端已有 Dashboard、Sites、Accounts、Policies、Decisions、Upstream Keys、Alerts、Events、Settings 等页面雏形。

### 2.2 已有实现与本次需求的关系

| 本次需求 | 当前实现 | 差异判断 |
| --- | --- | --- |
| 本地账号全局监控 | 已有 inventory、health、dashboard 雏形 | 需要把大盘指标改为账号托管和状态分布主线 |
| 账号默认不受管控 | 当前未见明确账号托管状态模型 | 缺少账号级 managed/monitored/enabled 开关 |
| 策略全局 + 账号级 | 已有 global/platform/group/account policy resolver | 能复用，但 UI 和字段语义需重构 |
| 检测间隔、失败阈值 | 已有 scheduler settings 和 `probe_consecutive_failures` 字段 | 字段未完整贯穿状态机与 UI |
| 模型数量、模型列表、至少成功数 | 已有 `models`、`max_models_per_round`，无清晰 `min_success_models_count` | 需要补字段并重构探测结果聚合 |
| 单请求时延阈值 | 已有 `timeout_ms`、`max_latency_ms`、`ttft_timeout_ms` | 需要明确“超时”和“业务时延失败”语义 |
| 连续恢复成功阈值 | 已有 `success_threshold` | 需要落到恢复状态机和 UI |
| 最低成功率取消 | 当前仍有 `min_model_success_rate` | 需要废弃或隐藏，不再用于新策略 |
| 临时不可调度和停用 | 已有 temp unschedulable、disable action | 需要按连续失败状态机驱动，而不是依赖分数段 |
| 自动恢复 | 已有 restore scheduler 和 recover action | 需要变成失败账号必经的恢复检测闭环 |
| 监控大盘账号总数/托管数/降级数/停用数 | Dashboard 有基础指标 | 需要新增托管、平台降级、平台停用等指标 |
| 账号明细字段 | 部分来自 account snapshot、inventory、upstream key | 需要整合组、平台、名称、优先级、余额、时延、倍率、托管状态 |
| 事件审计 | 已有 `EventRecord` | 需要补全事件类型、账号维度检索、操作来源、告警投递关联 |
| SMTP 告警 | 仅有 Webhook alert channel | 缺失，需要新增 SMTP channel |
| 健康分数可解释 | 已有 deductions，但用户反馈不可信 | 暂记录，不作为本轮主决策依据 |

### 2.3 现有结构性问题

1. 当前 SQLite store 使用 `pool_state` 单表 JSON payload 保存整体状态，便于快速迭代，但不利于事件检索、探测趋势、账号状态分布、告警投递查询和后续容量增长。
2. 决策引擎当前仍强依赖 `health_state` 和分数区间，和用户要求的“连续失败/连续恢复阈值”不完全一致。
3. 策略字段已经很多，但 UI 暴露的是 mode、priority buckets、idle probe、max models、failure TTL 等，不是用户口述的检测策略表单。
4. 当前 alerts 以 Webhook 为主，缺少 SMTP。
5. 账号级“是否托管”缺失，导致 dry-run/canary/auto 的边界不够符合用户预期。
6. 恢复逻辑已有执行器调度，但更像 action rollback/restore，不是独立的“失败账号恢复检测状态机”。
7. 上游站点配置和密钥成本能力已较多，容易在产品上喧宾夺主；本轮需要把它降为资产来源，主工作台转向本地账号调度稳定性。

## 3. 业界实践参考

本问题本质接近负载均衡健康检查、Outlier Detection 和 Readiness 控制。

1. Envoy Outlier Detection 将异常实例从健康负载均衡集合中移除，可基于连续失败、成功率、延迟等维度判断，并支持主动健康检查配合被动异常检测。被摘除实例会在 ejection time 后回到服务或通过主动健康检查恢复。
2. Kubernetes Probes 将 readiness 与 liveness 区分。readiness 失败代表暂时不接流量，liveness 失败才代表更强动作。Mikiko Pool 应把“临时不可调度”视为 readiness 语义，把“停用”视为更强的运维动作。
3. AWS ALB Target Health Check 提供 interval、timeout、healthy threshold、unhealthy threshold 等字段。Mikiko Pool 的检测间隔、失败阈值、恢复阈值、超时阈值可以采用同类配置模型。

参考链接：

1. Envoy Outlier Detection: https://www.envoyproxy.io/docs/envoy/latest/intro/arch_overview/upstream/outlier
2. Kubernetes Liveness, Readiness, and Startup Probes: https://kubernetes.io/docs/concepts/workloads/pods/probes/
3. AWS ALB Target Group Health Checks: https://docs.aws.amazon.com/elasticloadbalancing/latest/application/target-group-health-checks.html

设计启发：

1. 不要把一次错误立即等同于账号停用。
2. 使用连续失败阈值避免误杀。
3. 使用连续成功阈值避免抖动恢复。
4. 临时不可调度应优先于永久禁用。
5. 自动动作需要上限、审计、回滚和告警。
6. 主动探测和被动调度记录要能互相补充。

## 4. 推荐总体方案

### 4.1 技术路径

继续采用独立旁路控制面，不改 sub2api 请求热路径：

```mermaid
flowchart LR
    UI["Mikiko Pool Console"] --> API["Pool API"]
    API --> DB[("Mikiko Pool DB")]
    API --> Policy["Policy Engine"]
    API --> Monitor["Monitor Scheduler"]
    Monitor --> Collector["Local Account Collector"]
    Monitor --> Passive["Passive Signal Reader"]
    Monitor --> Probe["Active Probe Runner"]
    Passive --> State["Account Control State Machine"]
    Probe --> State
    State --> Decision["Decision Builder"]
    Decision --> Actuator["Sub2API Admin Actuator"]
    Actuator --> Local["Local Sub2API Admin API"]
    State --> Event["Event Audit"]
    Event --> Alert["Alert Dispatcher"]
    Alert --> SMTP["SMTP Email"]
    Alert --> Webhook["Webhook Optional"]
    Upstream["Upstream Supplier Sync"] --> DB
```

保留独立 sidecar 的原因：

1. 不改请求热路径，生产风险可控。
2. 可以先 shadow/dry-run，再开启托管账号的自动回写。
3. 支持跨上游资产和成本管理。
4. 用户目标是控制台和策略化调度，不是替换 sub2api 内部调度器。

### 4.2 产品信息架构调整

建议将控制台从现有“站点/密钥/策略/决策”平均分布，调整为以下主线：

1. 总览大盘：账号总数、托管数、正常、降级、临时不可调度、停用、恢复中、最近事件、告警状态。
2. 账号托管：账号列表、托管开关、当前状态、当前策略、最近探测、最近错误、手动探测、手动恢复。
3. 策略配置：全局策略、账号覆盖策略、策略预览。
4. 上游资产：上游供应商、API Key、分组倍率、成本、余额。
5. 事件审计：异常、动作、恢复、人工操作、告警投递。
6. 告警渠道：SMTP、Webhook。
7. 系统设置：调度器开关、并发、全局保护、数据保留。

### 4.3 核心状态机

新增或明确账号控制状态。建议字段 `control_state`：

1. `unmanaged`：未托管，不执行自动回写。
2. `observing`：仅监测，不执行自动回写，可用于前期灰度。
3. `managed_healthy`：托管且正常。
4. `suspect`：出现失败但未达清退阈值。
5. `temp_unschedulable`：临时不可调度，readiness 语义。
6. `temporarily_disabled`：临时停用，更强动作，到期后进入恢复检测。
7. `recovering`：恢复检测中。
8. `restored`：已恢复，下一轮归为 managed_healthy。
9. `manual_paused`：人工暂停托管或暂停自动动作。

状态流转：

```mermaid
stateDiagram-v2
    [*] --> unmanaged
    unmanaged --> observing: 开启监控
    observing --> managed_healthy: 开启托管
    managed_healthy --> suspect: 单轮失败
    suspect --> managed_healthy: 后续成功
    suspect --> temp_unschedulable: 连续失败达到失败阈值
    temp_unschedulable --> recovering: 到达恢复检测时间
    recovering --> managed_healthy: 连续成功达到恢复阈值
    recovering --> temporarily_disabled: 恢复检测继续失败且超过停用阈值
    temporarily_disabled --> recovering: 停用 TTL 到期
    managed_healthy --> manual_paused: 人工暂停
    suspect --> manual_paused: 人工暂停
    temp_unschedulable --> manual_paused: 人工暂停
    temporarily_disabled --> manual_paused: 人工暂停
    manual_paused --> observing: 恢复监控但不托管
    manual_paused --> managed_healthy: 恢复托管
```

### 4.4 监测决策规则

每轮监测对每个账号执行：

1. 解析有效策略：账号策略优先，否则全局策略。
2. 检查账号是否开启托管或观察。
3. 如果账号有近期使用记录：
   - 读取成功次数、错误次数、错误码、最近调用模型、P95 时延、最近错误时间。
   - 若错误信号足够明确，可直接计入失败计数。
   - 若信号不足或处于异常状态，进入主动探测。
4. 如果账号无近期使用记录：
   - 按策略执行主动探测。
5. 主动探测按模型列表选择最多 N 个模型。
6. 单模型探测如果请求失败、返回策略定义的失败状态码、超时或时延超过阈值，则该模型失败。
7. 本轮成功模型数达到 `min_success_model_count` 时，本轮通过，否则失败。
8. 本轮失败增加 `consecutive_failures`，成功清零失败计数并增加 `consecutive_successes`。
9. 达到失败阈值后执行临时不可调度或停用动作。
10. 达到恢复阈值后执行恢复动作。

## 5. 数据模型设计

当前 JSON payload store 可短期兼容，但建议为本轮重构引入结构化表。若为了快速交付，也可以先在 `fileState` 中新增结构，再在第二阶段迁移为结构化表。推荐最终结构如下。

### 5.1 `account_control_states`

记录本地账号托管和状态机。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | text | 内部 ID |
| `site_id` | text | 本地站点 ID，当前通常为 `local` |
| `account_id` | integer | sub2api 账号 ID |
| `managed` | boolean | 是否允许平台托管回写 |
| `monitor_enabled` | boolean | 是否进行监测 |
| `control_state` | text | 状态机状态 |
| `policy_id` | text nullable | 账号专属策略 |
| `consecutive_failures` | integer | 连续失败次数 |
| `consecutive_successes` | integer | 连续成功次数 |
| `last_probe_at` | datetime | 最近主动探测时间 |
| `last_passive_seen_at` | datetime | 最近使用记录时间 |
| `last_failure_at` | datetime | 最近失败时间 |
| `last_success_at` | datetime | 最近成功时间 |
| `ejected_until` | datetime nullable | 临时不可调度到期时间 |
| `disabled_until` | datetime nullable | 临时停用到期时间 |
| `last_action_run_id` | text nullable | 最近执行器动作 |
| `created_at` | datetime | 创建时间 |
| `updated_at` | datetime | 更新时间 |

索引：

1. `uk_account_control_site_account(site_id, account_id)`。
2. `idx_account_control_state(site_id, control_state)`。
3. `idx_account_control_managed(site_id, managed, monitor_enabled)`。
4. `idx_account_control_due(site_id, ejected_until, disabled_until)`。

### 5.2 `monitoring_policies`

可沿用当前 `MonitoringPolicyRecord`，但建议调整字段语义。

保留字段：

1. `scope`：`global`、`account` 优先；`platform`、`group` 可保留。
2. `probe.models`。
3. `probe.max_models_per_round`。
4. `probe.timeout_ms`。
5. `failure_conditions.probe_consecutive_failures`。
6. `failure_action.duration_seconds`。
7. `recovery_conditions.success_threshold`。
8. `recovery_conditions.max_latency_ms`。
9. `recovery_action.set_schedulable`、`clear_error`、`clear_rate_limit`、`restore_priority`。

新增或改名字段：

| 字段 | 说明 |
| --- | --- |
| `check_interval_seconds` | 检测间隔 |
| `recovery_check_interval_seconds` | 恢复检测间隔 |
| `min_success_model_count` | 每轮至少成功模型数 |
| `latency_threshold_ms` | 单次请求业务时延阈值 |
| `temporary_disable_after_failures` | 超过多少连续失败后进入临时停用，可大于失败阈值 |
| `temporary_disable_duration_seconds` | 临时停用时长 |

废弃字段：

1. `recovery_conditions.min_model_success_rate`：新 UI 不展示，新状态机不使用。

### 5.3 `probe_runs` 与 `probe_run_results`

当前 `ProbeRecord` 只保存每账号最近一次模型结果，不足以表达“一轮检测多个模型至少几个成功”。

`probe_runs`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | text | 探测轮次 ID |
| `site_id` | text | 站点 |
| `account_id` | integer | 账号 |
| `policy_id` | text | 使用策略 |
| `status` | text | `passed`/`failed`/`partial`/`skipped` |
| `success_count` | integer | 成功模型数 |
| `failure_count` | integer | 失败模型数 |
| `required_success_count` | integer | 要求成功数 |
| `latency_threshold_ms` | integer | 本轮时延阈值 |
| `started_at` | datetime | 开始时间 |
| `finished_at` | datetime | 结束时间 |

`probe_run_results`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | text | 结果 ID |
| `probe_run_id` | text | 探测轮次 |
| `model` | text | 模型 |
| `status` | text | `success`/`failed`/`timeout`/`latency_exceeded`/`error` |
| `status_code` | integer | HTTP 状态码 |
| `latency_ms` | integer | 总时延 |
| `ttft_ms` | integer | 首 token 时间 |
| `message` | text | 错误信息 |
| `created_at` | datetime | 时间 |

### 5.4 `event_audit_logs`

可以在现有 `EventRecord` 上增强：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | text | 事件 ID |
| `site_id` | text | 站点 |
| `account_id` | integer nullable | 账号 |
| `event_type` | text | 事件类型 |
| `level` | text | info/warn/error/critical |
| `source` | text | scheduler/operator/actuator/probe/upstream/alert |
| `operator` | text nullable | 人工操作者 |
| `action_type` | text nullable | 操作类型 |
| `before_state` | json nullable | 操作前 |
| `after_state` | json nullable | 操作后 |
| `payload` | json | 扩展信息 |
| `created_at` | datetime | 创建时间 |

### 5.5 `alert_channels`

当前已有 Webhook channel，需要扩展 SMTP。

新增 SMTP 配置字段可存为 `config_json`：

```json
{
  "type": "smtp",
  "host": "smtp.example.com",
  "port": 465,
  "security": "ssl",
  "username": "ops@example.com",
  "password_encrypted": "...",
  "from": "Mikiko Pool <ops@example.com>",
  "to": ["admin@example.com"],
  "cc": [],
  "event_levels": ["warn", "error", "critical"]
}
```

列表接口不得返回 `password_encrypted` 明文。

## 6. API 设计

沿用当前 `/api/sites/{siteID}` 风格，补充账号托管、策略、探测和 SMTP。

### 6.1 账号托管

#### `GET /api/sites/{siteID}/account-controls`

返回账号控制列表，合并 inventory、health、control state、last probe、policy、upstream cost。

关键响应字段：

```json
{
  "account_id": 101,
  "account_name": "gpt-main-01",
  "platform": "openai",
  "group_names": ["vip", "default"],
  "priority": 20,
  "balance": 12.5,
  "latency_ms": 832,
  "rate_multiplier": 1.2,
  "cost_cny_per_usd": 0.84,
  "monitor_enabled": true,
  "managed": true,
  "control_state": "managed_healthy",
  "policy_id": "policy_global",
  "consecutive_failures": 0,
  "consecutive_successes": 3,
  "last_probe_at": "2026-07-04T10:00:00Z"
}
```

#### `PUT /api/sites/{siteID}/account-controls/{accountID}`

设置监控/托管开关和账号策略。

请求：

```json
{
  "monitor_enabled": true,
  "managed": true,
  "policy_id": "policy_low_frequency",
  "manual_paused": false
}
```

行为：

1. 从未托管开启托管时，记录事件 `account_management_enabled`。
2. 关闭托管时，记录事件 `account_management_disabled`。
3. 关闭托管后不得继续执行自动降级和恢复回写，但可保留只读展示。

### 6.2 策略

#### `POST /api/sites/{siteID}/policies`

新策略请求建议形态：

```json
{
  "name": "默认全局策略",
  "scope": "global",
  "account_id": 0,
  "check_interval_seconds": 300,
  "recovery_check_interval_seconds": 600,
  "failure_threshold": 3,
  "temporary_disable_after_failures": 6,
  "temporary_disable_duration_seconds": 1800,
  "models": ["gpt-4.1-mini", "gpt-4o-mini"],
  "max_models_per_round": 2,
  "min_success_model_count": 1,
  "request_timeout_ms": 15000,
  "latency_threshold_ms": 10000,
  "recovery_success_threshold": 3,
  "failure_action": "temp_unschedulable",
  "recovery_action": {
    "set_schedulable": true,
    "clear_error": true,
    "clear_rate_limit": true,
    "restore_priority": true
  }
}
```

校验：

1. `min_success_model_count <= max_models_per_round`。
2. `max_models_per_round <= len(models)`，除非 models 为空表示不限制模型。
3. `failure_threshold >= 1`。
4. `recovery_success_threshold >= 1`。
5. 不接受 `min_success_rate`。

### 6.3 手动探测

#### `POST /api/sites/{siteID}/accounts/{accountID}/probe`

立即按账号有效策略执行一轮探测，可传 `dry_run` 或临时模型列表。

### 6.4 监控大盘

#### `GET /api/sites/{siteID}/control-dashboard`

返回：

1. `total_accounts`。
2. `managed_accounts`。
3. `monitor_enabled_accounts`。
4. `healthy_accounts`。
5. `degraded_accounts`。
6. `temp_unschedulable_accounts`。
7. `disabled_by_pool_accounts`。
8. `recovering_accounts`。
9. `unmanaged_accounts`。
10. `recent_events`。
11. `top_problem_accounts`。

### 6.5 SMTP 告警

#### `POST /api/sites/{siteID}/alert-channels`

支持 `type=smtp`：

```json
{
  "name": "运维邮箱",
  "type": "smtp",
  "status": "active",
  "config": {
    "host": "smtp.example.com",
    "port": 465,
    "security": "ssl",
    "username": "ops@example.com",
    "password": "secret",
    "from": "ops@example.com",
    "to": ["admin@example.com"],
    "event_levels": ["warn", "error", "critical"]
  }
}
```

#### `POST /api/sites/{siteID}/alert-channels/{channelID}/test`

发送测试邮件并写入投递记录。

## 7. 核心服务改造

### 7.1 Policy Engine

重构目标：

1. 保留现有 policy resolver 的 scope precedence。
2. UI 和 API 改为用户理解的检测策略字段。
3. 内部可通过 adapter 转换到现有 `MonitoringPolicyRecord`，减少一次性破坏。
4. 废弃 `min_model_success_rate`。
5. 增加策略解释接口，返回当前账号命中的字段来源。

### 7.2 Probe Runner

重构目标：

1. 从“单账号最近一次单模型 ProbeRecord”升级为“每轮多模型 ProbeRun”。
2. 一轮探测内按策略限制最多模型数。
3. 计算本轮 `success_count` 和 `required_success_count`。
4. 超过 `latency_threshold_ms` 的成功响应也判定为失败。
5. 探测结果需要进入审计和趋势数据。
6. 探测并发可全局配置，避免成本和上游限流。

### 7.3 Account Control State Machine

新增服务 `internal/control`：

职责：

1. 加载账号镜像、控制状态、有效策略、被动信号、主动探测结果。
2. 维护连续失败和连续成功计数。
3. 决定状态流转。
4. 生成动作建议。
5. 判断账号是否托管，未托管账号只记录建议，不回写 sub2api。
6. 为每次状态变化写事件审计。

### 7.4 Decision Engine

当前 decision engine 仍可保留 priority rebalance 能力，但本轮 P0 建议降低其优先级：

1. P0 先实现异常账号清退、临时停用、恢复。
2. P1 再恢复成本优先/稳定优先 priority rebalance。
3. 动作来源从 health score 改为 control state transition。
4. 每个 action 必须包含 `policy_id`、`trigger_signal`、`before_state`、`after_state`、`dry_run`、`managed`。

### 7.5 Actuator

执行器继续通过 sub2api Admin API 回写：

1. 临时不可调度：设置 `schedulable=false`，必要时提高 priority 或记录 restore schedule。
2. 临时停用：设置 `status=disabled` 和 `schedulable=false`，必须保存恢复前快照。
3. 恢复：恢复 `schedulable=true`，清理 error/rate-limit，恢复 priority，必要时恢复 status。
4. 未托管账号：只生成事件和建议，不执行回写。
5. 执行失败必须记录 `actuator_action_failed` 并触发告警。

### 7.6 Alert Dispatcher

新增 SMTP dispatcher：

1. 使用 Go 标准库 `net/smtp` 或更易维护的邮件库。若保持少依赖，优先标准库加 TLS 封装。
2. 支持 SSL/TLS/STARTTLS/None。
3. 邮件模板包含事件级别、账号、分组、策略、动作、原因、时间、链接。
4. 投递记录保存成功、错误、耗时、收件人。
5. 告警抑制规则可复用现有 duplicate suppression。

## 8. 前端改造

### 8.1 总览大盘

改造 Dashboard 首屏：

1. 账号总数。
2. 已托管账号。
3. 正常。
4. 降级。
5. 临时不可调度。
6. 平台停用。
7. 恢复中。
8. 最近 24 小时事件数。
9. 告警投递失败数。

### 8.2 账号页面

账号列表需要成为核心页面：

1. 表格列：托管开关、监控开关、状态、平台、账号名称、分组、优先级、余额、倍率、成本、最近时延、连续失败、连续成功、最近探测、当前策略、操作。
2. 操作：开启托管、暂停托管、手动探测、手动恢复、查看事件、绑定策略。
3. 筛选：平台、分组、托管状态、控制状态、是否异常、有无策略覆盖。

### 8.3 策略页面

策略表单围绕用户口述字段：

1. 检测间隔秒。
2. 失败阈值。
3. 检测模型列表。
4. 每轮测试模型数量。
5. 至少成功模型数。
6. 请求超时毫秒。
7. 时延阈值毫秒。
8. 临时停用阈值和时长。
9. 恢复成功阈值。
10. 作用范围：全局或指定账号。

不展示最低成功率。

### 8.4 告警页面

新增 SMTP 配置表单：

1. 主机。
2. 端口。
3. 安全协议。
4. 用户名。
5. 密码。
6. 发件人。
7. 收件人。
8. 事件级别。
9. 测试发送。
10. 投递历史。

## 9. 灰度和迁移

### 阶段 1：文档与对照

1. 输出差异清单。
2. 确认字段命名和状态机。
3. 确认 sub2api Admin API 可执行的回写能力。

### 阶段 2：只读状态机

1. 新增 account control state。
2. 新增托管开关，但默认全部 `managed=false`。
3. 执行监测，只记录状态和建议动作，不回写。
4. 大盘开始展示真实控制状态。

### 阶段 3：账号级托管灰度

1. 只允许手动选择少量账号托管。
2. 自动动作先 dry-run。
3. 验证事件、告警、恢复检测。
4. 可开启 canary，只执行第一条动作。

### 阶段 4：自动清退

1. 开启托管账号的自动临时不可调度。
2. 保留停用动作的二次确认或更高阈值。
3. 观察误杀率、恢复率、告警噪声。

### 阶段 5：结构化存储迁移

1. 从单表 JSON payload 迁移关键表。
2. 保留兼容读取。
3. 新增数据保留策略。

## 10. 测试策略

### 10.1 单元测试

1. 策略校验：阈值、模型数量、取消成功率字段。
2. Policy resolver：全局和账号级覆盖。
3. Probe aggregation：多模型成功数、时延失败、超时失败。
4. 状态机：连续失败、连续成功、临时不可调度、临时停用、恢复。
5. 未托管账号不执行 actuator。
6. SMTP 配置脱敏和投递失败记录。

### 10.2 集成测试

1. mock sub2api Admin API 拉取账号。
2. mock 使用记录和错误记录。
3. mock 探测接口返回成功/失败/慢响应。
4. 验证监控周期生成正确事件和动作。
5. 验证托管账号会回写，未托管账号不会回写。
6. 验证恢复检测成功后恢复 schedulable/status。

### 10.3 E2E

扩展当前 `mikiko-pool/e2e/smoke.mjs`：

1. 配置本地站点。
2. 同步账号。
3. 创建全局策略。
4. 开启一个账号托管。
5. 模拟探测连续失败。
6. 验证账号进入临时不可调度。
7. 模拟恢复连续成功。
8. 验证账号恢复正常。
9. 配置 SMTP mock server 或测试 double。
10. 验证关键事件触发邮件投递记录。

## 11. 风险与待确认项

### 11.1 风险

1. 误杀账号：通过连续失败阈值、托管开关、dry-run/canary、恢复检测降低风险。
2. 探测成本过高：通过账号级低频策略、模型数限制、被动优先、并发限制降低风险。
3. sub2api Admin API 能力不足：无法原生设置临时不可调度时，可用 `schedulable=false` + restore schedule 模拟。
4. 单表 JSON store 越来越重：本轮可短期兼容，但中期必须结构化。
5. SMTP 凭据泄漏：密码必须加密或至少不返回；日志不得打印明文。
6. 健康分数误导决策：本轮核心动作基于明确状态机和阈值，不基于分数。

### 11.2 待人工确认

| # | 问题 | 建议默认 |
| --- | --- | --- |
| 1 | “临时不可调度”在 sub2api 中是否只用 `schedulable=false` 表达 | 是，先不要求主项目新增接口 |
| 2 | “临时停用”是否允许写 `status=disabled` | 需要确认，风险高于 schedulable=false |
| 3 | 默认全局检测间隔 | 300 秒 |
| 4 | 默认失败阈值 | 连续 3 次失败 |
| 5 | 默认恢复阈值 | 连续 3 次成功 |
| 6 | 默认每轮模型数 | 1-2 个 |
| 7 | 默认时延阈值 | 10000 ms |
| 8 | SMTP 是否必须支持 STARTTLS 和 SSL | 建议都支持 |
| 9 | 是否保留 Webhook | 保留为附加渠道 |
| 10 | 是否立即迁移结构化 SQLite 表 | 建议先设计接口，实施可分阶段 |

## 12. 与现有文档的关系

当前已有 `docs/plans/2026-06-26-mikiko-pool-design.md` 和 `mikiko-pool/docs/completion-checklist.md`。这些文档说明项目原目标是独立旁路控制面，并已实现大量骨架能力。本文不是推翻旁路控制面的方向，而是重新校准产品重点：

1. 从“上游/成本/密钥/策略/决策能力集合”转为“本地账号托管与智能清退平台”。
2. 从“健康分数驱动”转为“明确阈值 + 状态机驱动”。
3. 从“全局策略雏形”转为“全局默认 + 账号级低频策略”。
4. 从“Webhook 告警”补齐到“SMTP 邮件告警”。
5. 从“事件列表”升级为“操作事件审计”。
6. 从“站点配置完成”升级为“账号大盘和账号明细可操作”。

## 13. 后续改造任务拆分建议

1. 需求差异审计：生成 current-vs-target checklist。
2. 数据模型：新增 account control state 和 probe run 聚合模型。
3. 策略 API：调整策略字段，废弃最低成功率。
4. 状态机：实现连续失败/恢复闭环。
5. 执行器保护：未托管账号不回写，托管账号才执行动作。
6. Dashboard：重做账号状态指标。
7. Accounts：增加托管开关、策略绑定和状态明细。
8. Alerts：新增 SMTP channel 和测试发送。
9. Events：增强事件类型、账号过滤和动作前后快照。
10. E2E：覆盖失败清退和恢复检测闭环。

## 14. 2026-07-05 实施校准记录

本次重构已将“账号健康分”和“自动探测”从旧的被动采样体系迁移到调度控制策略体系：

1. 账号健康分统一由 `dispatch_strategy` 产生，输入为账号基础状态、账号控制状态、最新 `ProbeRun` 和匹配策略。
2. 被动日志不再直接扣账号健康分；本地采集器可继续读取被动信号用于总览错误率，但账号列表与调度决策不再使用旧被动健康公式。
3. 自动周期探测只处理已开启监控且未手动暂停的账号；关闭监控或手动暂停后，该账号会退出周期探测。
4. 手动探测、批量探测和监控周期探测统一写入 `ProbeRun`；旧 `ProbeRecord` 仅作为历史兼容存储保留。
5. 功能开关型启动参数已迁移到 DB-backed scheduler settings，并在系统设置中可编辑，包括恢复任务、监控探测、本地采集、上游同步扫描、监控执行模式和相关间隔。
6. 账号工作台增加运行状态提示，展示监控调度器、本地快照采集、策略数量、进入周期处理的监控/托管账号数量。

需要保留的边界说明：

1. `addr`、`db`、`state`、`secret-key` 仍作为底层运行/数据/加密参数保留；它们不属于监控调度功能开关。
2. `health_signal_timeout_ms` 已进入 DB 设置，但健康分主路径不再依赖被动信号超时；该字段主要服务兼容采集路径。
