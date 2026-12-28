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

test('manage an account and sign out @noscript', async ({ auth, page }) => {
  const temporary = await auth.create('alice');
  const initial = 'a permanent example password';
  const replacement = 'another permanent example password';
  await page.goto(auth.url + '/login');
  await page.getByLabel('Username', { exact: true }).fill('alice');
  await page.getByLabel('Password', { exact: true }).fill(temporary);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await page.getByLabel('New password', { exact: true }).fill(initial);
  await page.getByLabel('Confirm password', { exact: true }).fill(initial);
  await page.getByRole('button', { name: 'Continue' }).click();

  await page.getByRole('link', { name: 'Change username' }).click();
  await page.getByLabel('Username', { exact: true }).fill('alice-renamed');
  await page.getByLabel('Current password', { exact: true }).fill(initial);
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByRole('status')).toHaveText('Username changed.');
  await expect(page.getByText('alice-renamed', { exact: true })).toBeVisible();

  await page.getByRole('link', { name: 'Change password' }).click();
  await page.getByLabel('Current password', { exact: true }).fill(initial);
  await page.getByLabel('New password', { exact: true }).fill(replacement);
  await page.getByLabel('Confirm password', { exact: true }).fill(replacement);
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByRole('status')).toHaveText('Password changed. Other sessions were signed out.');
  await page.getByRole('link', { name: 'Sign out', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Sign out of Vela?' })).toBeVisible();
  await page.getByRole('button', { name: 'Sign out', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'You are signed out.' })).toBeVisible();
  await page.goto(auth.url + '/account');
  await expect(page).toHaveURL(auth.url + '/login');
});
