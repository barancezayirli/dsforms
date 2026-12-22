import { createServer, type ServerResponse } from 'node:http';
import type { AddressInfo } from 'node:net';
import type { Page } from '@playwright/test';
import { expect, test as base } from '../test.ts';

// Pages with one thing wrong each, or nothing. watch.spec.ts runs these and reads which failed, and with what words.
// None of them asks for an error check.

const page = (head: string, body = '') =>
  `<!doctype html><html lang="en"><head><title>t</title><link rel="icon" href="data:,">${head}</head><body>${body}</body></html>`;

const pages: Record<string, [status: number, html: string]> = {
  '/fine': [200, page('<link rel="stylesheet" href="/here.css">')],
  '/script-throws': [200, page('<script>throw new Error("the menu is gone")</script>')],
  '/promise-rejects': [200, page('<script>Promise.reject(new Error("nobody caught this"))</script>')],
  '/console-error': [200, page('<script>console.error("the list is empty by mistake")</script>')],
  '/console-warning': [200, page('<script>console.warn("only a word of advice")</script>')],
  '/no-style': [200, page('<link rel="stylesheet" href="/gone.css">')],
  '/no-script': [200, page('<script src="/gone.js"></script>')],
  '/no-picture': [200, page('', '<img alt="" src="/gone.png">')],
  '/no-font': [200, page('<style>@font-face{font-family:Gone;src:url(/gone.woff2)} body{font-family:Gone}</style>', 'words')],
  '/broken-line': [200, page('', '<img alt="" src="/cut.png">')],
  '/no-frame': [200, page('', '<iframe title="f" src="/gone-frame"></iframe>')],
  '/slow': [200, page('', '<p>here</p><img alt="" src="/never.png">')],
  '/not-found': [404, page('<link rel="stylesheet" href="/here.css">')],
  '/server-error': [500, page('<link rel="stylesheet" href="/here.css">')],
  '/not-found-no-style': [404, page('<link rel="stylesheet" href="/gone.css">')],
};

const test = base.extend<object, { site: { url: string; asked(path: string): Promise<void> } }>({
  site: [async ({}, use) => {
    const waiting = new Map<string, () => void>();
    const seen = new Set<string>();
    const open: ServerResponse[] = [];
    const server = createServer((req, res) => {
      const path = req.url!;
      seen.add(path);
      waiting.get(path)?.();
      if (path === '/here.css') return void res.writeHead(200, { 'content-type': 'text/css' }).end('body{margin:0}');
      if (path === '/cut.png') return void res.destroy();
      if (path === '/never.png') return void open.push(res);
      const [status, html] = pages[path] ?? [404, 'nothing here'];
      res.writeHead(status, { 'content-type': 'text/html' }).end(html);
    });
    await new Promise<void>((ready) => server.listen(0, '127.0.0.1', ready));
    await use({
      url: `http://127.0.0.1:${(server.address() as AddressInfo).port}`,
      asked: (path) => new Promise((done) => (seen.has(path) ? done() : waiting.set(path, done))),
    });
    server.closeAllConnections();
    await new Promise((done) => server.close(done));
  }, { scope: 'worker' }],
  baseURL: async ({ site }, use) => use(site.url),
});

for (const path of Object.keys(pages).filter((p) => !['/slow', '/no-font'].includes(p))) {
  test(`opens ${path}`, async ({ page }) => {
    await page.goto(path);
  });
}

test('opens /no-font', async ({ page }) => {
  await page.goto('/no-font');
  await page.evaluate(() => document.fonts.ready.then(() => undefined));
});

test('moves on from /slow', async ({ page, site }) => {
  await page.goto('/slow', { waitUntil: 'commit' });
  await site.asked('/never.png');
  await page.goto('/fine');
});

test('opens /script-throws in a second tab', async ({ page, context }) => {
  await page.goto('/fine');
  await (await context.newPage()).goto('/script-throws');
});

test('opens /script-throws as a second person', async ({ browser, site }) => {
  const other = await browser.newContext();
  await (await other.newPage()).goto(`${site.url}/script-throws`);
  await other.close();
});

test('opens /console-error, then a fine page', async ({ page }) => {
  await page.goto('/console-error');
  await page.goto('/fine');
});

test('opens /no-style and fails by itself too', async ({ page }) => {
  await page.goto('/no-style');
  expect('the title').toBe('another title');
});

test.describe('with a page opened before the tests', () => {
  let shared: Page;
  test.beforeAll(async ({ browser, site }) => {
    shared = await browser.newPage();
    await shared.goto(`${site.url}/fine`);
  });
  test.afterAll(() => shared.close());

  test('opens /script-throws in a page the tests share', async ({ site }) => {
    await shared.goto(`${site.url}/script-throws`);
  });
});
