import { join } from 'node:path';
import type { Page, Route } from '@playwright/test';
import type { App } from './support/app.ts';
import { chance } from './support/chance.ts';
import { beside } from './support/happened.ts';
import { newForm } from './support/made.ts';
import { afterOneMore } from './support/open.ts';
import { drawer, heldPanel, main, rows } from './support/parts.ts';
import { focused, tabInto } from './support/read.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// What a yes deletes when the page changes while its question is open (T58): what the box named, and nothing else. It is
// judged by what is in the database. The rows that leave a list are in list-behind.spec.ts.

test.use(inOwnApp);

const changed = 'This changed while you were asked, so nothing was deleted.';
const tagged = 'lead';

/** The messages of an app, in the inbox of its one form and in the quarantine, which others change while a page is open. */
interface Data {
  form: string;
  /** A message so many minutes old, in the inbox with the tag or held: its id is "m-" or "h-" and the name. */
  arrives(name: string, minutes: number, held?: boolean): void;
  deletes(id: string): void;
  untags(id: string): void;
  ages(id: string, minutes: number): void;
  ids(): string[];
}

async function messages(page: Page, app: App, inbox: string[], held: string[]): Promise<Data> {
  await signIn(page);
  const form = await newForm(page, { name: 'Contact' });
  const file = join(app.folder, 'app.db');
  const run = (sql: string, ...values: (string | number)[]) => beside(file, (db) => { db.prepare(sql).run(...values); });
  const data: Data = {
    form,
    arrives(name, minutes, isHeld = false) {
      const [id, ago] = [`${isHeld ? 'h' : 'm'}-${name}`, `${Math.round(-60 * minutes)} seconds`];
      run("INSERT INTO submissions (id, form_id, data, created_at, is_held, held_at, spam_score, held_threshold, notified) VALUES (?, ?, ?, datetime('now', ?), ?, CASE WHEN ? THEN datetime('now', ?) ELSE '' END, ?, ?, ?)",
        id, form, JSON.stringify({ name, message: `A question from ${name}` }), ago, +isHeld, +isHeld, ago, isHeld ? 8 : 0, isHeld ? 6 : 0, +!isHeld);
      if (!isHeld) run('INSERT INTO tags (submission_id, form_id, key, name) VALUES (?, ?, ?, ?)', id, form, tagged, tagged);
    },
    deletes: (id) => { data.untags(id); run('DELETE FROM submissions WHERE id = ?', id); },
    untags: (id) => run('DELETE FROM tags WHERE submission_id = ?', id),
    ages: (id, minutes) => run("UPDATE submissions SET created_at = datetime('now', ?), held_at = CASE WHEN is_held THEN datetime('now', ?) ELSE '' END WHERE id = ?", `${Math.round(-60 * minutes)} seconds`, `${Math.round(-60 * minutes)} seconds`, id),
    ids: () => {
      let found: string[] = [];
      beside(file, (db) => { found = db.prepare('SELECT id FROM submissions ORDER BY id').all().map((row) => row['id'] as string); });
      return found;
    },
  };
  inbox.forEach((name, i) => data.arrives(name, 10 * (i + 1)));
  held.forEach((name, i) => data.arrives(name, 10 * (i + 1), true));
  return data;
}

const question = (page: Page) => page.locator('dialog.question[open]');
const saysYes = (page: Page) => question(page).getByRole('button', { name: /^Delete/ });
const wrote = (name: string) => `A question from ${name}`;

/** Holds back the answers that a page's script asks for at such an address, until they are let. */
async function late(page: Page, of: (url: URL) => boolean) {
  const waiting: Route[] = [];
  await page.route(of, (route) => (route.request().resourceType() === 'fetch' ? void waiting.push(route) : route.fallback()));
  return {
    waiting,
    /** Lets the first that waits, or the nth, and returns once the page has it. */
    async lets(n = 0) {
      const [route] = waiting.splice(n, 1);
      await route!.continue().catch(() => undefined);
      await route!.request().response().catch(() => undefined); // not to its end: the page reads none that it wants no more
      await afterOneMore(page, '/admin/forms');
    },
  };
}

for (const by of ['the mouse', 'the keyboard'] as const) {
  const press = async (page: Page, what: ReturnType<typeof saysYes>) => {
    if (by === 'the mouse') return what.click();
    await tabInto(page, what);
    await page.keyboard.press('Enter');
  };
  for (const [open, next] of [['Ada', 'Chen'], ['Chen', 'Ada']] as const) {
    test(`T58: in the quarantine ${next} comes late into the panel while ${open} is asked about: nobody is deleted, by ${by}`, async ({ page, ownApp }) => {
      const data = await messages(page, ownApp, [], ['Ada', 'Bela', 'Chen']);
      await page.goto('/admin/quarantine');
      const row = (name: string) => rows(page).getByRole('link', { name, exact: true });
      await row(open).click();
      await expect(heldPanel(page).getByText(wrote(open))).toBeVisible();
      const answers = await late(page, (url) => url.pathname === '/admin/quarantine');
      await row(next).click();
      await expect.poll(() => answers.waiting.length, `${next} is asked for`).toBe(1);
      const button = heldPanel(page).getByRole('button', { name: 'Delete', exact: true });
      if (by === 'the mouse') await button.click();
      else { await button.focus(); await page.keyboard.press('Enter'); }
      await expect(question(page)).toContainText('Delete this submission permanently?');
      await answers.lets();
      await expect(page.locator('#held-panel').getByText(wrote(next)), 'the panel has turned').toBeVisible();
      const says = await question(page).innerText();
      if (await saysYes(page).isVisible()) {
        const answered = page.waitForResponse((r) => r.request().method() === 'POST');
        await press(page, saysYes(page));
        await answered;
      }
      expect(data.ids(), 'what is there').toEqual(['h-Ada', 'h-Bela', 'h-Chen']);
      expect(says).toContain(changed);
      await expect(question(page).getByRole('button')).toHaveText(['Close']);
      await page.keyboard.press('Enter');
      await expect(question(page)).toHaveCount(0);
      await expect.poll(async () => (await focused(page)).where, 'the focus is on the panel').toBe('the open held message');

      await button.click();
      await expect(question(page), 'asked again, it is about the one that is open').toContainText('Delete this submission permanently?');
      await saysYes(page).click();
      await expect.poll(() => data.ids()).toEqual(['h-Ada', 'h-Bela', 'h-Chen'].filter((id) => id !== `h-${next}`));
    });
  }
}

test('T58: in the quarantine the same message comes late into the panel once more: a yes deletes it, and it alone', async ({ page, ownApp }) => {
  const data = await messages(page, ownApp, [], ['Ada', 'Bela', 'Chen']);
  await page.goto('/admin/quarantine');
  const row = rows(page).getByRole('link', { name: 'Bela', exact: true });
  await row.click();
  await expect(heldPanel(page).getByText(wrote('Bela'))).toBeVisible();
  const answers = await late(page, (url) => url.pathname === '/admin/quarantine');
  await row.click();
  await expect.poll(() => answers.waiting.length).toBe(1);
  await heldPanel(page).getByRole('button', { name: 'Delete', exact: true }).click();
  await heldPanel(page).evaluate((el) => { el.firstElementChild!.setAttribute('data-before', ''); });
  await answers.lets();
  await expect(page.locator('#held-panel [data-before]'), 'the panel is drawn anew').toHaveCount(0);
  await expect(question(page)).toContainText('Delete this submission permanently?');
  await saysYes(page).click();
  await expect.poll(() => data.ids()).toEqual(['h-Ada', 'h-Chen']);
});

test('T58: the panel is drawn anew behind its question, which is cancelled: the focus is on the same button in the panel', async ({ page, ownApp }) => {
  const data = await messages(page, ownApp, ['Ada', 'Bela', 'Chen'], []);
  await page.goto(`/admin/forms/${data.form}`);
  await rows(page).getByRole('link', { name: 'Bela' }).click();
  const answers = await late(page, (url) => url.pathname === '/admin/submissions/m-Bela/tag');
  await drawer(page).getByRole('button', { name: `Remove tag ${tagged}` }).click();
  await expect.poll(() => answers.waiting.length).toBe(1);
  await drawer(page).getByRole('button', { name: 'Delete submission' }).click();
  await answers.lets();
  await expect(page.locator('#drawer-root button[name="remove"]'), 'the panel is drawn anew').toHaveCount(0);
  await question(page).getByRole('button', { name: 'Cancel' }).click();
  await expect(question(page)).toHaveCount(0);
  await expect(drawer(page).getByRole('button', { name: 'Delete submission' })).toBeFocused();
  expect(data.ids()).toHaveLength(3);
});

test('T58: any field that a form would send otherwise by now, or another address or button, and a yes sends nothing', async ({ page, ownApp }) => {
  const data = await messages(page, ownApp, ['Ada'], []);
  const sent: string[] = [];
  await page.route('**/zz-*', (route) => { sent.push(`${route.request().method()} ${new URL(route.request().url()).pathname} ${route.request().postData() ?? ''}`); return route.fulfill({ status: 204 }); });
  const changes: Record<string, (form: HTMLFormElement) => void> = {
    'nothing': () => {},
    'a hidden field': (form) => { form.querySelector<HTMLInputElement>('[name="which"]')!.value = 'b'; },
    'one more field': (form) => { form.insertAdjacentHTML('beforeend', '<input type="hidden" name="also" value="c">'); },
    'one field less': (form) => { form.querySelector('[name="which"]')!.remove(); },
    'the address': (form) => { form.setAttribute('action', '/zz-other'); },
    'the method': (form) => { form.setAttribute('method', 'get'); },
    'what the button sends': (form) => { form.querySelector('button')!.value = 'all'; },
    'where the button leads': (form) => { form.querySelector('button')!.setAttribute('formaction', '/zz-other'); },
    'a box of its own': (form) => { form.querySelector<HTMLInputElement>('[name="too"]')!.checked = true; },
  };
  for (const [what, change] of Object.entries(changes)) {
    await page.goto(`/admin/forms/${data.form}`);
    await main(page).evaluate((el) => {
      el.insertAdjacentHTML('beforeend', '<form id="zz" method="post" action="/zz-one" data-confirm="Sure?"><input type="hidden" name="which" value="a"><input type="checkbox" name="too" value="d"><button name="do" value="one">Delete</button></form>');
    });
    await page.locator('#zz button').click();
    await expect(question(page)).toContainText('Sure?');
    await page.locator('#zz').evaluate(change);
    if (what === 'nothing') {
      await saysYes(page).click();
      await expect.poll(() => sent).toEqual(['POST /zz-one which=a&do=one']);
      sent.length = 0;
      continue;
    }
    if (await saysYes(page).isVisible()) await saysYes(page).click({ timeout: 2_000 }).catch(() => undefined);
    await expect(question(page), what).toContainText(changed);
    await afterOneMore(page, '/admin/forms');
    expect(sent, what).toEqual([]);
  }
});


/** The messages of the page, by the links of their rows. */
const listed = (page: Page) =>
  main(page).locator('tbody tr a[href], a.recent-row').evaluateAll((all) => all.flatMap((a) => /(?:\/submissions\/|[?&]sel=)([hm]-\w+)/.exec(a.getAttribute('href')!)?.[1] ?? []));
const ticked = (page: Page) => main(page).locator('tbody input[type=checkbox]:checked').evaluateAll((all) => all.map((box) => (box as HTMLInputElement).value).sort());
const rowLink = (page: Page, id: string) => main(page).locator(`a[href*="/submissions/${id}"], a[href*="sel=${id}"]`).first();

for (const seed of [1, 2, 3, 4]) {
  test(`T58: played at random over the inbox, Home and the quarantine, seed ${seed}: what is deleted is what the box last named`, async ({ page, ownApp, allowStatus }) => {
    test.setTimeout(180_000);
    allowStatus(404); // a message that another person deleted meanwhile
    page.setDefaultTimeout(10_000);
    const next = chance(seed);
    const below = (n: number) => Math.floor(next() * n);
    const one = <T>(of: T[]) => of[below(of.length)]!;
    const names = (letter: string) => Array.from({ length: 8 }, (_, i) => `${letter}${i + 1}`);
    const data = await messages(page, ownApp, names('P'), names('Q'));
    const answers = await late(page, (url) => url.pathname.startsWith('/admin'));
    let [came, deleted, refused, fewer] = [0, 0, 0, 0];
    const did: string[] = [];
    const newer = () => `n${String(++came).padStart(3, '0')}`;

    /** What others do. A message whose page is being asked for stays, since that page would be another. */
    const meanwhile = () => {
      const asked = answers.waiting.map((route) => route.request().url());
      const free = data.ids().filter((id) => !asked.some((url) => url.includes(id)));
      let [what, id] = [one(['arrives', 'arrives', 'moves', 'is untagged', 'is deleted']), one(free)];
      if (what === 'arrives') {
        const held = next() < 0.5;
        id = `${held ? 'Q' : 'P'}${newer()}`;
        data.arrives(id, below(90) + 0.5, held);
      } else if (id) {
        if (what === 'moves') data.ages(id, below(90) + 0.5);
        if (what === 'is untagged') data.untags(id);
        if (what === 'is deleted') data.deletes(id);
      }
      did.push(`${id} ${what}`);
    };
    const letsAll = async () => {
      for (let n = 0; answers.waiting.length; n++) {
        if (n > 20) throw new Error(`it asks without end: ${did.join(', ')}; ${answers.waiting.map((r) => r.request().url()).join(' ')}`);
        await answers.lets();
      }
    };

    for (let round = 0; round < 30; round++) {
      while (data.ids().filter((id) => id.startsWith('m')).length < 6) data.arrives(`P${newer()}`, below(90) + 0.5);
      while (data.ids().filter((id) => id.startsWith('h')).length < 6) data.arrives(`Q${newer()}`, below(90) + 0.5, true);
      answers.waiting.length = 0;
      did.length = 0;
      const where = one(['the inbox', 'its tag', 'Home', 'the quarantine', 'the quarantine']);
      await page.goto({ 'the inbox': `/admin/forms/${data.form}`, 'its tag': `/admin/forms/${data.form}?tag=${tagged}`, 'Home': '/admin', 'the quarantine': '/admin/quarantine' }[where]!);
      did.push(where);
      const isHeld = where === 'the quarantine';
      const panel = isHeld ? heldPanel(page) : drawer(page);
      const nameIn = async () => /A question from (\w+)/.exec(await panel.innerText())?.[1];
      const there = async () => { const all = data.ids(); return (await listed(page)).filter((id) => all.includes(id)); };

      if (!(await there()).length) continue;
      if (where === 'Home' || next() < 0.7) {
        const id = one(await there());
        await rowLink(page, id).click();
        did.push(`${id} is opened`);
        await expect.poll(() => answers.waiting.length).toBeGreaterThan(0);
        await answers.lets();
        await expect.poll(nameIn, did.join(', ')).toBe(id.slice(2));
        if (next() < 0.5) await letsAll();
        if (next() < 0.6) meanwhile();
        // Something that is answered late, and may turn the panel.
        if (isHeld) {
          for (let n = below(3); n > 0; n--) {
            const other = one(await there());
            await rowLink(page, other).click();
            did.push(`${other} is asked for`);
          }
        } else {
          const step = panel.locator('a[data-step]');
          const to = (await step.count()) ? await step.nth(below(await step.count())) : undefined;
          const target = to && /submissions\/([hm]-\w+)/.exec((await to.getAttribute('href'))!)![1]!;
          const what = one(['a step', 'its tag', 'closed', 'nothing']);
          if (what === 'a step' && to && data.ids().includes(target!)) { await to.click(); did.push(`${target} is asked for`); }
          if (what === 'its tag' && (await panel.locator('button[name="remove"]').count())) { await panel.locator('button[name="remove"]').first().click(); did.push('its tag is taken off'); }
          if (what === 'closed' && where !== 'Home') {
            await page.keyboard.press('Escape');
            await expect(drawer(page).getByRole('dialog')).toHaveCount(0);
            await page.waitForURL((url) => !url.pathname.includes('/submissions/'));
            did.push('closed');
          }
        }
      }

      // What is asked about, as somebody who presses the button sees it.
      let about: string[] = [];
      const open = isHeld || (await drawer(page).getByRole('dialog').count()) > 0;
      const how = !isHeld && open ? 'the panel' : one(isHeld ? ['the panel', 'the panel', 'the bar'] : ['a row', 'the bar']);
      if (how === 'the panel') {
        about = [`${isHeld ? 'h' : 'm'}-${await nameIn()}`];
        await panel.getByRole('button', { name: /^Delete/ }).click();
      } else {
        const some = await listed(page);
        if (how === 'a row') {
          about = [one(some)];
          await main(page).locator('tbody tr').filter({ has: page.locator(`a[href*="/submissions/${about[0]}"]`) }).getByRole('button', { name: /^Delete/ }).click();
        } else {
          for (const id of new Set([one(some), one(some), one(some)])) await main(page).locator('tbody tr').filter({ has: page.locator(`input[value="${id}"]`) }).locator('label').click();
          about = await ticked(page);
          await main(page).locator('[data-bulk-action]').filter({ hasText: 'Delete' }).click();
        }
      }
      did.push(`Delete of ${about.join(' and ')} by ${how}`);
      await expect(question(page), did.join(', ')).toContainText('Delete');

      for (let n = below(5); n > 0; n--) {
        if (next() < 0.5) meanwhile();
        else if (answers.waiting.length) {
          const at = below(answers.waiting.length);
          did.push(`the answer to ${new URL(answers.waiting[at]!.request().url()).pathname + new URL(answers.waiting[at]!.request().url()).search} comes`);
          await answers.lets(at);
        }
      }

      const when = `seed ${seed}, round ${round}: ${did.join(', ')}`;
      const says = await question(page).innerText();
      const before = data.ids();
      if (says.includes(changed)) {
        refused++;
        await expect(question(page).getByRole('button'), when).toHaveText(['Close']);
        await page.keyboard.press('Enter');
        await expect(question(page), when).toHaveCount(0);
        await afterOneMore(page, '/admin/forms');
        expect(data.ids(), when).toEqual(before);
        continue;
      }
      let named = about;
      const many = /Delete (\d+) /.exec(says);
      if (how === 'the bar') {
        named = await ticked(page);
        expect(named.length, `${when}: how many it names`).toBe(Number(many![1]));
        expect(about, `${when}: no other is ticked`).toEqual(expect.arrayContaining(named));
        if (named.length < about.length) fewer++;
      }
      const answered = page.waitForEvent('framenavigated');
      await saysYes(page).click();
      await answered;
      await page.waitForLoadState();
      expect(before.filter((id) => !data.ids().includes(id)), `${when}: it says "${says.trim().split('\n')[0]}"`).toEqual(before.filter((id) => named.includes(id)));
      deleted++;
    }
    expect({ deleted: deleted > 5, refused: refused > 0 }, `${deleted} times something was deleted, ${refused} times it had changed, ${fewer} times fewer were left`).toEqual({ deleted: true, refused: true });
    test.info().annotations.push({ type: 'played', description: `${deleted} deleted, ${refused} refused, ${fewer} fewer` });
  });
}
