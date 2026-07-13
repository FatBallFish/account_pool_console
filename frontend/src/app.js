import {
  actuatorApplyPayload,
  actuatorRollbackPayload,
  alertChannelPayload,
  alertDispatchPayload,
  apiURL,
  authHeaders,
  buildControlDashboardCards,
  buildDashboardSummary,
  buildUpstreamSyncSummary,
  filterActuatorRuns,
  formatNumber,
  policyPayload,
  policyResolvePath,
  sitePayload,
  upstreamGroupSyncPayload,
  upstreamKeyLinkPayload,
  upstreamKeyPayload,
  validatePolicyPayload,
} from './metrics.js';

const LOCAL_SITE_ID = 'local';

const state = {
  apiBaseURL: 'http://127.0.0.1:8090',
  adminPassword: localStorage.getItem('mikikoPool.adminPassword') || '',
  activeTab: localStorage.getItem('mikikoPool.activeTab') || 'dashboard',
  selectedSiteID: LOCAL_SITE_ID,
  localSite: null,
  upstreamSites: [],
  upstreamGroups: [],
  upstreamAPIKeys: [],
  upstreamBalance: null,
  upstreamBalances: {},
  schedulerSettings: null,
  selectedUpstreamSiteID: '',
  editingUpstreamSiteID: '',
  localSiteDirty: false,
  schedulerSettingsDirty: false,
  health: null,
  inventory: null,
  events: [],
  upstreamKeys: [],
  overview: null,
  accountSnapshot: null,
  accountControls: [],
  controlDashboard: null,
  groupSnapshot: null,
  alertChannels: [],
  alertDeliveries: [],
  policies: [],
  resolvedPolicy: null,
  decision: null,
  actuatorRun: null,
  actuatorRuns: [],
  upstreamLinks: [],
  selectedUpstreamKeyID: localStorage.getItem('mikikoPool.selectedUpstreamKeyID') || '',
  selectedAccountPlatform: '',
  selectedAccountAuthType: '',
  accountControlFilters: {
    platform: 'all',
    authType: 'all',
    monitor: 'all',
    managed: 'all',
    search: '',
  },
  siteTests: {},
  liveRefreshSource: null,
  liveRefreshPoller: null,
  liveRefreshInFlight: false,
  loading: false,
  error: '',
};

const $ = (selector) => document.querySelector(selector);

const labelMaps = {
  role: {
    local: '本地',
    upstream: '上游',
    both: '双向',
    site: '站点',
  },
  status: {
    active: '启用',
    inactive: '停用',
    healthy: '健康',
    degraded: '降级',
    ejected: '已摘除',
    unknown: '未知',
    linked: '已关联',
    synced: '已同步',
    failed: '失败',
    success: '成功',
    partial_success: '部分成功',
    previewed: '已预览',
    applied: '已执行',
    rolled_back: '已回滚',
  },
  source: {
    manual: '手动',
    api: '接口',
    derived: '估算',
    no_samples: '无样本',
    passive_traffic: '被动日志',
    account_state: '账号状态',
    dispatch_strategy: '调度策略',
  },
  auth_type: {
    api_key: 'API Key',
    oauth: 'OAuth',
    setup_token: 'Setup Token',
    unknown: '未知',
  },
  mode: {
    dry_run: '试运行',
    canary: '灰度',
    auto: '自动',
    rollback: '回滚',
    restore_due: '到期恢复',
    stability_first: '稳定优先',
    cost_first: '成本优先',
  },
  scope: {
    global: '全局',
    platform: '平台',
  },
  level: {
    unknown: '未知',
    normal: '正常',
    warning: '预警',
    critical: '紧急',
  },
  event_type: {
    local_collection_completed: '本地采集完成',
    local_collection_failed: '本地采集失败',
    monitor_cycle_completed: '监控周期完成',
    decision_generated: '调度决策已生成',
    cost_changed: '成本快照已更新',
    upstream_balance_low: '上游余额偏低',
    balance_low: '余额达到阈值',
    upstream_sync_completed: '上游同步完成',
    upstream_sync_failed: '上游同步失败',
    upstream_auth_failed: '上游登录失败',
    upstream_key_revealed: '上游密钥已查看',
    upstream_key_linked: '上游密钥已关联账号',
    upstream_key_synced: '上游密钥已同步到账号',
    group_cost_synced: '分组成本已同步',
    monitoring_policy_saved: '监控策略已保存',
    actuator_applied: '调度动作已执行',
    actuator_previewed: '调度动作已预览',
    actuator_rolled_back: '调度动作已回滚',
    actuator_restore_due_processed: '到期恢复已处理',
    batch_probe_completed: '批量探测完成',
    site_connection_tested: '站点连接已测试',
  },
};

window.addEventListener('DOMContentLoaded', () => {
  bindControls();
  renderShell();
  if (state.adminPassword) {
    startLiveRefresh();
    void refreshAll();
  }
});

function bindControls() {
  bindTabs();
  $('#apiBaseURL').value = state.apiBaseURL;
  $('#settingsAdminPassword').value = '';
  onClick('#loginSubmit', () => void loginWithPassword());
  $('#loginAdminPassword').addEventListener('keydown', (event) => {
    if (event.key === 'Enter') {
      void loginWithPassword();
    }
  });
  onClick('#saveConnection', () => {
    state.apiBaseURL = $('#apiBaseURL').value.trim();
    const nextPassword = $('#settingsAdminPassword').value.trim();
    if (nextPassword) {
      state.adminPassword = nextPassword;
      localStorage.setItem('mikikoPool.adminPassword', state.adminPassword);
      $('#settingsAdminPassword').value = '';
    }
    startLiveRefresh();
    void refreshAll();
  });
  onClick('#refreshAll', () => void refreshAll());
  onClick('#saveSchedulerSettings', () => void saveSchedulerSettings());
  bindSchedulerSettingsDirtyTracking();
  onClick('#runMonitor', () => void runMonitorCycle());
  onClick('#runDecision', () => void runDecision());
  onClick('#applyDecision', () => void applyDecision());
  onClick('#rollbackDecision', () => void rollbackDecision());
  $('#actuatorRunModeFilter').addEventListener('change', () => renderDecision());
  $('#actuatorRunStatusFilter').addEventListener('change', () => renderDecision());
  onClick('#saveLocalSite', () => void saveLocalSite());
  onClick('#testLocalSite', () => void testLocalSiteConnection());
  onClick('#createUpstreamSite', () => void createUpstreamSite());
  onClick('#saveUpstreamSiteEdit', () => void saveUpstreamSiteEdit());
  onClick('#cancelUpstreamSiteEdit', () => {
    state.editingUpstreamSiteID = '';
    renderShell();
  });
  for (const selector of ['#localSiteName', '#localSiteBaseURL', '#localSiteAdminToken']) {
    $(selector).addEventListener('input', updateLocalSiteDirtyState);
  }
  $('#upstreamSiteList').addEventListener('click', (event) => {
    const actionButton = event.target.closest('[data-upstream-action]');
    if (!actionButton) {
      return;
    }
    void handleUpstreamSiteAction(actionButton.dataset.upstreamAction, actionButton.dataset.upstreamSiteId);
  });
  $('#savePolicy').addEventListener('click', () => void savePolicy());
  $('#resolvePolicy').addEventListener('click', () => void resolvePolicy());
  $('#createUpstreamKey').addEventListener('click', () => void createUpstreamKey());
  $('#syncGroupCosts').addEventListener('click', () => void syncGroupCosts());
  $('#upstreamKeySelect').addEventListener('change', (event) => {
    state.selectedUpstreamKeyID = event.target.value;
    localStorage.setItem('mikikoPool.selectedUpstreamKeyID', state.selectedUpstreamKeyID);
    void refreshUpstreamLinks();
  });
  $('#linkUpstreamKey').addEventListener('click', () => void linkUpstreamKey());
  $('#syncLinkedAccounts').addEventListener('click', () => void syncLinkedAccounts());
  $('#createAlertChannel').addEventListener('click', () => void createAlertChannel());
  $('#dispatchAlert').addEventListener('click', () => void dispatchAlert());
  bindAccountControlFilters();
  $('#accountControlList')?.addEventListener('click', (event) => {
    const button = event.target.closest('[data-account-control-action]');
    if (!button) {
      return;
    }
    void handleAccountControlAction(button.dataset.accountControlAction, button.dataset.accountId);
  });
}

function bindAccountControlFilters() {
  const filterBindings = [
    ['#accountPlatformFilter', 'platform'],
    ['#accountAuthTypeFilter', 'authType'],
    ['#accountMonitorFilter', 'monitor'],
    ['#accountManagedFilter', 'managed'],
  ];
  for (const [selector, key] of filterBindings) {
    $(selector)?.addEventListener('change', (event) => {
      state.accountControlFilters[key] = event.target.value;
      renderAccounts();
    });
  }
  $('#accountNameSearch')?.addEventListener('input', (event) => {
    state.accountControlFilters.search = event.target.value;
    renderAccounts();
  });
}

function onClick(selector, handler) {
  const element = $(selector);
  if (element) {
    element.addEventListener('click', handler);
  }
}

function bindTabs() {
  for (const tab of document.querySelectorAll('[data-tab-target]')) {
    tab.addEventListener('click', () => {
      activateTab(tab.dataset.tabTarget);
    });
  }
  activateTab(state.activeTab);
}

async function loginWithPassword() {
  const password = $('#loginAdminPassword').value.trim();
  if (!password) {
    $('#loginError').hidden = false;
    $('#loginError').textContent = '请输入管理员密码';
    return;
  }
  state.adminPassword = password;
  localStorage.setItem('mikikoPool.adminPassword', state.adminPassword);
  $('#loginError').hidden = true;
  $('#loginError').textContent = '';
  setLoading(true);
  try {
    state.localSite = await getJSON('/api/local-site');
    state.selectedSiteID = LOCAL_SITE_ID;
    $('#loginAdminPassword').value = '';
    state.error = '';
    renderShell();
    startLiveRefresh();
    void refreshAll();
  } catch {
    // decodeResponse owns the unauthorized redirect state.
  } finally {
    setLoading(false);
    renderShell();
  }
}

function logoutToLogin(message = '管理员密码无效或已过期，请重新输入') {
  stopLiveRefresh();
  state.adminPassword = '';
  localStorage.removeItem('mikikoPool.adminPassword');
  state.localSite = null;
  state.upstreamSites = [];
  state.upstreamBalances = {};
  state.selectedSiteID = LOCAL_SITE_ID;
  state.error = '';
  $('#loginError').hidden = false;
  $('#loginError').textContent = message;
  renderShell();
}

function startLiveRefresh() {
  stopLiveRefresh();
  if (!state.adminPassword) {
    return;
  }
  const source = new EventSource(streamURL());
  state.liveRefreshSource = source;
  source.addEventListener('snapshot_tick', () => {
    void triggerLiveRefresh('sse');
  });
  source.onerror = () => {
    if (state.liveRefreshSource === source) {
      source.close();
      state.liveRefreshSource = null;
      startPollingRefresh();
    }
  };
}

function startPollingRefresh() {
  if (state.liveRefreshPoller) {
    return;
  }
  state.liveRefreshPoller = setInterval(() => void triggerLiveRefresh('polling'), 15000);
}

function stopLiveRefresh() {
  if (state.liveRefreshSource) {
    state.liveRefreshSource.close();
    state.liveRefreshSource = null;
  }
  if (state.liveRefreshPoller) {
    clearInterval(state.liveRefreshPoller);
    state.liveRefreshPoller = null;
  }
}

async function triggerLiveRefresh(source) {
  if (state.liveRefreshInFlight || !state.adminPassword) {
    return;
  }
  state.liveRefreshInFlight = true;
  try {
    await refreshLocalAndUpstream({ render: false });
    await refreshSiteData({ progressive: false });
    state.error = '';
  } catch (error) {
    state.error = `${source === 'sse' ? '实时刷新' : '自动刷新'}失败：${error.message}`;
    renderShell();
  } finally {
    state.liveRefreshInFlight = false;
  }
}

async function savePolicy() {
  if (!state.selectedSiteID) {
    return;
  }
  const payload = policyPayload({
    name: $('#policyName').value,
    scope: $('#policyScope').value,
    platform: $('#policyPlatform').value,
    accountID: $('#policyAccountID')?.value,
    mode: $('#policyMode').value,
    healthyPriorityBuckets: $('#policyBuckets').value,
    probeEnabledConfigured: true,
    probeEnabled: $('#policyProbeEnabled').checked,
    idleProbeAfterSeconds: $('#policyIdleProbeAfter').value,
    checkIntervalSeconds: $('#policyCheckInterval')?.value,
    recoveryCheckIntervalSeconds: $('#policyRecoveryCheckInterval')?.value,
    failureThreshold: $('#policyFailureThreshold')?.value,
    temporaryDisableAfterFailures: $('#policyTemporaryDisableAfterFailures')?.value,
    temporaryDisableDurationSeconds: $('#policyTemporaryDisableDuration')?.value,
    modelsText: $('#policyModels')?.value,
    maxModelsPerRound: $('#policyMaxModels').value,
    minSuccessModelCount: $('#policyMinSuccessModels')?.value,
    requestTimeoutMS: $('#policyRequestTimeout')?.value,
    latencyThresholdMS: $('#policyLatencyThreshold')?.value,
    recoverySuccessThreshold: $('#policyRecoverySuccessThreshold')?.value,
    failureDurationSeconds: $('#policyFailureTTL').value,
  });
  if (!payload.name) {
    state.error = '请填写策略名称';
    renderShell();
    return;
  }
  const validationError = validatePolicyPayload(payload);
  if (validationError) {
    state.error = validationError;
    renderShell();
    return;
  }
  setLoading(true);
  try {
    await postJSON(`/api/sites/${state.selectedSiteID}/policies`, payload);
    $('#policyName').value = '';
    await refreshSiteData();
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function resolvePolicy() {
  if (!state.selectedSiteID) {
    return;
  }
  setLoading(true);
  try {
    state.resolvedPolicy = await getJSON(policyResolvePath(state.selectedSiteID, {
      platform: $('#resolvePlatform').value,
      groupIDs: $('#resolveGroupIDs').value,
      accountID: $('#resolveAccountID').value,
    }));
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function saveLocalSite() {
  const payload = localSiteFormPayload();
  if (!payload.base_url) {
    state.error = '请填写本地站点地址';
    renderShell();
    return;
  }
  if (!payload.admin_token && !state.localSite?.admin_token_configured) {
    state.error = '请填写本地站点管理员令牌';
    renderShell();
    return;
  }
  setLoading(true);
  try {
    state.localSite = await putJSON('/api/local-site', payload);
    $('#localSiteAdminToken').value = '';
    state.localSiteDirty = false;
    await refreshAll();
    await waitForInitialLocalSnapshot();
    await refreshSiteData({ progressive: false });
    state.error = '';
    showToast('本地站点已保存');
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function testLocalSiteConnection() {
  const payload = localSiteFormPayload();
  const dirty = isLocalSiteFormDirty();
  if (!payload.base_url) {
    state.error = '请填写本地站点地址';
    renderShell();
    return;
  }
  if (dirty && !payload.admin_token) {
    state.error = '当前本地站点配置有未保存修改，测试前请重新输入管理员令牌';
    renderShell();
    return;
  }
  setLoading(true);
  try {
    const result = await postJSON('/api/local-site/test-connection', dirty ? payload : {});
    state.siteTests[LOCAL_SITE_ID] = result;
    state.error = '';
    if (result.success) {
      showToast('本地站点连接测试成功');
    }
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function createUpstreamSite() {
  const payload = {
    name: $('#upstreamSiteName').value.trim(),
    base_url: $('#upstreamSiteBaseURL').value.trim(),
    username: $('#upstreamSiteUsername').value.trim(),
    password: $('#upstreamSitePassword').value.trim(),
    recharge_ratio_cny_per_usd: Number($('#upstreamSiteRatio').value || 0),
  };
  if (!payload.base_url || !payload.username || !payload.password) {
    state.error = '请填写上游地址、用户邮箱和密码';
    renderShell();
    return;
  }
  setLoading(true);
  try {
    await postJSON('/api/upstream-sites/test-login', payload);
    const created = await postJSON('/api/upstream-sites', payload);
    state.selectedUpstreamSiteID = created.id;
    clearUpstreamSiteForm();
    await postJSON(`/api/upstream-sites/${created.id}/sync`, {});
    await refreshUpstreamSites({ render: false });
    await refreshUpstreamDetails(created.id, { render: false });
    state.error = '';
    showToast('上游供应商已添加并同步');
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function saveUpstreamSiteEdit() {
  const siteID = state.editingUpstreamSiteID;
  if (!siteID) {
    return;
  }
  const payload = {
    name: $('#upstreamEditName').value.trim(),
    base_url: $('#upstreamEditBaseURL').value.trim(),
    username: $('#upstreamEditUsername').value.trim(),
    password: $('#upstreamEditPassword').value.trim(),
    recharge_ratio_cny_per_usd: Number($('#upstreamEditRatio').value || 0),
    sync_enabled: $('#upstreamEditSyncEnabled').checked,
    sync_interval_seconds: Number($('#upstreamEditInterval').value || 600),
    balance_low_threshold: Number($('#upstreamEditBalanceThreshold').value || 0),
    eta_low_threshold_hours: Number($('#upstreamEditETAThreshold').value || 0),
    notify_group_changes: $('#upstreamEditNotifyGroupChanges').checked,
    notify_key_changes: $('#upstreamEditNotifyKeyChanges').checked,
  };
  if (!payload.base_url || !payload.username) {
    state.error = '请填写上游地址和用户邮箱';
    renderShell();
    return;
  }
  setLoading(true);
  try {
    const saved = await putJSON(`/api/upstream-sites/${siteID}`, payload);
    state.selectedUpstreamSiteID = saved.id;
    state.editingUpstreamSiteID = '';
    await refreshUpstreamSites({ render: false });
    await refreshUpstreamDetails(saved.id, { render: false });
    state.error = '';
    showToast('上游供应商已更新');
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function handleUpstreamSiteAction(action, siteID) {
  if (!siteID) {
    return;
  }
  if (action === 'select') {
    state.selectedUpstreamSiteID = siteID;
    await refreshUpstreamDetails(siteID);
    return;
  }
  if (action === 'edit') {
    const site = state.upstreamSites.find((item) => item.id === siteID);
    if (!site) {
      return;
    }
    state.editingUpstreamSiteID = siteID;
    state.selectedUpstreamSiteID = siteID;
    renderShell();
    fillUpstreamEditForm(site);
    return;
  }
  if (action === 'delete') {
    const site = state.upstreamSites.find((item) => item.id === siteID);
    if (!site || !window.confirm(`确认删除上游供应商「${site.name}」？`)) {
      return;
    }
    setLoading(true);
    try {
      await deleteJSON(`/api/upstream-sites/${siteID}`);
      if (state.selectedUpstreamSiteID === siteID) {
        state.selectedUpstreamSiteID = '';
      }
      await refreshUpstreamSites({ render: false });
      state.upstreamGroups = [];
      state.upstreamAPIKeys = [];
      state.upstreamBalance = null;
      state.error = '';
    } catch (error) {
      state.error = error.message;
    } finally {
      setLoading(false);
      renderShell();
    }
    return;
  }
  const endpoint = action === 'sync' ? 'sync' : 'test-login';
  setLoading(true);
  try {
    await postJSON(`/api/upstream-sites/${siteID}/${endpoint}`, {});
    await refreshUpstreamSites({ render: false });
    await refreshUpstreamDetails(siteID, { render: false });
    state.selectedUpstreamSiteID = siteID;
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function refreshAll() {
  setLoading(true);
  try {
    await refreshLocalAndUpstream({ render: false });
    state.error = '';
    setLoading(false);
    renderShell();
    void refreshSiteData({ progressive: true }).catch((error) => {
      state.error = error.message;
      renderShell();
    });
  } catch (error) {
    state.error = error.message;
    setLoading(false);
    renderShell();
  }
}

async function refreshLocalAndUpstream(options = {}) {
  const [localResult, upstreamResult, schedulerResult] = await Promise.allSettled([
    getJSON('/api/local-site'),
    getJSON('/api/upstream-sites'),
    getJSON('/api/settings/scheduler'),
  ]);
  state.localSite = settledValue(localResult);
  state.upstreamSites = settledValue(upstreamResult) || [];
  state.schedulerSettings = settledValue(schedulerResult);
  await refreshAllUpstreamBalances();
  if (!state.selectedUpstreamSiteID && state.upstreamSites.length) {
    state.selectedUpstreamSiteID = state.upstreamSites[0].id;
  }
  if (state.selectedUpstreamSiteID && !state.upstreamSites.some((site) => site.id === state.selectedUpstreamSiteID)) {
    state.selectedUpstreamSiteID = state.upstreamSites[0]?.id || '';
  }
  if (state.selectedUpstreamSiteID) {
    await refreshUpstreamDetails(state.selectedUpstreamSiteID, { render: false });
  }
  if (options.render !== false) {
    renderShell();
  }
}

async function saveSchedulerSettings() {
  setLoading(true);
  try {
    state.schedulerSettings = await putJSON('/api/settings/scheduler', schedulerSettingsFormPayload());
    state.schedulerSettingsDirty = false;
    state.error = '';
    showToast('后台采集设置已保存');
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function refreshUpstreamSites(options = {}) {
  state.upstreamSites = await getJSON('/api/upstream-sites');
  await refreshAllUpstreamBalances();
  if (options.render !== false) {
    renderShell();
  }
}

async function refreshAllUpstreamBalances() {
  const results = await Promise.allSettled(state.upstreamSites.map((site) => getJSON(`/api/upstream-sites/${site.id}/balance`)));
  state.upstreamBalances = {};
  state.upstreamSites.forEach((site, index) => {
    const balance = settledValue(results[index]);
    if (balance) {
      state.upstreamBalances[site.id] = balance;
    }
  });
}

async function refreshUpstreamDetails(siteID, options = {}) {
  if (!siteID) {
    state.upstreamGroups = [];
    state.upstreamAPIKeys = [];
    state.upstreamBalance = null;
    if (options.render !== false) {
      renderShell();
    }
    return;
  }
  const [groups, keys, balance] = await Promise.allSettled([
    getJSON(`/api/upstream-sites/${siteID}/groups`),
    getJSON(`/api/upstream-sites/${siteID}/api-keys`),
    getJSON(`/api/upstream-sites/${siteID}/balance`),
  ]);
  state.upstreamGroups = settledValue(groups) || [];
  state.upstreamAPIKeys = settledValue(keys) || [];
  state.upstreamBalance = settledValue(balance);
  if (state.upstreamBalance) {
    state.upstreamBalances[siteID] = state.upstreamBalance;
  } else {
    delete state.upstreamBalances[siteID];
  }
  if (options.render !== false) {
    renderShell();
  }
}

async function refreshSiteData(options = {}) {
  if (!state.selectedSiteID) {
    state.health = null;
    state.inventory = null;
    state.overview = null;
    state.accountSnapshot = null;
    state.accountControls = [];
    state.controlDashboard = null;
    state.groupSnapshot = null;
    state.events = [];
    state.upstreamKeys = [];
    state.alertChannels = [];
    state.alertDeliveries = [];
    state.policies = [];
    state.resolvedPolicy = null;
    state.decision = null;
    state.actuatorRun = null;
    state.actuatorRuns = [];
    state.upstreamLinks = [];
    state.selectedUpstreamKeyID = '';
    renderShell();
    return;
  }
  const siteID = state.selectedSiteID;
  const fastRequests = [
    { key: 'overview', load: () => getJSON('/api/local-site/overview'), apply: (value) => { state.overview = value; } },
    { key: 'accountSnapshot', load: () => getJSON('/api/local-site/accounts'), apply: (value) => { state.accountSnapshot = value; } },
    { key: 'accountControls', load: () => getJSON(`/api/sites/${siteID}/account-controls`), apply: (value) => { state.accountControls = value || []; } },
    { key: 'controlDashboard', load: () => getJSON(`/api/sites/${siteID}/control-dashboard`), apply: (value) => { state.controlDashboard = value || null; } },
    { key: 'groupSnapshot', load: () => getJSON('/api/local-site/groups'), apply: (value) => { state.groupSnapshot = value; } },
    { key: 'events', load: () => getJSON(`/api/sites/${siteID}/events`), apply: (value) => { state.events = value || []; } },
    {
      key: 'upstreamKeys',
      load: () => getJSON(`/api/sites/${siteID}/upstream-keys`),
      apply: (value) => {
        state.upstreamKeys = value || [];
        updateSelectedUpstreamKey();
      },
      after: () => refreshUpstreamLinks({ render: false }),
    },
    { key: 'policies', load: () => getJSON(`/api/sites/${siteID}/policies`), apply: (value) => { state.policies = value || []; } },
    { key: 'alertChannels', load: () => getJSON(`/api/sites/${siteID}/alert-channels`), apply: (value) => { state.alertChannels = value || []; } },
    { key: 'alertDeliveries', load: () => getJSON(`/api/sites/${siteID}/alert-deliveries`), apply: (value) => { state.alertDeliveries = value || []; } },
    { key: 'actuatorRuns', load: () => getJSON(`/api/sites/${siteID}/actuator/runs?limit=50`), apply: (value) => { state.actuatorRuns = value || []; } },
  ];
  const runRequest = async (request) => {
    try {
      const value = await request.load();
      if (siteID !== state.selectedSiteID) {
        return;
      }
      request.apply(value);
      if (request.after) {
        await request.after();
      }
      renderAfterSiteDataChunk(options);
    } catch (error) {
      if (siteID === state.selectedSiteID) {
        state.error = error.message;
        renderAfterSiteDataChunk(options);
      }
    }
  };
  await Promise.allSettled([
    ...fastRequests.map(runRequest),
  ]);
  renderShell();
}

async function waitForInitialLocalSnapshot() {
  for (let attempt = 0; attempt < 8; attempt += 1) {
    const [overviewResult, accountResult, groupResult] = await Promise.allSettled([
      getJSON('/api/local-site/overview'),
      getJSON('/api/local-site/accounts'),
      getJSON('/api/local-site/groups'),
    ]);
    const overview = settledValue(overviewResult);
    const accountSnapshot = settledValue(accountResult);
    const groupSnapshot = settledValue(groupResult);
    if (overview) {
      state.overview = overview;
    }
    if (accountSnapshot) {
      state.accountSnapshot = accountSnapshot;
    }
    if (groupSnapshot) {
      state.groupSnapshot = groupSnapshot;
    }
    if (hasFreshSnapshotTime(overview) || (accountSnapshot?.accounts || []).length || (groupSnapshot?.groups || []).length) {
      return;
    }
    await delay(500);
  }
}

function hasFreshSnapshotTime(snapshot) {
  const generatedAt = String(snapshot?.generated_at || '');
  return generatedAt !== '' && !generatedAt.startsWith('0001-');
}

function updateSelectedUpstreamKey() {
  if (state.selectedUpstreamKeyID && !state.upstreamKeys.some((key) => key.id === state.selectedUpstreamKeyID)) {
    state.selectedUpstreamKeyID = '';
  }
  if (!state.selectedUpstreamKeyID && state.upstreamKeys.length) {
    state.selectedUpstreamKeyID = state.upstreamKeys[0].id;
  }
  localStorage.setItem('mikikoPool.selectedUpstreamKeyID', state.selectedUpstreamKeyID);
}

function renderAfterSiteDataChunk(options = {}) {
  if (options.progressive !== false) {
    renderShell();
  }
}

async function refreshUpstreamLinks(options = {}) {
  if (!state.selectedSiteID || !state.selectedUpstreamKeyID) {
    state.upstreamLinks = [];
    if (options.render !== false) {
      renderShell();
    }
    return;
  }
  try {
    state.upstreamLinks = await getJSON(`/api/sites/${state.selectedSiteID}/upstream-keys/${state.selectedUpstreamKeyID}/links`);
    state.error = '';
  } catch (error) {
    state.upstreamLinks = [];
    state.error = error.message;
  }
  if (options.render !== false) {
    renderShell();
  }
}

async function runMonitorCycle() {
  if (!state.selectedSiteID) {
    return;
  }
  setLoading(true);
  try {
    await postJSON(`/api/sites/${state.selectedSiteID}/monitor/run`, { sync_inventory: true, apply_mode: 'dry_run' });
    await refreshSiteData();
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function runDecision() {
  if (!state.selectedSiteID) {
    return;
  }
  setLoading(true);
  try {
    state.decision = await postJSON(`/api/sites/${state.selectedSiteID}/decisions/run`, {});
    state.actuatorRun = null;
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function createUpstreamKey() {
  if (!state.selectedSiteID) {
    return;
  }
  const payload = upstreamKeyPayload({
    name: $('#upstreamName').value,
    platform: $('#upstreamPlatform').value,
    groupID: $('#upstreamGroupID').value,
    groupName: $('#upstreamGroupName').value,
    groupRateMultiplier: $('#upstreamGroupRate').value,
    rechargeRatioCNYPerUSDT: $('#upstreamRechargeRatio').value,
    keyPrefix: $('#upstreamKeyPrefix').value,
    keyPlaintext: $('#upstreamKeyPlaintext').value,
    source: 'manual',
    status: 'active',
  });
  if (!payload.name) {
    state.error = '请填写上游密钥名称';
    renderShell();
    return;
  }
  setLoading(true);
  try {
    const created = await postJSON(`/api/sites/${state.selectedSiteID}/upstream-keys`, payload);
    state.selectedUpstreamKeyID = created.id;
    localStorage.setItem('mikikoPool.selectedUpstreamKeyID', state.selectedUpstreamKeyID);
    clearUpstreamKeyForm();
    await refreshSiteData();
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function syncGroupCosts() {
  if (!state.selectedSiteID) {
    return;
  }
  const payload = upstreamGroupSyncPayload({
    rechargeRatioCNYPerUSDT: $('#groupSyncRechargeRatio').value,
  });
  if (!payload.recharge_ratio_cny_per_usdt) {
    state.error = '请填写充值倍率';
    renderShell();
    return;
  }
  setLoading(true);
  try {
    await postJSON(`/api/sites/${state.selectedSiteID}/upstream-keys/sync-groups`, payload);
    await refreshSiteData();
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function linkUpstreamKey() {
  if (!state.selectedSiteID || !state.selectedUpstreamKeyID) {
    return;
  }
  const payload = upstreamKeyLinkPayload({
    accountsText: $('#upstreamLinkAccounts').value,
  });
  if (!payload.accounts.length) {
    state.error = '请至少填写一个关联账号';
    renderShell();
    return;
  }
  setLoading(true);
  try {
    await postJSON(`/api/sites/${state.selectedSiteID}/upstream-keys/${state.selectedUpstreamKeyID}/links`, payload);
    $('#upstreamLinkAccounts').value = '';
    await refreshUpstreamLinks({ render: false });
    await refreshSiteData();
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function syncLinkedAccounts() {
  if (!state.selectedSiteID || !state.selectedUpstreamKeyID) {
    return;
  }
  setLoading(true);
  try {
    const result = await postJSON(`/api/sites/${state.selectedSiteID}/upstream-keys/${state.selectedUpstreamKeyID}/sync-linked-accounts`, {});
    state.error = result.failed_count ? `关联账号同步完成，失败 ${result.failed_count} 个` : '';
    await refreshUpstreamLinks({ render: false });
    await refreshSiteData();
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function createAlertChannel() {
  if (!state.selectedSiteID) {
    return;
  }
  const payload = alertChannelPayload({
    name: $('#alertChannelName').value,
    type: $('#alertChannelType').value,
    endpointURL: $('#alertEndpointURL').value,
    status: $('#alertChannelStatus').value,
    smtpHost: $('#alertSMTPHost')?.value,
    smtpPort: $('#alertSMTPPort')?.value,
    smtpSecurity: $('#alertSMTPSecurity')?.value,
    smtpUsername: $('#alertSMTPUsername')?.value,
    smtpPassword: $('#alertSMTPPassword')?.value,
    smtpFrom: $('#alertSMTPFrom')?.value,
    smtpTo: $('#alertSMTPTo')?.value,
  });
  const isSMTP = payload.type === 'smtp';
  if (!payload.name || (!isSMTP && !payload.endpoint_url) || (isSMTP && (!payload.config?.host || !payload.config?.from || !payload.config?.to?.length))) {
    state.error = isSMTP ? '请填写 SMTP 主机、发件人和收件人' : '请填写告警渠道名称和推送地址';
    renderShell();
    return;
  }
  setLoading(true);
  try {
    await postJSON(`/api/sites/${state.selectedSiteID}/alert-channels`, payload);
    $('#alertChannelName').value = '';
    $('#alertEndpointURL').value = '';
    for (const selector of ['#alertSMTPHost', '#alertSMTPPort', '#alertSMTPUsername', '#alertSMTPPassword', '#alertSMTPFrom', '#alertSMTPTo']) {
      if ($(selector)) {
        $(selector).value = '';
      }
    }
    await refreshSiteData();
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function dispatchAlert() {
  if (!state.selectedSiteID) {
    return;
  }
  const payload = alertDispatchPayload({ eventID: $('#alertEventID').value });
  if (!payload.event_id) {
    state.error = '请填写事件 ID';
    renderShell();
    return;
  }
  setLoading(true);
  try {
    await postJSON(`/api/sites/${state.selectedSiteID}/alerts/dispatch`, payload);
    await refreshSiteData();
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function handleAccountControlAction(action, accountID) {
  const account = state.accountControls.find((item) => String(item.account_id) === String(accountID));
  if (!account) {
    return;
  }
  if (action === 'probe') {
    await runAccountControlProbe(account.account_id);
    return;
  }
  const patch = {
    monitor_enabled: account.monitor_enabled,
    managed: account.managed,
    manual_paused: account.manual_paused,
    policy_id: account.policy_id || '',
  };
  if (action === 'toggle-monitor') {
    patch.monitor_enabled = !account.monitor_enabled;
    if (!patch.monitor_enabled) {
      patch.managed = false;
    }
  }
  if (action === 'toggle-managed') {
    patch.monitor_enabled = true;
    patch.managed = !account.managed;
  }
  await updateAccountControl(account.account_id, patch);
}

async function updateAccountControl(accountID, patch) {
  setLoading(true);
  try {
    await putJSON(`/api/sites/${state.selectedSiteID}/account-controls/${accountID}`, patch);
    await refreshSiteData({ progressive: false });
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function runAccountControlProbe(accountID) {
  setLoading(true);
  try {
    await postJSON(`/api/sites/${state.selectedSiteID}/accounts/${accountID}/probe`, {});
    await refreshSiteData({ progressive: false });
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function applyDecision() {
  if (!state.selectedSiteID || !state.decision?.id) {
    return;
  }
  const mode = $('#actuatorMode').value;
  setLoading(true);
  try {
    state.actuatorRun = await postJSON(`/api/sites/${state.selectedSiteID}/actuator/apply`, actuatorApplyPayload({
      planID: state.decision.id,
      mode,
    }));
    await refreshSiteData();
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function rollbackDecision() {
  if (!state.selectedSiteID || !state.actuatorRun?.id) {
    return;
  }
  setLoading(true);
  try {
    state.actuatorRun = await postJSON(`/api/sites/${state.selectedSiteID}/actuator/rollback`, actuatorRollbackPayload({
      runID: state.actuatorRun.id,
    }));
    await refreshSiteData();
    state.error = '';
  } catch (error) {
    state.error = error.message;
  } finally {
    setLoading(false);
    renderShell();
  }
}

async function getJSON(path) {
  const response = await fetch(apiURL(state.apiBaseURL, path), {
    headers: { Accept: 'application/json', ...authHeaders(state.adminPassword) },
  });
  return decodeResponse(response);
}

function streamURL() {
  const params = new URLSearchParams();
  if (state.adminPassword) {
    params.set('admin_password', state.adminPassword);
  }
  const query = params.toString();
  return apiURL(state.apiBaseURL, `/api/stream${query ? `?${query}` : ''}`);
}

async function postJSON(path, body) {
  const response = await fetch(apiURL(state.apiBaseURL, path), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json', ...authHeaders(state.adminPassword) },
    body: JSON.stringify(body || {}),
  });
  return decodeResponse(response);
}

async function deleteJSON(path) {
  const response = await fetch(apiURL(state.apiBaseURL, path), {
    method: 'DELETE',
    headers: { Accept: 'application/json', ...authHeaders(state.adminPassword) },
  });
  return decodeResponse(response);
}

async function putJSON(path, body) {
  const response = await fetch(apiURL(state.apiBaseURL, path), {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json', ...authHeaders(state.adminPassword) },
    body: JSON.stringify(body || {}),
  });
  return decodeResponse(response);
}

async function decodeResponse(response) {
  const payload = await response.json().catch(() => ({}));
  if (response.status === 401 || response.status === 403) {
    logoutToLogin(payload.message || '无权限，请重新输入管理员密码');
    throw new Error(payload.message || `请求失败，状态码 ${response.status}`);
  }
  if (!response.ok || payload.code !== 0) {
    throw new Error(payload.message || `请求失败，状态码 ${response.status}`);
  }
  return payload.data;
}

function renderShell() {
  const authenticated = Boolean(state.adminPassword);
  $('#loginView').hidden = authenticated;
  $('#appShell').hidden = !authenticated;
  if (!authenticated) {
    return;
  }
  renderTabs();
  document.body.classList.toggle('is-loading', state.loading);
  $('#errorBanner').hidden = !state.error;
  $('#errorBanner').textContent = state.error;
  renderDashboard();
  renderSites();
  renderAccounts();
  renderPolicies();
  renderDecision();
  renderUpstream();
  renderAlerts();
  renderEvents();
  renderSettings();
}

function renderDashboard() {
  const summary = buildDashboardSummary({
    overview: state.overview || {},
    accountSnapshot: state.accountSnapshot || {},
    groupSnapshot: state.groupSnapshot || {},
    events: state.events,
  });
  const upstreamSync = buildUpstreamSyncSummary(state.upstreamSites);
  $('#dashboardGrid').innerHTML = [
    metricCard('本地账号数', summary.accountCount, `${summary.schedulableCount} 个健康/降级，${summary.abnormalCount} 个异常`),
    metricCard('整体错误率', `${formatNumber(summary.errorRate * 100, 2)}%`, '来自最近一次后台采集快照'),
    metricCard('分组数', summary.groupCount, '已分配账号所在分组'),
    metricCard('上游同步', `${upstreamSync.successful}/${upstreamSync.enabled}`, `${upstreamSync.failed} 个失败，${upstreamSync.pending} 个待同步，${upstreamSync.disabled} 个关闭`),
  ].join('');
  $('#topStable').innerHTML = summary.topStableAccounts.length
    ? summary.topStableAccounts.map((account) => `<li><span>${escapeHTML(account.name || `#${account.account_id}`)} <small>${escapeHTML(localize('auth_type', account.auth_type || 'unknown'))}</small></span><strong>${formatNumber(account.score, 1)}</strong></li>`).join('')
    : '<li class="empty-line">暂无可管理账号健康数据</li>';
  const groups = state.groupSnapshot?.groups || [];
  $('#groupHealthList').innerHTML = groups.length
    ? groups.map(groupHealthRow).join('')
    : '<p class="empty-line">暂无分组健康数据</p>';
  $('#upstreamBalanceSummary').innerHTML = renderUpstreamBalanceSummary();
}

function groupHealthRow(group) {
  const authSummary = Object.entries(group.auth_type_counts || {})
    .map(([type, count]) => `${localize('auth_type', type)} ${count}`)
    .join('，') || '暂无账号';
  return `
    <article class="group-health-row">
      <div>
        <strong>${escapeHTML(group.group_name || `#${group.group_id}`)}</strong>
        <span>${escapeHTML(group.platform || '-')}，${escapeHTML(authSummary)}</span>
      </div>
      <meter min="0" max="100" value="${Number(group.score || 0)}"></meter>
      <b>${formatNumber(group.score, 1)}</b>
      <small>错误率 ${formatNumber(Number(group.error_rate || 0) * 100, 2)}%</small>
    </article>
  `;
}

function renderUpstreamBalanceSummary() {
  if (!state.upstreamSites.length) {
    return '<p class="empty-line">暂无上游供应商</p>';
  }
  return `
    <dl>
      ${state.upstreamSites.map((site) => {
        const balance = state.upstreamBalances[site.id];
        return `<dt>${escapeHTML(site.name || site.id)}</dt><dd>${balance ? `${formatNumber(balance.available_credit, 6)} ${escapeHTML(balance.currency || 'USD')}` : '暂无余额快照'}</dd>`;
      }).join('')}
    </dl>
  `;
}

function renderSites() {
  if (state.localSite && !state.localSiteDirty) {
    $('#localSiteName').value = $('#localSiteName').value || state.localSite.name || '';
    $('#localSiteBaseURL').value = $('#localSiteBaseURL').value || state.localSite.base_url || '';
  }
  $('#localSiteUnsavedHint').hidden = !state.localSiteDirty;
  const localTest = state.siteTests[LOCAL_SITE_ID];
  $('#localSiteStatus').innerHTML = state.localSite
    ? `
      <strong>${escapeHTML(localize('status', state.localSite.status || 'active'))}</strong>
      <span>令牌${state.localSite.admin_token_configured ? '已配置' : '未配置'}，最近同步 ${escapeHTML(state.localSite.last_sync_at || '从未同步')}</span>
      <small>${escapeHTML(localTest ? siteTestLabel(localTest) : '尚未测试连接')}</small>
    `
    : '<strong>未配置</strong><span>请先保存本地站点地址和管理员令牌</span>';

  $('#upstreamSiteList').innerHTML = state.upstreamSites.length
    ? state.upstreamSites.map((site) => `
      <tr class="${site.id === state.selectedUpstreamSiteID ? 'is-selected-row' : ''}">
        <td>${escapeHTML(site.name)}</td>
        <td>${escapeHTML(site.base_url)}</td>
        <td>${escapeHTML(site.username || '-')}</td>
        <td>${escapeHTML(formatUpstreamBalance(site.id))}</td>
        <td>${formatNumber(site.recharge_ratio_cny_per_usd, 3)} <small>${escapeHTML(site.recharge_ratio_source || '-')}</small></td>
        <td>${site.group_count || 0}</td>
        <td>${site.api_key_count || 0}</td>
        <td>${site.sync_enabled ? `${site.sync_interval_seconds || 600}s` : '关闭'}</td>
        <td>${escapeHTML(localize('status', site.status || '-'))}</td>
        <td class="table-actions">
          <button type="button" class="btn-small btn-secondary" data-upstream-action="select" data-upstream-site-id="${escapeHTML(site.id)}">查看</button>
          <button type="button" class="btn-small btn-secondary" data-upstream-action="edit" data-upstream-site-id="${escapeHTML(site.id)}">编辑</button>
          <button type="button" class="btn-small btn-secondary" data-upstream-action="test-login" data-upstream-site-id="${escapeHTML(site.id)}">测试</button>
          <button type="button" class="btn-small btn-secondary" data-upstream-action="sync" data-upstream-site-id="${escapeHTML(site.id)}">同步</button>
          <button type="button" class="btn-small btn-danger" data-upstream-action="delete" data-upstream-site-id="${escapeHTML(site.id)}">删除</button>
        </td>
      </tr>
    `).join('')
    : '<tr><td colspan="10" class="empty-line">暂无上游供应商</td></tr>';

  const selected = state.upstreamSites.find((site) => site.id === state.selectedUpstreamSiteID);
  const editing = state.upstreamSites.find((site) => site.id === state.editingUpstreamSiteID);
  $('#upstreamEditPanel').hidden = !editing;
  $('#upstreamDetailSummary').innerHTML = selected
    ? `
      <article class="metric-card"><span>当前上游</span><strong>${escapeHTML(selected.name)}</strong><p>${escapeHTML(selected.base_url)}</p></article>
      <article class="metric-card"><span>可用余额</span><strong>${state.upstreamBalance ? formatNumber(state.upstreamBalance.available_credit, 6) : '-'}</strong><p>${escapeHTML(state.upstreamBalance?.currency || '暂无余额快照')}</p></article>
      <article class="metric-card"><span>同步状态</span><strong>${escapeHTML(localize('status', selected.last_sync_status || selected.status || '-'))}</strong><p>${escapeHTML(selected.last_sync_at || '从未同步')}</p></article>
    `
    : '<p class="hint-text">选择一个上游供应商后查看余额、分组倍率和 API Key。</p>';
  $('#upstreamGroupList').innerHTML = state.upstreamGroups.length
    ? state.upstreamGroups.map((group) => `
      <tr>
        <td>${escapeHTML(group.name || group.remote_group_id)}</td>
        <td>${escapeHTML(group.platform || '-')}</td>
        <td>${formatNumber(group.rate_multiplier, 3)}</td>
        <td>${formatNumber(group.recharge_ratio_cny_per_usd, 3)}</td>
        <td>${formatNumber(group.unit_cost_cny_per_usd, 6)}</td>
        <td>${escapeHTML(localize('status', group.status || '-'))}</td>
      </tr>
    `).join('')
    : '<tr><td colspan="6" class="empty-line">暂无分组同步数据</td></tr>';
  $('#upstreamAPIKeyList').innerHTML = state.upstreamAPIKeys.length
    ? state.upstreamAPIKeys.map((key) => {
      const group = upstreamGroupForKey(key);
      return `
        <tr>
          <td>${escapeHTML(key.name || key.remote_key_id)}</td>
          <td>${escapeHTML([key.key_prefix, key.key_suffix].filter(Boolean).join('...') || '-')}</td>
          <td>${escapeHTML(key.group_name || key.remote_group_id || '-')}</td>
          <td>${escapeHTML(key.platform || group?.platform || '-')}</td>
          <td>${formatNumber(group?.rate_multiplier, 3)}</td>
          <td>${formatNumber(group?.unit_cost_cny_per_usd, 6)}</td>
          <td>${escapeHTML(localize('status', key.status || '-'))}</td>
        </tr>
      `;
    }).join('')
    : '<tr><td colspan="7" class="empty-line">暂无 API Key 同步数据</td></tr>';
}

function renderAccounts() {
  renderAccountControlWorkbench();
}

function renderAccountControlWorkbench() {
  const dashboardCards = buildControlDashboardCards(state.controlDashboard || {});
  $('#controlDashboardGrid').innerHTML = dashboardCards.map((card) => metricCard(card.label, card.value, '')).join('');
  renderAccountControlStatusHint();
  const rows = buildAccountControlRows();
  renderAccountControlFilterOptions(rows);
  const filteredRows = filterAccountControlRows(rows);
  $('#accountControlList').innerHTML = filteredRows.length
    ? filteredRows.map(({ account, snapshot }) => {
      const accountName = account.account_name || snapshot?.name || `#${account.account_id}`;
      const groups = (account.group_names || []).length
        ? account.group_names
        : (snapshot?.groups || []).map((group) => group.group_name || `#${group.group_id}`);
      const healthState = snapshot?.health_state ? localize('status', snapshot.health_state) : '未知';
      const source = snapshot?.source ? localize('source', snapshot.source) : '未知';
      const freshness = snapshot ? accountFreshnessText(snapshot, state.accountSnapshot) : '最近采样 暂无 / 最近探测 暂无';
      const costText = snapshot?.cost_cny_per_usd ? `${formatNumber(snapshot.cost_cny_per_usd, 6)} CNY/USD` : '暂无';
      return `
      <tr>
        <td>
          <div class="account-name-cell">
            <strong>${escapeHTML(accountName)}</strong>
            <span>${escapeHTML(healthState)}，来源 ${escapeHTML(source)}</span>
            <span>${escapeHTML(freshness)}</span>
          </div>
        </td>
        <td>${escapeHTML(account.platform || snapshot?.platform || '-')}</td>
        <td>${escapeHTML(localize('auth_type', snapshot?.auth_type || 'unknown'))}</td>
        <td>${escapeHTML(groups.join('，') || '-')}</td>
        <td>${escapeHTML(account.priority ?? '-')}</td>
        <td>${escapeHTML(costText)}</td>
        <td>${snapshot ? accountScoreCell(snapshot) : '-'}</td>
        <td>
          <div class="status-stack">
            <strong>${escapeHTML(controlStateLabel(account.control_state))}</strong>
            <span>${account.monitor_enabled ? '监控已开' : '监控未开'} / ${account.managed ? '已托管' : '未托管'}${account.manual_paused ? ' / 手动暂停' : ''}</span>
          </div>
        </td>
        <td>${escapeHTML(account.last_probe_status || '-')}</td>
        <td>${escapeHTML(account.consecutive_failures || 0)} / ${escapeHTML(account.consecutive_successes || 0)}</td>
        <td>${escapeHTML(account.policy_id || '默认')}</td>
        <td>
          <div class="table-actions">
            <button class="btn-text" type="button" data-account-control-action="toggle-monitor" data-account-id="${account.account_id}">${account.monitor_enabled ? '关闭' : '开启'}</button>
            <button class="btn-text" type="button" data-account-control-action="toggle-managed" data-account-id="${account.account_id}">${account.managed ? '取消' : '托管'}</button>
            <button class="btn-text" type="button" data-account-control-action="probe" data-account-id="${account.account_id}">探测</button>
          </div>
        </td>
      </tr>
    `;
    }).join('')
    : '<tr><td colspan="13" class="empty-line">暂无账号控制数据</td></tr>';
}

function renderAccountControlStatusHint() {
  const settings = state.schedulerSettings || {};
  const monitored = (state.accountControls || []).filter((account) => account.monitor_enabled).length;
  const managed = (state.accountControls || []).filter((account) => account.managed).length;
  const policies = state.policies || [];
  const items = [
    {
      label: '监控调度器',
      value: settings.monitor_scheduler_enabled === false ? '已关闭' : '已开启',
      tone: settings.monitor_scheduler_enabled === false ? 'danger' : 'success',
      detail: `周期 ${settings.monitor_interval_seconds || '-'} 秒，模式 ${localize('mode', settings.monitor_apply_mode || 'dry_run')}`,
    },
    {
      label: '本地快照采集',
      value: settings.local_collection_enabled === false ? '已关闭' : '已开启',
      tone: settings.local_collection_enabled === false ? 'warning' : 'success',
      detail: `周期 ${settings.local_collection_interval_seconds || '-'} 秒`,
    },
    {
      label: '监控策略',
      value: policies.length ? `${policies.length} 条` : '未配置',
      tone: policies.length ? 'success' : 'warning',
      detail: policies.length ? '将按匹配策略执行探测与恢复' : '将使用内置默认策略',
    },
    {
      label: '周期处理账号',
      value: `${monitored} 监控 / ${managed} 托管`,
      tone: monitored ? 'success' : 'warning',
      detail: monitored ? '开启监控的账号会进入自动探测周期' : '账号开启监控后才会进入自动探测周期',
    },
  ];
  const target = $('#accountControlStatusHint');
  if (!target) {
    return;
  }
  target.innerHTML = items.map((item) => `
    <div class="status-hint status-hint-${escapeHTML(item.tone)}">
      <span>${escapeHTML(item.label)}</span>
      <strong>${escapeHTML(item.value)}</strong>
      <small>${escapeHTML(item.detail)}</small>
    </div>
  `).join('');
}

function buildAccountControlRows() {
  const snapshots = new Map((state.accountSnapshot?.accounts || []).map((account) => [String(account.account_id), account]));
  return (state.accountControls || []).map((account) => ({
    account,
    snapshot: snapshots.get(String(account.account_id)) || null,
  }));
}

function renderAccountControlFilterOptions(rows) {
  const platformOptions = uniqueSorted(rows.map(({ account, snapshot }) => account.platform || snapshot?.platform || 'unknown'));
  const authTypeOptions = uniqueSorted(rows.map(({ snapshot }) => snapshot?.auth_type || 'unknown'));
  renderSelectOptions('#accountPlatformFilter', platformOptions, state.accountControlFilters.platform, '全部平台', (value) => value);
  renderSelectOptions('#accountAuthTypeFilter', authTypeOptions, state.accountControlFilters.authType, '全部类型', (value) => localize('auth_type', value));
}

function renderSelectOptions(selector, values, selectedValue, allLabel, labelFactory) {
  const select = $(selector);
  if (!select) {
    return;
  }
  const normalizedSelected = values.includes(selectedValue) ? selectedValue : 'all';
  if (normalizedSelected !== selectedValue) {
    if (selector === '#accountPlatformFilter') {
      state.accountControlFilters.platform = normalizedSelected;
    }
    if (selector === '#accountAuthTypeFilter') {
      state.accountControlFilters.authType = normalizedSelected;
    }
  }
  select.innerHTML = [
    `<option value="all">${escapeHTML(allLabel)}</option>`,
    ...values.map((value) => `<option value="${escapeHTML(value)}">${escapeHTML(labelFactory(value))}</option>`),
  ].join('');
  select.value = normalizedSelected;
}

function filterAccountControlRows(rows) {
  const filters = state.accountControlFilters;
  const search = String(filters.search || '').trim().toLowerCase();
  return rows.filter(({ account, snapshot }) => {
    const platform = account.platform || snapshot?.platform || 'unknown';
    const authType = snapshot?.auth_type || 'unknown';
    const name = String(account.account_name || snapshot?.name || `#${account.account_id}`).toLowerCase();
    const platformMatches = filters.platform === 'all' || platform === filters.platform;
    const authTypeMatches = filters.authType === 'all' || authType === filters.authType;
    const monitorMatches = filters.monitor === 'all'
      || (filters.monitor === 'enabled' && account.monitor_enabled)
      || (filters.monitor === 'disabled' && !account.monitor_enabled);
    const managedMatches = filters.managed === 'all'
      || (filters.managed === 'managed' && account.managed)
      || (filters.managed === 'unmanaged' && !account.managed && !account.manual_paused)
      || (filters.managed === 'paused' && account.manual_paused);
    const searchMatches = !search || name.includes(search);
    return platformMatches && authTypeMatches && monitorMatches && managedMatches && searchMatches;
  });
}

function uniqueSorted(values) {
  return [...new Set(values.filter(Boolean).map((value) => String(value)))].sort((left, right) => left.localeCompare(right));
}

function accountScoreCell(account) {
  return `
    <div class="score-inline">
      <meter min="0" max="100" value="${Number(account.score || 0)}"></meter>
      <b>${formatNumber(account.score, 1)}</b>
    </div>
  `;
}

function controlStateLabel(stateName) {
  return ({
    unmanaged: '未托管',
    observing: '观察中',
    managed_healthy: '正常',
    suspect: '降级',
    temp_unschedulable: '临时不可调度',
    temporarily_disabled: '平台停用',
    recovering: '恢复中',
    restored: '已恢复',
    manual_paused: '手动暂停',
  })[stateName] || stateName || '未知';
}

function accountRow(account) {
  const groups = (account.groups || []).map((group) => group.group_name || `#${group.group_id}`).join('，') || '未关联分组';
  const scoreDetails = deductionDetailRows(account.deductions || []);
  const freshness = accountFreshnessText(account, state.accountSnapshot);
  const costText = account.cost_cny_per_usd ? `${formatNumber(account.cost_cny_per_usd, 6)} CNY/USD` : '暂无';
  return `
    <article class="account-row">
      <div>
        <strong>${escapeHTML(account.name || `#${account.account_id}`)}</strong>
        <span>${escapeHTML(account.email || '-')}，${escapeHTML(groups)}</span>
        <span>${escapeHTML(localize('status', account.health_state || 'unknown'))}，来源 ${escapeHTML(localize('source', account.source || '-'))}${account.probe_candidate ? '，等待低频探测' : ''}</span>
        <span>账号成本 ${escapeHTML(costText)}</span>
        <span class="freshness-line">${escapeHTML(freshness)}</span>
      </div>
      <div class="score-detail" tabindex="0">
        <meter min="0" max="100" value="${Number(account.score || 0)}"></meter>
        <b>${formatNumber(account.score, 1)}</b>
        <div class="score-detail-popover">
          ${scoreDetails}
        </div>
      </div>
      ${connectivityBars(account.connectivity || [])}
    </article>
  `;
}

function deductionDetailRows(deductions) {
  if (!deductions.length) {
    return '<p>暂无扣分明细，当前分数未发现异常扣分。</p>';
  }
  return `
    <ul>
      ${deductions.map((item) => `
        <li>
          <strong>${escapeHTML(item.label || item.reason || '扣分项')}</strong>
          <span>-${formatNumber(item.points, 1)} 分</span>
          ${item.evidence ? `<small>${escapeHTML(formatEvidence(item.evidence))}</small>` : ''}
        </li>
      `).join('')}
    </ul>
  `;
}

function formatEvidence(evidence) {
  return Object.entries(evidence || {})
    .map(([key, value]) => `${key}: ${value}`)
    .join('，');
}

function accountFreshnessText(account, snapshot) {
  const snapshotTime = compactTime(snapshot?.generated_at);
  const sampleTime = compactTime(account.last_sample_at || latestTrafficBucketTime(account.connectivity || []));
  const probeTime = compactTime(account.last_probe_at);
  return [
    `快照 ${snapshotTime || '暂无'}`,
    `最近采样 ${sampleTime || '暂无'}`,
    `最近探测 ${probeTime || '暂无'}`,
  ].join('，');
}

function latestTrafficBucketTime(buckets) {
  for (let index = buckets.length - 1; index >= 0; index -= 1) {
    const bucket = buckets[index];
    if ((bucket.success_count || 0) > 0 || (bucket.error_count || 0) > 0 || (bucket.probe_count || 0) > 0) {
      return bucket.bucket_start;
    }
  }
  return '';
}

function connectivityBars(buckets) {
  const recent = buckets.slice(-30);
  if (!recent.length) {
    return '<div class="connectivity-bars"></div>';
  }
  return `
    <div class="connectivity-bars">
      ${recent.map((bucket) => `<span class="bar-${escapeHTML(bucket.status || 'no_traffic')}" title="${escapeHTML(bucket.bucket_start || '')} 成功 ${bucket.success_count || 0} / 错误 ${bucket.error_count || 0}"></span>`).join('')}
    </div>
  `;
}

function renderDecision() {
  const actions = state.decision?.actions || [];
  const canApply = Boolean(state.decision?.id);
  const canRollback = Boolean(state.actuatorRun?.id && state.actuatorRun.status === 'applied');
  $('#applyDecision').disabled = !canApply;
  $('#rollbackDecision').disabled = !canRollback;
  $('#decisionMeta').textContent = state.decision?.id
    ? `方案 ${state.decision.id}，共 ${actions.length} 个建议动作`
    : '请先生成调度方案，再以试运行、灰度或自动模式执行';
  $('#decisionList').innerHTML = actions.length
    ? actions.map((action) => `
      <tr>
        <td>${escapeHTML(action.account_name || `#${action.account_id}`)}</td>
        <td>${escapeHTML(action.action_type)}</td>
        <td>${action.current_priority} → ${action.target_priority}</td>
        <td>${escapeHTML(action.reason || '-')}</td>
      </tr>
    `).join('')
    : '<tr><td colspan="4" class="empty-line">运行一次决策周期后可预览动作</td></tr>';
  const results = state.actuatorRun?.results || [];
  $('#actuatorResult').innerHTML = state.actuatorRun?.id
    ? `
      <div class="result-summary">
        <strong>${escapeHTML(state.actuatorRun.status || '-')}</strong>
        <span>执行 ${escapeHTML(state.actuatorRun.id)}，模式 ${escapeHTML(localize('mode', state.actuatorRun.mode || '-'))}，共 ${results.length} 个动作</span>
      </div>
      <div class="table-wrap">
        <table>
          <thead><tr><th>账号</th><th>动作</th><th>已执行</th><th>优先级</th><th>错误</th></tr></thead>
          <tbody>
            ${results.map((result) => `
              <tr>
                <td>#${escapeHTML(result.account_id)}</td>
                <td>${escapeHTML(result.action_type || '-')}</td>
                <td>${result.applied ? '是' : '否'}</td>
                <td>${result.before?.priority ?? '-'} → ${result.after?.priority ?? '-'}</td>
                <td>${escapeHTML(result.error || '-')}</td>
              </tr>
            `).join('') || '<tr><td colspan="5" class="empty-line">暂无执行结果明细</td></tr>'}
          </tbody>
        </table>
      </div>
    `
    : '<p class="hint-text">暂无执行记录</p>';
  const filteredRuns = filterActuatorRuns(state.actuatorRuns, {
    mode: $('#actuatorRunModeFilter').value,
    status: $('#actuatorRunStatusFilter').value,
  });
  $('#actuatorRunHistory').innerHTML = filteredRuns.length
    ? filteredRuns.map((run) => `
      <tr>
        <td>${escapeHTML(run.id)}</td>
        <td>${escapeHTML(run.plan_id || '-')}</td>
        <td>${escapeHTML(localize('mode', run.mode || '-'))}</td>
        <td>${escapeHTML(localize('status', run.status || '-'))}</td>
        <td>${(run.results || []).length}</td>
        <td>${runErrorCount(run)}</td>
        <td>${escapeHTML(run.created_at || '-')}</td>
      </tr>
    `).join('')
    : '<tr><td colspan="7" class="empty-line">暂无符合当前筛选条件的执行记录</td></tr>';
}

function renderPolicies() {
  $('#policyList').innerHTML = state.policies.length
    ? state.policies.map((policy) => `
      <tr>
        <td>${escapeHTML(policy.name)}</td>
        <td>${escapeHTML(localize('scope', policy.scope))}</td>
        <td>${escapeHTML(policy.platform || '-')}</td>
        <td>${escapeHTML(localize('mode', policy.mode || '-'))}</td>
        <td>${escapeHTML((policy.healthy_priority_buckets || []).join(', ') || '-')}</td>
        <td>${policy.probe?.enabled ? '启用' : '停用'}</td>
        <td>${escapeHTML(policy.updated_at || policy.created_at || '-')}</td>
      </tr>
    `).join('')
    : '<tr><td colspan="7" class="empty-line">暂无监控策略</td></tr>';
  const resolved = state.resolvedPolicy;
  const policy = resolved?.policy;
  $('#resolvedPolicy').innerHTML = policy
    ? `
      <div class="result-summary">
        <strong>${escapeHTML(policy.name || '已命中策略')}</strong>
        <span>命中 ${escapeHTML((resolved.matched_policy_ids || []).join(', ') || '-')}</span>
      </div>
      <dl>
        <dt>范围</dt><dd>${escapeHTML(localize('scope', policy.scope || '-'))}</dd>
        <dt>模式</dt><dd>${escapeHTML(localize('mode', policy.mode || '-'))}</dd>
        <dt>优先级档位</dt><dd>${escapeHTML((policy.healthy_priority_buckets || []).join(', ') || '-')}</dd>
        <dt>探针</dt><dd>${policy.probe?.enabled ? '启用' : '停用'}，空闲 ${escapeHTML(policy.probe?.idle_probe_after_seconds || '-')} 秒</dd>
        <dt>失败处置</dt><dd>${escapeHTML(policy.failure_action?.type || '-')}，${escapeHTML(policy.failure_action?.duration_seconds || '-')} 秒</dd>
        <dt>恢复动作</dt><dd>${policy.recovery_action?.set_schedulable ? '设为可调度' : '不调整调度状态'}</dd>
      </dl>
    `
    : '<p class="hint-text">输入上下文后可预览最终继承生效的策略</p>';
}

function renderUpstream() {
  $('#upstreamKeySelect').innerHTML = state.upstreamKeys.map((key) => `<option value="${escapeHTML(key.id)}">${escapeHTML(key.name)} (${escapeHTML(key.platform || '-')})</option>`).join('');
  $('#upstreamKeySelect').value = state.selectedUpstreamKeyID;
  const hasSelectedKey = Boolean(state.selectedUpstreamKeyID);
  $('#linkUpstreamKey').disabled = !hasSelectedKey;
  $('#syncLinkedAccounts').disabled = !hasSelectedKey;
  $('#upstreamKeys').innerHTML = state.upstreamKeys.length
    ? state.upstreamKeys.map((key) => `
      <tr>
        <td>${escapeHTML(key.name)}</td>
        <td>${escapeHTML(key.platform)}</td>
        <td>${escapeHTML(key.group_name || '-')}</td>
        <td>${formatNumber(key.group_rate_multiplier, 3)}</td>
        <td>${formatNumber(key.cost_cny_per_usd, 3)}</td>
        <td>${escapeHTML(localize('status', key.status || '-'))}</td>
      </tr>
    `).join('')
    : '<tr><td colspan="6" class="empty-line">暂无上游密钥</td></tr>';
  $('#upstreamLinks').innerHTML = state.upstreamLinks.length
    ? state.upstreamLinks.map((link) => `
      <tr>
        <td>#${escapeHTML(link.account_id)}</td>
        <td>${escapeHTML(link.account_name || '-')}</td>
        <td>${escapeHTML(localize('status', link.status || '-'))}</td>
        <td>${escapeHTML(link.last_synced_at || '从未同步')}</td>
      </tr>
    `).join('')
    : '<tr><td colspan="4" class="empty-line">当前密钥暂无关联账号</td></tr>';
}

function renderEvents() {
  const html = state.events.length
    ? state.events.map((event) => `
      <li>
        <strong>${escapeHTML(eventTitle(event))}</strong>
        <span>${escapeHTML(localize('level', event.level || 'info'))}，${escapeHTML(event.created_at || '')}</span>
        ${event.message ? `<small>${escapeHTML(event.message)}</small>` : ''}
      </li>
    `).join('')
    : '<li class="empty-line">暂无最近事件</li>';
  $('#eventList').innerHTML = html;
  $('#eventArchive').innerHTML = html;
}

function eventTitle(event) {
  return localize('event_type', event.event_type) || event.title || event.event_type || '事件';
}

function renderAlerts() {
  $('#alertChannels').innerHTML = state.alertChannels.length
    ? state.alertChannels.map((channel) => `
      <tr>
        <td>${escapeHTML(channel.name)}</td>
        <td>${escapeHTML(channel.type)}</td>
        <td>${escapeHTML(alertChannelTarget(channel))}</td>
        <td>${escapeHTML(localize('status', channel.status || '-'))}</td>
        <td>${escapeHTML(channel.updated_at || channel.created_at || '-')}</td>
      </tr>
    `).join('')
    : '<tr><td colspan="5" class="empty-line">暂无告警渠道</td></tr>';
  $('#alertDeliveries').innerHTML = state.alertDeliveries.length
    ? state.alertDeliveries.map((delivery) => `
      <tr>
        <td>${escapeHTML(delivery.event_id || '-')}</td>
        <td>${escapeHTML(delivery.channel_name || delivery.channel_id || '-')}</td>
        <td>${delivery.success ? '成功' : '失败'}</td>
        <td>${delivery.status_code || '-'}</td>
        <td>${escapeHTML(delivery.error || '-')}</td>
        <td>${escapeHTML(delivery.created_at || '-')}</td>
      </tr>
    `).join('')
    : '<tr><td colspan="6" class="empty-line">暂无告警投递记录</td></tr>';
}

function alertChannelTarget(channel) {
  if (channel.type === 'smtp') {
    const to = Array.isArray(channel.config?.to) ? channel.config.to.join(', ') : '';
    return `${channel.config?.host || '-'}${to ? ` -> ${to}` : ''}`;
  }
  return channel.endpoint_url || '-';
}

function metricCard(label, value, detail) {
  return `<article class="metric-card"><span>${escapeHTML(label)}</span><strong>${escapeHTML(value)}</strong><p>${escapeHTML(detail)}</p></article>`;
}

function renderSettings() {
  const settings = state.schedulerSettings;
  if (!settings) {
    return;
  }
  if (state.schedulerSettingsDirty) {
    return;
  }
  setInputValueIfIdle('#localCollectionInterval', settings.local_collection_interval_seconds);
  setInputValueIfIdle('#monitorInterval', settings.monitor_interval_seconds);
  setInputValueIfIdle('#restoreInterval', settings.restore_interval_seconds);
  setInputValueIfIdle('#upstreamScanInterval', settings.upstream_scan_interval_seconds);
  setInputValueIfIdle('#passiveWindowSeconds', settings.passive_window_seconds);
  setInputValueIfIdle('#idleProbeAfterSeconds', settings.idle_probe_after_seconds);
  setInputValueIfIdle('#probeCooldownSeconds', settings.probe_cooldown_seconds);
  setInputValueIfIdle('#probeConcurrency', settings.probe_concurrency);
  setInputValueIfIdle('#healthSignalTimeout', settings.health_signal_timeout_ms);
  setSelectValueIfIdle('#monitorApplyMode', settings.monitor_apply_mode || 'dry_run');
  setCheckboxValue('#restoreSchedulerEnabled', settings.restore_scheduler_enabled !== false);
  setCheckboxValue('#monitorSchedulerEnabled', settings.monitor_scheduler_enabled !== false);
  setCheckboxValue('#localCollectionEnabled', settings.local_collection_enabled !== false);
  setCheckboxValue('#upstreamSyncSchedulerEnabled', settings.upstream_sync_scheduler_enabled !== false);
}

function setInputValueIfIdle(selector, value) {
  const element = $(selector);
  if (element && document.activeElement !== element) {
    element.value = value ?? '';
  }
}

function setSelectValueIfIdle(selector, value) {
  const element = $(selector);
  if (element && document.activeElement !== element) {
    element.value = value ?? '';
  }
}

function setCheckboxValue(selector, value) {
  const element = $(selector);
  if (element && document.activeElement !== element) {
    element.checked = Boolean(value);
  }
}

function bindSchedulerSettingsDirtyTracking() {
  for (const selector of schedulerSettingsFieldSelectors()) {
    const element = $(selector);
    if (!element) {
      continue;
    }
    const eventName = element.type === 'checkbox' || element.tagName === 'SELECT' ? 'change' : 'input';
    element.addEventListener(eventName, updateSchedulerSettingsDirtyState);
  }
}

function schedulerSettingsFieldSelectors() {
  return [
    '#restoreSchedulerEnabled',
    '#monitorSchedulerEnabled',
    '#localCollectionEnabled',
    '#upstreamSyncSchedulerEnabled',
    '#monitorApplyMode',
    '#monitorInterval',
    '#restoreInterval',
    '#localCollectionInterval',
    '#upstreamScanInterval',
    '#passiveWindowSeconds',
    '#idleProbeAfterSeconds',
    '#probeCooldownSeconds',
    '#probeConcurrency',
    '#healthSignalTimeout',
  ];
}

function schedulerSettingsFormPayload() {
  return {
    version: state.schedulerSettings?.version || 1,
    restore_scheduler_enabled: $('#restoreSchedulerEnabled').checked,
    monitor_scheduler_enabled: $('#monitorSchedulerEnabled').checked,
    local_collection_enabled: $('#localCollectionEnabled').checked,
    upstream_sync_scheduler_enabled: $('#upstreamSyncSchedulerEnabled').checked,
    monitor_apply_mode: $('#monitorApplyMode').value,
    monitor_interval_seconds: Number($('#monitorInterval').value || 0),
    restore_interval_seconds: Number($('#restoreInterval').value || 0),
    local_collection_interval_seconds: Number($('#localCollectionInterval').value || 0),
    upstream_scan_interval_seconds: Number($('#upstreamScanInterval').value || 0),
    passive_window_seconds: Number($('#passiveWindowSeconds').value || 0),
    idle_probe_after_seconds: Number($('#idleProbeAfterSeconds').value || 0),
    probe_cooldown_seconds: Number($('#probeCooldownSeconds').value || 0),
    probe_concurrency: Number($('#probeConcurrency').value || 0),
    health_signal_timeout_ms: Number($('#healthSignalTimeout').value || 0),
  };
}

function updateSchedulerSettingsDirtyState() {
  state.schedulerSettingsDirty = isSchedulerSettingsFormDirty();
}

function isSchedulerSettingsFormDirty() {
  const settings = state.schedulerSettings;
  if (!settings) {
    return false;
  }
  const payload = schedulerSettingsFormPayload();
  return payload.restore_scheduler_enabled !== (settings.restore_scheduler_enabled !== false) ||
    payload.monitor_scheduler_enabled !== (settings.monitor_scheduler_enabled !== false) ||
    payload.local_collection_enabled !== (settings.local_collection_enabled !== false) ||
    payload.upstream_sync_scheduler_enabled !== (settings.upstream_sync_scheduler_enabled !== false) ||
    payload.monitor_apply_mode !== (settings.monitor_apply_mode || 'dry_run') ||
    payload.monitor_interval_seconds !== Number(settings.monitor_interval_seconds || 0) ||
    payload.restore_interval_seconds !== Number(settings.restore_interval_seconds || 0) ||
    payload.local_collection_interval_seconds !== Number(settings.local_collection_interval_seconds || 0) ||
    payload.upstream_scan_interval_seconds !== Number(settings.upstream_scan_interval_seconds || 0) ||
    payload.passive_window_seconds !== Number(settings.passive_window_seconds || 0) ||
    payload.idle_probe_after_seconds !== Number(settings.idle_probe_after_seconds || 0) ||
    payload.probe_cooldown_seconds !== Number(settings.probe_cooldown_seconds || 0) ||
    payload.probe_concurrency !== Number(settings.probe_concurrency || 0) ||
    payload.health_signal_timeout_ms !== Number(settings.health_signal_timeout_ms || 0);
}

function siteTestLabel(result) {
  if (!result) {
    return '未测试';
  }
  return result.success
    ? `正常，${result.account_count} 个账号`
    : `失败，${escapeHTML(result.message || '-')}`;
}

function localSiteFormPayload() {
  return sitePayload({
    name: $('#localSiteName').value,
    baseURL: $('#localSiteBaseURL').value,
    adminToken: $('#localSiteAdminToken').value,
    role: 'local',
  });
}

function isLocalSiteFormDirty() {
  const payload = localSiteFormPayload();
  if (!state.localSite) {
    return Boolean(payload.name || payload.base_url || payload.admin_token);
  }
  return (payload.name || '') !== (state.localSite.name || '') ||
    (payload.base_url || '') !== (state.localSite.base_url || '') ||
    Boolean(payload.admin_token);
}

function updateLocalSiteDirtyState() {
  state.localSiteDirty = isLocalSiteFormDirty();
  const hint = $('#localSiteUnsavedHint');
  if (hint) {
    hint.hidden = !state.localSiteDirty;
  }
}

function formatUpstreamBalance(siteID) {
  const balance = state.upstreamBalances[siteID];
  if (!balance) {
    return '-';
  }
  return `${formatNumber(balance.available_credit, 6)} ${balance.currency || 'USD'}`;
}

function upstreamGroupForKey(key) {
  const remoteGroupID = String(key?.remote_group_id ?? '').trim();
  if (!remoteGroupID) {
    return null;
  }
  return state.upstreamGroups.find((group) => String(group.remote_group_id ?? '').trim() === remoteGroupID) || null;
}

function clearUpstreamSiteForm() {
  for (const id of ['upstreamSiteName', 'upstreamSiteBaseURL', 'upstreamSiteUsername', 'upstreamSitePassword', 'upstreamSiteRatio']) {
    const el = $(`#${id}`);
    if (el) {
      el.value = '';
    }
  }
}

function fillUpstreamEditForm(site) {
  $('#upstreamEditName').value = site.name || '';
  $('#upstreamEditBaseURL').value = site.base_url || '';
  $('#upstreamEditUsername').value = site.username || '';
  $('#upstreamEditPassword').value = '';
  $('#upstreamEditRatio').value = site.recharge_ratio_cny_per_usd || '';
  $('#upstreamEditSyncEnabled').checked = Boolean(site.sync_enabled);
  $('#upstreamEditNotifyGroupChanges').checked = site.notify_group_changes !== false;
  $('#upstreamEditNotifyKeyChanges').checked = site.notify_key_changes !== false;
  $('#upstreamEditInterval').value = site.sync_interval_seconds || 600;
  $('#upstreamEditBalanceThreshold').value = site.balance_low_threshold || '';
  $('#upstreamEditETAThreshold').value = site.eta_low_threshold_hours || '';
}

let toastTimer = 0;

function showToast(message) {
  const toast = $('#toast');
  if (!toast) {
    return;
  }
  toast.textContent = message;
  toast.hidden = false;
  window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => {
    toast.hidden = true;
  }, 2600);
}

function activateTab(tabName) {
  const target = document.querySelector(`[data-tab-panel="${CSS.escape(tabName)}"]`) ? tabName : 'dashboard';
  state.activeTab = target;
  localStorage.setItem('mikikoPool.activeTab', target);
  renderTabs();
}

function renderTabs() {
  for (const tab of document.querySelectorAll('[data-tab-target]')) {
    const active = tab.dataset.tabTarget === state.activeTab;
    tab.classList.toggle('is-active', active);
    tab.setAttribute('aria-selected', active ? 'true' : 'false');
  }
  for (const panel of document.querySelectorAll('[data-tab-panel]')) {
    const active = panel.dataset.tabPanel === state.activeTab;
    panel.hidden = !active;
    panel.classList.toggle('is-active', active);
  }
}

function localize(type, value) {
  const text = String(value ?? '');
  return labelMaps[type]?.[text] || text;
}

function compactTime(value) {
  const text = String(value || '');
  if (!text || text.startsWith('0001-')) {
    return '';
  }
  const date = new Date(text);
  if (Number.isNaN(date.getTime())) {
    return text;
  }
  return date.toLocaleTimeString('zh-CN', {
    hour12: false,
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

function runErrorCount(run) {
  return (run.results || []).filter((result) => result.error).length;
}

function clearUpstreamKeyForm() {
  for (const selector of ['#upstreamName', '#upstreamPlatform', '#upstreamGroupID', '#upstreamGroupName', '#upstreamGroupRate', '#upstreamKeyPrefix', '#upstreamKeyPlaintext']) {
    $(selector).value = '';
  }
}

function settledValue(result) {
  return result.status === 'fulfilled' ? result.value : null;
}

function delay(ms) {
  return new Promise((resolve) => {
    setTimeout(resolve, ms);
  });
}

function setLoading(value) {
  state.loading = value;
  document.body.classList.toggle('is-loading', value);
}

function escapeHTML(value) {
  return String(value ?? '').replace(/[&<>"']/g, (char) => ({
    '&': '&amp;',
    '<': '&lt;',
    '>': '&gt;',
    '"': '&quot;',
    "'": '&#39;',
  })[char]);
}
