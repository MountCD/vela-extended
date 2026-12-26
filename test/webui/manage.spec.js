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
