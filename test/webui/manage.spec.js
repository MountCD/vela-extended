import { test, expect } from './helpers.js';

test.use({ env: { VELA_WEB_WRITE: 'on' } });

for (const tag of ['', ' @noscript']) {
  test('Enter moves to the typed directory instead of browsing' + tag, async ({ page, velad }) => {
    await velad.put('source/note', 'note', { visibility: 'public' });
    await velad.put('other/item', 'item', { visibility: 'public' });
    await page.goto(velad.url + '/source/');
    await velad.signIn(page, await velad.key({ scope: 'rw' }));
    await page.goto(velad.url + '/_vela/move?path=source/note');
    await page.getByRole('button', { name: '/', exact: true }).click();
    await expect(page.getByRole('button', { name: 'other', exact: true })).toBeVisible();
    const directory = page.getByLabel('Or enter a directory');
    await directory.fill('typed');
    await directory.press('Enter');
    await expect(page.getByRole('status')).toHaveText('Moved 1 entry.');
    await expect(page.locator('[data-path="typed/note"]')).toBeVisible();
  });

  test('select all checks the current directory' + tag, async ({ page, velad }) => {
    await velad.put('selection/one', 'one', { visibility: 'public' });
    await velad.put('selection/two', 'two', { visibility: 'public' });
    await page.goto(velad.url + '/selection/');
    await velad.signIn(page, await velad.key({ scope: 'rw' }));
    await page.getByRole('link', { name: 'Select', exact: true }).click();
    await page.getByRole('link', { name: 'Select all' }).click({ timeout: 2000 });
    await expect(page.getByRole('checkbox', { checked: true })).toHaveCount(2);
    await page.getByRole('link', { name: 'Cancel' }).click();
    await expect(page.getByRole('checkbox')).toHaveCount(0);
    await expect(page.locator('[data-path="selection/one"]')).toBeVisible();
  });
}

async function openFolder(page, velad, folder) {
  await velad.put(folder + '/note', 'original', { visibility: 'public' });
  await page.goto(velad.url + '/' + folder + '/');
  await velad.signIn(page, await velad.key({ scope: 'rw' }));
}

async function action(page, path, name) {
  await page.locator(`[data-path="${path}"] summary`).click();
  await page.getByRole('link', { name, exact: true }).click();
}

test('create nested folders and upload @noscript', async ({ page, velad }) => {
  await openFolder(page, velad, 'create');
  await expect(page.locator('.entry[data-path="create/note"]')).toBeVisible();
  await expect(page.locator('.entry[draggable]')).toHaveCount(0);
  await expect(page.locator('.upload')).toHaveCount(0);
  for (const name of ['outer', 'inner']) {
    await page.getByRole('link', { name: 'New directory' }).click();
    await page.getByLabel('Name', { exact: true }).fill(name);
    await page.getByRole('button', { name: 'Create directory' }).click();
  }
  await page.getByRole('link', { name: 'Upload' }).click();
  await page.getByLabel('Files').setInputFiles({ name: 'file.txt', mimeType: 'text/plain', buffer: Buffer.from('text') });
  await page.getByRole('button', { name: 'Upload' }).click();
  await expect(page.locator('[data-path="create/outer/inner/file.txt"]')).toBeVisible();
});

test('rename a file @noscript', async ({ page, velad }) => {
  await openFolder(page, velad, 'rename');
  await action(page, 'rename/note', 'Rename');
  await page.getByLabel('Name', { exact: true }).fill('new');
  await page.getByRole('button', { name: 'Rename' }).click();
  await expect(page.locator('[data-path="rename/new"]')).toBeVisible();
});

test('move using the picker @noscript', async ({ page, velad }) => {
  await openFolder(page, velad, 'picker');
  await velad.put('picker/target/file', 'text', { visibility: 'public' });
  await action(page, 'picker/note', 'Move');
  await page.getByRole('button', { name: 'target', exact: true }).click();
  await page.getByRole('button', { name: 'Move here', exact: true }).click();
  await expect(page.locator('[data-path="picker/target/note"]')).toBeVisible();
});

test('edit metadata @noscript', async ({ page, velad }) => {
  await openFolder(page, velad, 'metadata');
  await action(page, 'metadata/note', 'Edit metadata');
  await page.getByLabel('Title').fill('Updated title');
  await page.getByRole('button', { name: 'Edit metadata' }).click();
  await expect(page.getByText('Updated title')).toBeVisible();
});

test('change directory visibility @noscript', async ({ page, velad }) => {
  await openFolder(page, velad, 'visibility');
  await page.getByRole('link', { name: 'Files', exact: true }).click();
  await action(page, 'visibility/', 'Change visibility');
  await page.getByRole('radio', { name: /Private/ }).check();
  await page.getByRole('button', { name: 'Change visibility' }).click();
  await expect(page.getByRole('status')).toHaveText('Changes saved.');
  expect((await page.request.get(velad.url + '/visibility/note', { headers: { Cookie: '' } })).status()).toBe(404);
});

async function trashAll(page, velad, folder) {
  await openFolder(page, velad, folder);
  await velad.put(folder + '/second', 'text', { visibility: 'public' });
  await page.reload();
  await page.getByRole('link', { name: 'Select', exact: true }).click();
  await page.getByRole('link', { name: 'Select all' }).click();
  await page.locator('button[value="trash"]').click();
  await expect(page.getByRole('status')).toContainText('Moved to trash.');
  await expect(page.locator('[data-path]')).toHaveCount(0);
}

test('trash the selection @noscript', async ({ page, velad }) => {
  await trashAll(page, velad, 'deleted');
  await page.getByRole('link', { name: 'Trash', exact: true }).click();
  await expect(page.getByRole('row').filter({ hasText: '/deleted/' })).toContainText('2 selected entries');
});

test('undo a group @noscript', async ({ page, velad }) => {
  await trashAll(page, velad, 'undo');
  await page.getByRole('button', { name: 'Undo' }).click();
  await expect(page.getByRole('status')).toHaveText('Restored 2 files.');
  await expect(page.locator('[data-path]')).toHaveCount(2);
});

async function restore(page, velad, folder) {
  await trashAll(page, velad, folder);
  await page.getByRole('link', { name: 'Trash', exact: true }).click();
  await page.getByRole('row').filter({ hasText: '/' + folder + '/' }).getByRole('link', { name: 'Restore' }).click();
  return page.getByLabel('Restore to');
}

test('restore elsewhere @noscript', async ({ page, velad }) => {
  const directory = await restore(page, velad, 'restore');
  await directory.fill('elsewhere');
  await page.getByRole('button', { name: 'Restore' }).click();
  await expect(page.locator('[data-path="elsewhere/note"]')).toBeVisible();
});

test('correct a retained destination after a conflict @noscript', async ({ page, velad }) => {
  const directory = await restore(page, velad, 'conflict');
  await velad.put('occupied/note', 'text', { visibility: 'public' });
  await directory.fill('occupied');
  await page.getByRole('button', { name: 'Restore' }).click();
  await expect(page.getByRole('alert')).toContainText('Something already exists at occupied/note. Choose another directory.');
  await expect(directory).toHaveValue('occupied');
  await directory.fill('corrected');
  await page.getByRole('button', { name: 'Restore' }).click();
  await expect(page.locator('[data-path="corrected/note"]')).toBeVisible();
});
