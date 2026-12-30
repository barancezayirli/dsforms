import { join } from 'node:path';
import type { Page } from '@playwright/test';
import { expectNoSidewaysScroll, phone, slides, wide } from './support/expect.ts';
import { beside } from './support/happened.ts';
import { newForm, tag, write } from './support/made.ts';
import { manyTags } from './support/many-tags.ts';
import { afterOneMore } from './support/open.ts';
import { button, drawer, field, main, rowOf, rows, says, senders } from './support/parts.ts';
import { focused, readPage, tabTo } from './support/read.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// The tags on messages (T51): what only a browser shows. What the pages say is in message_tags_test.go and
// inbox_tags_test.go, how they look in look.spec.ts by the states in support/pages.ts, and that they work without a script
// in no-script.spec.ts.

test.use(inOwnApp);

/** The line over the list, as somebody reads it: each tag with its number. */
const line = (page: Page) => main(page).getByRole('navigation', { name: 'Filter by tag' }).getByRole('link');

/** A new form with a message of each of these people, whose list is open: its address, and the message of each. */
async function inbox(page: Page, people: string[]): Promise<{ path: string; ids: Record<string, string> }> {
  await signIn(page);
  const form = await newForm(page, { name: 'Contact' });
  await write(page, form, people.map((name) => ({ name, message: `A question from ${name}` })));
  const path = `/admin/forms/${form}`;
  await page.goto(path);
  const ids: Record<string, string> = {};
  for (const name of people) ids[name] = /\/submissions\/([^/?]+)/.exec((await rowOf(page, name).getByRole('link', { name }).getAttribute('href'))!)![1]!;
  return { path, ids };
}

/** Marks the page that is loaded now, and says whether it is still that one: nothing was loaded anew. */
const staysLoaded = async (page: Page) => {
  await page.evaluate(() => { document.documentElement.dataset.loaded = 'before'; });
  return () => page.evaluate(() => document.documentElement.dataset.loaded === 'before');
};

/** What the list says is what it says when it is loaded again. */
const isUpToDate = async (page: Page) => {
  const now = (await readPage(page)).text;
  await page.reload();
  expect(now, 'the same as when it is loaded again').toBe((await readPage(page)).text);
};

test('TAG-AC1, TAG-AC2: a tag is put on and taken off with the keyboard, in the panel, and the list behind it has it at once', async ({ page }) => {
  const { path } = await inbox(page, ['Ada', 'Kenji']);
  const ticked = rowOf(page, 'Kenji').getByRole('checkbox');
  await rowOf(page, 'Kenji').locator('label').click();
  await expect(ticked).toBeChecked();
  const same = await staysLoaded(page);
  await rowOf(page, 'Ada').getByRole('link', { name: 'Ada' }).focus();
  await page.keyboard.press('Enter');
  await expect(drawer(page).getByText('A question from Ada')).toBeVisible();
  await tabTo(page, /^New tag$/);
  await page.keyboard.type('Sales lead');
  await page.keyboard.press('Enter');
  await expect(drawer(page).getByRole('button', { name: 'Remove tag Sales lead', exact: true })).toBeVisible();
  await expect.poll(async () => (await focused(page)).name, 'the next one can be typed').toMatch(/^New tag$/);
  await page.keyboard.type('big order');
  await page.keyboard.press('Enter');
  await expect(drawer(page).getByRole('button', { name: /^Remove tag / })).toHaveCount(2);
  await expect(line(page), 'the line behind the panel').toHaveText([/^\s*All\s*2\s*$/, /^\s*big order\s*1\s*$/, /^\s*Sales lead\s*1\s*$/]);
  await expect(rowOf(page, 'Ada'), 'its row').toContainText('Sales lead');

  await tabTo(page, /^Remove tag big order$/);
  await page.keyboard.press('Enter');
  await expect(drawer(page).getByRole('button', { name: /^Remove tag / })).toHaveCount(1);
  await expect.poll(() => focused(page), 'the focus stays there and can be seen').toMatchObject({ where: 'the panel', shown: true });
  await expect(line(page)).toHaveText([/^\s*All\s*2\s*$/, /^\s*Sales lead\s*1\s*$/]);

  await page.keyboard.press('Escape');
  await expect(drawer(page).getByRole('dialog')).toHaveCount(0);
  await page.waitForURL((url) => url.pathname === path);
  expect(await same(), 'nothing was loaded anew').toBe(true);
  await expect(ticked, 'what was picked stays so').toBeChecked();
  await rowOf(page, 'Kenji').locator('label').click();
  await isUpToDate(page);
});

test('TAG-AC2: the last message of a tag is untagged in its filter, and the list says that nothing has it', async ({ page }) => {
  const { path, ids } = await inbox(page, ['Ada', 'Kenji', 'Omar']);
  await tag(page, ids['Ada']!, 'big order', 'urgent');
  await tag(page, ids['Kenji']!, 'big order');
  await page.goto(`${path}?tag=big+order`);
  expect((await senders(page)).sort()).toEqual(['Ada', 'Kenji']);
  const same = await staysLoaded(page);
  const untags = async (who: string) => {
    await rowOf(page, who).getByRole('link', { name: who }).click();
    await drawer(page).getByRole('button', { name: 'Remove tag big order', exact: true }).click();
    await expect(drawer(page).getByRole('button', { name: 'Remove tag big order', exact: true })).toHaveCount(0);
  };
  await untags('Kenji');
  await expect(line(page)).toHaveText([/^\s*All\s*3\s*$/, /^\s*big order\s*1\s*$/, /^\s*urgent\s*1\s*$/]);
  await page.keyboard.press('Escape');
  await expect(drawer(page).getByRole('dialog')).toHaveCount(0);
  await expect(rows(page), 'one is left').toHaveCount(1);

  await untags('Ada');
  await page.keyboard.press('Escape');
  await expect(drawer(page).getByRole('dialog')).toHaveCount(0);
  await expect(main(page).getByRole('link', { name: 'See all messages' }), 'T58: no row is left to have the focus').toBeFocused();
  await expect(main(page).getByRole('heading', { name: /^Nothing has the tag/ })).toContainText('big order');
  await expect(rows(page)).toHaveCount(0);
  await expect(line(page)).toHaveText([/^\s*All\s*3\s*$/, /^\s*urgent\s*1\s*$/]);
  expect(await same(), 'nothing was loaded anew').toBe(true);
  expect(new URL(page.url()).search, 'it is the filter still').toBe('?tag=big+order');
  await main(page).getByRole('link', { name: 'See all messages' }).click();
  await expect(rows(page)).toHaveCount(3);
});

test('TAG-R1: a tag that is refused in the panel says why there, and the message stays open', async ({ page }) => {
  await inbox(page, ['Ada']);
  await rowOf(page, 'Ada').getByRole('link', { name: 'Ada' }).click();
  await drawer(page).getByLabel('New tag', { exact: true }).fill('https://shop.example');
  await drawer(page).getByRole('button', { name: 'Add', exact: true }).click();
  await expect(drawer(page).getByText("A tag has only letters, digits, blanks and - _ / & . ' in it.")).toBeVisible();
  await expect(drawer(page).getByText('A question from Ada')).toBeVisible();
  await expect(drawer(page).getByRole('button', { name: /^Remove tag / })).toHaveCount(0);
});

test('TAG-AC1: a tag that is answered late does not come into the message opened after it', async ({ page }) => {
  const { ids, path } = await inbox(page, ['Ada', 'Kenji']);
  let release = () => {};
  const late = new Promise<void>((go) => { release = go; });
  let sent = false;
  let answered = () => {};
  const done = new Promise<void>((is) => { answered = is; });
  await page.route((url) => url.pathname === `/admin/submissions/${ids['Ada']}/tag`, async (route) => {
    sent = true;
    await late;
    await route.continue().catch(() => undefined);
    answered();
  });
  await rowOf(page, 'Ada').getByRole('link', { name: 'Ada' }).click();
  await drawer(page).getByLabel('New tag', { exact: true }).fill('sales lead');
  await drawer(page).getByRole('button', { name: 'Add', exact: true }).click();
  await expect.poll(() => sent, 'the tag is sent').toBe(true);
  await page.keyboard.press('Escape');
  await rowOf(page, 'Kenji').getByRole('link', { name: 'Kenji' }).click();
  await expect(drawer(page).getByText('A question from Kenji')).toBeVisible();
  release();
  await done;
  await expect(rowOf(page, 'Ada'), 'it was kept, and its row says so').toContainText('sales lead');
  await afterOneMore(page, path);
  await expect(drawer(page).getByText('A question from Kenji')).toBeVisible();
  await expect(drawer(page).getByRole('button', { name: /^Remove tag / })).toHaveCount(0);
});

const refusedTag = "A tag has only letters, digits, blanks and - _ / & . ' in it.";

test('TAG-R1: what is half typed for a new tag stays when another is taken off', async ({ page }) => {
  const { ids } = await inbox(page, ['Ada']);
  await tag(page, ids['Ada']!, 'big order', 'urgent');
  await page.reload();
  await rowOf(page, 'Ada').getByRole('link', { name: 'Ada' }).click();
  await drawer(page).getByLabel('New tag', { exact: true }).fill('sales le');
  await drawer(page).getByRole('button', { name: 'Remove tag big order', exact: true }).click();
  await expect(drawer(page).getByRole('button', { name: /^Remove tag / })).toHaveCount(1);
  await expect(drawer(page).getByLabel('New tag', { exact: true })).toHaveValue('sales le');
  await drawer(page).getByLabel('New tag', { exact: true }).press('End');
  await page.keyboard.type('ad');
  await page.keyboard.press('Enter');
  await expect(drawer(page).getByRole('button', { name: 'Remove tag sales lead', exact: true })).toBeVisible();
  await expect(drawer(page).getByLabel('New tag', { exact: true }), 'it was put on, and the field is free').toHaveValue('');
});

for (const scripts of [true, false]) {
  test.describe(`on the message's own page, JavaScript ${scripts ? 'on' : 'off'}`, () => {
    test.use({ javaScriptEnabled: scripts });
    test('TAG-R1, TAG-R2: a tag that is refused stays in the field as it was typed', async ({ page }) => {
      const { path, ids } = await inbox(page, ['Ada']);
      await page.goto(`${path}/submissions/${ids['Ada']}`);
      for (const typed of ['https://shop.example/?a=1&b=2#c', '"><img src=x>']) {
        await field(page, 'New tag').fill(typed);
        await button(page, 'Add').click();
        await says(page, refusedTag);
        await expect(field(page, 'New tag')).toHaveValue(typed);
      }
      await field(page, 'New tag').fill('sales lead');
      await button(page, 'Add').click();
      await expect(button(page, 'Remove tag sales lead')).toBeVisible();
      await expect(field(page, 'New tag'), 'it was put on, and the field is free').toHaveValue('');
    });
  });
}

test('GRD-R12: the buttons over a message stay at the top as it is read, but where the head of the page stays there', async ({ page }) => {
  await signIn(page);
  const form = await newForm(page, { name: 'Contact' });
  await write(page, form, [{ name: 'Ada', message: 'A long question. '.repeat(600) }]);
  await page.goto(`/admin/forms/${form}`);
  await page.goto((await rowOf(page, 'Ada').getByRole('link', { name: 'Ada' }).getAttribute('href'))!);
  const seen = { head: 0, buttons: 0 };
  for (const width of [320, 390, 640, 700, 768, 900, 1000, 1280]) {
    await page.setViewportSize({ width, height: 700 });
    await page.evaluate(() => window.scrollTo({ top: 1500, behavior: 'instant' }));
    const at = await page.evaluate(() => {
      const box = (what: string) => { const { top, bottom } = document.querySelector(what)!.getBoundingClientRect(); return { top: Math.round(top), bottom: Math.round(bottom) }; };
      return { scrolled: Math.round(scrollY), head: box('header.header'), buttons: box('.drawer-toolbar') };
    });
    expect(at.scrolled, `${width} px: it is scrolled`).toBe(1500);
    const headStays = at.head.bottom > 0;
    seen[headStays ? 'head' : 'buttons']++;
    if (headStays) expect.soft(at.buttons.bottom, `${width} px: the head stays, and they are not under it`).toBeLessThanOrEqual(0);
    else expect.soft(at.buttons.top, `${width} px: they stay at the top`).toBe(0);
  }
  expect(seen.head, 'widths at which the head stays').toBeGreaterThan(0);
  expect(seen.buttons, 'widths at which it does not').toBeGreaterThan(0);
});

test.describe('L1: more tags than there is room for', () => {
  const many = 36;
  const name = (n: number) => `tag number ${String(n).padStart(2, '0')}`;
  /** The links of the line, how much of each is in sight in its height, and the box they are scrolled in. */
  const measured = (page: Page) => main(page).locator(slides).evaluate((nav) => {
    const box = nav.getBoundingClientRect();
    const links = [...nav.querySelectorAll('a')].map((a) => {
      const { left, right, top, bottom } = a.getBoundingClientRect();
      return { name: a.textContent!.replace(/\s+/g, ' ').trim(), chosen: a.hasAttribute('aria-current'), top: Math.round(top), part: Math.max(0, Math.min(bottom, box.bottom) - Math.max(top, box.top)) / (bottom - top), inSight: left >= Math.max(0, box.left) - 1 && right <= Math.min(innerWidth, box.right) + 1 && top >= box.top - 1 && bottom <= box.bottom + 1 };
    });
    return { links, across: nav.scrollWidth - nav.clientWidth, down: nav.scrollHeight - nav.clientHeight };
  });
  /** How much of each row is in sight, from the first. */
  const rowsInSight = (links: { top: number; part: number }[]) => [...new Map(links.map(({ top, part }) => [top, part])).values()];
  for (const [size, lines] of [[phone, 1], [wide, 3]] as const) {
    test(`TAG-AC1, GRD-AC31: at ${size.width} px they take ${lines} line${lines > 1 ? 's' : ''}, the chosen one is in sight, and Tab reaches each`, async ({ page, ownApp }) => {
      await page.setViewportSize(size);
      const { path, ids } = await inbox(page, ['Ada', 'Kenji']);
      beside(join(ownApp.folder, 'app.db'), (db) => {
        const put = db.prepare('INSERT INTO tags (submission_id, form_id, key, name) VALUES (?, ?, ?, ?)');
        // The last ones have one message each, so they stand at the end of the line.
        for (let n = 1; n <= many; n++) for (const id of n > many - 2 ? [ids['Ada']!] : Object.values(ids)) put.run(id, path.split('/').at(-1)!, name(n), name(n));
      });
      for (const chosen of [undefined, name(many), name(20), name(1)]) {
        await page.goto(chosen ? `${path}?tag=${encodeURIComponent(chosen)}` : path);
        const when = `${chosen ?? 'All'} is chosen`;
        await expectNoSidewaysScroll(page);
        await expect.poll(async () => (await measured(page)).links.filter((a) => a.chosen), when).toEqual([expect.objectContaining({ name: expect.stringContaining(chosen ?? 'All'), inSight: true })]);
        const now = await measured(page);
        expect(now.links, 'all of them are there').toHaveLength(many + 1);
        const whole = new Set(now.links.filter((a) => a.inSight).map((a) => a.top)).size;
        // Scrolled to the chosen one, half a line can be cut at the top and half at the bottom.
        expect(chosen && lines > 1 ? [lines - 1, lines] : [lines], `${when}: whole lines in sight`).toContain(whole);
        if (lines === 1) expect(new Set(now.links.map((a) => a.top)).size, `${when}: lines in all`).toBe(1);
        expect(lines === 1 ? now.across : now.down, `${when}: the rest is scrolled within`).toBeGreaterThan(0);
        expect(lines === 1 ? now.down : now.across, `${when}: and the other way nothing is`).toBeLessThanOrEqual(1);
      }
      await page.goto(path);
      await line(page).first().focus();
      for (let n = 0; n <= many; n++) {
        if (n) await page.keyboard.press('Tab');
        await expect(line(page).nth(n), `after ${n} times Tab`).toBeFocused();
        await expect.poll(async () => { const { links } = await measured(page); return links[n]!.inSight && (await focused(page)).shown; }, `tag ${n} has the focus, and is in sight`).toBe(true);
      }
      await expectNoSidewaysScroll(page);
    });
  }

  test('F2 of the check of phase 5: where they are scrolled down, three rows are whole and the fourth is cut by half, so that one sees that there is more', async ({ page, ownApp }) => {
    const { path } = await inbox(page, ['Ada']);
    const form = path.split('/').at(-1)!;
    manyTags(join(ownApp.folder, 'app.db'), form, 60);
    for (const width of [1280, 1000, 768]) {
      await page.setViewportSize({ width, height: 800 });
      await page.goto(path);
      const now = await measured(page);
      expect(now.down, `${width} px: they are scrolled`).toBeGreaterThan(0);
      const rows = rowsInSight(now.links);
      const cut = rows.filter((part) => part > 0 && part < 0.99);
      expect(cut, `${width} px: one row is cut, of ${rows.map((part) => part.toFixed(2)).join(' ')}`).toHaveLength(1);
      expect(cut[0]!, `${width} px: by half`).toBeGreaterThan(0.3);
      expect(cut[0]!, `${width} px: by half`).toBeLessThan(0.7);
      expect(rows.findIndex((part) => part < 0.99), `${width} px: the rows over it are whole`).toBe(3);
    }
  });

  test('F2 of the check of phase 5: three rows have room, and are neither cut nor scrolled; one tag more, on a fourth, and they are', async ({ page, ownApp }) => {
    const { path } = await inbox(page, ['Ada']);
    const form = path.split('/').at(-1)!;
    const db = join(ownApp.folder, 'app.db');
    manyTags(db, form, 60);
    // As many as three rows have room for, by where the tags stand; the last of a fourth is taken away until it is gone.
    const rowsOf = async () => { await page.goto(path); const now = await measured(page); return { ...now, tops: [...new Set(now.links.map((a) => a.top))] }; };
    const all = await rowsOf();
    expect(all.tops.length, 'rows of all of them').toBeGreaterThan(4);
    const inRows = (n: number) => all.links.filter((a) => all.tops.indexOf(a.top) < n).map((a) => a.name.replace(/ \d+$/, ''));
    const keeps = (names: string[]) => beside(db, (db) => db.prepare(`DELETE FROM tags WHERE form_id = ? AND name NOT IN (${names.map(() => '?').join(', ')})`).run(form, ...names));
    const three = inRows(3);
    const four = all.links[three.length]!.name.replace(/ \d+$/, '');
    keeps([...three, four]);
    const more = await rowsOf();
    expect([more.tops.length, more.down > 0], 'a fourth row of one tag').toEqual([4, true]);
    expect(rowsInSight(more.links).slice(0, 3).every((part) => part > 0.99), 'the three are whole').toBe(true);
    expect(rowsInSight(more.links)[3]!, 'half of the fourth').toBeGreaterThan(0.4);
    expect(rowsInSight(more.links)[3]!, 'half of the fourth').toBeLessThan(0.6);
    keeps(three);
    const now = await rowsOf();
    expect([now.tops.length, now.down, rowsInSight(now.links).filter((part) => part < 0.99)], 'three rows exactly').toEqual([3, 0, []]);
  });

  for (const size of [phone, wide]) {
    test(`F2 of the check of phase 5, TAG-AC2: that they are the 200 most used is in sight at ${size.width} px, however far they are scrolled`, async ({ page, ownApp }) => {
      await page.setViewportSize(size);
      const { path } = await inbox(page, ['Ada']);
      const words = main(page).getByText('200 most used', { exact: true });
      manyTags(join(ownApp.folder, 'app.db'), path.split('/').at(-1)!, 199);
      await page.goto(path);
      await expect(line(page)).toHaveCount(200);
      await expect(words, 'nothing is left out').toHaveCount(0);
      beside(join(ownApp.folder, 'app.db'), (db) => db.prepare("INSERT INTO tags (submission_id, form_id, key, name) VALUES ('tagged-1', ?, 'one more', 'one more'), ('tagged-1', ?, 'and one', 'and one')").run(path.split('/').at(-1)!, path.split('/').at(-1)!));
      await page.goto(path);
      const inSight = async (when: string) => {
        await expect(words, when).toHaveCount(1);
        const seen = await words.evaluate((el, slides) => {
          const box = el.getBoundingClientRect();
          const nav = document.querySelector(slides)!.getBoundingClientRect();
          const at = document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
          return { shown: box.x >= 0 && box.right <= innerWidth && !!at && (el.contains(at) || at.contains(el)), scrolled: !!el.closest(slides), near: Math.min(Math.abs(box.top - nav.bottom), Math.abs(nav.top - box.bottom)) < 40 || (box.bottom > nav.top && box.top < nav.bottom) };
        }, slides);
        expect(seen, when).toEqual({ shown: true, scrolled: false, near: true });
      };
      await inSight('as the page comes');
      await main(page).locator(slides).evaluate((nav) => nav.scrollTo({ left: nav.scrollWidth, top: nav.scrollHeight, behavior: 'instant' }));
      await inSight('at the end of the tags');
      await main(page).locator(slides).evaluate((nav) => nav.scrollTo({ left: 0, top: 0, behavior: 'instant' }));
      await expectNoSidewaysScroll(page);
    });
  }
});

for (const javaScriptEnabled of [true, false]) {
  for (const size of [wide, phone]) {
    test.describe(`a message as a page of its own, with JavaScript ${javaScriptEnabled ? 'on' : 'off'}, at ${size.width}`, () => {
      test.use({ javaScriptEnabled, viewport: size });
      test('F5 of the check of phase 5, TAG-AC1: after a tag is put on or taken off one is at the tags again, and types the next', async ({ page }) => {
        await signIn(page);
        const form = await newForm(page, { name: 'Contact' });
        await write(page, form, [{ name: 'Ada', message: 'A long question.\n'.repeat(80) }]);
        await page.goto(`/admin/forms/${form}`);
        await page.goto((await rowOf(page, 'Ada').getByRole('link', { name: 'Ada' }).getAttribute('href'))!);
        const next = field(page, 'New tag');
        const isThere = async (when: string) => {
          if (javaScriptEnabled) await expect(next, `${when}, the focus is in the field`).toBeFocused();
          await expect(next, `${when}, the field is in sight`).toBeInViewport({ ratio: 1 });
        };
        await expect(next, 'one who opens it begins at the message').not.toBeFocused();
        await expect(next).not.toBeInViewport();
        await next.fill('sales lead');
        await next.press('Enter');
        await expect(button(page, 'Remove tag sales lead')).toHaveCount(1);
        await isThere('put on');
        await next.pressSequentially('big order');
        await button(page, 'Add').click();
        await expect(button(page, 'Remove tag big order')).toHaveCount(1);
        await isThere('with the button');
        await button(page, 'Remove tag sales lead').click();
        await expect(button(page, 'Remove tag sales lead')).toHaveCount(0);
        await isThere('taken off');
      });
    });
  }
}
