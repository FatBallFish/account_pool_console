import { mkdir, cp, readdir, rm } from 'node:fs/promises';
import { resolve } from 'node:path';

const root = resolve(import.meta.dirname, '..');
const dist = resolve(root, 'dist');

await mkdir(dist, { recursive: true });
await cp(resolve(root, 'index.html'), resolve(dist, 'index.html'));
await rm(resolve(dist, 'src'), { recursive: true, force: true });
await mkdir(resolve(dist, 'src'), { recursive: true });
for (const entry of await readdir(resolve(root, 'src'))) {
  if (entry.endsWith('.test.js')) {
    continue;
  }
  await cp(resolve(root, 'src', entry), resolve(dist, 'src', entry), { recursive: true });
}

console.log(`Built Mikiko Pool console into ${dist}`);
