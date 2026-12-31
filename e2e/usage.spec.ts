import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import type { Page } from '@playwright/test';
import { expect, startHosted, test, two, type Hosted } from './support/hosted.ts';
import { openSite } from './support/site.ts';

// Counting visits (T69 of phase 6: LCH-R6, LCH-R7, E14 and E17), as far as a browser alone shows it: that it asks no one but
// the service, what its own setting not to be tracked does, and the button on the page about privacy. What is sent of a visit,
// and all the rest, is in hosted_usage_test.go. That something isn't counted is shown by a visit that is made after it and is.

/** A browser of today: the one of the tests says that it has no window, and is taken for a crawler. */
const today = 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.0.0 Safari/537.36';
const dontCount = "Don't count my visits";

interface Counted {
  service: Hosted;
  /** The pages that were counted until now, in their order: once a visit that is made for it is there. */
  until(): Promise<string[]>;
}

/** The service beside a made-up OpenPanel, for one test. */
async function counted(does: (c: Counted) => Promise<void>): Promise<void> {
  const pages: string[] = [];
  const panel = await openSite({
    '/api/track': (req, res) => {
      let body = '';
      req.on('data', (piece) => (body += piece));
      req.on('end', () => {
        const { payload } = JSON.parse(body) as { payload: { name: string; properties: Record<string, string> } };
        pages.push(new URL(payload.properties.__path!).pathname);
        res.setHeader('Content-Type', 'application/json');
        res.end(JSON.stringify({ deviceId: payload.properties.__deviceId, sessionId: '' }));
      });
    },
  });
  try {
    const service = await startHosted(two, { env: { OPENPANEL_URL: panel.url, OPENPANEL_CLIENT_ID: 'zz_made_up', OPENPANEL_CLIENT_SECRET: 'zz_made_up_too' } });
    try {
      const until = async () => {
        const last = '/acceptable-use'; // which no test opens for itself
        const before = pages.filter((path) => path === last).length;
        expect((await fetch(service.url + last, { headers: { 'User-Agent': today } })).status).toBe(200);
        await expect.poll(() => pages.filter((path) => path === last).length, { message: 'the visit that was made last' }).toBe(before + 1);
        return pages.filter((path) => path !== last);
      };
      await does({ service, until });
    } finally {
      await service.stop();
    }
  } finally {
    panel.close();
  }
}

/** Opens the prices and what a link there leads to. */
async function looksAround(page: Page, service: Hosted) {
  await page.goto(`${service.url}/pricing`);
  await page.getByRole('banner').getByRole('link', { name: 'Host it yourself', exact: true }).click();
  await expect(page).toHaveURL(`${service.url}/self-hosting`);
}

test('LCH-R6: a visit is counted by the service alone: the browser asks nobody else and keeps nothing', async ({ browser }) => {
  await counted(async ({ service, until }) => {
    const context = await browser.newContext({ userAgent: today });
    const asked: string[] = [];
    context.on('request', (request) => void asked.push(new URL(request.url()).origin));
    const page = await context.newPage();
    await looksAround(page, service);
    expect(await until()).toEqual(['/pricing', '/self-hosting']);
    expect([...new Set(asked)]).toEqual([service.url]);
    expect(await context.cookies()).toEqual([]);
    expect(await page.evaluate(() => [localStorage.length, sessionStorage.length])).toEqual([0, 0]);
    await context.close();
  });
});

test('LCH-R7: a browser that is set to ask websites not to track it is not counted', async ({ playwright }) => {
  await counted(async ({ service, until }) => {
    const folder = mkdtempSync(join(tmpdir(), 'formward-no-tracking-'));
    try {
      mkdirSync(join(folder, 'Default'));
      writeFileSync(join(folder, 'Default', 'Preferences'), JSON.stringify({ enable_do_not_track: true }));
      const context = await playwright.chromium.launchPersistentContext(folder, { channel: 'chromium', userAgent: today });
      const page = await context.newPage();
      await looksAround(page, service);
      expect(await page.evaluate(() => navigator.doNotTrack), 'the setting of the browser').toBe('1');
      expect(await until()).toEqual([]);
      await context.close();
    } finally {
      rmSync(folder, { recursive: true, force: true });
    }
  });
});

for (const javaScriptEnabled of [true, false]) {
  test(`LCH-R7: whoever presses "Don't count my visits" ${javaScriptEnabled ? '' : 'without a script '}is not counted any more`, async ({ browser }) => {
    await counted(async ({ service, until }) => {
      const context = await browser.newContext({ userAgent: today, javaScriptEnabled });
      const page = await context.newPage();
      await page.goto(`${service.url}/privacy`);
      await page.getByRole('main').getByRole('link', { name: dontCount, exact: true }).click();
      await expect(page).toHaveURL(`${service.url}/privacy/dont-count`);
      await page.getByRole('main').getByRole('button', { name: dontCount, exact: true }).click();
      await expect(page.getByRole('main')).toContainText(/(aren['’]t|not) counted/);
      await expect(page.getByRole('main').getByRole('button', { name: dontCount, exact: true })).toHaveCount(0);
      expect((await context.cookies()).map((one) => [one.name, one.httpOnly])).toEqual([['formward_pause', true]]);
      await looksAround(page, service);
      await looksAround(await context.newPage(), service); // in another tab
      expect(await until()).toEqual(['/privacy']);
      await context.close();
    });
  });
}

test('E17: the button has the space above it that the first button of the home page has', async ({ browser }) => {
  const service = await startHosted(two);
  try {
    for (const width of [1280, 390]) {
      const context = await browser.newContext({ viewport: { width, height: 800 } });
      const page = await context.newPage();
      /** The space between the first row of buttons on the page and the words above it. */
      const above = async (path: string) => {
        await page.goto(service.url + path);
        return page.getByRole('main').locator('.cluster').first().evaluate((row) =>
          Math.round(row.getBoundingClientRect().top - row.previousElementSibling!.getBoundingClientRect().bottom));
      };
      expect(await above('/'), `the home page, ${width} wide`).toBe(22);
      expect(await above('/privacy/dont-count'), `the page to say no, ${width} wide`).toBe(22);
      await context.close();
    }
  } finally {
    await service.stop();
  }
});
