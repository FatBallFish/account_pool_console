import assert from 'node:assert/strict';
import { test } from 'node:test';

import {
  artifactName,
  normalizeTarget,
  releaseLayout,
} from './release-utils.mjs';

test('normalizeTarget uses current process defaults and accepts explicit target', () => {
  const current = normalizeTarget({});
  assert.ok(current.goos);
  assert.ok(current.goarch);
  assert.equal(normalizeTarget({ goos: 'linux', goarch: 'amd64' }).label, 'linux-amd64');
});

test('artifactName includes package version and target label', () => {
  assert.equal(
    artifactName({ name: 'server', version: '0.1.0', target: { label: 'linux-amd64' }, extension: '.tar.gz' }),
    'server_0.1.0_linux-amd64.tar.gz',
  );
});

test('releaseLayout keeps backend and console artifacts independent', () => {
  const layout = releaseLayout({
    root: '/repo/mikiko-pool',
    version: '0.1.0',
    target: { label: 'linux-arm64' },
  });

  assert.equal(layout.releaseDir, '/repo/mikiko-pool/dist/release');
  assert.equal(layout.serverBinary, '/repo/mikiko-pool/dist/release/backend/mikiko-pool-server');
  assert.equal(layout.syncBinary, '/repo/mikiko-pool/dist/release/backend/mikiko-pool-sync');
  assert.equal(layout.consoleDir, '/repo/mikiko-pool/dist/release/console');
  assert.equal(layout.backendArchive, '/repo/mikiko-pool/dist/release/mikiko-pool-backend_0.1.0_linux-arm64.tar.gz');
  assert.equal(layout.consoleArchive, '/repo/mikiko-pool/dist/release/mikiko-pool-console_0.1.0_linux-arm64.tar.gz');
});
