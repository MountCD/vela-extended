import { test, expect } from './helpers.js';

test.use({ env: { VELA_WEB_WRITE: 'on' } });

async function drop(target, name) {
  return target.evaluate((element, filename) => {
    const dataTransfer = new DataTransfer();
    dataTransfer.items.add(new File(['dropped content'], filename, { type: 'text/plain' }));
    const options = { dataTransfer, bubbles: true, cancelable: true };
    const over = new DragEvent('dragover', options);
    element.dispatchEvent(over);
    const highlighted = Array.from(document.querySelectorAll('.drop-target'), node =>
      node.getAttribute('data-drop') ?? node.className);
    const dropped = new DragEvent('drop', options);
    element.dispatchEvent(dropped);
    return { highlighted, prevented: over.defaultPrevented && dropped.defaultPrevented };
  }, name);
}

test('drops files on the list, directory row, parent, breadcrumb and virtual directory', async ({ page, velad }) => {
  const directory = 'drop-files';
  await velad.put(directory + '/child/deeper/existing', 'existing', { visibility: 'public' });
  await page.goto(velad.url + '/' + directory + '/');
  await velad.signIn(page, await velad.key({ scope: 'rw' }));

  async function verifyDrop(target, name, destination, highlight) {
    expect(await drop(target, name)).toEqual({ highlighted: [highlight], prevented: true });
    await expect(page.locator('.drop-target')).toHaveCount(0);
    const path = destination + name;
    await expect.poll(async () => (await page.request.get(velad.url + '/' + path)).text()).toBe('dropped content');
  }

  await verifyDrop(page.locator('.entries'), 'list.txt', directory + '/', 'entries drop-target');
  await verifyDrop(page.locator('.dir[data-drop] a').first(), 'row.txt', directory + '/child/', directory + '/child/');
  await page.goto(velad.url + '/' + directory + '/child/deeper/');
  await verifyDrop(page.locator('.parent a'), 'parent.txt', directory + '/child/', directory + '/child/');
  await verifyDrop(page.locator('.crumbs [data-drop="' + directory + '/"]'), 'crumb.txt', directory + '/', directory + '/');

  const virtual = directory + '/empty/';
  await page.goto(velad.url + '/_vela/directory?path=' + encodeURIComponent(virtual));
  await verifyDrop(page.locator('main'), 'first.txt', virtual, 'entries drop-target');
  await expect(page).toHaveURL(velad.url + '/' + virtual);
});

test('drops on the site header suppress browser navigation without uploading', async ({ page, velad }) => {
  await velad.put('drop-header/existing', 'existing', { visibility: 'public' });
  const url = velad.url + '/drop-header/';
  await page.goto(url);
  await velad.signIn(page, await velad.key({ scope: 'rw' }));
  const uploads = [];
  page.on('request', request => {
    if (request.url().endsWith('/_vela/upload')) uploads.push(request);
  });
  expect(await drop(page.locator('header.site'), 'outside.txt')).toEqual({
    highlighted: [], prevented: true,
  });
  await expect(page).toHaveURL(url);
  await expect(page.locator('.upload')).toHaveCount(0);
  expect(uploads).toHaveLength(0);
});
