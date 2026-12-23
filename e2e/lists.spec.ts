import type { Locator } from '@playwright/test';
import { expectNoSidewaysScroll, phone, wide } from './support/expect.ts';
import { newForm, write } from './support/made.ts';
import { open } from './support/open.ts';
import { pageOf, pages } from './support/pages.ts';
import { bar, main, rows } from './support/parts.ts';
import { seed } from './support/seed.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// What every list has, measured as a browser draws it (T11): the quarantine, an inbox and the filter rules are one look.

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
    for (const entry of pages.filter((p) => p.data === 'seeded')) {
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
    expect(lists).toBeGreaterThanOrEqual(7);
  });
});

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

test('U1: the parts of a rule stand in one row on a wide screen, and below each other on a phone', async ({ page, allowStatus, seeded }) => {
  await open(page, allowStatus, pageOf('rules'), seeded);
  const parts = (field: string) => main(page).locator('form').filter({ has: page.getByLabel(field) }).evaluate((form) =>
    [...form.children].filter((el) => el.checkVisibility()).map((el) => {
      const { left, right, top, bottom } = el.getBoundingClientRect();
      return { left, right, top, bottom, middle: (top + bottom) / 2, edge: form.getBoundingClientRect().right };
    }));
  for (const [field, name] of [['Rule to block', 'kind, field and "Block"'], ['Address to allow', 'address, reason and "Allow"']] as const) {
    for (const width of [1280, 1440, 390]) {
      await page.setViewportSize({ width, height: 800 });
      const all = await parts(field);
      expect(all, name).toHaveLength(3);
      for (const [i, next] of all.slice(1).entries()) {
        const before = all[i]!;
        if (width === 390) expect.soft(next.top, `${name} at ${width}: part ${i + 2} is below part ${i + 1}`).toBeGreaterThanOrEqual(before.bottom);
        else {
          expect.soft(Math.abs(next.middle - before.middle), `${name} at ${width}: part ${i + 2} is in the row of part ${i + 1}`).toBeLessThanOrEqual(2);
          expect.soft(next.left, `${name} at ${width}: and after it`).toBeGreaterThanOrEqual(before.right);
        }
        expect.soft(next.right, `${name} at ${width}: part ${i + 2} is inside the card`).toBeLessThanOrEqual(next.edge + 1);
      }
    }
  }
});

/** Each place in `part` that says all of `name`: its lines in sight, and what is wrong when that isn't all of them. */
const written = (part: Locator, name: string) =>
  part.evaluate((el, name) => {
    const says = (e: Element) => e.textContent!.trim() === name;
    return [...el.querySelectorAll('*')].filter((e) => says(e) && ![...e.children].some(says) && e.checkVisibility()).map((e) => {
      let box: Element | null = e;
      while (box && getComputedStyle(box).overflowY === 'visible') box = box.parentElement;
      const edge = box?.getBoundingClientRect(); // none: nothing can cut it
      const words = document.createRange();
      words.selectNodeContents(e);
      const middles = [...words.getClientRects()].filter((r) => r.width > 1).map((r) => (r.top + r.bottom) / 2);
      const seen = middles.filter((y) => !edge || (y > edge.top && y < edge.bottom));
      const cut = box && (seen.length < middles.length || box.scrollWidth > box.clientWidth + 1 || box.scrollHeight > box.clientHeight + 1);
      const style = getComputedStyle(box ?? e);
      const wrong = [];
      if (cut && style.textOverflow !== 'ellipsis' && ['', 'none'].includes(style.webkitLineClamp)) wrong.push('cut without "…"');
      if (cut && e.closest('[title]')?.getAttribute('title') !== name) wrong.push('cut, and its title is not the whole name');
      return { lines: seen.filter((y, i) => !seen.slice(0, i).some((other) => Math.abs(other - y) < 6)).length, wrong };
    });
  }, name);

test.describe('names of 200 letters', () => {
  test.use(inOwnApp);
  test('U2: a name takes two lines at most in a list and three as a heading, and all of it can be read', async ({ page }) => {
    await signIn(page);
    for (const name of ['w'.repeat(200), 'Spring open day '.repeat(13).slice(0, 200).trim()]) {
      const form = await newForm(page, { name });
      await write(page, form, [{ name: 'Ada', message: 'A question' }, { name: 'Kenji', message: 'Look <a href="http://example.com/x">here</a>' }]);
      const made = await page.request.post('/admin/waitlists/new', { form: { name }, maxRedirects: 0 });
      const waitlist = made.headers()['location']!.replace('/edit', '');
      const places: [path: string, part: string, most: number][] = [
        ['/admin', 'main table', 2], ['/admin/forms', 'main', 2], ['/admin/waitlists', 'main', 2],
        ['/admin/quarantine', 'main table', 2], ['/admin/search?q=question', 'main', 2],
        [`/admin/forms/${form}`, '.page-head', 3], [`/admin/forms/${form}/edit`, '.page-head', 3],
        [waitlist, '.page-head', 3], [`${waitlist}/edit`, '.page-head', 3],
      ];
      for (const size of [wide, phone]) {
        await page.setViewportSize(size);
        for (const [path, part, most] of places) {
          await page.goto(path);
          const where = `${name.slice(0, 6)}… on ${path} at ${size.width}`;
          const found = await written(page.locator(part).first(), name);
          expect.soft(found.length, `${where}: it is there`).toBeGreaterThan(0);
          for (const one of found) {
            expect.soft(one.lines, `${where}: lines`).toBeLessThanOrEqual(most);
            expect.soft(one.wrong, where).toEqual([]);
          }
          await expectNoSidewaysScroll(page);
        }
      }
    }
  });
});
