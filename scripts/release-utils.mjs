import { join } from 'node:path';

const platformMap = {
  darwin: 'darwin',
  linux: 'linux',
  win32: 'windows',
};

const archMap = {
  arm64: 'arm64',
  x64: 'amd64',
};

export function normalizeTarget(input = {}) {
  const goos = String(input.goos || platformMap[process.platform] || process.platform).trim();
  const goarch = String(input.goarch || archMap[process.arch] || process.arch).trim();
  return {
    goos,
    goarch,
    label: `${goos}-${goarch}`,
  };
}

export function artifactName({ name, version, target, extension = '.tar.gz' }) {
  return `${name}_${version}_${target.label}${extension}`;
}

export function releaseLayout({ root, version, target }) {
  const releaseDir = join(root, 'dist', 'release');
  return {
    releaseDir,
    backendDir: join(releaseDir, 'backend'),
    consoleDir: join(releaseDir, 'console'),
    serverBinary: join(releaseDir, 'backend', binaryName('mikiko-pool-server', target)),
    syncBinary: join(releaseDir, 'backend', binaryName('mikiko-pool-sync', target)),
    backendArchive: join(releaseDir, artifactName({ name: 'mikiko-pool-backend', version, target })),
    consoleArchive: join(releaseDir, artifactName({ name: 'mikiko-pool-console', version, target })),
  };
}

export function binaryName(name, target) {
  return target.goos === 'windows' ? `${name}.exe` : name;
}
