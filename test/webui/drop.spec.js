import { test, expect } from './helpers.js';

test.use({ env: { VELA_WEB_WRITE: 'on' } });

async function drop(target, name) {
  return target.evaluate((element, filename) => {
    const dataTransfer = new DataTransfer();
    dataTransfer.items.add(new File(['dropped content'], filename, { type: 'text/plain' }));
    const options = { dataTransfer, bubbles: true, cancelable: true };
    const over = new DragEvent('dragover', options);
    element.dispatchEvent(over);
    const highlighted = Array.from(document.querySelectorAll('.drop-target'), node =>
      node.getAttribute('data-drop') ?? node.className);
    const dropped = new DragEvent('drop', options);
    element.dispatchEvent(dropped);
    return { highlighted, prevented: over.defaultPrevented && dropped.defaultPrevented };
  }, name);
}

test('drops files on the list, directory row, parent, breadcrumb and virtual directory', async ({ page, velad }) => {
  const directory = 'drop-files';
  await velad.put(directory + '/child/deeper/existing', 'existing', { visibility: 'public' });
  await page.goto(velad.url + '/' + directory + '/');
  await velad.signIn(page, await velad.key({ scope: 'rw' }));

  async function verifyDrop(target, name, destination, highlight) {
    expect(await drop(target, name)).toEqual({ highlighted: [highlight], prevented: true });
    await expect(page.locator('.drop-target')).toHaveCount(0);
    const path = destination + name;
    await expect.poll(async () => (await page.request.get(velad.url + '/' + path)).text()).toBe('dropped content');
  }

  await verifyDrop(page.locator('.entries'), 'list.txt', directory + '/', 'entries drop-target');
  await verifyDrop(page.locator('.dir[data-drop] a').first(), 'row.txt', directory + '/child/', directory + '/child/');
  await expect(page.locator('.upload')).toContainText('child/row.txt');
  await page.goto(velad.url + '/' + directory + '/child/deeper/');
  await verifyDrop(page.locator('.parent a'), 'parent.txt', directory + '/child/', directory + '/child/');
  await expect(page.locator('.upload')).toContainText('../parent.txt');
  await verifyDrop(page.locator('.crumbs [data-drop="' + directory + '/"]'), 'crumb.txt', directory + '/', directory + '/');
  await expect(page.locator('.upload')).toContainText('../../crumb.txt');

  const virtual = directory + '/empty/';
  await page.goto(velad.url + '/_vela/directory?path=' + encodeURIComponent(virtual));
  await verifyDrop(page.locator('main'), 'first.txt', virtual, 'entries drop-target');
  await expect(page).toHaveURL(velad.url + '/' + virtual);
});

test('drops on the site header suppress browser navigation without uploading', async ({ page, velad }) => {
  await velad.put('drop-header/existing', 'existing', { visibility: 'public' });
  const url = velad.url + '/drop-header/';
  await page.goto(url);
  await velad.signIn(page, await velad.key({ scope: 'rw' }));
  const uploads = [];
  page.on('request', request => {
    if (request.url().endsWith('/_vela/upload')) uploads.push(request);
  });
  expect(await drop(page.locator('header.site'), 'outside.txt')).toEqual({
    highlighted: [], prevented: true,
  });
  await expect(page).toHaveURL(url);
  await expect(page.locator('.upload')).toHaveCount(0);
  expect(uploads).toHaveLength(0);
});

test('moving off a drop target and leaving the window clears the highlight', async ({ page, velad }) => {
  await openDropFolder(page, velad, 'drop-highlight');
  await expect(page.locator('[data-path="drop-highlight/existing"]')).toHaveAttribute('draggable', 'true');
  const effects = await page.evaluate(() => {
    const dataTransfer = { types: ['Files'] };
    const over = element => {
      const event = new DragEvent('dragover', { bubbles: true, cancelable: true });
      Object.defineProperty(event, 'dataTransfer', { value: dataTransfer });
      element.dispatchEvent(event);
      return dataTransfer.dropEffect;
    };
    const copy = over(document.querySelector('.entries'));
    const outside = over(document.querySelector('header.site'));
    const afterOutside = document.querySelectorAll('.drop-target').length;
    over(document.querySelector('.entries'));
    window.dispatchEvent(new DragEvent('dragleave'));
    const afterLeave = document.querySelectorAll('.drop-target').length;
    over(document.querySelector('.entries'));
    document.dispatchEvent(new DragEvent('dragend'));
    const afterEnd = document.querySelectorAll('.drop-target').length;
    return { copy, outside, afterOutside, afterLeave, afterEnd };
  });
  expect(effects).toEqual({ copy: 'copy', outside: 'none', afterOutside: 0, afterLeave: 0, afterEnd: 0 });
});

async function dropTree(page, tree) {
  return page.locator('main').evaluate((target, specs) => {
    const observed = { entriesRead: [], batches: {} };
    window.dropTraversal = observed;
    let dispatching = true;
    function entry({ name, children, count, unreadable, hold }) {
      if (children || count) {
        const entries = (children ?? []).map(entry);
        for (let i = count ?? 0; i > 0; i--) {
          entries.push(entry({ name: 'file-' + String(i).padStart(4, '0') + '.txt' }));
        }
        return {
          name, isDirectory: true,
          createReader() {
            let offset = 0;
            return { readEntries(resolve) {
              observed.batches[name] = (observed.batches[name] ?? 0) + 1;
              const batch = entries.slice(offset, offset + 100);
              offset += batch.length;
              if (hold && observed.batches[name] === 1) window.releaseDropRead = () => resolve(batch);
              else queueMicrotask(() => resolve(batch));
            } };
          },
        };
      }
      return {
        name, isFile: true,
        file(resolve, reject) {
          queueMicrotask(() => unreadable
            ? reject(new DOMException('Read failed', 'NotReadableError'))
            : resolve(new File(['tree content'], name)));
        },
      };
    }
    const dataTransfer = {
      types: ['Files'],
      files: [],
      items: specs.map(spec => ({
        webkitGetAsEntry() {
          observed.entriesRead.push({ name: spec.name, synchronous: dispatching });
          return dispatching ? entry(spec) : null;
        },
      })),
    };
    const event = new DragEvent('drop', { bubbles: true, cancelable: true });
    Object.defineProperty(event, 'dataTransfer', { value: dataTransfer });
    target.dispatchEvent(event);
    dispatching = false;
    return event.defaultPrevented;
  }, tree);
}

async function openDropFolder(page, velad, name) {
  await velad.put(name + '/existing', 'existing', { visibility: 'public' });
  await page.goto(velad.url + '/' + name + '/');
  await velad.signIn(page, await velad.key({ scope: 'rw' }));
}

async function openVirtualDropFolder(page, velad, name) {
  await openDropFolder(page, velad, name);
  const directory = name + '/virtual/';
  const virtual = velad.url + '/_vela/directory?path=' + encodeURIComponent(directory);
  const canonical = velad.url + '/' + directory;
  await page.goto(virtual);
  return { virtual, canonical };
}

test('a virtual directory waits for a folder drop already being read', async ({ page, velad }) => {
  const { virtual, canonical } = await openVirtualDropFolder(page, velad, 'drop-during-refresh');

  const firstStarted = Promise.withResolvers();
  const releaseFirst = Promise.withResolvers();
  await page.route('**/_vela/upload', async route => {
    firstStarted.resolve();
    await releaseFirst.promise;
    await route.continue();
  }, { times: 1 });
  await drop(page.locator('main'), 'first.txt');
  await firstStarted.promise;
  await dropTree(page, [{ name: 'held', hold: true, children: [{ name: 'second.txt' }] }]);
  expect(await page.evaluate(() => typeof window.releaseDropRead)).toBe('function');

  releaseFirst.resolve();
  await expect.poll(async () => (await page.request.get(canonical + 'first.txt')).status()).toBe(200);
  await expect(page.waitForURL(canonical, { timeout: 1000 })).rejects.toThrow(/Timeout/);
  await expect(page).toHaveURL(virtual);

  await page.evaluate(() => window.releaseDropRead());
  await expect(page).toHaveURL(canonical);
  expect(await (await page.request.get(canonical + 'held/second.txt')).text()).toBe('tree content');
});

test('a drop that starts during refresh keeps its empty-folder note visible', async ({ page, velad }) => {
  const { virtual, canonical } = await openVirtualDropFolder(page, velad, 'drop-during-fetch');
  const refreshStarted = Promise.withResolvers();
  const releaseRefresh = Promise.withResolvers();
  await page.route(url => url.href === virtual, async route => {
    refreshStarted.resolve();
    await releaseRefresh.promise;
    await route.continue();
  }, { times: 1 });
  await drop(page.locator('main'), 'first.txt');
  await refreshStarted.promise;

  await dropTree(page, [{ name: 'empty', hold: true, children: [] }]);
  expect(await page.evaluate(() => typeof window.releaseDropRead)).toBe('function');
  releaseRefresh.resolve();
  await expect(page.waitForURL(canonical, { timeout: 1000 })).rejects.toThrow(/Timeout/);

  await page.evaluate(() => window.releaseDropRead());
  await expect(page.locator('.upload')).toContainText('1 empty folders were skipped.');
  await expect(page.locator('.entries')).toContainText('first.txt');
  await expect(page).toHaveURL(virtual);
});

test('drops a sorted folder tree, keeping unreadable files visible and skipping empty folders', async ({ page, velad }) => {
  await openDropFolder(page, velad, 'drop-tree');
  expect(await dropTree(page, [
    { name: 'z-last.txt' },
    { name: 'photos', children: [
      { name: 'unreadable.txt', unreadable: true },
      { name: 'empty', children: [] },
      { name: '.DS_Store' },
      { name: 'desktop.ini' },
      { name: 'Thumbs.db' },
      { name: 'album', count: 250 },
    ] },
  ])).toBe(true);

  const panel = page.locator('.upload');
  const rows = panel.locator(':scope > div');
  await expect(rows).toHaveCount(252);
  await expect(rows.first()).toContainText('photos/album/file-0001.txt');
  await expect(rows.last()).toContainText('z-last.txt');
  const failed = rows.filter({ hasText: 'photos/unreadable.txt' });
  await expect(failed).toContainText('This file could not be read.');
  await expect(failed.locator('button')).toHaveCount(0);
  await expect(panel).toContainText('1 empty folders were skipped.');
  expect(await page.evaluate(() => window.dropTraversal)).toMatchObject({
    entriesRead: [
      { name: 'z-last.txt', synchronous: true },
      { name: 'photos', synchronous: true },
    ],
    batches: { album: 4 },
  });
  await expect(panel.locator('[data-success]')).toHaveCount(251, { timeout: 20000 });
  for (const path of ['photos/album/file-0001.txt', 'photos/album/file-0250.txt', 'z-last.txt']) {
    expect(await (await page.request.get(velad.url + '/drop-tree/' + path)).text()).toBe('tree content');
  }
  for (const path of ['photos/.DS_Store', 'photos/desktop.ini', 'photos/Thumbs.db', 'photos/empty/', 'photos/unreadable.txt']) {
    expect((await page.request.get(velad.url + '/drop-tree/' + path)).status()).toBe(404);
  }
});

test('the server rejects invalid dropped directory names independently', async ({ page, velad }) => {
  await openDropFolder(page, velad, 'drop-invalid');
  await dropTree(page, [
    { name: 'bad\\name', children: [{ name: 'backslash.txt' }] },
    { name: 'bad\u0001name', children: [{ name: 'control.txt' }] },
    { name: 'valid.txt' },
  ]);
  const panel = page.locator('.upload');
  await expect(panel.getByRole('button', { name: 'Retry backslash.txt' })).toBeVisible();
  await expect(panel.getByRole('button', { name: 'Retry control.txt' })).toBeVisible();
  await expect(panel.locator('[data-success]')).toHaveCount(1);
  expect(await (await page.request.get(velad.url + '/drop-invalid/valid.txt')).text()).toBe('tree content');
});

const limitNote = 'This folder is too large to upload here: at most 1000 files and 32 levels at once. Use the vela command line for larger trees.';
let tooDeep = { name: 'deep.txt' };
for (let i = 0; i < 33; i++) tooDeep = { name: 'level-' + i, children: [tooDeep] };

for (const [label, tree] of [
  ['1001 files', [{ name: 'oversized', count: 1001 }]],
  ['33 levels', [tooDeep]],
  ['two folders over the total limit', [{ name: 'first', count: 600 }, { name: 'second', count: 600 }]],
]) {
  test('rejects the entire drop with ' + label, async ({ page, velad }) => {
    await openDropFolder(page, velad, 'drop-limit');
    const uploads = [];
    page.on('request', request => {
      if (request.url().endsWith('/_vela/upload')) uploads.push(request);
    });
    expect(await dropTree(page, tree)).toBe(true);
    await expect(page.locator('.upload')).toContainText(limitNote);
    await expect(page.locator('.upload > div')).toHaveCount(0);
    expect(uploads).toHaveLength(0);
  });
}
