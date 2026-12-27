import { test, expect } from './helpers.js';

test.use({ env: { VELA_WEB_WRITE: 'on' } });

test('dragging a file moves it into the destination directory', async ({ page, velad }) => {
  await velad.put('drag/source', 'source', { visibility: 'public' });
  await velad.put('drag/target/child', 'child', { visibility: 'public' });
  await page.goto(velad.url + '/drag/');
  await velad.signIn(page, await velad.key({ scope: 'rw' }));
  const source = page.locator('[data-path="drag/source"]');
  const target = page.locator('[data-path="drag/target/"]');
  await expect(source).toHaveAttribute('draggable', 'true');
  await source.dragTo(target);
  await expect(page).toHaveURL(/\/drag\/target\//);
  await expect(page.locator('[data-path="drag/target/source"]')).toBeVisible();
});

const row = (page, path) => page.locator(`[data-path="${path}"]`);

async function openDragFolder(page, velad, directory, files) {
  for (const file of files) await velad.put(directory + file, file, { visibility: 'public' });
  await page.goto(velad.url + '/' + directory);
  await velad.signIn(page, await velad.key({ scope: 'rw' }));
}

for (const checked of [true, false]) {
  test(`dragging an ${checked ? 'already checked' : 'unchecked'} entry moves ${checked ? 'the selection' : 'only itself'}`,
    async ({ page, velad }) => {
      const prefix = 'drag-selection/';
      await openDragFolder(page, velad, prefix, ['one', 'two', 'three', 'target/child']);
      await page.getByRole('link', { name: 'Select', exact: true }).click();
      for (const name of ['one', 'two']) await row(page, prefix + name).getByRole('checkbox').check();
      const moved = checked ? ['one', 'two'] : ['three'];
      const untouched = checked ? ['three'] : ['one', 'two'];

      const submitted = page.waitForRequest(request =>
        request.method() === 'POST' && new URL(request.url()).pathname === '/_vela/move', { timeout: 5000 });
      // Drag the row padding, outside the name link and selection checkbox.
      await row(page, prefix + moved[0]).dragTo(row(page, prefix + 'target/'), {
        sourcePosition: { x: 6, y: 6 },
      });
      const fields = new URLSearchParams((await submitted).postData());
      expect(fields.getAll('selected')).toEqual(moved.map(name => prefix + name));
      expect(fields.get('at')).toBe(prefix + 'target/');
      expect(fields.get('directory')).toBe(prefix + 'target/');
      expect(fields.get('go')).toBe('1');
      expect(fields.get('csrf')).toBeTruthy();
      for (const name of moved) await expect(row(page, prefix + 'target/' + name)).toBeVisible();
      for (const name of untouched) {
        expect((await page.request.get(velad.url + '/' + prefix + name)).status()).toBe(200);
      }
    });
}

test('moves a file to its parent and then to an ancestor breadcrumb', async ({ page, velad }) => {
  await openDragFolder(page, velad, 'drag-ancestors/a/b/c/', ['source']);
  await row(page, 'drag-ancestors/a/b/c/source').dragTo(page.locator('.entry.parent a'));
  await expect(row(page, 'drag-ancestors/a/b/source')).toBeVisible();
  const crumb = page.locator('.crumbs [data-drop="drag-ancestors/"]');
  await row(page, 'drag-ancestors/a/b/source').dragTo(crumb);
  await expect(page).toHaveURL(/\/drag-ancestors\//);
  await expect(row(page, 'drag-ancestors/source')).toBeVisible();
});

test('refuses dropping a directory on itself, its child or the current directory', async ({ page, velad }) => {
  await openDragFolder(page, velad, 'drag-invalid/', ['a/b/child']);
  const result = await row(page, 'drag-invalid/a/').evaluate(source => {
    const transfer = new DataTransfer();
    const event = type => new DragEvent(type, { dataTransfer: transfer, bubbles: true, cancelable: true });
    const child = document.createElement('div');
    child.dataset.drop = 'drag-invalid/a/b/';
    source.after(child);
    const current = document.querySelector('.crumbs [data-drop="drag-invalid/"]');
    const accepted = [source, child, current].map(target => {
      source.dispatchEvent(event('dragstart'));
      const over = event('dragover');
      target.dispatchEvent(over);
      const highlighted = target.classList.contains('drop-target');
      target.dispatchEvent(event('drop'));
      const submitted = document.querySelector('main > form[hidden][action="/_vela/move"]');
      return over.defaultPrevented || highlighted || Boolean(submitted);
    });
    source.dispatchEvent(event('dragend'));
    return { accepted, types: transfer.types };
  });
  expect(result.types).toContain('application/x-vela-move');
  expect(result.accepted).toEqual([false, false, false]);
  await expect(row(page, 'drag-invalid/a/')).toBeVisible();
});

test('ignores a move started in another window', async ({ page, velad }) => {
  const prefix = 'drag-window/';
  await openDragFolder(page, velad, prefix, ['source', 'target/child']);
  const other = await page.context().newPage();
  await other.goto(page.url());
  const source = row(other, prefix + 'source');
  await expect(source).toHaveAttribute('draggable', 'true');
  const payload = await source.evaluate(element => {
    const transfer = new DataTransfer();
    element.dispatchEvent(new DragEvent('dragstart', { dataTransfer: transfer, bubbles: true }));
    return transfer.types.map(type => [type, transfer.getData(type)]);
  });
  expect(payload.map(([type]) => type)).toContain('application/x-vela-move');
  const accepted = await row(page, prefix + 'target/').evaluate((target, data) => {
    const dataTransfer = new DataTransfer();
    for (const [type, value] of data) dataTransfer.setData(type, value);
    return ['dragover', 'drop'].map(type => {
      const event = new DragEvent(type, { dataTransfer, bubbles: true, cancelable: true });
      target.dispatchEvent(event);
      return event.defaultPrevented;
    });
  }, payload);
  expect(accepted).toEqual([false, false]);
  await expect(row(page, prefix + 'source')).toBeVisible();
});

test('leaves text and link drags alone', async ({ page, velad }) => {
  const prefix = 'drag-text/';
  await openDragFolder(page, velad, prefix, ['source', 'target/child']);
  const result = await row(page, prefix + 'source').evaluate(element => {
    const target = document.querySelector('[data-path="drag-text/target/"]');
    return ['.meta', 'a'].map((selector, index) => {
      const dataTransfer = new DataTransfer();
      dataTransfer.setData(index ? 'text/uri-list' : 'text/plain', 'source');
      element.querySelector(selector).dispatchEvent(new DragEvent('dragstart', { dataTransfer, bubbles: true }));
      const over = new DragEvent('dragover', { dataTransfer, bubbles: true, cancelable: true });
      target.dispatchEvent(over);
      return { move: dataTransfer.types.includes('application/x-vela-move'), accepted: over.defaultPrevented };
    });
  });
  expect(result).toEqual([{ move: false, accepted: false }, { move: false, accepted: false }]);
});

test('shows the ordinary move form on a conflict', async ({ page, velad }) => {
  const prefix = 'drag-conflict/';
  await openDragFolder(page, velad, prefix, ['source', 'target/source']);
  await row(page, prefix + 'source').dragTo(row(page, prefix + 'target/'));
  await expect(page).toHaveURL(/\/_vela\/move$/);
  await expect(page.getByRole('alert')).toContainText('Something already exists at drag-conflict/target/source.');
  await expect(page.getByRole('button', { name: 'Move here', exact: true })).toBeVisible();
  expect(await (await page.request.get(velad.url + '/' + prefix + 'source')).text()).toBe('source');
  expect(await (await page.request.get(velad.url + '/' + prefix + 'target/source')).text()).toBe('target/source');
});

test('uploaded entries become draggable after a list refresh', async ({ page, velad }) => {
  const prefix = 'drag-refresh/';
  await openDragFolder(page, velad, prefix, ['target/child']);
  await page.locator('main').evaluate(element => {
    const dataTransfer = new DataTransfer();
    dataTransfer.items.add(new File(['new file'], 'new.txt'));
    element.dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer }));
  });
  const file = row(page, prefix + 'new.txt');
  await expect(file).toHaveAttribute('draggable', 'true');
  await file.dragTo(row(page, prefix + 'target/'));
  await expect(row(page, prefix + 'target/new.txt')).toBeVisible();
});
