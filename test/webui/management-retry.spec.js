import { test, expect } from './helpers.js';

test.use({ env: { VELA_WEB_WRITE: 'on' } });

async function openForm(page, velad, folder, action, prefix) {
  await velad.put(folder + '/note', 'original', { visibility: 'public' });
  await page.goto(velad.url + '/' + folder + '/');
  await velad.signIn(page, await velad.key({ scope: 'rw', prefix }));
  const response = await page.goto(velad.url + '/_vela/' + action + '?path=' + folder + '/');
  expect(response.status()).toBe(200);
}

test('reject stale directory visibility after an overwrite @noscript', async ({ page, velad }) => {
  await openForm(page, velad, 'stale', 'visibility');
  await velad.put('stale/note', 'replacement', { visibility: 'private' });
  await page.getByRole('radio', { name: /Public:/ }).check();
  await page.locator('button.button-primary').click();
  await expect(page.getByRole('alert')).toContainText('changed since you opened');
  await expect(page.getByRole('radio', { name: /Private:/ })).toBeChecked();
  const anonymous = await page.request.get(velad.url + '/stale/note', { headers: { Cookie: '' } });
  expect(anonymous.status()).toBe(404);
});

test('change visibility at the key prefix @noscript', async ({ page, velad }) => {
  await openForm(page, velad, 'scoped', 'visibility', 'scoped/');
  await page.getByRole('radio', { name: /Private:/ }).check();
  await page.locator('button.button-primary').click();
  await expect(page.getByRole('status')).toHaveText('Changes saved.');
  expect(new URL(page.url()).pathname).toBe('/scoped/');
});

test('retain directory settings through validation and save @noscript', async ({ page, velad }) => {
  await openForm(page, velad, 'settings', 'directory/edit', 'settings/');
  const form = page.url();
  const hidden = page.getByLabel('Hide from the parent listing');
  const description = page.getByLabel('Description');
  const submit = page.locator('button.button-primary');
  await hidden.check();
  await description.fill('\nfirst\nsecond');
  await page.getByLabel('Title', { exact: true }).fill('x'.repeat(257));
  await submit.click();
  await expect(page.locator('#title')).toHaveAttribute('aria-invalid', 'true');
  await expect.soft(hidden).toBeChecked();
  await expect(description).toHaveValue('\nfirst\nsecond');
  await page.locator('#title').fill('Notes');
  await submit.click();
  await expect(page.getByRole('status')).toHaveText('Changes saved.');
  await page.goto(form);
  await expect.soft(hidden).toBeChecked();
  await expect(description).toHaveValue('\nfirst\nsecond');
});
