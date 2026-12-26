import { randomUUID } from 'node:crypto';
import { test as base, expect } from '@playwright/test';
import { execFile, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, open, readFile, rm } from 'node:fs/promises';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

export { expect };
const binary = fileURLToPath(new URL('../../bin/velad', import.meta.url));

async function address() {
  const socket = createServer();
  socket.listen(0, '127.0.0.1');
  await once(socket, 'listening');
  const port = socket.address().port;
  await promisify(socket.close.bind(socket))();
  return '127.0.0.1:' + port;
}

async function ready(url, child) {
  const deadline = Date.now() + 10000;
  while (Date.now() < deadline) {
    if (child.exitCode !== null) throw new Error('velad exited during startup');
    const response = await fetch(url + '/healthz', {
      signal: AbortSignal.timeout(deadline - Date.now()),
    }).catch(() => null);
    if (response?.ok) return;
    await new Promise(resolve => setTimeout(resolve, 50));
  }
  throw new Error('velad health check timed out');
}

export const test = base.extend({
  env: [{}, { scope: 'worker', option: true }],
  velad: [async ({ env }, use) => {
    const listen = await address();
    const url = 'http://' + listen;
    const directory = await mkdtemp(join(tmpdir(), 'vela-webui-'));
    const log = join(directory, 'server.log');
    const inherited = Object.fromEntries(
      Object.entries(process.env).filter(([name]) => !name.startsWith('VELA_')),
    );
    const settings = {
      ...inherited,
      ...env,
      // Keep uploads and janitor scans inside the worker's temporary directory.
      VELA_STORAGE: 'fs',
      VELA_DATA_DIR: directory,
      VELA_LISTEN: listen,
      VELA_PUBLIC_URL: url,
      VELA_WEB_AUTH: 'on',
      VELA_WEB_INSECURE_COOKIE: 'on',
    };
    let child;
    let stopped;
    try {
      const output = await open(log, 'w');
      child = spawn(binary, ['serve'], {
        env: settings, stdio: ['ignore', output.fd, output.fd],
      });
      stopped = new Promise(resolve => child.once('close', resolve));
      const started = once(child, 'spawn');
      await output.close();
      await started;
      await ready(url, child);

      async function key({ scope, prefix }) {
        const args = ['key', 'create', '--name', randomUUID(), '--scope', scope];
        if (prefix) args.push('--prefix', prefix);
        const { stdout } = await promisify(execFile)(binary, args, { env: settings });
        return stdout.trim();
      }

      await use({
        url, log, key,
        async put(path, content, { visibility }) {
          const target = path.split('/').map(encodeURIComponent).join('/');
          const response = await fetch(url + '/api/v1/content/' + target, {
            method: 'PUT',
            headers: {
              Authorization: 'Bearer ' + await key({ scope: 'rw' }),
              'X-Vela-Visibility': visibility,
            },
            body: content,
          });
          if (!response.ok) throw new Error('Upload failed: ' + response.status);
          return response.json();
        },
        async signIn(page, token) {
          await page.getByRole('link', { name: 'sign in' }).click();
          await page.getByLabel('API key').fill(token);
          await page.getByRole('button', { name: 'Sign in' }).click();
        },
      });
    } catch (error) {
      console.error(await readFile(log, 'utf8'));
      throw error;
    } finally {
      if (child) {
        child.kill('SIGTERM');
        const timer = setTimeout(() => child.kill('SIGKILL'), 5000);
        await stopped;
        clearTimeout(timer);
      }
      await rm(directory, { recursive: true, force: true });
    }
  }, { scope: 'worker' }],
  serverLog: [async ({ velad }, use, info) => {
    await use();
    if (info.status !== 'passed') console.error(await readFile(velad.log, 'utf8'));
  }, { auto: true }],
});
