import type { Page } from '@playwright/test';
import { pixels } from './support/drawn.ts';
import { open } from './support/open.ts';
import { pageOf } from './support/pages.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// The shared parts on every page that has them, as a browser draws them (lead, 2026-12-21, on the second look at T7).

const phone = { width: 390, height: 844 };
const wide = { width: 1280, height: 800 };

/** How high each button of the page is drawn, links that look like one too. */
async function buttons(page: Page): Promise<{ name: string; height: number }[]> {
  const all = await page.getByRole('main').locator('button, a.btn').filter({ visible: true }).evaluateAll((els) =>
    els.map((el) => ({ name: el.textContent!.trim(), height: el.getBoundingClientRect().height })));
  expect(all.length, 'buttons on the page').toBeGreaterThan(0);
  return all;
}

test.describe('a page without a menu', () => {
  for (const name of ['sign in', 'not found', 'consent']) {
    test(`T7: ${name}: its buttons are 42 px high, and 44 px on a phone`, async ({ page, allowStatus, seeded }) => {
      await open(page, allowStatus, pageOf(name), seeded);
      for (const width of [641, wide.width]) {
        await page.setViewportSize({ width, height: 800 });
        for (const b of await buttons(page)) expect.soft(Math.abs(b.height - 42), `"${b.name}" at ${width} is ${b.height} px high`).toBeLessThan(0.6);
      }
      await page.setViewportSize(phone);
      for (const b of await buttons(page)) expect.soft(b.height, `"${b.name}" on a phone`).toBeGreaterThanOrEqual(43.5);
    });
  }
});

const differ = (a: number[], b: number[]) => a.reduce((sum, one, i) => sum + Math.abs(one - b[i]), 0) > 12;

/** The rows of a table, the head first, each with where the line under it is drawn: how far from the left side of the row it begins and ends. */
async function lines(page: Page, which: number) {
  const rows = await page.getByRole('main').locator('table').nth(which).locator('tr').evaluateAll((all) =>
    all.map((row) => {
      const { left, right, bottom } = row.getBoundingClientRect();
      const x = Math.round(left);
      return { x, width: Math.round(right) - x, foot: Math.round(bottom), head: !!row.closest('thead'), words: row.textContent!.replace(/\s+/g, ' ').trim().slice(0, 40) };
    }));
  const out = [];
  for (const { x, width, foot, ...row } of rows) {
    const [ground, ...feet] = await pixels(page, [foot - 5, foot - 2, foot - 1, foot].map((y) => ({ x, y, width, height: 1 })));
    const found = feet.map((pixel) => ({ start: pixel.findIndex((c, i) => differ(c, ground[i])), end: pixel.findLastIndex((c, i) => differ(c, ground[i])) }));
    out.push({ ...row, width, ...found.reduce((a, b) => (b.end - b.start > a.end - a.start ? b : a)) });
  }
  return out;
}

for (const name of ['home', 'form', 'rules', 'waitlist', 'users', 'tokens']) {
  test(`T7: ${name}: the line under a row of a list is as long as the one under its head`, async ({ page, allowStatus, seeded }) => {
    await page.setViewportSize({ width: wide.width, height: 1600 }); // all of it in the window
    await open(page, allowStatus, pageOf(name), seeded);
    const tables = await page.getByRole('main').locator('table').count();
    expect(tables, 'lists on the page').toBeGreaterThan(0);
    for (let which = 0; which < tables; which++) {
      const [head, ...rows] = await lines(page, which);
      expect(head.head).toBe(true);
      expect(head.end - head.start, 'the line under the head goes from side to side').toBeGreaterThanOrEqual(head.width - 2);
      expect(rows.length).toBeGreaterThan(0);
      for (const row of rows) {
        expect.soft([Math.abs(row.start - head.start) <= 1, Math.abs(row.end - head.end) <= 1], `under "${row.words}": from ${row.start} to ${row.end}, under the head from ${head.start} to ${head.end}`).toEqual([true, true]);
      }
    }
  });
}

test('T7: a row that is pointed at or picked has round corners', async ({ page, seeded }) => {
  await signIn(page);
  for (const [path, link] of [['/admin', `[href="/admin/forms/${seeded.form.id}"]`], [`/admin/quarantine?sel=${seeded.held.id}`, `[href*="sel=${seeded.held.id}"]`]]) {
    await page.goto(path);
    const row = page.getByRole('main').locator('tbody tr').filter({ has: page.locator(`a${link}`) });
    if (path === '/admin') await row.hover();
    const box = (await row.boundingBox())!;
    const [edge] = await pixels(page, [{ x: Math.ceil(box.x), y: Math.ceil(box.y), width: 40, height: 1 }]);
    expect(edge[30].join(), `${path}: the row is marked, and its corner is not`).not.toBe(edge[0].join());
  }
});

// Firefox rounds a cell's background and not a row's (U8), and in a stacked row the cells leave gaps between them.
test('T7: a marked row has its tint on its cells in a table, and on itself where it is stacked', async ({ page, seeded }) => {
  await signIn(page);
  const seen = new Set<string>();
  for (const [path, width] of [['/admin', 1280], ['/admin', 390], ['/admin/quarantine', 1280], ['/admin/quarantine', 700], ['/admin/quarantine', 390]] as const) {
    await page.setViewportSize({ width, height: 800 });
    await page.goto(path);
    const row = page.getByRole('main').locator('tbody tr').filter({ has: page.locator(`a[href*="${path === '/admin' ? seeded.form.id : seeded.held.id}"]`) });
    await row.hover();
    const has = await row.evaluate((tr) => {
      const tint = (el: Element) => { const s = getComputedStyle(el); return s.backgroundColor !== 'rgba(0, 0, 0, 0)' || s.backgroundImage !== 'none'; };
      const cells = [...tr.children].filter((td) => td.checkVisibility());
      return { table: getComputedStyle(tr).display === 'table-row', row: tint(tr), cells: cells.filter(tint).length, all: cells.length };
    });
    seen.add(`${has.table ? 'a table' : 'stacked'}`);
    expect.soft(has, `${path} at ${width}`).toEqual({ ...has, row: !has.table, cells: has.table ? has.all : 0 });
  }
  expect([...seen].sort(), 'both ways a list is drawn').toEqual(['a table', 'stacked']);
});

test.describe('the page numbers under a list', () => {
  test.use({ ...inOwnApp, viewport: phone });
  test('T7: on a phone each is 44 px to tap', async ({ page }) => {
    await signIn(page);
    /** What the app makes of a form sent to it: its address. */
    const made = async (path: string, fields: Record<string, string>) =>
      (await page.request.post(path, { form: fields, maxRedirects: 0 })).headers()['location'].replace(/\/[a-z]+$/, '');
    const form = await made('/admin/forms/new', { name: 'Contact' });
    const list = await made('/admin/waitlists/new', { name: 'Launch' });
    for (let i = 0; i < 27; i++) { // one page more than any of the three shows
      const headers = { 'x-forwarded-for': `2001:db8::${i + 1}` }; // each from an address of their own
      const from = { name: 'Jane', email: `jane${i}@example.com` };
      await page.request.post(form.replace('/admin/forms', '/f'), { headers, form: { ...from, message: `Hello number ${i}` }, maxRedirects: 0 });
      await page.request.post(form.replace('/admin/forms', '/f'), { headers, form: { ...from, message: `<a href="http://example.com/${i}">look</a>` }, maxRedirects: 0 });
      await page.request.post(list.replace('/admin/waitlists', '/w'), { headers, form: { email: from.email }, maxRedirects: 0 });
    }
    for (const path of [form, '/admin/quarantine', list]) {
      await page.goto(path);
      const all = page.getByRole('navigation', { name: 'Pagination' }).locator('a, button').filter({ visible: true });
      expect(await all.count(), `${path} has page numbers`).toBeGreaterThan(0);
      for (const one of await all.all()) {
        const box = (await one.boundingBox())!;
        const name = `${path}: "${(await one.getAttribute('aria-label')) ?? (await one.textContent())!.trim()}"`;
        expect.soft(box.height, `${name}, height`).toBeGreaterThanOrEqual(43.5);
        expect.soft(box.width, `${name}, width`).toBeGreaterThanOrEqual(43.5);
      }
    }
  });
});
