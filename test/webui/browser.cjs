// Test-only browser driver. The server runs with a fresh data directory.
const { chromium } = require('playwright')
const { spawn, execFileSync } = require('node:child_process')
const { mkdtempSync, rmSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { join } = require('node:path')
const { createServer } = require('node:net')
const { once } = require('node:events')
const assert = require('node:assert/strict')

async function main() {
  const listener = createServer().listen(0, '127.0.0.1')
  await once(listener, 'listening')
  const address = '127.0.0.1:' + listener.address().port
  listener.close()
  const url = 'http://' + address
  const data = mkdtempSync(join(tmpdir(), 'vela-browser-'))
  const env = {
    PATH: process.env.PATH,
    VELA_DATA_DIR: data,
    VELA_PUBLIC_URL: url,
    VELA_LISTEN: address,
    VELA_WEB_AUTH: 'on',
    VELA_WEB_INSECURE_COOKIE: 'on',
    VELA_WEB_WRITE: 'on',
  }
  let server, browser
  try {
    const key = execFileSync('./bin/velad', ['key', 'create', '--name', 'browser', '--scope', 'rw'], { env, encoding: 'utf8' }).trim()
    server = spawn('./bin/velad', ['serve'], { env, stdio: 'ignore' })
    for (let attempt = 0; attempt < 100; attempt++) {
      if (server.exitCode !== null) throw new Error('velad exited during startup')
      if (await fetch(url + '/healthz').then(r => r.ok, () => false)) break
      await new Promise(resolve => setTimeout(resolve, 100))
    }
    browser = await chromium.launch()
    for (const [width, javaScriptEnabled] of [[320, false], [640, true], [1200, true]]) {
      const page = await browser.newPage({ viewport: { width, height: 800 }, javaScriptEnabled, colorScheme: width === 640 ? 'dark' : 'light' })
      page.setDefaultTimeout(5000)
      await page.goto(url)
      assert.equal(await page.locator('script').count(), 0)
      await page.getByText('sign in', { exact: true }).click()
      await page.locator('input[name=key]').fill(key)
      await page.locator('.login button').click()
      await page.getByText('New directory', { exact: true }).click()
      await page.locator('input[name=name]').fill('browser-' + width)
      await page.locator('.form button').click()
      await page.getByText('Upload', { exact: true }).click()
      await page.locator('input[type=file]').setInputFiles({ name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('example') })
      await page.locator('.form button').click()
      await page.getByText('notes.txt', { exact: true }).waitFor()
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
      if (javaScriptEnabled) {
        const transfer = await page.evaluateHandle(() => {
          const data = new DataTransfer()
          data.items.add(new File(['test'], 'drop.txt', { type: 'text/plain' }))
          return data
        })
        await page.locator('.entries').dispatchEvent('drop', { dataTransfer: transfer })
        await page.getByText('drop.txt', { exact: true }).waitFor()
        await page.locator('.entry.file').first().dragTo(page.locator('.entry.parent'))
      }
      await page.close()
    }
  } finally {
    await browser?.close()
    if (server && server.exitCode === null) {
      const exited = once(server, 'exit')
      server.kill()
      await exited
    }
    rmSync(data, { recursive: true, force: true })
  }
}

main().catch(error => {
  console.error(error.message)
  process.exitCode = 1
})
