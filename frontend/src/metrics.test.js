import assert from 'node:assert/strict';
import { test } from 'node:test';

import {
  apiURL,
  authHeaders,
  buildControlDashboardCards,
  buildDashboardSummary,
  buildUpstreamSyncSummary,
  filterActuatorRuns,
  actuatorApplyPayload,
  actuatorRollbackPayload,
  alertChannelPayload,
  alertDispatchPayload,
  groupAccountsByPlatformAndAuthType,
  policyPayload,
  policyResolvePath,
  sitePayload,
  upstreamGroupSyncPayload,
  upstreamKeyLinkPayload,
  upstreamKeyPayload,
  validatePolicyPayload,
} from './metrics.js';

test('buildDashboardSummary aggregates local snapshots and excludes oauth from stability ranking', () => {
  const summary = buildDashboardSummary({
    overview: { account_count: 4, error_rate: 0.125 },
    accountSnapshot: {
      accounts: [
        { account_id: 1, auth_type: 'api_key', health_state: 'healthy', score: 95, name: 'fast', cost_cny_per_usd: 1.2 },
        { account_id: 2, auth_type: 'oauth', health_state: 'healthy', score: 99, name: 'oauth' },
        { account_id: 3, auth_type: 'setup_token', health_state: 'degraded', score: 65, name: 'slow', cost_cny_per_usd: 2.1 },
        { account_id: 4, auth_type: 'api_key', health_state: 'healthy', score: 98, name: 'unlinked' },
      ],
    },
    groupSnapshot: {
      groups: [
        { group_id: 1, group_name: 'OpenAI Fast', score: 92 },
        { group_id: 2, group_name: 'Claude Stable', score: 82 },
      ],
    },
    events: [
      { id: 'event_1', event_type: 'local_collection_completed' },
    ],
  });

  assert.equal(summary.accountCount, 4);
  assert.equal(summary.schedulableCount, 4);
  assert.equal(summary.abnormalCount, 0);
  assert.equal(summary.errorRate, 0.125);
  assert.equal(summary.groupCount, 2);
  assert.equal(summary.recentEventCount, 1);
  assert.deepEqual(summary.topStableAccounts.map((account) => account.account_id), [1, 3]);
});

test('buildDashboardSummary only ranks manageable accounts with upstream cost', () => {
  const summary = buildDashboardSummary({
    accountSnapshot: {
      accounts: [
        { account_id: 1, auth_type: 'api_key', score: 85, cost_cny_per_usd: 1.2 },
        { account_id: 2, auth_type: 'api_key', score: 99 },
        { account_id: 3, auth_type: 'oauth', score: 100, cost_cny_per_usd: 1.0 },
        { account_id: 4, auth_type: 'setup_token', score: 90, cost_cny_per_usd: 1.4 },
      ],
    },
  });

  assert.deepEqual(summary.topStableAccounts.map((account) => account.account_id), [4, 1]);
});

test('buildControlDashboardCards maps account control metrics to Chinese cards', () => {
  const cards = buildControlDashboardCards({
    total_accounts: 5,
    managed_accounts: 2,
    healthy_accounts: 1,
    degraded_accounts: 1,
    temp_unschedulable_accounts: 1,
    disabled_by_pool_accounts: 1,
    recovering_accounts: 1,
    unmanaged_accounts: 1,
  });

  assert.deepEqual(cards.map((card) => card.label), [
    '全部账号',
    '已托管',
    '正常',
    '降级',
    '临时不可调度',
    '平台停用',
    '恢复中',
    '未托管',
  ]);
  assert.deepEqual(cards.map((card) => card.value), [5, 2, 1, 1, 1, 1, 1, 1]);
});

test('buildUpstreamSyncSummary counts enabled upstream sync states', () => {
  const summary = buildUpstreamSyncSummary([
    { id: 'vendor-a', sync_enabled: true, last_sync_status: 'success' },
    { id: 'vendor-b', sync_enabled: true, last_sync_status: 'partial_success' },
    { id: 'vendor-c', sync_enabled: true, last_sync_status: 'failed' },
    { id: 'vendor-d', sync_enabled: true },
    { id: 'vendor-e', sync_enabled: false, last_sync_status: 'success' },
  ]);

  assert.deepEqual(summary, {
    total: 5,
    enabled: 4,
    successful: 2,
    failed: 1,
    pending: 1,
    disabled: 1,
  });
});

test('buildUpstreamSyncSummary requires explicit sync enabled flag', () => {
  const summary = buildUpstreamSyncSummary([
    { id: 'vendor-a', last_sync_status: 'success' },
  ]);

  assert.equal(summary.enabled, 0);
  assert.equal(summary.successful, 0);
  assert.equal(summary.disabled, 1);
});

test('groupAccountsByPlatformAndAuthType groups accounts in two dimensions', () => {
  const grouped = groupAccountsByPlatformAndAuthType({
    accounts: [
      { account_id: 2, name: 'b', platform: 'openai', auth_type: 'oauth', score: 80 },
      { account_id: 1, name: 'a', platform: 'openai', auth_type: 'api_key', score: 95 },
      { account_id: 3, name: 'c', platform: 'gemini', auth_type: 'setup_token', score: 70 },
    ],
  });

  assert.deepEqual(grouped.map((group) => group.platform), ['gemini', 'openai']);
  assert.deepEqual(grouped[1].authTypes.map((group) => group.authType), ['api_key', 'oauth']);
  assert.deepEqual(grouped[1].authTypes[0].accounts.map((account) => account.account_id), [1]);
});

test('apiURL joins base URL and path without duplicate slashes', () => {
  assert.equal(apiURL('http://127.0.0.1:8090/', '/api/sites'), 'http://127.0.0.1:8090/api/sites');
  assert.equal(apiURL('', '/api/sites'), '/api/sites');
});

test('authHeaders adds admin password only when configured', () => {
  assert.deepEqual(authHeaders('secret'), { 'X-Admin-Password': 'secret' });
  assert.deepEqual(authHeaders(''), {});
});

test('sitePayload trims site form values and preserves admin token for create request', () => {
  assert.deepEqual(sitePayload({
    name: ' Local ',
    baseURL: ' http://sub2api.local/ ',
    adminToken: ' token ',
    role: '',
  }), {
    name: 'Local',
    base_url: 'http://sub2api.local',
    admin_token: 'token',
    role: 'local',
  });
});

test('policyPayload builds a compact monitoring policy request with typed values', () => {
  assert.deepEqual(policyPayload({
    name: ' Global Stability ',
    scope: 'global',
    platform: ' openai ',
    mode: 'stability_first',
    healthyPriorityBuckets: '10, 20,60',
    probeEnabledConfigured: true,
    probeEnabled: false,
    idleProbeAfterSeconds: '1800',
    maxModelsPerRound: '2',
    failureDurationSeconds: '120',
  }), {
    name: 'Global Stability',
    scope: 'global',
    mode: 'stability_first',
    healthy_priority_buckets: [10, 20, 60],
    probe: {
      enabled: false,
      idle_probe_after_seconds: 1800,
      max_models_per_round: 2,
    },
    failure_action: {
      duration_seconds: 120,
    },
  });
});

test('policyPayload omits probe enabled when the field is not explicitly configured', () => {
  assert.deepEqual(policyPayload({
    name: ' Cost First ',
    scope: 'global',
    mode: 'cost_first',
    probeEnabled: false,
  }), {
    name: 'Cost First',
    scope: 'global',
    mode: 'cost_first',
  });
});

test('policyPayload includes platform only for platform policies', () => {
  assert.equal(policyPayload({ name: 'OpenAI', scope: 'platform', platform: 'openai' }).platform, 'openai');
});

test('policyPayload builds dispatch control policy fields without success rate', () => {
  const payload = policyPayload({
    name: ' Account Low Cost ',
    scope: 'account',
    accountID: '101',
    checkIntervalSeconds: '900',
    recoveryCheckIntervalSeconds: '1200',
    failureThreshold: '3',
    temporaryDisableAfterFailures: '6',
    temporaryDisableDurationSeconds: '1800',
    modelsText: 'gpt-4.1-mini\n gpt-4o-mini ',
    maxModelsPerRound: '2',
    minSuccessModelCount: '1',
    requestTimeoutMS: '15000',
    latencyThresholdMS: '10000',
    recoverySuccessThreshold: '4',
  });

  assert.deepEqual(payload, {
    name: 'Account Low Cost',
    scope: 'account',
    account_id: 101,
    check_interval_seconds: 900,
    recovery_check_interval_seconds: 1200,
    failure_threshold: 3,
    temporary_disable_after_failures: 6,
    temporary_disable_duration_seconds: 1800,
    models: ['gpt-4.1-mini', 'gpt-4o-mini'],
    max_models_per_round: 2,
    min_success_model_count: 1,
    request_timeout_ms: 15000,
    latency_threshold_ms: 10000,
    recovery_success_threshold: 4,
  });
  assert.equal('min_success_rate' in payload, false);
  assert.equal('min_model_success_rate' in payload, false);
});

test('validatePolicyPayload catches backend control policy validation errors before submit', () => {
  assert.equal(validatePolicyPayload({
    check_interval_seconds: 10,
  }), '检测间隔不能小于 30 秒');

  assert.equal(validatePolicyPayload({
    check_interval_seconds: 30,
    models: ['gpt-5.5', 'gpt-5.4'],
    max_models_per_round: 5,
  }), '最大探测模型数不能超过模型列表数量');
});

test('actuatorApplyPayload trims plan id and mode and creates an idempotency key', () => {
  const payload = actuatorApplyPayload({
    planID: ' plan_123 ',
    mode: ' canary ',
    idempotencyKey: ' run-once ',
  });

  assert.deepEqual(payload, {
    plan_id: 'plan_123',
    mode: 'canary',
    idempotency_key: 'run-once',
  });
});

test('actuatorApplyPayload falls back to dry_run and generated idempotency key', () => {
  const payload = actuatorApplyPayload({
    planID: 'plan_1',
    idempotencyKeyFactory: () => 'generated-key',
  });

  assert.deepEqual(payload, {
    plan_id: 'plan_1',
    mode: 'dry_run',
    idempotency_key: 'generated-key',
  });
});

test('actuatorRollbackPayload trims run id', () => {
  assert.deepEqual(actuatorRollbackPayload({ runID: ' run_abc ' }), { run_id: 'run_abc' });
});

test('upstreamKeyPayload builds typed key create request', () => {
  assert.deepEqual(upstreamKeyPayload({
    name: ' Cheap key ',
    platform: ' openai ',
    groupID: '12',
    groupName: ' Fast ',
    groupRateMultiplier: '0.18',
    rechargeRatioCNYPerUSDT: '7.2',
    keyPrefix: ' sk-abc ',
    keyPlaintext: ' ',
    source: ' manual ',
    status: '',
  }), {
    name: 'Cheap key',
    platform: 'openai',
    group_id: 12,
    group_name: 'Fast',
    group_rate_multiplier: 0.18,
    recharge_ratio_cny_per_usdt: 7.2,
    key_prefix: 'sk-abc',
    source: 'manual',
    status: 'active',
  });
});

test('upstreamKeyPayload sends plaintext instead of prefix when provided', () => {
  const payload = upstreamKeyPayload({
    name: 'Secret',
    keyPrefix: 'sk-prefix',
    keyPlaintext: ' sk-secret ',
  });

  assert.equal(payload.key_plaintext, 'sk-secret');
  assert.equal(payload.key_prefix, undefined);
});

test('upstreamGroupSyncPayload parses recharge ratio', () => {
  assert.deepEqual(upstreamGroupSyncPayload({ rechargeRatioCNYPerUSDT: '7.2' }), {
    recharge_ratio_cny_per_usdt: 7.2,
  });
});

test('upstreamKeyLinkPayload parses newline account links', () => {
  assert.deepEqual(upstreamKeyLinkPayload({
    accountsText: '10, openai-01\n11\nbad\n12, gemini',
  }), {
    accounts: [
      { account_id: 10, account_name: 'openai-01' },
      { account_id: 11, account_name: '' },
      { account_id: 12, account_name: 'gemini' },
    ],
  });
});

test('alertChannelPayload builds webhook channel request', () => {
  assert.deepEqual(alertChannelPayload({
    name: ' Ops ',
    type: '',
    endpointURL: ' https://hooks.example.com ',
    status: '',
  }), {
    name: 'Ops',
    type: 'webhook',
    endpoint_url: 'https://hooks.example.com',
    status: 'active',
  });
});

test('alertChannelPayload builds smtp channel config', () => {
  assert.deepEqual(alertChannelPayload({
    name: ' Mail ',
    type: 'smtp',
    smtpHost: ' smtp.example.com ',
    smtpPort: '587',
    smtpSecurity: 'starttls',
    smtpUsername: ' ops ',
    smtpPassword: ' secret ',
    smtpFrom: ' ops@example.com ',
    smtpTo: 'dev@example.com, ops@example.com',
  }), {
    name: 'Mail',
    type: 'smtp',
    status: 'active',
    config: {
      host: 'smtp.example.com',
      security: 'starttls',
      username: 'ops',
      password: 'secret',
      from: 'ops@example.com',
      to: ['dev@example.com', 'ops@example.com'],
      port: 587,
    },
  });
});

test('alertDispatchPayload trims event id', () => {
  assert.deepEqual(alertDispatchPayload({ eventID: ' event_1 ' }), { event_id: 'event_1' });
});

test('policyResolvePath builds query from platform group and account context', () => {
  assert.equal(
    policyResolvePath('site_1', { platform: ' openai ', groupIDs: '10, 20', accountID: '300' }),
    '/api/sites/site_1/policies/resolve?platform=openai&group_ids=10%2C+20&account_id=300',
  );
});

test('policyResolvePath omits empty context fields', () => {
  assert.equal(policyResolvePath('site_1', {}), '/api/sites/site_1/policies/resolve');
});

test('filterActuatorRuns filters by mode and status', () => {
  const runs = [
    { id: 'run_1', mode: 'dry_run', status: 'previewed' },
    { id: 'run_2', mode: 'canary', status: 'applied' },
    { id: 'run_3', mode: 'auto', status: 'failed' },
  ];

  assert.deepEqual(filterActuatorRuns(runs, { mode: 'canary', status: 'applied' }).map((run) => run.id), ['run_2']);
  assert.deepEqual(filterActuatorRuns(runs, { mode: 'all', status: 'failed' }).map((run) => run.id), ['run_3']);
  assert.deepEqual(filterActuatorRuns(runs, {}).map((run) => run.id), ['run_1', 'run_2', 'run_3']);
});
