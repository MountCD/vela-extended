import { test, expect } from './helpers.js';

test('new account can sign in and finish setup @noscript', async ({ auth, page }) => {
  const temporary = await auth.create('alice');
  await page.goto(auth.url + '/login');
  await page.getByLabel('Username', { exact: true }).fill('alice');
  await page.getByLabel('Password', { exact: true }).fill(temporary);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).toHaveURL(auth.url + '/setup');
  await expect(page.getByLabel('Username')).toHaveValue('alice');
  await page.getByLabel('New password', { exact: true }).fill('a new password for testing');
  await page.getByLabel('Confirm password', { exact: true }).fill('a new password for testing');
  await page.getByRole('button', { name: 'Continue' }).click();
  await expect(page).toHaveURL(auth.url + '/account');
  await expect(page.getByRole('heading', { name: 'Account' })).toBeVisible();
  await expect(page.getByText('alice', { exact: true })).toBeVisible();
});
