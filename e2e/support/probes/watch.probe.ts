import { createServer, type ServerResponse } from 'node:http';
import type { AddressInfo } from 'node:net';
import type { Page } from '@playwright/test';
import { seed } from '../seed.ts';
import { signIn } from '../signin.ts';
import { expect, inOwnApp, test as base } from '../test.ts';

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
  '/piece': [200, page('<script>fetch("/server-error", { headers: { "x-fragment": "1" } }).then(() => { document.title = "asked"; })</script>')],
  '/slow': [200, page('', '<p>here</p><img alt="" src="/never.png">')],
  '/form': [200, page('', '<form method="post" action="/server-error"><button>Save</button></form>')],
  '/form-slow': [200, page('', '<form method="post" action="/held"><button>Save</button></form>')],
  '/not-found': [404, page('<link rel="stylesheet" href="/here.css">')],
  '/server-error': [500, page('<link rel="stylesheet" href="/here.css">')],
  '/not-found-no-style': [404, page('<link rel="stylesheet" href="/gone.css">')],
};

interface Site { url: string; asked(path: string): Promise<void> }

const test = base.extend<object, { site: Site; visitor: Page }>({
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
      if (path === '/never.png' || path === '/held') return void open.push(res);
      if (path === '/signed-out') return void res.writeHead(302, { location: '/admin/login' }).end();
      if (path === '/admin/login') return void res.writeHead(200, { 'content-type': 'text/html' }).end(page('', 'Sign in'));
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
  visitor: [async ({ browser }, use) => {
    const context = await browser.newContext();
    await use(await context.newPage());
    await context.close();
  }, { scope: 'worker' }],
  baseURL: async ({ site }, use) => use(site.url),
});

for (const path of Object.keys(pages).filter((p) => !['/slow', '/piece', '/no-font', '/form', '/form-slow', '/not-found-no-style'].includes(p))) {
  test(`opens ${path}`, async ({ page }) => {
    await page.goto(path);
  });
}

test('opens /no-font', async ({ page }) => {
  await page.goto('/no-font');
  await page.evaluate(() => document.fonts.ready.then(() => undefined));
});

for (const [path, status] of [['/not-found', 404], ['/server-error', 500], ['/not-found-no-style', 404], ['/no-frame', 404]] as const) {
  test(`opens ${path} and allows ${status}`, async ({ page, allowStatus }) => {
    allowStatus(status);
    await page.goto(path);
  });
}

for (const allowed of [undefined, 500]) {
  test(`opens /piece${allowed ? ` and allows ${allowed}` : ''}`, async ({ page, allowStatus }) => {
    if (allowed) allowStatus(allowed);
    await page.goto('/piece');
    await expect(page).toHaveTitle('asked');
  });
}

test('opens /server-error and allows 404', async ({ page, allowStatus }) => {
  allowStatus(404);
  await page.goto('/server-error');
});

test('posts a form into /server-error', async ({ page }) => {
  await page.goto('/form');
  await page.getByRole('button', { name: 'Save' }).click();
  await page.waitForURL('**/server-error');
});

test('posts a form into /held and moves on', async ({ page, site }) => {
  await page.goto('/form-slow');
  await page.getByRole('button', { name: 'Save' }).click({ noWaitAfter: true }); // as where a script sends the form
  await site.asked('/held');
  await page.goto('/fine');
});

test('sends to /server-error by itself', async ({ page }) => void (await page.request.post('/server-error')));
test('sends to /form by itself, which is the form again', async ({ page }) => void (await page.request.post('/form')));
test('sends to /signed-out by itself, which leads to the sign-in', async ({ page }) => void (await page.request.post('/signed-out')));
test('sends to /signed-out by itself, and is not led on', async ({ page }) => void (await page.request.post('/signed-out', { maxRedirects: 0 })));
test('sends to /server-error by itself and looks', async ({ page }) => {
  expect((await page.request.post('/server-error')).status()).toBe(500);
});

test.describe('with a page of a worker fixture', () => {
  test.describe.configure({ mode: 'default' }); // One worker, so the second test gets the page the first one had.

  test('opens /fine in a page of a worker fixture', async ({ visitor, site }) => {
    await visitor.goto(`${site.url}/fine`);
  });

  test('opens /script-throws in a page of a worker fixture', async ({ visitor, site }) => {
    await visitor.goto(`${site.url}/script-throws`);
  });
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

test.describe('with a page that went wrong before the tests', () => {
  test.beforeAll(async ({ browser, site }) => {
    const early = await browser.newPage();
    await early.goto(`${site.url}/console-error`);
    await early.close();
  });

  test('comes after /console-error was opened', () => {});
});

test('adds to the shared app', async ({ app }) => void (await seed(app)));

test.describe(() => {
  test.use({ baseURL: async ({ app }, use) => use(app.url) });
  test('signs in to the shared app and reads what seed made', async ({ page, seeded }) => {
    await signIn(page);
    await page.goto(`/admin/forms/${seeded.form.id}/submissions/${seeded.message.id}`);
  });
  test('finds a message new that was opened before in the shared app', async ({ page, seeded }) => {
    await signIn(page);
    await page.goto(`/admin/forms/${seeded.form.id}/submissions/${seeded.message.id}`);
    await page.goto(`/admin/forms/${seeded.form.id}`);
    await expect(page.locator('tbody tr').getByText('new', { exact: true })).toBeVisible();
  });
  test('changes what is in the shared app', async ({ page, seeded }) => {
    await signIn(page);
    await page.goto(`/admin/forms/${seeded.form.id}/edit`);
    await page.getByLabel('Name', { exact: true }).fill('Another name');
    await page.getByRole('button', { name: 'Save changes' }).click();
    await expect(page.getByText('Saved.')).toBeVisible();
  });
});

test.describe(() => {
  test.use(inOwnApp);
  test('adds to an app of its own', async ({ page, ownApp }) => {
    await seed(ownApp);
    await signIn(page);
  });
});
