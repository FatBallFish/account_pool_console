export function apiURL(baseURL, path) {
  const cleanBase = String(baseURL || '').replace(/\/+$/, '');
  const cleanPath = String(path || '').replace(/^\/+/, '');
  if (!cleanBase) {
    return `/${cleanPath}`;
  }
  return `${cleanBase}/${cleanPath}`;
}

export function authHeaders(token) {
  const value = String(token || '').trim();
  return value ? { 'X-Admin-Password': value } : {};
}

export function buildDashboardSummary({ overview = {}, accountSnapshot = {}, groupSnapshot = {}, events = [] } = {}) {
  const accounts = Array.isArray(accountSnapshot.accounts) ? accountSnapshot.accounts : [];
  const groups = Array.isArray(groupSnapshot.groups) ? groupSnapshot.groups : [];
  const schedulableStates = new Set(['healthy', 'degraded']);
  const schedulableCount = accounts.filter((account) => schedulableStates.has(account.health_state)).length;
  const manageableAccounts = accounts.filter((account) => (
    String(account.auth_type || '').toLowerCase() !== 'oauth' &&
    Number(account.cost_cny_per_usd || 0) > 0
  ));
  return {
    accountCount: Number(overview.account_count ?? accounts.length),
    schedulableCount,
    abnormalCount: accounts.length - schedulableCount,
    errorRate: Number(overview.error_rate || 0),
    groupCount: groups.length,
    recentEventCount: events.length,
    topStableAccounts: [...manageableAccounts].sort((left, right) => Number(right.score || 0) - Number(left.score || 0)).slice(0, 5),
  };
}

export function buildControlDashboardCards(data = {}) {
  return [
    { label: '全部账号', value: Number(data.total_accounts || 0) },
    { label: '已托管', value: Number(data.managed_accounts || 0) },
    { label: '正常', value: Number(data.healthy_accounts || 0) },
    { label: '降级', value: Number(data.degraded_accounts || 0) },
    { label: '临时不可调度', value: Number(data.temp_unschedulable_accounts || 0) },
    { label: '平台停用', value: Number(data.disabled_by_pool_accounts || 0) },
    { label: '恢复中', value: Number(data.recovering_accounts || 0) },
    { label: '未托管', value: Number(data.unmanaged_accounts || 0) },
  ];
}

export function buildUpstreamSyncSummary(upstreamSites = []) {
  const sites = Array.isArray(upstreamSites) ? upstreamSites : [];
  return sites.reduce((summary, site) => {
    summary.total += 1;
    if (site.sync_enabled !== true) {
      summary.disabled += 1;
      return summary;
    }
    summary.enabled += 1;
    const status = String(site.last_sync_status || '').trim();
    if (status === 'success' || status === 'partial_success') {
      summary.successful += 1;
    } else if (status === 'failed') {
      summary.failed += 1;
    } else {
      summary.pending += 1;
    }
    return summary;
  }, {
    total: 0,
    enabled: 0,
    successful: 0,
    failed: 0,
    pending: 0,
    disabled: 0,
  });
}

export function groupAccountsByPlatformAndAuthType(accountSnapshot = {}) {
  const accounts = Array.isArray(accountSnapshot.accounts) ? accountSnapshot.accounts : [];
  const platforms = new Set(accounts.map((account) => account.platform || 'unknown'));
  return [...platforms].sort().map((platform) => {
    const platformAccounts = accounts.filter((account) => (account.platform || 'unknown') === platform);
    const authTypes = new Set(platformAccounts.map((account) => account.auth_type || 'unknown'));
    return {
      platform,
      accountCount: platformAccounts.length,
      authTypes: [...authTypes].sort().map((authType) => ({
        authType,
        accounts: platformAccounts
          .filter((account) => (account.auth_type || 'unknown') === authType)
          .sort((left, right) => Number(right.score || 0) - Number(left.score || 0)),
      })),
    };
  });
}

export function filterActuatorRuns(runs = [], filters = {}) {
  const mode = String(filters.mode || 'all').trim();
  const status = String(filters.status || 'all').trim();
  return (Array.isArray(runs) ? runs : []).filter((run) => {
    const modeMatches = !mode || mode === 'all' || run.mode === mode;
    const statusMatches = !status || status === 'all' || run.status === status;
    return modeMatches && statusMatches;
  });
}

export function formatNumber(value, digits = 2) {
  const number = Number(value);
  if (!Number.isFinite(number)) {
    return '-';
  }
  return number.toFixed(digits);
}

export function sitePayload(input = {}) {
  return {
    name: String(input.name || '').trim(),
    base_url: String(input.baseURL || '').trim().replace(/\/+$/, ''),
    admin_token: String(input.adminToken || '').trim(),
    role: String(input.role || '').trim() || 'local',
  };
}

export function policyPayload(input = {}) {
  const scope = String(input.scope || 'global').trim() || 'global';
  const payload = {
    name: String(input.name || '').trim(),
    scope,
  };
  const platform = String(input.platform || '').trim();
  if (scope === 'platform' && platform) {
    payload.platform = platform;
  }
  const mode = String(input.mode || '').trim();
  if (mode) {
    payload.mode = mode;
  }
  if (scope === 'account') {
    assignInt(payload, 'account_id', input.accountID);
  }
  const usesControlFields = hasControlPolicyFields(input);
  if (usesControlFields) {
    assignInt(payload, 'check_interval_seconds', input.checkIntervalSeconds);
    assignInt(payload, 'recovery_check_interval_seconds', input.recoveryCheckIntervalSeconds);
    assignInt(payload, 'failure_threshold', input.failureThreshold);
    assignInt(payload, 'temporary_disable_after_failures', input.temporaryDisableAfterFailures);
    assignInt(payload, 'temporary_disable_duration_seconds', input.temporaryDisableDurationSeconds);
    assignInt(payload, 'max_models_per_round', input.maxModelsPerRound);
    assignInt(payload, 'min_success_model_count', input.minSuccessModelCount);
    assignInt(payload, 'request_timeout_ms', input.requestTimeoutMS);
    assignInt(payload, 'latency_threshold_ms', input.latencyThresholdMS);
    assignInt(payload, 'recovery_success_threshold', input.recoverySuccessThreshold);
    const models = parseStringList(input.modelsText);
    if (models.length) {
      payload.models = models;
    }
  }
  const buckets = parseNumberList(input.healthyPriorityBuckets);
  if (buckets.length) {
    payload.healthy_priority_buckets = buckets;
  }
  const probe = {};
  if (input.probeEnabledConfigured && typeof input.probeEnabled === 'boolean') {
    probe.enabled = input.probeEnabled;
  }
  assignInt(probe, 'idle_probe_after_seconds', input.idleProbeAfterSeconds);
  if (!usesControlFields) {
    assignInt(probe, 'max_models_per_round', input.maxModelsPerRound);
  }
  if (Object.keys(probe).length) {
    payload.probe = probe;
  }
  const failureAction = {};
  assignInt(failureAction, 'duration_seconds', input.failureDurationSeconds);
  if (Object.keys(failureAction).length) {
    payload.failure_action = failureAction;
  }
  return payload;
}

export function validatePolicyPayload(payload = {}) {
  if (Number(payload.check_interval_seconds || 0) > 0 && Number(payload.check_interval_seconds) < 30) {
    return '检测间隔不能小于 30 秒';
  }
  if (Array.isArray(payload.models) && payload.models.length > 0 && Number(payload.max_models_per_round || 0) > payload.models.length) {
    return '最大探测模型数不能超过模型列表数量';
  }
  if (Number(payload.min_success_model_count || 0) > 0 &&
    Number(payload.max_models_per_round || 0) > 0 &&
    Number(payload.min_success_model_count) > Number(payload.max_models_per_round)) {
    return '最少成功模型数不能超过最大探测模型数';
  }
  if (Number(payload.temporary_disable_after_failures || 0) > 0 &&
    Number(payload.failure_threshold || 0) > 0 &&
    Number(payload.temporary_disable_after_failures) < Number(payload.failure_threshold)) {
    return '临时停用失败次数不能小于失败阈值';
  }
  return '';
}

function hasControlPolicyFields(input = {}) {
  return [
    'accountID',
    'checkIntervalSeconds',
    'recoveryCheckIntervalSeconds',
    'failureThreshold',
    'temporaryDisableAfterFailures',
    'temporaryDisableDurationSeconds',
    'modelsText',
    'minSuccessModelCount',
    'requestTimeoutMS',
    'latencyThresholdMS',
    'recoverySuccessThreshold',
  ].some((key) => String(input[key] ?? '').trim() !== '');
}

export function policyResolvePath(siteID, input = {}) {
  const params = new URLSearchParams();
  const platform = String(input.platform || '').trim();
  if (platform) {
    params.set('platform', platform);
  }
  const groupIDs = String(input.groupIDs || '').trim();
  if (groupIDs) {
    params.set('group_ids', groupIDs);
  }
  const accountID = String(input.accountID || '').trim();
  if (accountID) {
    params.set('account_id', accountID);
  }
  const query = params.toString();
  return `/api/sites/${siteID}/policies/resolve${query ? `?${query}` : ''}`;
}

export function actuatorApplyPayload(input = {}) {
  const keyFactory = typeof input.idempotencyKeyFactory === 'function'
    ? input.idempotencyKeyFactory
    : defaultIdempotencyKey;
  return {
    plan_id: String(input.planID || '').trim(),
    mode: String(input.mode || 'dry_run').trim() || 'dry_run',
    idempotency_key: String(input.idempotencyKey || keyFactory()).trim(),
  };
}

export function actuatorRollbackPayload(input = {}) {
  return {
    run_id: String(input.runID || '').trim(),
  };
}

export function upstreamKeyPayload(input = {}) {
  const payload = {
    name: String(input.name || '').trim(),
    platform: String(input.platform || '').trim(),
    group_name: String(input.groupName || '').trim(),
    source: String(input.source || '').trim() || 'manual',
    status: String(input.status || '').trim() || 'active',
  };
  assignNumber(payload, 'group_id', input.groupID);
  assignNumber(payload, 'group_rate_multiplier', input.groupRateMultiplier);
  assignNumber(payload, 'recharge_ratio_cny_per_usdt', input.rechargeRatioCNYPerUSDT);
  const keyPlaintext = String(input.keyPlaintext || '').trim();
  if (keyPlaintext) {
    payload.key_plaintext = keyPlaintext;
  } else {
    const keyPrefix = String(input.keyPrefix || '').trim();
    if (keyPrefix) {
      payload.key_prefix = keyPrefix;
    }
  }
  return payload;
}

export function upstreamGroupSyncPayload(input = {}) {
  const payload = {};
  assignNumber(payload, 'recharge_ratio_cny_per_usdt', input.rechargeRatioCNYPerUSDT);
  return payload;
}

export function upstreamKeyLinkPayload(input = {}) {
  return {
    accounts: parseAccountLinks(input.accountsText),
  };
}

export function alertChannelPayload(input = {}) {
  const payload = {
    name: String(input.name || '').trim(),
    type: String(input.type || 'webhook').trim() || 'webhook',
    endpoint_url: String(input.endpointURL || '').trim(),
    status: String(input.status || 'active').trim() || 'active',
  };
  if (payload.type === 'smtp') {
    payload.config = {
      host: String(input.smtpHost || '').trim(),
      security: String(input.smtpSecurity || 'starttls').trim() || 'starttls',
      username: String(input.smtpUsername || '').trim(),
      password: String(input.smtpPassword || '').trim(),
      from: String(input.smtpFrom || '').trim(),
      to: parseStringList(input.smtpTo),
    };
    assignInt(payload.config, 'port', input.smtpPort);
    delete payload.endpoint_url;
  }
  return payload;
}

export function alertDispatchPayload(input = {}) {
  return {
    event_id: String(input.eventID || '').trim(),
  };
}

function parseNumberList(value) {
  return String(value || '')
    .split(',')
    .map((item) => Number.parseInt(item.trim(), 10))
    .filter((number) => Number.isFinite(number));
}

function parseStringList(value) {
  return String(value || '')
    .split(/[\n,]+/)
    .map((item) => item.trim())
    .filter(Boolean);
}

function assignInt(target, key, value) {
  const number = Number.parseInt(String(value ?? '').trim(), 10);
  if (Number.isFinite(number) && number > 0) {
    target[key] = number;
  }
}

function assignNumber(target, key, value) {
  const number = Number(String(value ?? '').trim());
  if (Number.isFinite(number) && number > 0) {
    target[key] = number;
  }
}

function defaultIdempotencyKey() {
  if (globalThis.crypto?.randomUUID) {
    return globalThis.crypto.randomUUID();
  }
  return `act_${Date.now()}_${Math.random().toString(36).slice(2, 10)}`;
}

function parseAccountLinks(value) {
  return String(value || '')
    .split(/\n+/)
    .map((line) => {
      const [idPart, ...nameParts] = line.split(',');
      const accountID = Number.parseInt(String(idPart || '').trim(), 10);
      if (!Number.isFinite(accountID) || accountID <= 0) {
        return null;
      }
      return {
        account_id: accountID,
        account_name: nameParts.join(',').trim(),
      };
    })
    .filter(Boolean);
}
