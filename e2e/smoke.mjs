import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { mkdir, mkdtemp, readFile, rm } from 'node:fs/promises';
import http from 'node:http';
import { tmpdir } from 'node:os';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const backendDir = resolve(root, 'backend');
const serverBin = resolve(backendDir, 'mikiko-pool-server-e2e');

const tempDir = await mkdtemp(resolve(tmpdir(), 'mikiko-pool-e2e-'));
const processes = [];
const servers = [];

try {
  await run('go', ['build', '-o', serverBin, './cmd/mikiko-pool-server'], { cwd: backendDir });
  await run('npm', ['run', 'build'], { cwd: resolve(root, 'frontend') });
  await assertConsoleBuild();

  const upstream = await startMockSub2API();
  const poolPort = await freePort();
  const dbPath = resolve(tempDir, 'pool.db');
  const pool = spawn(serverBin, [
    '-addr', `127.0.0.1:${poolPort}`,
    '-db', dbPath,
    '-secret-key', '1234567890abcdef1234567890abcdef',
  ], {
    cwd: backendDir,
    env: { ...process.env, MIKIKO_POOL_ADMIN_PASSWORD: 'pool-secret' },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  processes.push(pool);
  pool.stdout.on('data', (chunk) => process.stdout.write(`[pool] ${chunk}`));
  pool.stderr.on('data', (chunk) => process.stderr.write(`[pool] ${chunk}`));
  await waitFor(() => fetch(`http://127.0.0.1:${poolPort}/api/local-site`, {
    headers: authHeaders(),
  }).then((response) => response.ok));

  const poolBase = `http://127.0.0.1:${poolPort}`;
  await putJSON(poolBase, '/api/settings/scheduler', {
    version: 1,
    restore_scheduler_enabled: false,
    monitor_scheduler_enabled: false,
    local_collection_enabled: false,
    upstream_sync_scheduler_enabled: false,
    monitor_apply_mode: 'dry_run',
    monitor_interval_seconds: 300,
    restore_interval_seconds: 60,
    local_collection_interval_seconds: 60,
    upstream_scan_interval_seconds: 60,
    idle_probe_after_seconds: 1800,
    probe_cooldown_seconds: 600,
    probe_concurrency: 4,
    passive_window_seconds: 300,
    health_signal_timeout_ms: 1500,
  });
  const localSite = await putJSON(poolBase, '/api/local-site', {
    name: 'E2E Local',
    base_url: upstream.baseURL,
    admin_token: 'upstream-secret',
  });
  assert.equal(localSite.id, 'local');
  assert.equal(localSite.admin_token_configured, true);

  const connection = await postJSON(poolBase, '/api/local-site/test-connection', {});
  assert.equal(connection.success, true);
  assert.equal(connection.account_count, 2);

  const inventory = await postJSON(poolBase, '/api/local-site/sync', {});
  assert.equal(inventory.inventory.Accounts.length, 2);
  assert.equal(inventory.inventory.Groups.length, 2);

  const health = await getJSON(poolBase, '/api/local-site/health');
  assert.equal(health.accounts.length, 2);
  assert.ok(health.platforms.openai, 'openai platform summary should exist');

  const upstreamSite = await postJSON(poolBase, '/api/upstream-sites', {
    name: 'E2E Vendor',
    base_url: upstream.baseURL,
    username: 'vendor@example.com',
    password: 'vendor-password',
    recharge_ratio_cny_per_usd: 7.2,
    sync_interval_seconds: 600,
    balance_low_threshold: 20,
  });
  assert.ok(upstreamSite.id, 'upstream site id should be returned');
  assert.equal(upstreamSite.password_configured, true);
  assert.equal(upstreamSite.password, undefined);

  const login = await postJSON(poolBase, `/api/upstream-sites/${upstreamSite.id}/test-login`, {});
  assert.equal(login.success, true);

  const upstreamSync = await postJSON(poolBase, `/api/upstream-sites/${upstreamSite.id}/sync`, {});
  assert.equal(upstreamSync.group_count, 2);
  assert.equal(upstreamSync.api_key_count, 1);
  assert.equal(upstreamSync.available_credit, 88.5);

  const vendorGroups = await getJSON(poolBase, `/api/upstream-sites/${upstreamSite.id}/groups`);
  assert.equal(vendorGroups.length, 2);
  assert.ok(Math.abs(vendorGroups[0].unit_cost_cny_per_usd - 1.44) < 0.000001);

  const vendorKeys = await getJSON(poolBase, `/api/upstream-sites/${upstreamSite.id}/api-keys`);
  assert.equal(vendorKeys.length, 1);
  assert.equal(vendorKeys[0].remote_group_id, '1');

  const vendorBalance = await getJSON(poolBase, `/api/upstream-sites/${upstreamSite.id}/balance`);
  assert.equal(vendorBalance.available_credit, 88.5);

  const siteID = 'local';
  const balance = await postJSON(poolBase, `/api/sites/${siteID}/balance-samples`, {
    available_credit: 120,
    source: 'manual',
    burn_rate_1h: 6,
    burn_rate_6h: 5,
    burn_rate_24h: 4,
  });
  assert.equal(balance.source, 'manual');
  assert.equal(balance.available_credit, 120);
  const latestBalance = await getJSON(poolBase, `/api/sites/${siteID}/balance`);
  assert.equal(latestBalance.id, balance.id);

  const policy = await postJSON(poolBase, `/api/sites/${siteID}/policies`, {
    name: 'E2E Global',
    scope: 'global',
    mode: 'stability_first',
    healthy_priority_buckets: [10, 20],
    probe: { enabled: false },
    check_interval_seconds: 300,
    recovery_check_interval_seconds: 300,
    failure_threshold: 2,
    recovery_success_threshold: 2,
    models: ['gpt-4o-mini', 'gpt-4.1-mini'],
    max_models_per_round: 2,
    min_success_model_count: 1,
    request_timeout_ms: 15000,
    latency_threshold_ms: 10000,
    failure_action: { type: 'temp_unschedulable', duration_seconds: 1 },
  });
  assert.equal(policy.name, 'E2E Global');

  const resolved = await getJSON(poolBase, `/api/sites/${siteID}/policies/resolve?platform=openai&group_id=1&account_id=10`);
  assert.equal(resolved.policy.name, 'E2E Global');
  assert.deepEqual(resolved.matched_policy_ids, [policy.id]);

  const decision = await postJSON(poolBase, `/api/sites/${siteID}/decisions/run`, {});
  assert.ok(decision.id, 'decision plan id should exist');

  const apply = await postJSON(poolBase, `/api/sites/${siteID}/actuator/apply`, {
    plan_id: decision.id,
    mode: 'dry_run',
    idempotency_key: 'e2e-dry-run',
  });
  assert.equal(apply.status, 'previewed');
  const actuatorRuns = await getJSON(poolBase, `/api/sites/${siteID}/actuator/runs?limit=10`);
  assert.equal(actuatorRuns[0].id, apply.id);
  assert.equal(actuatorRuns[0].status, 'previewed');

  const managedControl = await putJSON(poolBase, `/api/sites/${siteID}/account-controls/10`, {
    monitor_enabled: true,
    managed: true,
  });
  assert.equal(managedControl.control_state, 'managed_healthy');
  const observedControl = await putJSON(poolBase, `/api/sites/${siteID}/account-controls/11`, {
    monitor_enabled: true,
    managed: false,
  });
  assert.equal(observedControl.control_state, 'observing');

  upstream.setProbeMode('fail');
  const firstManagedFailure = await postJSON(poolBase, `/api/sites/${siteID}/accounts/10/probe`, {});
  assert.equal(firstManagedFailure.status, 'failed');
  const firstUnmanagedFailure = await postJSON(poolBase, `/api/sites/${siteID}/accounts/11/probe`, {});
  assert.equal(firstUnmanagedFailure.status, 'failed');
  const firstFailureRun = await postJSON(poolBase, `/api/sites/${siteID}/monitor/run`, {
    apply_mode: 'auto',
    idempotency_key: 'e2e-control-failure-probe-1',
  });
  assert.equal(firstFailureRun.action_count, 0);

  const secondManagedFailure = await postJSON(poolBase, `/api/sites/${siteID}/accounts/10/probe`, {});
  assert.equal(secondManagedFailure.status, 'failed');
  const secondUnmanagedFailure = await postJSON(poolBase, `/api/sites/${siteID}/accounts/11/probe`, {});
  assert.equal(secondUnmanagedFailure.status, 'failed');

  const failedControlRun = await postJSON(poolBase, `/api/sites/${siteID}/monitor/run`, {
    apply_mode: 'auto',
    idempotency_key: 'e2e-control-failure-probe-2',
  });
  if (failedControlRun.action_count !== 1) {
    const debugControls = await getJSON(poolBase, `/api/sites/${siteID}/account-controls`);
    const debugEvents = await getJSON(poolBase, `/api/sites/${siteID}/events`);
    throw new Error(`expected one failure action, got ${failedControlRun.action_count}; controls=${JSON.stringify(debugControls)} events=${JSON.stringify(debugEvents.slice(0, 8))}`);
  }
  assert.equal(failedControlRun.applied_action_count, 1);
  assert.equal(upstream.schedulingUpdates.length, 1);
  assert.equal(upstream.schedulingUpdates[0].accountID, 10);
  assert.equal(upstream.schedulingUpdates[0].body.schedulable, false);

  const controlsAfterFailure = await getJSON(poolBase, `/api/sites/${siteID}/account-controls`);
  const managedAfterFailure = controlsAfterFailure.find((item) => item.account_id === 10);
  const unmanagedAfterFailure = controlsAfterFailure.find((item) => item.account_id === 11);
  assert.equal(managedAfterFailure.control_state, 'temp_unschedulable');
  assert.equal(unmanagedAfterFailure.managed, false);

  await sleep(1200);
  upstream.setProbeMode('pass');
  const firstManagedPass = await postJSON(poolBase, `/api/sites/${siteID}/accounts/10/probe`, {});
  assert.equal(firstManagedPass.status, 'passed');
  const firstRecoveryRun = await postJSON(poolBase, `/api/sites/${siteID}/monitor/run`, {
    apply_mode: 'auto',
    idempotency_key: 'e2e-control-recovery-probe-1',
  });
  assert.equal(firstRecoveryRun.action_count, 0);

  const secondManagedPass = await postJSON(poolBase, `/api/sites/${siteID}/accounts/10/probe`, {});
  assert.equal(secondManagedPass.status, 'passed');
  const recoveredRun = await postJSON(poolBase, `/api/sites/${siteID}/monitor/run`, {
    apply_mode: 'auto',
    idempotency_key: 'e2e-control-recovery-probe-2',
  });
  assert.equal(recoveredRun.action_count, 1);
  assert.equal(recoveredRun.applied_action_count, 1);
  assert.deepEqual(upstream.recoveryCalls.map((item) => item.accountID), [10, 10, 10]);

  const controlEvents = await getJSON(poolBase, `/api/sites/${siteID}/events`);
  assert.ok(controlEvents.some((event) => event.event_type === 'account_failure_threshold_reached' && event.account_id === 10));
  assert.ok(controlEvents.some((event) => event.event_type === 'account_recovered' && event.account_id === 10));

  const dashboard = await getJSON(poolBase, `/api/sites/${siteID}/control-dashboard`);
  assert.equal(dashboard.managed_accounts, 1);

  const upstreamKeys = await postJSON(poolBase, `/api/sites/${siteID}/upstream-keys/sync-groups`, {
    recharge_ratio_cny_per_usdt: 7.2,
  });
  assert.equal(upstreamKeys.length, 2);
  assert.equal(upstreamKeys[0].source, 'api_group_sync');

  const secretKey = await postJSON(poolBase, `/api/sites/${siteID}/upstream-keys`, {
    name: 'E2E Secret Key',
    platform: 'openai',
    group_id: 1,
    group_name: 'OpenAI Fast',
    group_rate_multiplier: 0.2,
    recharge_ratio_cny_per_usdt: 7.2,
    key_plaintext: 'sk-e2e-secret',
    source: 'manual',
  });
  assert.ok(secretKey.key_plaintext_encrypted, 'secret key should be encrypted');

  const links = await postJSON(poolBase, `/api/sites/${siteID}/upstream-keys/${secretKey.id}/links`, {
    accounts: [{ account_id: 10, account_name: 'openai-healthy' }],
  });
  assert.equal(links.length, 1);

  const syncResult = await postJSON(poolBase, `/api/sites/${siteID}/upstream-keys/${secretKey.id}/sync-linked-accounts`, {});
  assert.equal(syncResult.synced_count, 1);
  assert.equal(upstream.credentialsUpdates.length, 1);
  assert.deepEqual(upstream.credentialsUpdates[0], { accountID: 10, apiKey: 'sk-e2e-secret' });

  const channel = await postJSON(poolBase, `/api/sites/${siteID}/alert-channels`, {
    name: 'E2E Webhook',
    type: 'webhook',
    endpoint_url: upstream.webhookURL,
    status: 'active',
  });
  assert.equal(channel.status, 'active');

  const smtpChannel = await postJSON(poolBase, `/api/sites/${siteID}/alert-channels`, {
    name: 'E2E SMTP',
    type: 'smtp',
    status: 'inactive',
    config: {
      host: 'smtp.example.test',
      port: 587,
      username: 'ops',
      password: 'smtp-secret',
      from: 'ops@example.test',
      to: ['dev@example.test'],
    },
  });
  assert.equal(smtpChannel.config.password, undefined);
  assert.equal(smtpChannel.config.password_configured, true);

  const events = await getJSON(poolBase, `/api/sites/${siteID}/events`);
  assert.ok(events.length > 0, 'events should exist for manual dispatch');
  const deliveries = await postJSON(poolBase, `/api/sites/${siteID}/alerts/dispatch`, { event_id: events[0].id });
  assert.equal(deliveries.length, 1);
  assert.equal(deliveries[0].success, true);
  assert.equal(upstream.webhookPayloads.length, 1);

  const deliveryAudit = await getJSON(poolBase, `/api/sites/${siteID}/alert-deliveries`);
  assert.equal(deliveryAudit.length, 1);
  assert.equal(deliveryAudit[0].success, true);

  console.log('Mikiko Pool E2E smoke passed');
} finally {
  for (const proc of processes.reverse()) {
    proc.kill('SIGTERM');
  }
  for (const server of servers.reverse()) {
    await new Promise((resolveClose) => server.close(resolveClose));
  }
  await rm(serverBin, { force: true });
  await rm(tempDir, { recursive: true, force: true });
}

async function assertConsoleBuild() {
  const html = await readFile(resolve(root, 'frontend', 'dist', 'index.html'), 'utf8');
  assert.match(html, /Mikiko Pool 控制台/);
  assert.match(html, /data-tab-target="dashboard"/);
  const appJS = await readFile(resolve(root, 'frontend', 'dist', 'src', 'app.js'), 'utf8');
  assert.match(appJS, /resolvePolicy/);
}

async function startMockSub2API() {
  const port = await freePort();
  const credentialsUpdates = [];
  const schedulingUpdates = [];
  const recoveryCalls = [];
  const webhookPayloads = [];
  let probeMode = 'pass';
  const server = http.createServer(async (req, res) => {
    const url = new URL(req.url || '/', `http://${req.headers.host}`);
    if (url.pathname.startsWith('/webhook')) {
      webhookPayloads.push(await readJSON(req));
      return writeJSON(res, 202, { ok: true });
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/auth/login') {
      const body = await readJSON(req);
      if (body.email !== 'vendor@example.com' || body.password !== 'vendor-password') {
        return writeJSON(res, 401, { code: 401, message: 'invalid credentials' });
      }
      return writeEnvelope(res, { access_token: 'vendor-access', refresh_token: 'vendor-refresh', expires_in: 3600 });
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/auth/refresh') {
      return writeEnvelope(res, { access_token: 'vendor-access-refreshed', refresh_token: 'vendor-refresh-2', expires_in: 3600 });
    }
    if (url.pathname.startsWith('/api/v1/console') || url.pathname === '/api/v1/groups/available' || url.pathname === '/api/v1/groups/rates' || url.pathname === '/api/v1/keys') {
      if (!String(req.headers.authorization || '').startsWith('Bearer vendor-access')) {
        return writeJSON(res, 401, { code: 401, message: 'unauthorized user token' });
      }
      if (req.method === 'GET' && url.pathname === '/api/v1/console/billing') {
        return writeEnvelope(res, { balance: 88.5, currency: 'USD', ratio_hint: 7.2 });
      }
      if (req.method === 'GET' && url.pathname === '/api/v1/groups/available') {
        return writeEnvelope(res, groupsFixture());
      }
      if (req.method === 'GET' && url.pathname === '/api/v1/groups/rates') {
        return writeEnvelope(res, { '1': 0.2, '2': 0.12 });
      }
      if (req.method === 'GET' && url.pathname === '/api/v1/keys') {
        return writeEnvelope(res, pageData([{
          id: 100,
          name: 'Vendor API Key',
          key: 'sk-vendor-secret',
          group_id: 1,
          group: { id: 1, name: 'OpenAI Fast', platform: 'openai' },
          status: 'active',
        }]));
      }
    }
    if (req.headers.authorization !== 'Bearer upstream-secret') {
      return writeJSON(res, 401, { code: 401, message: 'unauthorized' });
    }
    if (req.method === 'POST' && url.pathname === '/v1/chat/completions') {
      const body = await readJSON(req);
      if (!body.model) {
        return writeJSON(res, 400, { error: { message: 'model is required' } });
      }
      if (probeMode === 'fail') {
        return writeJSON(res, 503, { error: { message: 'probe forced failure' } });
      }
      return writeJSON(res, 200, {
        id: 'chatcmpl-e2e',
        object: 'chat.completion',
        choices: [{ message: { role: 'assistant', content: 'ok' } }],
      });
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/accounts') {
      return writeEnvelope(res, pageData(accountsFixture()));
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/groups') {
      return writeEnvelope(res, pageData(groupsFixture()));
    }
    const modelsMatch = url.pathname.match(/^\/api\/v1\/admin\/accounts\/(\d+)\/models$/);
    if (req.method === 'GET' && modelsMatch) {
      return writeEnvelope(res, { models: ['gpt-4o-mini', 'gpt-4.1-mini'] });
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/usage') {
      return writeEnvelope(res, pageData(usageFixture()));
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/ops/errors') {
      return writeEnvelope(res, pageData([]));
    }
    const accountMatch = url.pathname.match(/^\/api\/v1\/admin\/accounts\/(\d+)$/);
    if (req.method === 'GET' && accountMatch) {
      const account = accountsFixture().find((item) => item.id === Number(accountMatch[1]));
      if (!account) {
        return writeJSON(res, 404, { code: 404, message: 'account not found' });
      }
      return writeEnvelope(res, account);
    }
    if (req.method === 'PUT' && accountMatch) {
      const body = await readJSON(req);
      if (body.credentials?.api_key || body.api_key) {
        credentialsUpdates.push({
          accountID: Number(accountMatch[1]),
          apiKey: body.credentials?.api_key || body.api_key,
        });
      }
      if ('priority' in body || 'status' in body || 'schedulable' in body) {
        schedulingUpdates.push({
          accountID: Number(accountMatch[1]),
          body,
        });
      }
      return writeEnvelope(res, { id: Number(accountMatch[1]), updated: true });
    }
    const recoveryMatch = url.pathname.match(/^\/api\/v1\/admin\/accounts\/(\d+)\/(recover-state|clear-error|clear-rate-limit)$/);
    if (req.method === 'POST' && recoveryMatch) {
      recoveryCalls.push({
        accountID: Number(recoveryMatch[1]),
        action: recoveryMatch[2],
      });
      return writeEnvelope(res, { id: Number(recoveryMatch[1]), recovered: true });
    }
    return writeJSON(res, 404, { code: 404, message: `not found: ${req.method} ${url.pathname}` });
  });
  await new Promise((resolveListen) => server.listen(port, '127.0.0.1', resolveListen));
  servers.push(server);
  return {
    baseURL: `http://127.0.0.1:${port}`,
    webhookURL: `http://127.0.0.1:${port}/webhook`,
    setProbeMode(mode) {
      probeMode = mode;
    },
    credentialsUpdates,
    schedulingUpdates,
    recoveryCalls,
    webhookPayloads,
  };
}

function accountsFixture() {
  return [
    {
      id: 10,
      name: 'openai-healthy',
      platform: 'openai',
      type: 'api_key',
      status: 'active',
      schedulable: true,
      priority: 50,
      group_ids: [1],
      models: ['gpt-4o-mini', 'gpt-4.1-mini'],
    },
    {
      id: 11,
      name: 'openai-backup',
      platform: 'openai',
      type: 'api_key',
      status: 'active',
      schedulable: true,
      priority: 60,
      group_ids: [2],
      models: ['gpt-4o-mini', 'gpt-4.1-mini'],
    },
  ];
}

function groupsFixture() {
  return [
    { id: 1, name: 'OpenAI Fast', platform: 'openai', rate_multiplier: 0.2, models: ['gpt-4o-mini', 'gpt-4.1-mini'] },
    { id: 2, name: 'OpenAI Cheap', platform: 'openai', rate_multiplier: 0.12, models: ['gpt-4o-mini', 'gpt-4.1-mini'] },
  ];
}

function usageFixture() {
  return [
    {
      account_id: 10,
      group_id: 1,
      model: 'gpt-4o-mini',
      status: 'success',
      success: true,
      actual_cost: 0.2,
      latency_ms: 420,
      ttft_ms: 120,
      created_at: new Date().toISOString(),
    },
    {
      account_id: 11,
      group_id: 2,
      model: 'gpt-4o-mini',
      status: 'success',
      success: true,
      actual_cost: 0.1,
      latency_ms: 520,
      ttft_ms: 160,
      created_at: new Date().toISOString(),
    },
  ];
}

function pageData(items) {
  return {
    items,
    total: items.length,
    page: 1,
    page_size: 200,
    pages: 1,
  };
}

async function getJSON(baseURL, path) {
  const response = await fetch(`${baseURL}${path}`, { headers: authHeaders() });
  return decodeResponse(response);
}

async function postJSON(baseURL, path, body) {
  const response = await fetch(`${baseURL}${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...authHeaders() },
    body: JSON.stringify(body),
  });
  return decodeResponse(response);
}

async function putJSON(baseURL, path, body) {
  const response = await fetch(`${baseURL}${path}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json', ...authHeaders() },
    body: JSON.stringify(body),
  });
  return decodeResponse(response);
}

async function decodeResponse(response) {
  const payload = await response.json();
  if (!response.ok || payload.code !== 0) {
    throw new Error(`${response.status} ${payload.message || JSON.stringify(payload)}`);
  }
  return payload.data;
}

function authHeaders() {
  return { 'X-Admin-Password': 'pool-secret' };
}

async function readJSON(req) {
  const chunks = [];
  for await (const chunk of req) {
    chunks.push(chunk);
  }
  const raw = Buffer.concat(chunks).toString('utf8');
  return raw ? JSON.parse(raw) : {};
}

function writeEnvelope(res, data) {
  return writeJSON(res, 200, { code: 0, message: 'success', data });
}

function writeJSON(res, status, payload) {
  res.writeHead(status, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify(payload));
}

async function run(command, args, options = {}) {
  await new Promise((resolveRun, rejectRun) => {
    const proc = spawn(command, args, { ...options, stdio: ['ignore', 'pipe', 'pipe'] });
    let stderr = '';
    proc.stdout.on('data', (chunk) => process.stdout.write(chunk));
    proc.stderr.on('data', (chunk) => {
      stderr += chunk;
      process.stderr.write(chunk);
    });
    proc.on('exit', (code) => {
      if (code === 0) {
        resolveRun();
      } else {
        rejectRun(new Error(`${command} ${args.join(' ')} exited with ${code}: ${stderr}`));
      }
    });
  });
}

async function waitFor(fn, timeoutMs = 10_000) {
  const started = Date.now();
  let lastError;
  while (Date.now() - started < timeoutMs) {
    try {
      if (await fn()) {
        return;
      }
    } catch (error) {
      lastError = error;
    }
    await new Promise((resolveWait) => setTimeout(resolveWait, 100));
  }
  throw lastError || new Error('condition timed out');
}

async function sleep(ms) {
  await new Promise((resolveSleep) => setTimeout(resolveSleep, ms));
}

async function freePort() {
  const server = http.createServer();
  await new Promise((resolveListen) => server.listen(0, '127.0.0.1', resolveListen));
  const { port } = server.address();
  await new Promise((resolveClose) => server.close(resolveClose));
  return port;
}
