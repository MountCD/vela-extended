import { test, expect } from './helpers.js';

test.use({ env: { VELA_WEB_WRITE: 'on', VELA_MAX_UPLOAD: '1MiB' } });

async function openFolder(page, velad, folder) {
  await velad.put(folder + '/existing', 'original', { visibility: 'public' });
  await page.goto(velad.url + '/' + folder + '/');
  await velad.signIn(page, await velad.key({ scope: 'rw' }));
}

async function pick(page, names) {
  const chooser = page.waitForEvent('filechooser', { timeout: 3000 });
  await page.getByRole('link', { name: 'Upload', exact: true }).click();
  await (await chooser).setFiles(names.map(name => ({
    name, mimeType: 'text/plain', buffer: Buffer.from(name),
  })));
}

const row = (page, name) => page.locator('.upload > div').filter({ hasText: name });

async function holdUploads(page) {
  const requests = [];
  await page.route('**/_vela/upload', async route => {
    const body = route.request().postDataBuffer().toString();
    const name = body.match(/filename="([^"]+)"/)[1];
    const gate = Promise.withResolvers();
    requests.push({ name, release: gate.resolve });
    const action = await gate.promise;
    if (action === 'abort') await route.abort();
    else if (action === 'signout') await route.fulfill({ status: 401, json: { error: { code: 'signed_out' } } });
    else await route.continue();
  });
  return requests;
}

test('picker uploads two files and displays names as text', async ({ page, velad }) => {
  await openFolder(page, velad, 'picker-upload');
  await pick(page, ['one', '<b>two<b>']);
  await expect(page.getByRole('heading', { name: 'Uploads' })).toBeVisible();
  await expect(page.locator('.upload > div').filter({ hasText: 'Uploaded' })).toHaveCount(2);
  await expect(page.locator('.upload b')).toHaveCount(0);
  await expect(row(page, '<b>two<b>')).toBeVisible();
  await expect(page.locator('.upload progress[value="100"]')).toHaveCount(2);
});

test('three slots and a canceled waiting file retries last', async ({ page, velad }) => {
  await openFolder(page, velad, 'slots');
  const requests = await holdUploads(page);
  await pick(page, ['one', 'two', 'three', 'four', 'five']);
  await expect.poll(() => requests.length).toBe(3);
  await expect(row(page, 'four')).toContainText('Waiting');
  await page.getByRole('button', { name: 'Cancel four' }).click();
  await expect(row(page, 'four')).toContainText('Canceled');
  await page.getByRole('button', { name: 'Retry four' }).click();
  await expect(row(page, 'four')).toContainText('Waiting');
  expect(requests).toHaveLength(3);
  for (const request of requests.slice(0, 3)) request.release();
  await expect.poll(() => requests.length).toBe(5);
  expect(requests.slice(3).map(request => request.name)).toEqual(['five', 'four']);
  for (const request of requests.slice(3)) request.release();
  await expect(page.locator('.upload > div').filter({ hasText: 'Uploaded' })).toHaveCount(5);
});

test('cancel a running upload and retry', async ({ page, velad }) => {
  await openFolder(page, velad, 'cancel');
  const requests = await holdUploads(page);
  await pick(page, ['note']);
  await expect.poll(() => requests.length).toBe(1);
  await page.getByRole('button', { name: 'Cancel note' }).click();
  requests[0].release('abort');
  await expect(row(page, 'note')).toContainText('Canceled');
  expect((await page.request.get(velad.url + '/cancel/note')).status()).toBe(404);
  await page.getByRole('button', { name: 'Retry note' }).click();
  await expect.poll(() => requests.length).toBe(2);
  requests[1].release();
  await expect(row(page, 'note')).toContainText('Uploaded');
});

test('existing file fails independently and oversized file never starts', async ({ page, velad }) => {
  await openFolder(page, velad, 'conflict-upload');
  const requests = await holdUploads(page);
  await pick(page, ['existing', 'fresh']);
  await expect.poll(() => requests.length).toBe(2);
  for (const request of requests) request.release();
  await expect(row(page, 'existing')).toContainText('A file with this name already exists.');
  await expect(row(page, 'fresh')).toContainText('Uploaded');
  await page.locator('input[type=file]').setInputFiles({
    name: 'large', mimeType: 'application/octet-stream', buffer: Buffer.alloc(1048577),
  });
  await expect(row(page, 'large')).toContainText('The file is larger than the upload limit of 1.0 MiB.');
  await expect(row(page, 'large').locator('button')).toHaveCount(0);
  expect(requests).toHaveLength(2);
});

test('signed-out response pauses new requests until retry', async ({ page, velad }) => {
  await openFolder(page, velad, 'expired-upload');
  const requests = await holdUploads(page);
  await pick(page, ['one', 'two', 'three', 'four']);
  await expect.poll(() => requests.length).toBe(3);
  requests[0].release('signout');
  await expect(row(page, requests[0].name)).toContainText('Your session has ended. Sign in again, then retry.');
  requests[1].release();
  requests[2].release();
  await expect(page.locator('.upload > div').filter({ hasText: 'Uploaded' })).toHaveCount(2);
  await expect(row(page, 'four')).toContainText('Waiting');
  expect(requests).toHaveLength(3);
  await page.getByRole('button', { name: 'Retry ' + requests[0].name }).click();
  await expect.poll(() => requests.length).toBe(5);
  for (const request of requests.slice(3)) request.release();
  await expect(page.locator('.upload > div').filter({ hasText: 'Uploaded' })).toHaveCount(4);
});

test('a lost response after commit warns before retry', async ({ page, velad }) => {
  await openFolder(page, velad, 'lost-response');
  await page.route('**/_vela/upload', async route => {
    const response = await route.fetch();
    expect(response.status()).toBe(200);
    await route.abort();
  }, { times: 1 });
  await pick(page, ['stored']);
  await expect(row(page, 'stored')).toContainText('Connection lost. Check whether the file arrived before you retry.');
  await page.getByRole('button', { name: 'Retry stored' }).click();
  await expect(row(page, 'stored')).toContainText('A file with this name already exists.');
});

test('sending all bytes removes cancel before the server replies', async ({ page, velad }) => {
  await openFolder(page, velad, 'saving');
  const requests = await holdUploads(page);
  // Playwright intercepts the request before Chromium emits upload progress.
  await page.evaluate(() => {
    const send = XMLHttpRequest.prototype.send;
    XMLHttpRequest.prototype.send = function (body) {
      send.call(this, body);
      this.upload.dispatchEvent(new ProgressEvent('progress', {
        lengthComputable: true, loaded: 100, total: 100,
      }));
    };
  });
  await pick(page, ['note']);
  await expect.poll(() => requests.length).toBe(1);
  await expect(row(page, 'note')).toContainText('Saving');
  await expect(row(page, 'note').locator('button')).toHaveCount(0);
  requests[0].release();
  await expect(row(page, 'note')).toContainText('Uploaded');
});
