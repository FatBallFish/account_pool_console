import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import { test } from 'node:test';

const root = resolve(import.meta.dirname, '..');

test('console HTML cache-busts stylesheet updates', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  assert.match(html, /\.\/src\/styles\.css\?v=\d+/);
  assert.match(html, /\.\/src\/app\.js\?v=\d+/);
});

test('console shell uses Chinese copy and tab buttons instead of hash anchors', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  assert.match(html, /智能号池监控/);
  assert.match(html, /data-tab-target="dashboard"/);
  assert.match(html, /data-tab-target="settings"/);
  assert.doesNotMatch(html, /href="#dashboard"/);
});

test('console layout has a designed app shell and page headers', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  assert.match(html, /class="app-shell"/);
  assert.match(html, /class="main-header"/);
  assert.match(html, /class="page-header"/);
  assert.match(html, /class="[^"]*connection-panel[^"]*"/);
  assert.match(html, /class="panel"/);
});

test('connection settings live under system settings tab', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  assert.match(html, /<section id="settings"[\s\S]*id="apiBaseURL"[\s\S]*id="settingsAdminPassword"/);
  assert.doesNotMatch(html, /<header class="main-header"[\s\S]*id="apiBaseURL"[\s\S]*<\/header>/);
  assert.doesNotMatch(html, /id="siteSelect"/);
});

test('console has an admin password gate', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  assert.match(html, /id="loginView"/);
  assert.match(html, /id="loginAdminPassword"/);
  assert.match(html, /id="loginSubmit"/);
});

test('login enters console after password validation without waiting for full data refresh', async () => {
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  const loginFunction = app.match(/async function loginWithPassword\(\) \{[\s\S]*?\n\}/)?.[0] || '';
  assert.match(loginFunction, /await getJSON\('\/api\/local-site'\)/);
  assert.match(loginFunction, /void refreshAll\(\)/);
  assert.doesNotMatch(loginFunction, /await refreshAll\(\)/);
});

test('site management is split into one local site and upstream suppliers', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  assert.match(html, /本地站点/);
  assert.match(html, /上游供应商/);
  assert.match(html, /id="localSiteBaseURL"/);
  assert.match(html, /id="upstreamSiteUsername"/);
  assert.match(html, /id="upstreamGroupList"/);
});

test('local site can be tested before saving and warns about unsaved changes', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  assert.match(html, /id="localSiteUnsavedHint"/);
  assert.match(html, /id="toast"/);
  const testFunction = app.match(/async function testLocalSiteConnection\(\) \{[\s\S]*?\n\}/)?.[0] || '';
  assert.match(testFunction, /localSiteFormPayload\(\)/);
  assert.match(testFunction, /postJSON\('\/api\/local-site\/test-connection', dirty \? payload : \{\}\)/);
  assert.match(app, /function updateLocalSiteDirtyState\(\)/);
  assert.match(app, /showToast\('本地站点连接测试成功'\)/);
});

test('upstream create form is minimal and advanced settings are edited later', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  const supplierPanel = html.match(/<h3>上游供应商<\/h3>[\s\S]*?<div class="table-wrap">/)?.[0] || '';
  assert.match(supplierPanel, /id="upstreamSiteName"/);
  assert.match(supplierPanel, /id="upstreamSiteBaseURL"/);
  assert.match(supplierPanel, /id="upstreamSiteUsername"/);
  assert.match(supplierPanel, /id="upstreamSitePassword"/);
  assert.match(supplierPanel, /id="upstreamSiteRatio"/);
  assert.doesNotMatch(supplierPanel, /id="upstreamSiteSyncEnabled"/);
  assert.doesNotMatch(supplierPanel, /id="upstreamSiteInterval"/);
  assert.match(html, /id="upstreamEditPanel"/);
  assert.match(app, /data-upstream-action="edit"/);
});

test('upstream create validates login first and refreshes details after sync', async () => {
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  const createFunction = app.match(/async function createUpstreamSite\(\) \{[\s\S]*?\n\}/)?.[0] || '';
  assert.match(createFunction, /postJSON\('\/api\/upstream-sites\/test-login', payload\)/);
  assert.match(createFunction, /postJSON\(`\/api\/upstream-sites\/\$\{created\.id\}\/sync`, \{\}\)/);
  assert.match(createFunction, /await refreshUpstreamDetails\(created\.id/);
});

test('upstream detail shows API keys before collapsed group costs', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  const detailPanel = html.match(/<h3>上游详情<\/h3>[\s\S]*?<\/section>/)?.[0] || '';
  assert.match(detailPanel, /<h4>用户 API Keys<\/h4>[\s\S]*id="upstreamAPIKeyList"[\s\S]*<details class="upstream-group-details">[\s\S]*<summary>分组倍率与成本<\/summary>[\s\S]*id="upstreamGroupList"/);
  assert.doesNotMatch(detailPanel, /<details class="upstream-group-details" open>/);
  assert.match(detailPanel, /<th>倍率<\/th><th>成本 CNY\/USD<\/th><th>状态<\/th>/);
  assert.match(app, /upstreamGroupForKey\(key\)/);
  assert.match(app, /formatNumber\(group\?\.rate_multiplier, 3\)/);
  assert.match(app, /formatNumber\(group\?\.unit_cost_cny_per_usd, 6\)/);
});

test('upstream supplier list loads balances for every supplier', async () => {
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  assert.match(app, /upstreamBalances: \{\}/);
  assert.match(app, /async function refreshAllUpstreamBalances\(\)/);
  assert.match(app, /Promise\.allSettled\(state\.upstreamSites\.map/);
  assert.match(app, /state\.upstreamBalances\[site\.id\]/);
  assert.match(app, /state\.upstreamBalances\[siteID\]/);
  assert.doesNotMatch(app, /siteID !== state\.selectedUpstreamSiteID \|\| !state\.upstreamBalance/);
});

test('initial refresh renders shell before slow site data and loads site endpoints progressively', async () => {
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  const refreshAllFunction = app.match(/async function refreshAll\(\) \{[\s\S]*?\n\}/)?.[0] || '';
  assert.match(refreshAllFunction, /await refreshLocalAndUpstream\(\{ render: false \}\)/);
  assert.match(refreshAllFunction, /renderShell\(\)/);
  assert.match(refreshAllFunction, /void refreshSiteData\(\{ progressive: true \}\)/);
  assert.doesNotMatch(refreshAllFunction, /await refreshSiteData\(\)/);

  assert.match(app, /async function refreshSiteData\(options = \{\}\)/);
  assert.match(app, /const fastRequests = \[/);
  assert.match(app, /getJSON\('\/api\/local-site\/overview'\)/);
  assert.match(app, /getJSON\('\/api\/local-site\/accounts'\)/);
  assert.match(app, /getJSON\('\/api\/local-site\/groups'\)/);
  assert.match(app, /renderAfterSiteDataChunk\(options\)/);
});

test('dashboard is snapshot based and does not expose local manual sync or balance sample form', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  assert.doesNotMatch(html, /id="syncSite"/);
  assert.doesNotMatch(html, /id="syncLocalSite"/);
  assert.doesNotMatch(html, /id="balanceAvailableCredit"/);
  assert.doesNotMatch(app, /saveBalanceSample/);
  assert.doesNotMatch(app, /syncBalance/);
  assert.doesNotMatch(app, /syncSite/);
  assert.match(html, /id="groupHealthList"/);
  assert.match(html, /id="upstreamBalanceSummary"/);
  assert.match(app, /本地账号数/);
});

test('dashboard includes upstream sync summary', async () => {
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  assert.match(app, /buildUpstreamSyncSummary/);
  assert.match(app, /上游同步/);
});

test('accounts page uses one managed workbench with table filters and row actions', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  assert.match(html, /托管工作台/);
  assert.match(html, /id="accountPlatformFilter"/);
  assert.match(html, /id="accountAuthTypeFilter"/);
  assert.match(html, /id="accountMonitorFilter"/);
  assert.match(html, /id="accountManagedFilter"/);
  assert.match(html, /id="accountNameSearch"/);
  assert.match(html, /id="accountControlStatusHint"/);
  assert.match(html, /class="table-wrap account-control-table-wrap"/);
  assert.match(html, /class="account-control-table"/);
  assert.match(html, /<th>账号名称<\/th><th>平台类型<\/th><th>账号类型<\/th><th>分组<\/th><th>优先级<\/th><th>成本<\/th><th>健康分<\/th><th>状态<\/th><th>最近探测<\/th><th>失败\/成功<\/th><th>策略<\/th><th>操作<\/th>/);
  assert.doesNotMatch(html, /class="account-control-table"[\s\S]*?<th>倍率<\/th>[\s\S]*?<\/table>/);
  assert.doesNotMatch(html, /id="accountPlatformTabs"/);
  assert.doesNotMatch(html, /id="accountAuthTabs"/);
  assert.doesNotMatch(html, /id="accountList"/);
  assert.doesNotMatch(html, /id="runBatchProbe"/);
  assert.doesNotMatch(app, /runBatchProbe/);
  assert.match(app, /filterAccountControlRows/);
  assert.match(app, /renderAccountControlStatusHint/);
  assert.match(app, /data-account-control-action="toggle-monitor"/);
  assert.match(app, /data-account-control-action="toggle-managed"/);
  assert.match(app, /data-account-control-action="probe"/);
  const styles = await readFile(resolve(root, 'src', 'styles.css'), 'utf8');
  assert.match(styles, /\.account-control-table th:last-child/);
  assert.match(styles, /\.account-control-table td:last-child/);
  assert.match(styles, /position: sticky/);
});

test('scheduler settings live under system settings', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  for (const id of [
    'restoreSchedulerEnabled',
    'monitorSchedulerEnabled',
    'localCollectionEnabled',
    'upstreamSyncSchedulerEnabled',
    'monitorApplyMode',
    'monitorInterval',
    'restoreInterval',
    'healthSignalTimeout',
  ]) {
    assert.match(html, new RegExp(`id="${id}"`));
  }
  assert.match(html, /id="localCollectionInterval"/);
  assert.match(html, /id="upstreamScanInterval"/);
  assert.match(html, /id="saveSchedulerSettings"/);
  assert.match(app, /\/api\/settings\/scheduler/);
  assert.match(app, /version:\s*state\.schedulerSettings\?\.version \|\| 1/);
  assert.match(app, /monitor_scheduler_enabled/);
  assert.match(app, /upstream_sync_scheduler_enabled/);
  assert.match(app, /health_signal_timeout_ms/);
});

test('scheduler settings form keeps unsaved edits across live refresh renders', async () => {
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  assert.match(app, /schedulerSettingsDirty:\s*false/);
  assert.match(app, /bindSchedulerSettingsDirtyTracking\(\)/);
  assert.match(app, /function updateSchedulerSettingsDirtyState\(\)/);
  const renderSettingsFunction = app.match(/function renderSettings\(\) \{[\s\S]*?\n\}/)?.[0] || '';
  assert.match(renderSettingsFunction, /state\.schedulerSettingsDirty/);
  assert.match(renderSettingsFunction, /return/);
  const saveFunction = app.match(/async function saveSchedulerSettings\(\) \{[\s\S]*?\n\}/)?.[0] || '';
  assert.match(saveFunction, /state\.schedulerSettingsDirty = false/);
});

test('scheduler settings explain every background collection option', async () => {
  const html = await readFile(resolve(root, 'index.html'), 'utf8');
  for (const id of [
    'localCollectionIntervalTip',
    'upstreamScanIntervalTip',
    'passiveWindowSecondsTip',
    'idleProbeAfterSecondsTip',
    'probeCooldownSecondsTip',
    'probeConcurrencyTip',
  ]) {
    assert.match(html, new RegExp(`id="${id}"`));
  }
  assert.match(html, /多久采集一次本地站点账号/);
  assert.match(html, /同一账号两次主动探测/);
});

test('event type labels include upstream sync completion', async () => {
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  assert.match(app, /upstream_sync_completed:\s*'上游同步完成'/);
});

test('console starts SSE live refresh and has a polling fallback', async () => {
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  assert.match(app, /new EventSource/);
  assert.match(app, /\/api\/stream/);
  assert.match(app, /startLiveRefresh\(\)/);
  assert.match(app, /setInterval\(\(\) => void triggerLiveRefresh\('polling'\), 15000\)/);
});

test('account health rows expose score details and data freshness', async () => {
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  assert.match(app, /score-detail-popover/);
  assert.match(app, /deductionDetailRows/);
  assert.match(app, /accountFreshnessText/);
  assert.match(app, /最近采样/);
  assert.match(app, /快照/);
  assert.match(app, /账号成本/);
  assert.match(app, /cost_cny_per_usd/);
});

test('frontend does not store site business configuration in localStorage', async () => {
  const app = await readFile(resolve(root, 'src', 'app.js'), 'utf8');
  assert.doesNotMatch(app, /localStorage\.getItem\('mikikoPool\.apiBaseURL'\)/);
  assert.doesNotMatch(app, /localStorage\.setItem\('mikikoPool\.apiBaseURL'/);
  assert.doesNotMatch(app, /localStorage\.getItem\('mikikoPool\.selectedSiteID'/);
  assert.doesNotMatch(app, /localStorage\.setItem\('mikikoPool\.selectedSiteID'/);
});
