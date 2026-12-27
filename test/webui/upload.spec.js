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
  await expect(page.locator('[data-path="picker-upload/one"]')).toBeVisible();
  await expect(page.locator('[data-path="picker-upload/<b>two<b>"]')).toBeVisible();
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

test('refreshes the list in place and keeps a failed row', async ({ page, velad }) => {
  await openFolder(page, velad, 'refresh');
  await page.evaluate(() => {
    document.body.dataset.loaded = 'yes';
    document.body.style.minHeight = '300vh';
  });
  const requests = await holdUploads(page);
  await pick(page, ['existing', 'added']);
  await expect.poll(() => requests.length).toBe(2);
  await page.evaluate(() => scrollTo(0, 350));
  const position = await page.evaluate(() => scrollY);
  expect(position).toBeGreaterThan(0);
  for (const request of requests) request.release();
  await expect(page.locator('[data-path="refresh/added"]')).toBeVisible();
  await expect(row(page, 'existing')).toContainText('A file with this name already exists.');
  await expect(page.locator('body')).toHaveAttribute('data-loaded', 'yes');
  expect(await page.evaluate(() => scrollY)).toBe(position);
});

test('the first upload redirects a virtual directory to its plain URL', async ({ page, velad }) => {
  await openFolder(page, velad, 'virtual-upload');
  await page.goto(velad.url + '/_vela/directory?path=virtual-upload%2Fempty%2F');
  await pick(page, ['first']);
  await expect(page).toHaveURL(velad.url + '/virtual-upload/empty/');
  await expect(page.locator('[data-path="virtual-upload/empty/first"]')).toBeVisible();
});

test('a failed refresh offers a link', async ({ page, velad }) => {
  await openFolder(page, velad, 'refresh-failure');
  await page.route('**/refresh-failure/', route => route.abort());
  await pick(page, ['added']);
  await expect(page.getByRole('link', { name: 'Refresh list' })).toHaveAttribute('href', /refresh-failure\/$/);
});

test('leaving during an upload prompts only while busy', async ({ page, velad }) => {
  await openFolder(page, velad, 'leaving');
  const requests = await holdUploads(page);
  await pick(page, ['note']);
  await expect.poll(() => requests.length).toBe(1);
  const dialogs = [];
  page.on('dialog', async dialog => {
    dialogs.push(dialog.type());
    await dialog.dismiss();
  });
  await page.evaluate(() => location.assign('/'));
  await expect.poll(() => dialogs.length).toBe(1);
  expect(dialogs).toEqual(['beforeunload']);
  requests[0].release();
  await expect(page.locator('[data-path="leaving/note"]')).toBeVisible();
  await page.goto(velad.url + '/');
  expect(dialogs).toHaveLength(1);
});

test('a partial upload into a virtual directory keeps the error and removes the empty notice', async ({ page, velad }) => {
  await openFolder(page, velad, 'partial');
  await page.goto(velad.url + '/_vela/directory?path=partial%2Fempty%2F');
  const url = page.url();
  await pick(page, ['first', 'first']);
  await expect(page.locator('[data-path="partial/empty/first"]')).toBeVisible();
  await expect(page.locator('.upload')).toContainText('A file with this name already exists.');
  await expect(page.locator('main > .empty')).toHaveCount(0);
  await expect(page).toHaveURL(url);
});

test('retry after signing in again uses the new session for uploads and moving a row', async ({ page, velad }) => {
  await openFolder(page, velad, 'new-session');
  await velad.put('new-session/target/child', 'child', { visibility: 'public' });
  const other = await page.context().newPage();
  await other.goto(velad.url + '/new-session/');
  await other.getByRole('button', { name: 'sign out' }).click();
  await expect(other.getByRole('link', { name: 'sign in' })).toBeVisible();

  await pick(page, ['one', 'two', 'three', 'four']);
  const expired = page.locator('.upload > div').filter({ hasText: 'Your session has ended.' });
  await expect(expired).toHaveCount(3);
  await expect(row(page, 'four')).toContainText('Waiting');
  await page.getByRole('button', { name: 'Retry one' }).click();
  await expect(row(page, 'one')).toContainText('Your session has ended.');
  await expect(row(page, 'four')).toContainText('Waiting');

  await velad.signIn(other, await velad.key({ scope: 'rw', prefix: 'new-session/' }));
  await expect(other.locator('#bulk')).toHaveCount(1);
  await page.getByRole('button', { name: 'Retry one' }).click();
  await expect(row(page, 'four')).toContainText('Uploaded');
  await expect(row(page, 'one')).toContainText('Uploaded');
  const uploaded = page.locator('[data-path="new-session/one"]');
  await expect(uploaded).toHaveAttribute('draggable', 'true');
  await expect(page.locator('[data-path="new-session/four"]')).toBeVisible();
  await uploaded.dragTo(page.locator('[data-path="new-session/target/"]'), {
    sourcePosition: { x: 6, y: 6 },
  });
  await expect(page).toHaveURL(url => url.pathname === '/new-session/target/');
  await expect(page.getByRole('status')).toHaveText('Moved 1 entry.');
  await expect(page.locator('[data-path="new-session/target/one"]')).toBeVisible();
});

test('a delayed signed-out response cannot pause a resumed queue', async ({ page, velad }) => {
  await openFolder(page, velad, 'delayed-signout');
  const requests = await holdUploads(page);
  await pick(page, ['one', 'two', 'three', 'four', 'five']);
  await expect.poll(() => requests.length).toBe(3);
  const first = requests[0].name;
  const delayed = requests[1].name;
  requests[0].release('signout');
  await expect(row(page, first)).toContainText('Your session has ended.');

  // The page still has a valid session, so retry refreshes the form.
  await page.getByRole('button', { name: 'Retry ' + first }).click();
  await expect.poll(() => requests.length).toBe(4);
  expect(requests[3].name).toBe('four');

  requests[1].release('signout');
  await expect(row(page, delayed)).toContainText('Your session has ended.');
  await expect.poll(() => requests.length).toBe(5);
  expect(requests[4].name).toBe('five');

  requests[2].release();
  requests[3].release();
  requests[4].release();
  await expect.poll(() => requests.length).toBe(6);
  expect(requests[5].name).toBe(first);
  requests[5].release();
  await expect(page.locator('.upload > div').filter({ hasText: 'Uploaded' })).toHaveCount(4);
});
