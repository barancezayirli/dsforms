import type { Locator, Page } from '@playwright/test';
import { expectNoSidewaysScroll, phone, pushedSideways, wide } from './support/expect.ts';
import { open } from './support/open.ts';
import { pages, type PageEntry } from './support/pages.ts';
import { seed, type Typed } from './support/seed.ts';
import { letIn } from './support/letin.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// Every page, and every question on it, when whatever a person or an app chose is long or runs from right to left (T13:
// GRD-AC27, GRD-AC28). A page that is new in support/pages.ts is in here too.

const label = 'ow'.repeat(30);
const typed: Record<string, Typed> = {
  '200 letters without a blank': {
    text: (plain, limit = 200) => plain.replaceAll(' ', '-').padEnd(limit, 'OW'), // wide, and not so odd that it is held as spam
    host: `${label}.${label}.${label}.example`,
    redirect: `https://${label}.${label}.${label}.example/${'c'.repeat(200)}`,
  },
  'from right to left': {
    text: (plain) => `שלום ${plain}!`, // read from the right, so what comes after its first word stands on the left of it
    host: 'example.com',
    redirect: 'https://xn--9dbne9b.example/callback',
  },
};
const main = (page: Page) => page.getByRole('main');
const settings = ['waitlist', 'waitlist settings', 'new email to a waitlist', 'email to a waitlist', 'users', 'consent'];

/** Cells, rows and labels that took their direction from what stands in them. A text that is cut may. */
const turned = (part: Locator) =>
  part.locator('td, th, tr, label, .field-key').evaluateAll((all) =>
    all.filter((el) => el.checkVisibility() && getComputedStyle(el).direction !== 'ltr' && !el.matches('.truncate')).map((el) => el.outerHTML.slice(0, 160)));

/** Blocks of lines of which one starts further in than another: the name and what is under it, and a first cell. */
const uneven = (part: Locator) =>
  part.locator('.person-text, .list td:first-child:not(:has(.person-text))').evaluateAll((all) =>
    all.filter((el) => el.checkVisibility()).flatMap((el) => {
      const lines = new Map<number, number>(); // by where a line ends, where it starts
      const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
      for (let node = walk.nextNode(); node; node = walk.nextNode()) {
        if (!node.textContent!.trim()) continue;
        const range = document.createRange();
        range.selectNodeContents(node);
        for (const r of range.getClientRects()) {
          if (r.width <= 1) continue;
          const middle = (r.top + r.bottom) / 2;
          const same = [...lines.keys()].find((y) => Math.abs(y - middle) < 6) ?? middle;
          lines.set(same, Math.min(lines.get(same) ?? Infinity, r.left));
        }
      }
      const starts = [...lines.values()];
      return Math.max(...starts) - Math.min(...starts) > 1.5 ? [`${starts.map(Math.round).join(', ')}: ${el.textContent!.replace(/\s+/g, ' ').trim().slice(0, 100)}`] : [];
    }));

/** Typed names whose words stand in another order than they do alone: a sentence around them has pulled them apart. */
const pulledApart = (part: Locator) =>
  part.evaluate((el) => {
    const found: string[] = [];
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const text = node.textContent!;
      const at = (i: number) => {
        const range = document.createRange();
        range.setStart(node!, i);
        range.setEnd(node!, i + 1);
        return range.getBoundingClientRect();
      };
      for (const { index, 0: name } of text.matchAll(/שלום [\w]/g)) {
        const [first, next] = [at(index), at(index + name.length - 1)];
        if (!first.width || !next.width || Math.abs(first.top + first.bottom - next.top - next.bottom) > 12) continue; // cut, or on two lines
        if (first.left < next.left) found.push(text.replace(/\s+/g, ' ').trim().slice(0, 100));
      }
    }
    return found;
  });

/** What a page of the settings shows, and the side panel. The other pages have tests of their own for what is in them. */
const whole = (page: Page) => page.locator('main, .bare').first();

/**
 * Looks at the page as it is, closer at `part` of it, and at each question that `main` asks. Returns all that is wrong,
 * so that one run names every page.
 */
async function look(page: Page, name: string, part?: Locator, { asks = true } = {}): Promise<string[]> {
  const wrong: string[] = [];
  const note = (what: string, found: string[]) => wrong.push(...found.map((one) => `${name}: ${what}: ${one}`));
  const fits = async (what: string) => expectNoSidewaysScroll(page).catch((e: Error) => note(what, [e.message]));
  await fits('the page');
  note('turned around by a name', await turned(page.locator('body')));
  note('a name is pulled apart', await pulledApart(page.locator('body')));
  if (part) {
    note('cut, or scrolled by itself', await pushedSideways(part));
    note('its lines start at different places', await uneven(part));
  }
  if (!asks) return wrong;
  const asking = page.locator('main button:visible:enabled:not([type=button])');
  for (let i = 0; i < (await asking.count()); i++) {
    const button = asking.nth(i);
    if (!(await button.evaluate((b: HTMLButtonElement) => b.dataset.confirm || b.form?.dataset.confirm))) continue;
    await button.click({ timeout: 5_000 });
    const question = page.getByRole('dialog').filter({ has: page.getByRole('button', { name: 'Cancel' }) });
    await expect(question, `${name}: it asks`).toBeVisible();
    const words = (await question.innerText()).replace(/\s+/g, ' ').slice(0, 90);
    await fits(`the question "${words}"`);
    note(`cut in the question "${words}"`, await pushedSideways(question));
    for (const text of await question.locator('h2:visible, p:visible').all()) note('a name is pulled apart in the question', await pulledApart(text));
    await question.getByRole('button', { name: 'Cancel' }).click();
    await expect(question).toBeHidden();
  }
  return wrong;
}

test.describe('in an app of its own', () => {
  test.use(inOwnApp);
  for (const [how, as] of Object.entries(typed)) {
    for (const size of [phone, wide]) {
      test(`GRD-AC27, GRD-AC28: ${how}: every page of the app and its questions, ${size.width} px wide`, async ({ page, ownApp, allowStatus }) => {
        test.slow(); // every page there is
        await page.setViewportSize(size);
        const d = await seed(ownApp, as);
        await signIn(page);
        // Names shorter than the line under them.
        const password = 'a new long password';
        for (const [path, form] of [
          [`/w/${d.waitlist.id}`, { email: `ada-and-more-of-her@${as.host}`, name: as.text('Ada') }],
          ['/admin/users/new', { username: as.text('Al'), password, confirm_password: password }],
        ] as const) expect((await page.request.post(path, { form, maxRedirects: 0 })).status(), path).toBe(302);
        const wrong: string[] = [];
        for (const entry of pages.filter((p: PageEntry) => p.data === 'seeded')) {
          await page.context().clearCookies();
          await open(page, allowStatus, { ...entry, shows: undefined }, d);
          if (entry.name === 'new email to a waitlist') {
            await page.getByLabel('Subject').fill(as.text('We open'));
            await page.getByLabel('Text').fill(as.text('Today.'));
          }
          wrong.push(...(await look(page, entry.name, settings.includes(entry.name) ? whole(page) : undefined)));
        }

        await letIn(page, d);
        await page.goto('/admin/tokens');
        await expect(main(page).getByRole('button', { name: /^Disconnect/ })).toBeVisible();
        wrong.push(...(await look(page, 'tokens, with an app', whole(page))));

        await page.goto('/admin/backups');
        await main(page).locator('input[type=file]').setInputFiles({ name: `${as.text('my copy')}.db`, mimeType: 'application/octet-stream', buffer: Buffer.from('x') });
        wrong.push(...(await look(page, 'backups, with a file', whole(page))));

        await page.goto('/admin/tokens');
        await page.getByRole('link', { name: 'New token' }).first().click();
        const panel = page.getByRole('dialog', { name: 'New token' });
        await panel.getByLabel('Name', { exact: true }).fill(as.text('Second', 64));
        await panel.getByText('Only the ones I choose').click();
        wrong.push(...(await look(page, 'the side panel for a new token', panel, { asks: false })));
        for (const form of await panel.getByRole('checkbox', { name: /Contact|Quiet/ }).all()) await form.check();
        await panel.getByRole('button', { name: 'Make the token' }).click();
        await expect(page.getByText('Token made. Copy it now, it is shown only once.')).toBeVisible();
        wrong.push(...(await look(page, 'a new token', whole(page))));
        expect(wrong).toEqual([]);
      });
    }
  }
});
