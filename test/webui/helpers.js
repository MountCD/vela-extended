import { randomUUID } from 'node:crypto';
import { test as base, expect } from '@playwright/test';
import { execFile, spawn } from 'node:child_process';
import { once } from 'node:events';
import { request } from 'node:http';
import { mkdtemp, open, readFile, rm, writeFile } from 'node:fs/promises';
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
  auth: async ({}, use) => {
    const listen = await address();
    const url = 'http://auth.localhost:' + listen.split(':')[1];
    const directory = await mkdtemp(join(tmpdir(), 'vela-auth-webui-'));
    const socketPath = join(directory, 'admin.sock');
    const secret = join(directory, 'secret');
    const binary = fileURLToPath(new URL('../../bin/vela-auth', import.meta.url));
    const inherited = Object.fromEntries(
      Object.entries(process.env).filter(([name]) => !name.startsWith('VELA_')),
    );
    let child;
    let stopped;
    try {
      await writeFile(secret, randomUUID(), { mode: 0o600 });
      child = spawn(binary, ['serve'], {
        stdio: 'ignore',
        env: {
          ...inherited,
          VELA_AUTH_LISTEN: listen,
          VELA_AUTH_ISSUER: url,
          VELA_AUTH_CLIENT_URL: 'http://' + listen,
          VELA_AUTH_CLIENT_SECRET_FILE: secret,
          VELA_AUTH_DB: join(directory, 'auth.sqlite'),
          VELA_AUTH_SOCKET: socketPath,
          VELA_AUTH_INSECURE: 'on',
        },
      });
      stopped = once(child, 'close');
      await once(child, 'spawn');
      await ready('http://' + listen, child);
      await use({
        url,
        create: username => new Promise((resolve, reject) => {
          const body = JSON.stringify({ username });
          const req = request({
            socketPath,
            path: new URL('create', 'http://localhost/users/').pathname,
            method: 'POST',
            headers: { Host: 'localhost', 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(body) },
          }, response => {
            let raw = '';
            response.setEncoding('utf8');
            response.on('data', chunk => { raw += chunk; });
            response.on('error', reject);
            response.on('end', () => {
              if (response.statusCode !== 200) {
                reject(new Error('Account creation failed: ' + response.statusCode));
                return;
              }
              try { resolve(JSON.parse(raw).temporary_password); } catch (error) { reject(error); }
            });
          });
          req.on('error', reject);
          req.end(body);
        }),
      });
    } finally {
      if (child?.pid) {
        child.kill('SIGTERM');
        const timer = setTimeout(() => child.kill('SIGKILL'), 5000);
        await stopped;
        clearTimeout(timer);
      }
      await rm(directory, { recursive: true, force: true });
    }
  },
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
