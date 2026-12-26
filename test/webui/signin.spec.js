import { test, expect } from './helpers.js';

for (const tag of ['', ' @noscript']) {
  test('private file appears only during a session' + tag, async ({ page, velad }) => {
    await velad.put('private.txt', 'hidden', { visibility: 'private' });
    const file = page.getByRole('link', { name: 'private.txt' });
    await page.goto(velad.url);
    await expect(file).toHaveCount(0);

    await velad.signIn(page, await velad.key({ scope: 'ro' }));
    await expect(file).toBeVisible();
    await expect(file.locator('..').locator('.flag-private')).toBeVisible();

    await page.getByRole('button', { name: 'sign out' }).click();
    await expect(page.getByRole('link', { name: 'sign in' })).toBeVisible();
    await expect(file).toHaveCount(0);
  });
}
