import { join } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import type { Locator, Page } from '@playwright/test';
import type { App } from './support/app.ts';
import { expectNoSidewaysScroll, phone, pushedSideways, tablet, wide } from './support/expect.ts';
import { open } from './support/open.ts';
import { pages, type PageEntry } from './support/pages.ts';
import { letIn } from './support/letin.ts';
import { withoutMarks } from './support/naming.ts';
import { seed, type Seeded, type Typed } from './support/seed.ts';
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

/**
 * Typed text that starts at the right because it is read from there. Each starts at the left edge of the page, as what
 * stands beside or under it does, and only its own letters run the other way. A message by itself is a text of its own.
 */
const atTheRight = (part: Locator) =>
  part.evaluate((el) => {
    const found = new Set<string>();
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const near = node.parentElement!;
      if (!node.textContent!.includes('שלום') || !near.checkVisibility() || near.closest('.message, textarea, option, button, .btn')) continue;
      let block = near;
      while (['inline', 'contents'].includes(getComputedStyle(block).display)) block = block.parentElement!;
      const style = getComputedStyle(block);
      if (style.textAlign === 'center' || (['right', 'end'].includes(style.textAlign) && block.closest('td[data-label]'))) continue; // so for every value
      const edge = block.getBoundingClientRect().left + parseFloat(style.borderLeftWidth) + parseFloat(style.paddingLeft);
      const range = document.createRange();
      range.selectNodeContents(block);
      const lines = new Map<number, number>();
      for (const r of [...range.getClientRects()].filter((r) => r.width > 1)) {
        const middle = (r.top + r.bottom) / 2;
        const same = [...lines.keys()].find((y) => Math.abs(y - middle) < 8) ?? middle;
        lines.set(same, Math.min(lines.get(same) ?? Infinity, r.left));
      }
      const from = Math.max(...lines.values()) - edge;
      if (from > 1.5) found.add(`${Math.round(from)} px in, <${block.tagName.toLowerCase()} class="${block.className}">: ${block.textContent!.replace(/\s+/g, ' ').trim().slice(0, 80)}`);
    }
    return [...found];
  });

/**
 * Buttons of more than one line, higher than a button, or with words outside of them. What is cut with "…" is inside.
 * The two by two in the quarantine have words of ours alone, and wrap there (T11).
 */
const badButtons = (part: Locator) =>
  part.locator('button, .btn').evaluateAll((all) =>
    all.filter((el) => el.checkVisibility() && el.textContent!.trim() && !el.closest('.held-actions')).flatMap((el) => {
      const box = el.getBoundingClientRect();
      const lines: number[] = [];
      const bad = new Set<string>();
      if (box.height > Math.max(44, parseFloat(getComputedStyle(el).minHeight) || 0) + 1) bad.add(`${Math.round(box.height)} px high`);
      const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
      for (let node = walk.nextNode(); node; node = walk.nextNode()) {
        if (!node.textContent!.trim() || node.parentElement!.closest('.unseen')) continue;
        const range = document.createRange();
        range.selectNodeContents(node);
        let cut: Element | null = node.parentElement;
        while (cut && cut !== el && getComputedStyle(cut).textOverflow !== 'ellipsis') cut = cut.parentElement;
        const style = getComputedStyle(cut!);
        const inside = style.textOverflow === 'ellipsis' && style.overflowX !== 'visible' ? cut!.getBoundingClientRect() : null;
        for (const r of range.getClientRects()) {
          if (r.width <= 1) continue;
          const middle = (r.top + r.bottom) / 2;
          if (!lines.some((y) => Math.abs(y - middle) < 6)) lines.push(middle);
          const [left, right] = inside ? [inside.left, inside.right] : [r.left, r.right];
          if (left < box.left - 1 || right > box.right + 1 || r.top < box.top - 1 || r.bottom > box.bottom + 1) bad.add('its words leave it');
        }
      }
      if (lines.length > 1) bad.add(`${lines.length} lines`);
      return bad.size ? [`${[...bad].join(', ')}: ${el.textContent!.replace(/\s+/g, ' ').trim().slice(0, 60)}`] : [];
    }));

/**
 * Words in a list that are broken although they had room: in a fair share of their row, or in what their cell has. An
 * address that needs two lines breaks after its "@", and within a part only when that part alone is too long.
 */
const brokenWords = (part: Locator) =>
  part.locator('.list td').evaluateAll((all) =>
    all.filter((el) => el.checkVisibility()).flatMap((td) => {
      const found: string[] = [];
      const row = td.parentElement!;
      const [cell, style] = [td.getBoundingClientRect(), getComputedStyle(td)];
      const [from, to] = [cell.left + parseFloat(style.paddingLeft), cell.right - parseFloat(style.paddingRight)];
      const walk = document.createTreeWalker(td, NodeFilter.SHOW_TEXT);
      const texts: Text[] = [];
      for (let node = walk.nextNode(); node; node = walk.nextNode()) texts.push(node as Text);
      for (const node of texts) {
        let block = node.parentElement!;
        while (block !== td && ['inline', 'contents'].includes(getComputedStyle(block).display)) block = block.parentElement!;
        const left = Math.max(from, block.getBoundingClientRect().left);
        const share = style.display === 'table-cell' ? row.getBoundingClientRect().width / row.children.length - (left - cell.left) - parseFloat(style.paddingRight) : 0;
        const room = Math.max(to - left, share);
        const wide = (text: string) => {
          const one = document.createElement('span');
          one.style.cssText = 'position: absolute; visibility: hidden; white-space: nowrap;';
          one.textContent = text;
          node.parentElement!.append(one);
          const { width } = one.getBoundingClientRect();
          one.remove();
          return width;
        };
        const broken = (at: number, text: string) => {
          const range = document.createRange();
          range.setStart(node, at);
          range.setEnd(node, at + text.length);
          const middles = [...range.getClientRects()].filter((r) => r.width > 0).map((r) => (r.top + r.bottom) / 2);
          return Math.max(...middles) - Math.min(...middles) > 6;
        };
        for (const { index, 0: word } of node.data.matchAll(/\S+/g)) {
          if (!broken(index, word)) continue;
          if (wide(word) <= room) found.push(`"${word.slice(0, 60)}" is ${Math.round(wide(word))} px wide, has ${Math.round(room)}, and is broken`);
          else if (word.includes('@')) {
            const at = index + word.indexOf('@') + 1;
            for (const [start, half] of [[index, word.slice(0, at - index)], [at, word.slice(at - index)]] as const) {
              if (half && broken(start, half) && wide(half) <= room) found.push(`"${half.slice(0, 60)}" of "${word.slice(0, 60)}" is ${Math.round(wide(half))} px wide, has ${Math.round(room)}, and is broken`);
            }
          }
        }
      }
      return found;
    }));

/** Notices whose icon does not stand beside the first line of their words. */
const lonelyIcons = (part: Locator) =>
  part.locator('.notice:has(> .i)').evaluateAll((all) =>
    all.filter((el) => el.checkVisibility()).flatMap((el) => {
      const icon = el.querySelector(':scope > .i')!.getBoundingClientRect();
      const range = document.createRange();
      range.selectNodeContents(el.querySelector(':scope > :not(.i)')!);
      const words = range.getBoundingClientRect();
      return icon.right <= words.left && icon.bottom > words.top && icon.top < words.bottom ? [] : [el.textContent!.replace(/\s+/g, ' ').trim().slice(0, 80)];
    }));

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
  note('it starts at the right', await atTheRight(page.locator('body')));
  note('a button', await badButtons(page.locator('body')));
  note('a word in a list', await brokenWords(page.locator('body')));
  note('a notice without its icon beside it', await lonelyIcons(page.locator('body')));
  if (part) {
    note('cut, or scrolled by itself', await pushedSideways(part));
    note('its lines start at different places', await uneven(part));
  }
  if (!asks) return wrong;
  const asking = page.locator('main button:visible:enabled:not([type=button])');
  for (let i = 0; i < (await asking.count()); i++) {
    const button = asking.nth(i);
    if (!(await button.evaluate((b: HTMLButtonElement) => b.dataset.confirm || b.form?.dataset.confirm))) continue;
    const whom = withoutMarks(await button.evaluate((b) => b.textContent!.trim() || b.getAttribute('aria-label')!)).replace(/\s+/g, ' ');
    await button.click({ timeout: 5_000 });
    const question = page.getByRole('dialog').filter({ has: page.getByRole('button', { name: 'Cancel' }) });
    await expect(question, `${name}: it asks`).toBeVisible();
    const words = (await question.innerText()).replace(/\s+/g, ' ').slice(0, 90);
    await fits(`the question "${words}"`);
    note(`cut in the question "${words}"`, await pushedSideways(question));
    for (const text of await question.locator('h2:visible, p:visible').all()) note('a name is pulled apart in the question', await pulledApart(text));
    note(`a button of the question "${words}"`, await badButtons(question));
    const yes = question.getByRole('button').first();
    note('a name is pulled apart in the button of the question', await pulledApart(yes));
    // Cut or not, all of it is there for who hears it, and for who points at it.
    const has = await yes.evaluate((b) => ({
      name: b.getAttribute('aria-label') ?? b.textContent!,
      title: b.title,
      cut: [b, ...b.querySelectorAll('*')].some((el) => getComputedStyle(el).textOverflow === 'ellipsis' && el.scrollWidth > el.clientWidth + 1),
    }));
    const plain = (text: string) => withoutMarks(text).replace(/\s+/g, ' ').trim();
    if (plain(has.name) !== whom) note('the button of the question is not called', [`"${whom}", but "${plain(has.name)}"`]);
    if (has.cut && plain(has.title) !== whom) note('the button of the question is cut, and its title is not', [`"${whom}", but "${plain(has.title)}"`]);
    await question.getByRole('button', { name: 'Cancel' }).click();
    await expect(question).toBeHidden();
  }
  return wrong;
}

/** Every page with data in it, ten to a test, so that no test is long however many pages there are. */
const seededPages = pages.filter((p: PageEntry) => p.data === 'seeded');
const tens = Array.from({ length: Math.ceil(seededPages.length / 10) }, (_, i) => seededPages.slice(i * 10, i * 10 + 10));
const addressOf = (entry: PageEntry, d: Seeded) => (typeof entry.path === 'string' ? entry.path : entry.path(d));

/** An app in which everything is called `as`, with someone signed in. */
async function named(page: Page, app: App, as: Typed): Promise<Seeded> {
  const d = await seed(app, as);
  await signIn(page);
  // Names shorter than the line under them, and ordinary ones beside the long.
  const password = 'a new long password';
  for (const [path, form] of [
    [`/w/${d.waitlist.id}`, { email: `ada-and-more-of-her@${as.host}`, name: as.text('Ada') }],
    [`/w/${d.waitlist.id}`, { email: 'noa.levi@example.com', name: 'Noa Levi' }],
    ['/admin/users/new', { username: as.text('Al'), password, confirm_password: password }],
    ['/admin/users/new', { username: 'noa.levi@example.com', password, confirm_password: password }],
  ] as const) expect((await page.request.post(path, { form, maxRedirects: 0 })).status(), path).toBe(302);
  // What a mail server said, with blanks in it and without.
  const db = new DatabaseSync(join(app.folder, 'app.db'), { timeout: 5_000 });
  for (const [who, why] of [['noa.levi@example.com', 'the mailbox is full, and will be for some time '.repeat(6)], ['omar.haddad@example.org', 'OW'.repeat(150)], ['short@example.com', 'no such mailbox']]) {
    db.prepare("INSERT INTO deliveries (id, broadcast_id, email, status, attempts, error) VALUES (?, ?, ?, 'failed', 3, ?)").run(who, d.broadcast.id, who, `send mail: RCPT: 550 ${why}`);
  }
  db.close();
  return d;
}

/** Asks for pages without looking at them, so that the ones after them stand as they do for who has seen these. */
async function pass(page: Page, entries: PageEntry[], d: Seeded): Promise<void> {
  for (const entry of entries) expect((await page.request.get(addressOf(entry, d))).status(), entry.name).toBe(entry.status);
}

test.describe('in an app of its own', () => {
  test.use(inOwnApp);
  for (const [how, as] of Object.entries(typed)) {
    for (const size of [wide, tablet, phone, { width: 320, height: 640 }]) {
      for (const [i, ten] of tens.entries()) {
        test(`GRD-AC27, GRD-AC28: ${how}: every page of the app and its questions, ${size.width} px wide, from "${ten[0].name}"`, async ({ page, ownApp, allowStatus }) => {
          await page.setViewportSize(size);
          const d = await named(page, ownApp, as);
          await pass(page, tens.slice(0, i).flat(), d);
          const wrong: string[] = [];
          for (const entry of ten) {
            await open(page, allowStatus, { ...entry, signedIn: false, shows: undefined }, d); // as who signed in above
            if (entry.name === 'new email to a waitlist') {
              await page.getByLabel('Subject').fill(as.text('We open'));
              await page.getByLabel('Text').fill(as.text('Today.'));
            }
            wrong.push(...(await look(page, entry.name, settings.includes(entry.name) ? whole(page) : undefined)));
          }
          expect(wrong).toEqual([]);
        });
      }

      test(`GRD-AC27, GRD-AC28: ${how}: an app let in, a chosen file and a new token, ${size.width} px wide`, async ({ page, ownApp }) => {
        await page.setViewportSize(size);
        const d = await named(page, ownApp, as);
        await pass(page, seededPages, d);
        const wrong: string[] = [];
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
