import { test, expect } from './helpers.js';

test.use({ env: { VELA_WEB_WRITE: 'on' } });

for (const tag of ['', ' @noscript']) {
  test('selection controls' + tag, async ({ page, velad }) => {
    for (const name of ['one', 'two', 'three']) {
      await velad.put('selection/' + name, name, { visibility: 'public' });
    }
    await page.goto(velad.url + '/selection/');
    await velad.signIn(page, await velad.key({ scope: 'rw' }));
    await page.getByRole('link', { name: 'Select', exact: true }).click();
    const bar = page.locator('.selection');
    const count = bar.getByRole('status');
    const buttons = bar.getByRole('button');
    const boxes = page.getByRole('checkbox');
    if (tag) {
      await expect(buttons.first()).toBeEnabled();
    } else {
      await expect(count).toHaveText('0 selected');
      await expect(bar.locator('button:enabled')).toHaveCount(0);
      await boxes.first().check();
      await expect(count).toHaveText('1 selected');
      await expect(bar.locator('button:disabled')).toHaveCount(0);
      await boxes.first().uncheck();
      await expect(buttons.first()).toBeDisabled();
    }
    const url = page.url();
    await page.getByRole('link', { name: 'Select all' }).click();
    await expect(page.getByRole('checkbox', { checked: true })).toHaveCount(3);
    if (tag) {
      await expect(page).toHaveURL(/all=1/);
    } else {
      await expect(page).toHaveURL(url);
      await expect(count).toHaveText('3 selected');
      await page.evaluate(() => {
        const list = document.querySelector('.entries');
        list.replaceWith(list.cloneNode(true));
        document.dispatchEvent(new CustomEvent('vela:list'));
      });
      await boxes.first().uncheck();
      await expect(count).toHaveText('2 selected');
    }
  });
}
