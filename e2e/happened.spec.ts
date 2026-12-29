import { join } from 'node:path';
import type { Page } from '@playwright/test';
import type { App } from './support/app.ts';
import { expectNoSidewaysScroll, phone, wide } from './support/expect.ts';
import { again, aHook, answered, beingTried, beside, fiveSteps, happened, pressesAgain, saysAllFive, steps, type Hook } from './support/happened.ts';
import { test as service } from './support/hosted.ts';
import { keptMail, type KeptMail } from './support/mailserver.ts';
import { newForm, write } from './support/made.ts';
import { drawer, rowOf, tabsTo } from './support/parts.ts';
import { seed } from './support/seed.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// "What happened next" on an open message, and "Try again" (T35 of phase 4): what only a browser shows. What each line
// says is in happened_test.go and what a press does in happened_again_test.go, the states of the page in light and dark
// and by keyboard in support/pages.ts and support/service-pages.ts, and the press with and without a script in
// support/actions.ts too.

/** A form whose messages go to a server that refuses the first of them, and that message: its address. */
async function refusedOnce(page: Page, hook: Hook): Promise<string> {
  await signIn(page);
  const form = await newForm(page, { name: 'Quotes', webhook_url: hook.url, webhook_format: 'generic' });
  hook.answers(404);
  await write(page, form, [{ name: 'Ada', message: 'How much are the tea boxes?' }]);
  await expect.poll(hook.times, 'the server is told of the message').toBe(1);
  const list = await (await page.request.get(`/admin/forms/${form}`)).text();
  const id = new RegExp(`/admin/forms/${form}/submissions/([0-9a-f-]{36})`).exec(list)?.[1];
  if (!id) throw new Error('the message is not in the inbox');
  return `/admin/forms/${form}/submissions/${id}`;
}

/** Opens the message again until its one line says this. */
const comesTo = (page: Page, path: string, says: () => Promise<boolean>, what: string) =>
  expect.poll(async () => { await page.goto(path); return says(); }, what).toBe(true);

for (const javaScriptEnabled of [true, false]) {
  for (const size of [wide, phone]) {
    test.describe(`with JavaScript ${javaScriptEnabled ? 'on' : 'off'}, at ${size.width}`, () => {
      test.use({ ...inOwnApp, javaScriptEnabled, viewport: size });

      test('ACT-AC11: the open message says what each step did, and shows no address', async ({ page, ownApp }) => {
        const d = await seed(ownApp);
        fiveSteps(join(ownApp.folder, 'app.db'), d.form.id, d.message.id);
        await signIn(page);
        await page.goto(`/admin/forms/${d.form.id}/submissions/${d.message.id}`);
        await saysAllFive(page);
        await expectNoSidewaysScroll(page);
      });

      test('ACT-AC13: "Try again" says at once that it is being tried, however slow the other side is, and later that it was done', async ({ page }) => {
        const hook = await aHook();
        try {
          const path = await refusedOnce(page, hook);
          await comesTo(page, path, async () => (await again(page, 0).count()) === 1, 'the step that failed has its button');
          hook.answers('hold');
          await pressesAgain(page, 0);
          await expect.poll(hook.times, 'the server is told once more').toBe(2);
          await expect(page, 'the message stays open').toHaveURL(new RegExp(`${path}(\\?|$)`));
          await expect(steps(page)).toHaveCount(1);
          await expect(steps(page).first()).toContainText(beingTried);
          await expect(again(page, 0)).toHaveCount(0);
          hook.letGo();
          await comesTo(page, path, async () => (await steps(page).first().getByLabel('Done', { exact: true }).count()) === 1, 'opened again it says that it was done');
          await expect(again(page, 0)).toHaveCount(0);
          expect(hook.times(), 'in all').toBe(2);
        } finally {
          await hook.stop();
        }
      });
    });
  }
}

test.describe('in an app of its own', () => {
  test.use(inOwnApp);
  let hook: Hook;
  test.beforeEach(async () => { hook = await aHook(); });
  test.afterEach(() => hook.stop());

  test('ACT-AC11, ACT-AC13: the step is tried again from the panel beside the list, with the keyboard alone', async ({ page }) => {
    const path = await refusedOnce(page, hook);
    await comesTo(page, path, async () => (await again(page, 0).count()) === 1, 'the step that failed has its button');
    hook.answers(200);
    await page.goto(path.split('/submissions/')[0]!);
    await rowOf(page, 'Ada').getByRole('link').first().focus();
    await page.keyboard.press('Enter');
    await expect(drawer(page).getByRole('heading', { name: 'What happened next' })).toBeVisible();
    await tabsTo(page, /^Try again/);
    await answered(page, () => page.keyboard.press('Enter'));
    await expect.poll(hook.times, 'the server is told once more').toBe(2);
    await comesTo(page, path, async () => (await steps(page).first().getByLabel('Done', { exact: true }).count()) === 1, 'it was done');
  });

  test('ACT-AC13: pressed twice as fast as can be, it is tried once', async ({ page }) => {
    const path = await refusedOnce(page, hook);
    await comesTo(page, path, async () => (await again(page, 0).count()) === 1, 'the step that failed has its button');
    const older = await page.context().newPage();
    await older.goto(path);
    hook.answers(200);
    const done = (on: Page) => comesTo(on, path, async () => (await steps(on).first().getByLabel('Done', { exact: true }).count()) === 1, 'it was done');
    await pressesAgain(page, 0, 'dblclick');
    await expect.poll(hook.times, 'the server is told once more').toBe(2);
    await done(page);
    // Of a double click a browser may send one press alone, so one more comes from a tab that still has the button.
    await pressesAgain(older, 0);
    await done(older);
    expect(hook.times(), 'the first time and one more').toBe(2);
  });
});

/** The database of an organization. */
const ofOrganization = (app: App & { id(name: string): string }, name: string) => join(app.folder, 'hosted', 'orgs', `${app.id(name)}.db`);

service.describe('on the hosted service', () => {
  let mail: KeptMail;
  service.beforeAll(async () => { mail = await keptMail(); });
  service.afterAll(() => mail.stop());
  service.use({
    holds: {
      organizations: [{ name: 'Acme', members: [{ email: 'ada@example.com', role: 'owner' }, { email: 'mia@example.com', role: 'member' }], forms: [{ id: 'acme-form', name: 'Acme quotes', tells: ['ada@example.com'] }] }],
    },
    hostedOptions: async ({}, use) => use({ mail }),
  });

  for (const javaScriptEnabled of [true, false]) {
    for (const size of [wide, phone]) {
      service(`ACT-AC11, ACT-AC13: a member reads what happened and tries the email again, with JavaScript ${javaScriptEnabled ? 'on' : 'off'}, at ${size.width}`, async ({ hosted, browserOf }) => {
        const page = await (await browserOf('mia@example.com', { javaScriptEnabled, viewport: size })).newPage();
        await write(page, 'acme-form', [{ name: 'Ada', message: 'How much are the tea boxes?' }]);
        let path = '';
        const db = ofOrganization(hosted, 'Acme');
        await expect.poll(() => {
          let state = '';
          beside(db, (d) => {
            const run = d.prepare("SELECT submission_id, state FROM runs WHERE kind = 'email'").get();
            state = String(run?.state);
            path = hosted.at('Acme', `/admin/forms/acme-form/submissions/${run?.submission_id}`);
          });
          return state;
        }, 'the email goes out').toBe('done');
        beside(db, (d) => void d.exec("UPDATE runs SET state = 'failed', why = 'refused', said = 'The mail server refused it', ended_at = '2026-12-21 04:20:00'"));
        await page.goto(path);
        await expect(steps(page)).toHaveCount(1);
        await expect(steps(page).first()).toContainText('Dec 21, 04:20');
        await expect(happened(page)).not.toContainText('ada@example.com');
        await expectNoSidewaysScroll(page);
        await pressesAgain(page, 0);
        await comesTo(page, path, async () => (await steps(page).first().getByLabel('Done', { exact: true }).count()) === 1, 'the email went out');
        await expect(steps(page).first()).toContainText(/^\s*Email sent/);
        await expect(steps(page).first()).not.toContainText('Dec 21, 04:20');
      });
    }
  }
});

test('E3: nothing in an app that tests share is tried again while they run, or whichever runs then is blamed for it', async ({ app, emptyApp, full }) => {
  for (const [name, { folder }] of Object.entries({ app, emptyApp, full: full.app })) {
    beside(join(folder, 'app.db'), (db) => {
      const soon = db.prepare("SELECT kind, tries, not_before FROM runs WHERE state = 'waits' AND not_before NOT BETWEEN datetime('now', '+1 hour') AND datetime('now', '+7 hours')").all();
      expect(soon, `steps of ${name} that are tried soon`).toEqual([]);
    });
  }
});
