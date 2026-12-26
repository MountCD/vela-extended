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
