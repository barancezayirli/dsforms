import type { Page } from '@playwright/test';
import { phone, wide } from './support/expect.ts';
import { open } from './support/open.ts';
import { pages } from './support/pages.ts';
import { seed } from './support/seed.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// What every list has, measured as a browser draws it (T11): the quarantine, an inbox and the filter rules are one look.

const main = (page: Page) => page.getByRole('main');
const rows = (page: Page) => main(page).locator('tbody tr');
const bar = (page: Page) => main(page).locator('.bar');
const pageOf = (name: string) => pages.find((p) => p.name === name)!;
const narrow = { width: 320, height: 640 };

for (const scripts of [true, false]) {
  test.describe(`JavaScript ${scripts ? 'on' : 'off'}`, () => {
    test.use({ javaScriptEnabled: scripts });
    for (const name of ['form', 'quarantine, the list']) {
      test(`T11 A10: ${name}: Enter on a tick box sends nothing, and a button sends once`, async ({ page, allowStatus, seeded }) => {
        await open(page, allowStatus, pageOf(name), seeded);
        const sent: string[] = [];
        await page.route('**/*', async (route) => {
          if (route.request().method() !== 'POST') return route.fallback();
          sent.push(new URLSearchParams(route.request().postData() ?? '').getAll('ids').join());
          await route.fulfill({ status: 204 });
        });
        const boxes = main(page).getByRole('checkbox');
        await rows(page).first().locator('label').click();
        expect(await boxes.count()).toBeGreaterThanOrEqual(scripts ? 2 : 1); // the one for all is the script's
        for (const box of await boxes.all()) {
          await box.focus();
          await box.press('Enter');
          await expect(page.getByRole('dialog'), 'it asks nothing').toHaveCount(0);
        }
        // Whatever Enter had sent would be here before this one.
        await bar(page).getByRole('button', { name: 'Delete', exact: true }).click();
        if (scripts) await page.getByRole('dialog').getByRole('button', { name: 'Delete', exact: true }).click();
        await expect.poll(() => sent.length, 'sent by the button').toBeGreaterThan(0);
        expect(sent, 'sent in all').toHaveLength(1);
        expect(sent[0]).not.toBe('');
      });
    }
  });
}

test.describe('in an app of its own, since opening every page reads a message', () => {
  test.use(inOwnApp);

  test('T11 U10, U17: every column of a list has a name to be heard, and the headings of one list have one size', async ({ page, allowStatus, ownApp }) => {
    const seeded = await seed(ownApp);
    await page.setViewportSize(wide);
    await signIn(page);
    let lists = 0;
    const later = ['waitlist', 'users', 'tokens']; // T13 brings these to the new look
    for (const entry of pages.filter((p) => p.data === 'seeded' && !later.includes(p.name))) {
      await open(page, allowStatus, { ...entry, signedIn: false }, seeded);
      for (const table of await main(page).locator('table').all()) {
        lists++;
        const heads = await table.locator('thead th').all();
        expect(heads.length, entry.name).toBeGreaterThan(1);
        await expect(table.getByRole('columnheader'), `${entry.name}: as many columns for a screen reader`).toHaveCount(heads.length);
        for (const [n, head] of heads.entries()) await expect.soft(head, `${entry.name}: column ${n + 1}`).toHaveAccessibleName(/\S/);
        const sizes = await table.locator('thead th').evaluateAll((all) => all.filter((th) => th.textContent!.trim()).map((th) => `${th.textContent!.trim()} ${getComputedStyle(th).fontSize}`));
        expect.soft(new Set(sizes.map((s) => s.split(' ').at(-1))).size, `${entry.name}: ${sizes}`).toBe(1);
      }
    }
    expect(lists).toBeGreaterThanOrEqual(4);
  });
});

/** The words of the page that stick out of the cell, card, button, tag or notice they stand in. */
const stickOut = (page: Page) =>
  main(page).evaluate((el) => {
    const out: string[] = [];
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const holder = node.parentElement!;
      const box = holder.closest('td, th, .card, .btn, .tag, .notice, .bar, .panel-box, .rule-box');
      if (!box || !node.textContent!.trim() || !holder.checkVisibility()) continue;
      let cut = false; // one that scrolls or ends in "…" keeps its words by itself
      for (let at: Element | null = holder; at && at !== box.parentElement; at = at.parentElement) cut ||= getComputedStyle(at).overflowX !== 'visible';
      if (cut) continue;
      const range = document.createRange();
      range.selectNodeContents(node);
      const s = getComputedStyle(box);
      const edge = box.getBoundingClientRect();
      const [left, right] = [edge.left + parseFloat(s.paddingLeft), edge.right - parseFloat(s.paddingRight)];
      for (const r of range.getClientRects()) {
        if (r.width > 1 && (r.right > right + 1 || r.left < left - 1)) out.push(`"${node.textContent!.trim().slice(0, 40)}" from ${Math.round(r.left)} to ${Math.round(r.right)}, in ${Math.round(left)} to ${Math.round(right)}`);
      }
    }
    return out;
  });

for (const name of ['quarantine', 'quarantine, the list', 'form', 'rules']) {
  test(`T11 U15: ${name}: at 320 px no word leaves its place`, async ({ page, allowStatus, seeded }) => {
    await page.setViewportSize(narrow);
    await open(page, allowStatus, pageOf(name), seeded);
    expect(await stickOut(page)).toEqual([]);
  });
}

test('T11 U16: a bar that has more than one line has the shape of a card, and not of a pill', async ({ page, allowStatus, seeded }) => {
  for (const name of ['form', 'quarantine, the list']) {
    let twice = 0;
    await page.setViewportSize(phone);
    await open(page, allowStatus, pageOf(name), seeded);
    for (const width of [390, 360, 320, 280, 240, 200]) {
      await page.setViewportSize({ width, height: 844 });
      const { lines, round, card } = await bar(page).evaluate((el) => {
        const s = getComputedStyle(el);
        const inner = el.clientHeight - parseFloat(s.paddingTop) - parseFloat(s.paddingBottom);
        const button = Math.max(...[...el.querySelectorAll('button, label')].map((b) => b.getBoundingClientRect().height));
        return { lines: inner / button, round: parseFloat(s.borderTopLeftRadius), card: parseFloat(getComputedStyle(el.closest('.card')!).borderTopLeftRadius) };
      });
      if (lines < 1.5) continue;
      twice++;
      expect.soft(round, `${name} at ${width}: how round the corners are`).toBeLessThanOrEqual(card);
      expect.soft(round, `${name} at ${width}`).toBeGreaterThan(0);
    }
    expect(twice, `${name}: widths at which the bar has more than one line`).toBeGreaterThan(0);
  }
});

test('T11 U18: the example in a field of the filter rules can be read whole', async ({ page, allowStatus, seeded }) => {
  await open(page, allowStatus, pageOf('rules'), seeded);
  for (const size of [wide, phone]) {
    await page.setViewportSize(size);
    const fields = await main(page).locator('input[placeholder], textarea[placeholder]').evaluateAll((all) =>
      (all as HTMLInputElement[]).map((el) => {
        const s = getComputedStyle(el, '::placeholder');
        const ruler = document.createElement('span');
        ruler.textContent = el.placeholder;
        ruler.style.cssText = `position:absolute;white-space:pre;font:${s.font};letter-spacing:${s.letterSpacing}`;
        document.body.append(ruler);
        const needs = ruler.getBoundingClientRect().width;
        ruler.remove();
        const own = getComputedStyle(el);
        return { text: el.placeholder, needs, has: el.clientWidth - parseFloat(own.paddingLeft) - parseFloat(own.paddingRight) };
      }));
    expect(fields.length).toBeGreaterThanOrEqual(3);
    for (const f of fields) expect.soft(f.has, `"${f.text}" at ${size.width}: ${Math.round(f.needs)} px of words`).toBeGreaterThanOrEqual(f.needs - 0.5);
  }
});
