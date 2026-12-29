import { join } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import type { Page } from '@playwright/test';
import { phone, wide } from './support/expect.ts';
import { getsOne, gives, newForm, write } from './support/made.ts';
import { pages } from './support/pages.ts';
import { naming } from './support/naming.ts';
import { bar, drawer, heldPanel, main, notices, rows } from './support/parts.ts';
import { seed, type Seeded } from './support/seed.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// What a person finds after something: after "Back", after a reload, and after an action that loads the page again (T11).
// Each test finds the pages it is about itself, so that a new one is looked at too.

/** The addresses of an app in use whose page has something, one for each kind of page. Asking for a message reads it. */
async function pagesWith(page: Page, d: Seeded, has: RegExp): Promise<string[]> {
  const found: string[] = [];
  for (const entry of pages.filter((p) => p.data === 'seeded')) {
    const path = typeof entry.path === 'string' ? entry.path : entry.path(d);
    if (has.test(await (await page.request.get(path)).text())) found.push(path);
  }
  return found;
}

/** The page with its menu and its own look, and not a piece of it alone. */
async function isWhole(page: Page, when: string): Promise<void> {
  await expect(main(page), when).toBeVisible();
  await expect(page.locator('link[rel="stylesheet"]'), when).not.toHaveCount(0);
  await expect(page.getByRole('navigation').first(), when).toBeAttached();
}

for (const scripts of [true, false]) {
  test.describe(`with JavaScript ${scripts ? 'on' : 'off'}`, () => {
    test.use({ ...inOwnApp, javaScriptEnabled: scripts });

    test('T11 U2: after "Back" and after a reload no row of a list is ticked, and the bar says so', async ({ page, ownApp }) => {
      const seeded = await seed(ownApp);
      await signIn(page);
      const lists = await pagesWith(page, seeded, /<tbody[\s\S]*<input type="checkbox"/);
      expect(lists.length, `lists with tick boxes: ${lists}`).toBeGreaterThanOrEqual(2);
      for (const path of new Set(lists.map((l) => l.split('?')[0]!))) {
        for (const [how, again] of Object.entries({
          'after "Back"': async (): Promise<void> => { await page.goto('/admin/account'); await page.goBack(); },
          'after a reload': async (): Promise<void> => void (await page.reload()),
        })) {
          await page.goto(path);
          await rows(page).first().locator('label').click();
          await expect(rows(page).getByRole('checkbox', { checked: true })).toHaveCount(1);
          await again();
          await expect(rows(page), `${path} ${how}`).not.toHaveCount(0);
          await expect.soft(main(page).getByRole('checkbox', { checked: true }), `${path} ${how}: ticked`).toHaveCount(0);
          if (!scripts) continue;
          await expect.soft(main(page).getByText(/^\d+ selected$/), `${path} ${how}`).toHaveText('0 selected');
          await expect.soft(bar(page).getByRole('button').and(page.locator(':enabled')), `${path} ${how}: buttons with nothing to do`).toHaveCount(0);
        }
      }
    });
  });
}

test.describe('in an app of its own', () => {
  test.use(inOwnApp);

  /** Signs in and makes a form with as many messages in its inbox as in the quarantine. */
  async function both(page: Page, n: number): Promise<{ inbox: string; quarantine: string }> {
    await signIn(page);
    const form = await newForm(page, { name: 'Contact' });
    const many = Array.from({ length: n }, (_, i) => ({ name: `Person ${i}`, email: `person${i}@example.com` }));
    await write(page, form, many.map((m, i) => ({ ...m, message: `Please call me about order ${i}` })));
    await write(page, form, many.map((m, i) => ({ ...m, message: `Look at this <a href="http://example.com/${i}">offer</a>` })));
    return { inbox: `/admin/forms/${form}`, quarantine: '/admin/quarantine' };
  }

  test('T11 U1: "Back" to a page that was asked for in pieces shows all of it', async ({ page, ownApp }) => {
    const seeded = await seed(ownApp); // what is opened is read, so not in the app that others look at
    await page.setViewportSize(wide);
    await signIn(page);
    const kinds = new Set<string>();
    for (const path of await pagesWith(page, seeded, /data-(?:drawer|held-link)(?!-)\b/)) {
      await page.goto(path);
      const opens = page.locator('a[data-drawer], a[data-held-link]').filter({ visible: true }).first();
      const kind = (await opens.getAttribute('href'))!.replace(/[0-9a-f-]{36}/g, '*').split(/[?#]/)[0]!;
      if (kinds.has(kind)) continue;
      kinds.add(kind);
      const asked = page.waitForResponse((r) => !!r.request().headers()['x-fragment']);
      await opens.click();
      await (await asked).finished();
      await expect(page.locator('#drawer-root .drawer').or(heldPanel(page).getByRole('heading')).first()).toBeVisible();
      await expect.poll(() => page.evaluate(() => location.pathname + location.search), 'the address is that of what is open').toContain((await opens.getAttribute('href'))!.split('#')[0]!);
      await page.goto('/admin/account');
      await page.goBack();
      await isWhole(page, `${kind}, opened from ${path}, after leaving it and "Back"`);
    }
    expect([...kinds].length, `kinds of pieces: ${[...kinds]}`).toBeGreaterThanOrEqual(3);
  });

  test('T11 U1: "Back" after a message was opened and deleted or given back shows a whole page', async ({ page, allowStatus }) => {
    const { inbox, quarantine } = await both(page, 3);
    allowStatus(404); // the message is gone
    await page.goto(inbox);
    await rows(page).first().getByRole('link').click();
    await drawer(page).getByRole('button', { name: 'Delete submission' }).click();
    await page.locator('dialog').getByRole('button', { name: 'Delete submission' }).click();
    await expect(page.getByText('Submission deleted.', { exact: true })).toBeVisible();
    await page.goBack();
    await expect(page.getByRole('heading', { name: 'Page not found' }).or(rows(page).first())).toBeVisible();
    await expect(page.locator('link[rel="stylesheet"]'), 'the inbox: a page with its look').not.toHaveCount(0);
    for (const button of ['Not spam', 'Delete']) {
      await page.goto(quarantine);
      const name = await rows(page).first().getByRole('link').innerText();
      const asked = page.waitForURL((url) => url.searchParams.has('sel'));
      await rows(page).first().getByRole('link').click();
      await asked;
      await heldPanel(page).getByRole('button', { name: button, exact: true }).click();
      if (button === 'Delete') await page.getByRole('dialog').getByRole('button', { name: 'Delete', exact: true }).click();
      await expect(rows(page).getByRole('link', { name, exact: true })).toHaveCount(0);
      await page.goBack();
      await isWhole(page, `the quarantine, "Back" after "${button}"`);
    }
  });

  test('T11 U2: the question says how many are deleted, and it is as many as are ticked', async ({ page }) => {
    const { inbox, quarantine } = await both(page, 4);
    for (const [path, what] of [[inbox, 'submission'], [quarantine, 'held submission']] as const) {
      const asks = async (n: number, when: string) => {
        await expect(rows(page).getByRole('checkbox', { checked: true }), when).toHaveCount(n);
        await expect(main(page).getByText(/^\d+ selected$/), when).toHaveText(`${n} selected`);
        await bar(page).getByRole('button', { name: 'Delete', exact: true }).click();
        const says = `Delete ${n} ${what}${n === 1 ? '' : 's'}? This cannot be undone.`;
        await expect(page.getByRole('dialog').getByText(says, { exact: true }), `${path}, ${when}`).toBeVisible();
        await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
      };
      await page.goto(path);
      const label = (n: number) => rows(page).nth(n).locator('label');
      await label(1).click();
      await asks(1, 'one ticked');
      await label(0).click();
      await label(3).click();
      await asks(3, 'three ticked');
      await bar(page).locator('label').click();
      await asks(4, 'all ticked');
      await label(2).click();
      await asks(3, 'one of them not');
      await page.goto(`${inbox}/edit`);
      await page.goBack();
      await label(2).click();
      await asks(1, 'one ticked after "Back"');
      await bar(page).getByRole('button', { name: 'Delete', exact: true }).click();
      await page.getByRole('dialog').getByRole('button', { name: 'Delete', exact: true }).click();
      await expect(page.getByText(path === inbox ? 'Submission deleted.' : '1 submission deleted.', { exact: true })).toBeVisible();
      await expect(rows(page), `${path}: as many as it said`).toHaveCount(3);
    }
  });

  test('E11: the question before the ticked ones are deleted says how many download links stop, and none where none does', async ({ page, ownApp }) => {
    await signIn(page);
    const form = await newForm(page, { name: 'Contact' });
    await write(page, form, [{ name: 'Before', email: 'before@example.com', message: 'I came before there was anything' }]);
    await gives(page, form, { name: 'Price list 2027.pdf', content: Buffer.from('a list') });
    for (const name of ['Ada', 'Grace', 'Mary']) await getsOne(page, form, { name, email: `${name.toLowerCase()}@example.com` });
    // Mary's keys are over.
    const db = (...does: string[]) => {
      const file = new DatabaseSync(join(ownApp.folder, 'app.db'), { timeout: 5_000 });
      try { for (const one of does) file.exec(one); } finally { file.close(); }
    };
    const over = `until = datetime('now', '-1 hours') WHERE submission_id = (SELECT id FROM submissions WHERE data LIKE '%mary@%')`;
    db(`UPDATE gifts SET ${over}`, `UPDATE gift_keys SET ${over}`);
    const [one, several] = [' Their download link stops working, too.', ' Their download links stop working, too.'];
    for (const [path, what] of [[`/admin/forms/${form}`, 'submission'], ['/admin/quarantine', 'held submission']] as const) {
      if (path === '/admin/quarantine') db(`UPDATE submissions SET is_held = 1, held_at = datetime('now')`); // marked by hand
      await page.goto(path);
      await expect(rows(page)).toHaveCount(4);
      const label = (name: string) => rows(page).filter({ hasText: path === '/admin/quarantine' ? name : `${name.toLowerCase()}@example.com` }).locator('label');
      const asks = async (when: string, n: number, more: string) => {
        await expect(rows(page).getByRole('checkbox', { checked: true }), when).toHaveCount(n);
        await bar(page).getByRole('button', { name: 'Delete', exact: true }).click();
        await expect(page.getByRole('dialog').getByText(`Delete ${n} ${what}${n === 1 ? '' : 's'}? This cannot be undone.${more}`, { exact: true }), `${path}, ${when}`).toBeVisible();
        await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
      };
      await label('Before').click();
      await asks('one that got nothing', 1, '');
      await label('Mary').click();
      await asks('and one whose link is over', 2, '');
      await label('Ada').click();
      await asks('and one whose link works', 3, one);
      await bar(page).locator('label').click();
      await asks('all of them', 4, several);
      await label('Before').click();
      await label('Mary').click();
      await asks('two whose links work', 2, several);
      await label('Grace').click();
      await asks('one whose link works', 1, one);
      await label('Ada').click();
      await label('Before').click();
      await asks('again one that got nothing', 1, '');
    }
  });

  for (const scripts of [true, false]) {
    test.describe(`JavaScript ${scripts ? 'on' : 'off'}`, () => {
      test.use({ javaScriptEnabled: scripts });

      test('T11 U4: after an action the focus is on the notice that says what happened', async ({ page }) => {
        const { inbox, quarantine } = await both(page, 6);
        const yes = async () => {
          if (scripts) await page.getByRole('dialog').getByRole('button').first().click();
        };
        const open = (button: string) => async () => { await heldPanel(page).getByRole('button', { name: button, exact: true }).click(); };
        const picked = (button: string, asks: boolean) => async () => {
          await rows(page).nth(1).locator('label').click();
          await bar(page).getByRole('button', { name: button, exact: true }).click();
          if (asks) await yes();
        };
        const rule = (value: string) => async () => {
          await main(page).getByLabel('Rule to block').fill(value);
          await main(page).getByRole('button', { name: 'Block', exact: true }).click();
        };
        const steps: [path: string, what: string, act: () => Promise<void>, says: RegExp][] = [
          [quarantine, 'Block this sender', open('Block this sender'), /^Rule added\./],
          [quarantine, 'Block this sender, a second time', open('Block this sender'), /already exists/],
          [quarantine, 'Block this IP address', open('Block this IP address'), /^Rule added\./],
          [quarantine, 'Always allow this sender', open('Always allow this sender'), /^Rule added\./],
          [quarantine, 'Report a mistake', open('Report a mistake'), /false positive/],
          [quarantine, 'Not spam, ticked', picked('Not spam', false), /^1 submission\b.*\bunread/],
          [quarantine, 'Delete, ticked', picked('Delete', true), /^1 submission deleted\./],
          [inbox, 'Delete, ticked', picked('Delete', true), /^Submission deleted\./],
          ['/admin/rules', 'a rule is added', rule('spam.example@example.com'), /^Rule added\./],
          ['/admin/rules', 'a rule is removed', async () => main(page).getByRole('button', { name: naming('Remove rule ', 'spam.example@example.com') }).click(), /^Rule removed\./],
          [`${inbox}/edit`, 'settings are saved', async () => main(page).getByRole('button', { name: 'Save changes' }).click(), /saved/i],
          [quarantine, 'Empty quarantine', async () => { await main(page).getByRole('button', { name: 'Empty quarantine' }).click(); await yes(); }, /^\d submissions deleted\./],
        ];
        if (!scripts) {
          const nothing = async () => { await bar(page).getByRole('button', { name: 'Delete', exact: true }).click(); };
          steps.unshift([quarantine, 'Delete with nothing ticked', nothing, /^(?!The default password)./], [inbox, 'Delete with nothing ticked', nothing, /^(?!The default password)./]);
        }
        const wrong: string[] = [];
        for (const [path, what, act, says] of steps) {
          await page.setViewportSize(wide);
          await page.goto(path);
          await act();
          await expect.poll(async () => (await notices(page).allInnerTexts()).map((s) => s.trim()), `${path}: ${what}`).toContainEqual(expect.stringMatching(says));
          const at = () => page.evaluate(() => {
            const el = document.activeElement!;
            const { top, bottom } = el.getBoundingClientRect();
            const notice = el.closest('.notice')?.textContent?.replace(/\s+/g, ' ').trim() ?? `none, but <${el.tagName.toLowerCase()}> ${el.textContent!.trim().slice(0, 30)}`;
            return { notice, seen: top >= 0 && bottom <= innerHeight };
          });
          await expect.poll(at, `${path}: ${what}: the focus`).toEqual({ notice: expect.stringMatching(says), seen: true }).catch((e: Error) => wrong.push(e.message));
        }
        expect(wrong).toEqual([]);
      });

      test('T11 U4: after a rule was refused the focus is on its field, which is tied to the reason', async ({ page }) => {
        await signIn(page);
        for (const size of [wide, phone]) {
          await page.setViewportSize(size);
          for (const [field, button, value] of [['Rule to block', 'Block', 'not an address'], ['Keyword to add', 'Add', 'a'], ['Address to allow', 'Allow', 'nobody']] as const) {
            await page.goto('/admin/rules');
            await main(page).getByLabel(field).fill(value);
            await main(page).getByRole('button', { name: button, exact: true }).click();
            await expect(main(page).getByLabel(field), field).toHaveValue(value);
            await expect(main(page).getByLabel(field), field).toBeFocused();
            await expect(main(page).getByLabel(field), field).toBeInViewport({ ratio: 1 });
            await expect(main(page).getByLabel(field), field).toHaveAccessibleDescription(/^[A-Z].{15,}\.$/);
          }
        }
      });
    });
  }
});
