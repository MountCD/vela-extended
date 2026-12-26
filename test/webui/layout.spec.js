import AxeBuilder from '@axe-core/playwright';
import { test, expect } from './helpers.js';

test.use({ env: { VELA_WEB_WRITE: 'on', VELA_MAX_UPLOAD: '1024' } });

async function setup(page, velad, folder) {
  for (const name of ['note', 'a'.repeat(255), 'مرحبا', '🌍']) {
    await velad.put(folder + '/' + name, 'data', { visibility: 'public' });
  }
  await page.goto(velad.url + '/' + folder + '/');
  await velad.signIn(page, await velad.key({ scope: 'rw' }));
}

async function check(page) {
  const label = page.url();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), label).toBe(true);
  expect(await page.locator('h1').count(), label).toBeLessThanOrEqual(1);
  expect(await page.locator('button.button-primary').count(), label).toBeLessThanOrEqual(1);
  const results = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22a', 'wcag22aa'])
    .analyze();
  expect(results.violations.map(v => [v.id, v.nodes.map(n => n.target)]), label).toEqual([]);
}

for (const width of [320, 640, 1280]) {
  for (const colorScheme of ['light', 'dark']) {
    test(`management pages at ${width} in ${colorScheme}`, async ({ page, velad }) => {
      test.setTimeout(90000);
      const folder = colorScheme + width;
      await page.setViewportSize({ width, height: 800 });
      await page.emulateMedia({ colorScheme });
      await setup(page, velad, folder);
      await check(page);
      await page.getByRole('link', { name: 'Select', exact: true }).click();
      await check(page);
      const route = name => page.goto(velad.url + '/_vela/' + name);
      await route('directory?path=' + folder + '/empty/');
      await check(page);
      const path = folder + '/note';
      for (const [action, field, value] of [
        ['directory/new?directory=' + folder + '/', 'name', '../bad'],
        ['rename?path=' + path, 'name', '../bad'],
        ['metadata?path=' + path, 'tags', Array.from({ length: 33 }, (_, i) => 'tag' + i).join(',')],
        ['directory/edit?path=' + folder + '/', 'title', 'x'.repeat(1024)],
        ['move?path=' + path, 'directory', '../bad'],
      ]) {
        await route(action);
        if (field === 'directory') await check(page);
        await page.locator('#' + field).fill(value);
        await page.locator('button.button-primary').click();
        await expect(page.locator('.notice-error, [aria-invalid=true]').first()).toBeVisible();
        await check(page);
      }
      await page.goto(velad.url + '/' + folder + '/?select=1&all=1');
      await page.locator('button[value="metadata"]').click();
      await page.locator('button.button-primary').click();
      await expect(page.getByRole('alert')).toContainText('Choose at least one change.');
      await check(page);
      await route('visibility?path=' + path);
      await check(page);
      await velad.put(path, 'new data', { visibility: 'public' });
      await page.locator('button.button-primary').click();
      await expect(page.getByRole('alert')).toContainText('This entry changed');
      await check(page);
      await route('upload?directory=' + folder + '/');
      await page.getByLabel('Files').setInputFiles({ name: 'large', mimeType: 'text/plain', buffer: Buffer.alloc(2048) });
      await page.locator('button.button-primary').click();
      await expect(page.getByRole('table')).toBeVisible();
      await check(page);
      await page.goto(velad.url + '/' + folder + '/');
      await page.locator(`[data-path="${path}"] summary`).click();
      await page.getByRole('button', { name: 'Move to trash' }).click();
      await page.getByRole('link', { name: 'Trash', exact: true }).click();
      await check(page);
      await page.getByRole('row').filter({ hasText: '/' + folder + '/' }).getByRole('link', { name: 'Restore' }).click();
      await page.getByLabel('Restore to').fill('../bad');
      await page.locator('button.button-primary').click();
      await check(page);
    });
  }
}

test('keyboard reaches every file action and submits rename', async ({ page, velad }) => {
  await setup(page, velad, 'keyboard');
  const menu = page.locator('[data-path="keyboard/note"] details');
  await menu.locator('summary').focus();
  await page.keyboard.press('Enter');
  for (const name of ['Download', 'Rename', 'Move', 'Edit metadata', 'Change visibility', 'Move to trash']) {
    await page.keyboard.press('Tab');
    await expect(menu.locator(':focus')).toHaveText(name);
  }
  for (let i = 0; i < 4; i++) await page.keyboard.press('Shift+Tab');
  await page.keyboard.press('Enter');
  await page.getByLabel('Name', { exact: true }).fill('renamed');
  await page.keyboard.press('Enter');
  await expect(page.locator('[data-path="keyboard/renamed"]')).toBeVisible();
});
