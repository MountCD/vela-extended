import { test, expect } from './helpers.js';

test.use({ env: { VELA_WEB_WRITE: 'on' } });

for (const tag of ['', ' @noscript']) {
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
