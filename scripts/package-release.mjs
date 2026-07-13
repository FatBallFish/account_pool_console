import { spawn } from 'node:child_process';
import { cp, mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

import { normalizeTarget, releaseLayout } from './release-utils.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const packageJSON = JSON.parse(await readFile(resolve(root, 'package.json'), 'utf8'));
const args = parseArgs(process.argv.slice(2));
const component = args.component || 'all';
const target = normalizeTarget({ goos: args.goos, goarch: args.goarch });
const layout = releaseLayout({ root, version: packageJSON.version, target });

if (!['backend', 'console', 'all'].includes(component)) {
  throw new Error('--component must be backend, console, or all');
}

await mkdir(layout.releaseDir, { recursive: true });

if (component === 'backend' || component === 'all') {
  await buildBackend();
}
if (component === 'console' || component === 'all') {
  await buildConsole();
}

console.log(`Release artifacts written to ${layout.releaseDir}`);

async function buildBackend() {
  await rm(layout.backendDir, { recursive: true, force: true });
  await mkdir(layout.backendDir, { recursive: true });
  await run('go', ['build', '-o', layout.serverBinary, './cmd/mikiko-pool-server'], {
    cwd: resolve(root, 'backend'),
    env: { ...process.env, GOOS: target.goos, GOARCH: target.goarch },
  });
  await run('go', ['build', '-o', layout.syncBinary, './cmd/mikiko-pool-sync'], {
    cwd: resolve(root, 'backend'),
    env: { ...process.env, GOOS: target.goos, GOARCH: target.goarch },
  });
  await writeFile(resolve(layout.backendDir, 'README.txt'), backendReadme(), 'utf8');
  await archive(layout.backendArchive, ['backend']);
  console.log(`Backend archive: ${layout.backendArchive}`);
}

async function buildConsole() {
  await run('npm', ['run', 'build'], { cwd: resolve(root, 'frontend') });
  await rm(layout.consoleDir, { recursive: true, force: true });
  await mkdir(layout.consoleDir, { recursive: true });
  await cp(resolve(root, 'frontend', 'dist'), layout.consoleDir, { recursive: true });
  await writeFile(resolve(layout.consoleDir, 'README.txt'), consoleReadme(), 'utf8');
  await archive(layout.consoleArchive, ['console']);
  console.log(`Console archive: ${layout.consoleArchive}`);
}

async function archive(output, entries) {
  await rm(output, { force: true });
  await run('tar', ['-czf', output, ...entries], { cwd: layout.releaseDir });
}

async function run(command, commandArgs, options = {}) {
  await new Promise((resolveRun, rejectRun) => {
    const proc = spawn(command, commandArgs, { stdio: 'inherit', ...options });
    proc.on('exit', (code) => {
      if (code === 0) {
        resolveRun();
      } else {
        rejectRun(new Error(`${command} ${commandArgs.join(' ')} exited with ${code}`));
      }
    });
  });
}

function parseArgs(argv) {
  const out = {};
  for (let index = 0; index < argv.length; index++) {
    const arg = argv[index];
    if (!arg.startsWith('--')) {
      continue;
    }
    const key = arg.slice(2);
    const value = argv[index + 1] && !argv[index + 1].startsWith('--') ? argv[++index] : 'true';
    out[key] = value;
  }
  return out;
}

function backendReadme() {
  return [
    'Mikiko Pool backend release',
    '',
    'Run example:',
    'MIKIKO_POOL_ADMIN_PASSWORD="change-me" ./mikiko-pool-server -addr 127.0.0.1:8090 -db data/mikiko-pool.db -secret-key "$MIKIKO_POOL_SECRET_KEY"',
    '',
    'When MIKIKO_POOL_ADMIN_PASSWORD is set, API requests must include X-Admin-Password with the same value.',
    '',
    'The secret key must be 16, 24, or 32 bytes when encrypted upstream key plaintext is used.',
    '',
    'Runtime data is stored in SQLite by default. Set MIKIKO_POOL_DB or -db to choose the database path.',
    'The deprecated -state option is only for JSON FileStore compatibility.',
    '',
    'Configure one local site through /api/local-site and upstream suppliers through /api/upstream-sites.',
    '',
  ].join('\n');
}

function consoleReadme() {
  return [
    'Mikiko Pool console release',
    '',
    'Serve this directory as static files through nginx, Caddy, or another static file server.',
    'The console connects to the Pool API base URL configured in the browser.',
    '',
  ].join('\n');
}
