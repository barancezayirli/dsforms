import { readFileSync } from 'node:fs';
import type { Locator, Page } from '@playwright/test';
import { given } from './support/asks.ts';
import { expect, onlyOnTheService, test as ofTheService, type Hosted } from './support/hosted.ts';
import { keptMail, type KeptMail } from './support/mailserver.ts';
import { phone } from './support/expect.ts';
import { withoutMarks } from './support/naming.ts';
import { menuButton } from './support/menu.ts';
import { button, field, main, rowOf, says, switcher } from './support/parts.ts';
import { acceptsTheTerms, chosen, invites, linkTo, signsUp } from './support/people.ts';
import { asksToBeLetIn } from './support/question.ts';
import { focused, tabInto } from './support/read.ts';
import { deletesForm, first, form, people, second, world } from './support/service-pages.ts';
import { pays, sold } from './support/stripe.ts';

// The hosted service without a script and without a mouse (ORG-AC33). The whole way of one person is gone once, from the
// sign-up on; what each page does is tested in accounts.spec.ts, organizations.spec.ts and the Go tests of the pages.

const test = ofTheService.extend<{ mail: KeptMail; as(email?: string): Promise<Page> }>({
  mail: async ({}, use) => {
    const mail = await keptMail();
    await use(mail);
    await mail.stop();
  },
  holds: world,
  hostedOptions: async ({ mail }, use) => use({ mail, env: { MCP_ENABLED: 'true', MCP_OAUTH: 'true' } }),
  as: async ({ browserOf, browser, hosted, javaScriptEnabled }, use) => {
    const nobody: Awaited<ReturnType<typeof browser.newContext>>[] = [];
    await use(async (email) => {
      if (email) return (await browserOf(email, { javaScriptEnabled, viewport: phone })).newPage();
      nobody.push(await browser.newContext({ baseURL: hosted.url, javaScriptEnabled, viewport: phone }));
      return nobody.at(-1)!.newPage();
    });
    await Promise.all(nobody.map((context) => context.close()));
  },
});

/** The first organization is suspended, which every page of it answers with 403. */
const isSuspended = async ({ hosted, allowStatus }: { hosted: Hosted; allowStatus(status: number): void }) => {
  allowStatus(403);
  hosted.suspends(first);
};

test.describe('without a script, on a phone', () => {
  test.use({ javaScriptEnabled: false });

  /**
   * Presses what can't be undone, and fails unless the service asks first: it names what it is about, has a way out, and
   * nothing is done yet, nor after "Cancel", which leads back. Goes on with a yes.
   */
  const asksFirst = async (page: Page, press: Locator, asks: string, yes: RegExp, notYet: () => Promise<void>) => {
    const from = page.url();
    await press.click();
    const said = withoutMarks(await page.locator('body').innerText()).replace(/\s+/g, ' ');
    expect.soft(said.includes(asks), `ORG-AC33: without a script "${asks}" is asked first, on a page that says: ${said.slice(0, 200)}`).toBe(true);
    if (!said.includes(asks)) return;
    await notYet();
    await main(page).getByRole('link', { name: 'Cancel' }).click();
    await expect(page, 'where "Cancel" leads').toHaveURL(from);
    await notYet();
    await press.click();
    await main(page).getByRole('button', { name: yes }).click();
  };

  test('ORG-AC33: one person signs up, makes an organization, has others in it, joins another, leaves it and lets an app in', async ({ as, hosted, mail }) => {
    test.slow(); // it is all of it, in four browsers
    const [me, friend, name] = [people.newcomer, 'a.friend@example.com', 'Harbour'];
    const page = await as();

    // The account, by the button in its email, and the first organization.
    await signsUp(page, me);
    await page.goto(await linkTo(mail, hosted, me));
    await button(page, 'Confirm').click();
    await main(page).getByRole('link', { name: 'Go on' }).click();
    await field(page, 'Name').fill(name);
    await button(page, 'Create organization').click();
    await expect(page).toHaveURL(/\/o\/[^/]+\/admin$/);
    const mine = new URL(page.url()).pathname;

    // Somebody is invited, joins, gets another role, and is removed.
    await page.goto(`${mine}/members`);
    await main(page).getByRole('link', { name: /^Invite/ }).first().click();
    await field(page, 'Email').fill(friend);
    await button(page, 'Send invite').click();
    await says(page, `Invite sent to ${friend}.`);
    const other = await as();
    await other.goto(await linkTo(mail, hosted, friend));
    await field(other, 'Password').fill(chosen);
    await acceptsTheTerms(other);
    await button(other, 'Create account and join').click();
    await expect(other).toHaveURL(hosted.url + mine);
    await page.goto(`${mine}/members`);
    await rowOf(page, friend).getByRole('combobox').selectOption({ label: 'Admin' });
    await rowOf(page, friend).getByRole('button', { name: /save/i }).click();
    await says(page, `${friend} is now an admin.`);
    await asksFirst(page, rowOf(page, friend).getByRole('button', { name: /remove/i }), `Remove ${friend}?`, /^Remove/, async () => {
      expect((await other.goto(mine))?.status(), 'they are in it still').toBe(200);
      await expect(other).toHaveURL(hosted.url + mine);
    });
    await says(page, `${friend} was removed.`);

    // Another organization: joined, opened from the menu, asked for more there, and left.
    const owner = await as(people.owner);
    await invites(owner, hosted, first, me, 'Admin');
    await says(owner, `Invite sent to ${me}.`);
    await page.goto(await linkTo(mail, hosted, me, 2));
    await button(page, 'Join').click();
    await expect(page).toHaveURL(hosted.url + hosted.at(first));
    const menu = async () => {
      if (!(await switcher(page).locator('summary').isVisible())) await menuButton(page).click();
      await switcher(page).locator('summary').click();
    };
    await menu();
    await switcher(page).getByRole('link', { name }).click();
    await expect(page).toHaveURL(hosted.url + mine);
    await page.goto(`${mine}/plan`);
    await expect(main(page).getByRole('link', { name: 'Ask us for more' })).toHaveAttribute('href', `mailto:hello@forms.example?subject=${name}`);
    await menu();
    await switcher(page).getByRole('link', { name: first }).click();
    await expect(page).toHaveURL(hosted.url + hosted.at(first));
    await page.goto(hosted.at(first, '/admin/organization'));
    await asksFirst(page, button(page, /^Leave/), `Leave ${first}?`, /^Leave/, async () => {
      await owner.goto(hosted.at(first, '/admin/members'));
      await expect(rowOf(owner, me), 'they are in it still').toHaveCount(1);
    });
    await says(page, `You left ${first}.`);
    await expect(page).toHaveURL(hosted.url + mine);

    // An app.
    await asksToBeLetIn({ page, hosted }, 'Assistant', '');
    await expect(main(page)).toContainText(name);
    await main(page).getByRole('button', { name: 'Allow', exact: true }).click();
    expect((await given(page)).get('code'), 'the app gets a code').toBeTruthy();
  });
});

test.describe('with the keyboard alone', () => {
  test.use({ sells: sold }); // for the question of the plan
  /** What opens something over the page, what of it is reached from there, and what closes it by its own button. */
  interface Opens {
    who: string;
    path: string;
    /** What comes before the page is opened. */
    before?: (here: { page: Page; hosted: Hosted; allowStatus(status: number): void }) => Promise<void>;
    opener: (page: Page) => Locator;
    over: (page: Page) => Locator;
    /** What has the focus once it is open. */
    at: (page: Page) => Locator;
    /** What stands in it, in the order in which the focus goes there. */
    inside: (page: Page) => Locator[];
    /** Its button to close it. */
    closes: (page: Page) => Locator;
  }
  const dialog = (page: Page) => page.getByRole('dialog');
  const question = (name: RegExp, no = 'Cancel'): Pick<Opens, 'over' | 'at' | 'inside' | 'closes'> => ({
    over: dialog, at: (page) => dialog(page).getByRole('button', { name: no }), closes: (page) => dialog(page).getByRole('button', { name: no }),
    inside: (page) => [dialog(page).getByRole('button', { name }), dialog(page).getByRole('button', { name: no })],
  });
  /** Pays for the second plan. */
  const begins = async ({ page, hosted }: { page: Page; hosted: Hosted }) => {
    await page.goto(hosted.at(first, '/admin/plan/choose'));
    await main(page).getByRole('link', { name: 'Upgrade' }).first().click();
    await button(page, 'Go on to payment').click();
    await pays(page);
    await says(page, /plan now\.$/);
  };
  const all: Record<string, Opens> = {
    'the menu of the organizations': {
      who: people.admin, path: '/admin/members', opener: (page) => switcher(page).locator('summary'), over: (page) => switcher(page).locator('.switch-list'),
      at: (page) => switcher(page).locator('summary'), closes: (page) => switcher(page).locator('summary'),
      inside: (page) => [first, second, 'New organization'].map((name) => switcher(page).getByRole('link', { name })),
    },
    'the question before somebody is removed (members.html)': { who: people.owner, path: '/admin/members', opener: (page) => rowOf(page, people.member).getByRole('button', { name: /remove/i }), ...question(/^Remove/) },
    'the question before leaving (organization.html)': { who: people.admin, path: '/admin/organization', opener: (page) => button(page, /^Leave/), ...question(/^Leave/) },
    'the question before leaving a suspended one (account_state.html)': { who: people.admin, path: '/admin', before: isSuspended, opener: (page) => button(page, /^Leave/), ...question(/^Leave/) },
    'the question before a form of a suspended one is deleted (suspended_forms.html)': { who: people.admin, path: '/admin/organization/forms', before: isSuspended, opener: (page) => deletesForm(page, form.id), ...question(/^Delete form/) },
    'the question before the plan is cancelled (plan_billing.html)': { who: people.owner, path: '/admin/plan/payment', before: begins, opener: (page) => button(page, 'Cancel the plan'), ...question(/^Cancel the plan/, 'Keep the plan') },
  };

  test('ORG-AC33: every question that only the service asks is gone through here', () => {
    const template = (file: string) => readFileSync(new URL(`../templates/${file}`, import.meta.url), 'utf8');
    const asks = onlyOnTheService.templates.filter((file) => template(file).includes('data-confirm'));
    expect(asks.length, 'the search finds the questions').toBeGreaterThan(0);
    const unasked = asks.filter((file) => (template(file).match(/data-confirm=/g) ?? []).length !== (template(file).match(/name="ask" value="first" data-ask>/g) ?? []).length);
    expect(unasked, 'a question that is not asked without a script').toEqual([]);
    expect(asks.filter((file) => !Object.keys(all).some((name) => name.includes(`(${file})`)))).toEqual([]);
  });

  for (const [name, it] of Object.entries(all)) {
    test(`ORG-AC33: ${name}: opened, gone through, closed with Escape and by its button, and the focus is back where it was`, async ({ browserOf, hosted, allowStatus }) => {
      const page = await (await browserOf(it.who)).newPage();
      await it.before?.({ page, hosted, allowStatus });
      const posted: string[] = [];
      page.on('request', (r) => void (r.method() === 'POST' && posted.push(r.url())));
      await page.goto(hosted.at(first, it.path));
      const [opener, over] = [it.opener(page), it.over(page)];
      await tabInto(page, opener);
      const back = async (how: string) => {
        await expect(over, `closed ${how}`).toBeHidden();
        await expect(opener, `the focus, after it was closed ${how}`).toBeFocused();
        expect((await focused(page)).shown, 'the ring is there').toBe(true);
      };
      const opens = async () => {
        await page.keyboard.press('Enter');
        await expect(over).toBeVisible();
        await expect(it.at(page)).toBeFocused();
      };

      await opens();
      await page.keyboard.press('Escape');
      await back('with Escape');

      await opens();
      const inside = it.inside(page);
      if (it.at(page).toString() === inside.at(-1)!.toString()) await page.keyboard.press('Shift+Tab');
      else await page.keyboard.press('Tab');
      for (const [n, one] of inside.entries()) {
        if (n) await page.keyboard.press('Tab');
        await expect(one, `number ${n + 1} in it`).toBeFocused();
        expect((await focused(page)).shown, 'the ring is there').toBe(true);
      }
      await page.keyboard.press('Escape');
      await back('with Escape, from the last in it');

      await opens();
      await tabInto(page, it.closes(page));
      await page.keyboard.press('Enter');
      await back('by its button');
      expect(posted, 'nothing was sent').toEqual([]);
    });
  }
});

test.describe('with the script', () => {
  const both: Record<string, { who: string; path: string; before?: typeof isSuspended; press(page: Page): Locator; yes: RegExp; to: RegExp; says: string }> = {
    'somebody is removed': { who: people.owner, path: '/admin/members', press: (page: Page) => rowOf(page, people.member).getByRole('button', { name: /remove/i }), yes: /^Remove/, to: /\/members\/[^/]+\/remove$/, says: `${people.member} was removed.` },
    'an admin leaves': { who: people.admin, path: '/admin/organization', press: (page: Page) => button(page, /^Leave/), yes: /^Leave/, to: /\/organization\/leave$/, says: `You left ${first}.` },
    'an admin leaves a suspended one': { who: people.admin, path: '/admin', before: isSuspended, press: (page: Page) => button(page, /^Leave/), yes: /^Leave/, to: /\/organization\/leave$/, says: `You left ${first}.` },
    'a form of a suspended one is deleted': { who: people.admin, path: '/admin/organization/forms', before: isSuspended, press: (page: Page) => deletesForm(page, form.id), yes: /^Delete form/, to: /\/forms\/long-form\/delete$/, says: 'Form deleted.' },
  };
  for (const [what, it] of Object.entries(both)) {
    for (const [box, without] of [["the page's own box", undefined], ["the browser's box, where the page can show none", () => Reflect.deleteProperty(HTMLDialogElement.prototype, 'showModal')], ["the browser's box, where a form can't be sent again", () => Reflect.deleteProperty(HTMLFormElement.prototype, 'requestSubmit')]] as const) {
      test(`ORG-AC33: ${what}, asked once, by ${box}, and never again on a page`, async ({ browserOf, hosted, allowStatus }) => {
        await it.before?.({ hosted, allowStatus });
        const page = await (await browserOf(it.who)).newPage();
        const own = !without;
        if (without) await page.addInitScript(without);
        const [posted, asked]: [{ to: string; fields: string }[], string[]] = [[], []];
        page.on('request', (r) => void (r.method() === 'POST' && posted.push({ to: new URL(r.url()).pathname, fields: r.postData() ?? '' })));
        let yes = false;
        page.on('dialog', (d) => { asked.push(d.message()); return yes ? d.accept() : d.dismiss(); });
        await page.goto(hosted.at(first, it.path));
        const dialog = page.getByRole('dialog');

        // First a no, after which it asks again.
        await it.press(page).click();
        if (own) await dialog.getByRole('button', { name: 'Cancel' }).click();
        else await expect.poll(() => asked.length).toBe(1);
        expect(posted, 'sent after a no').toEqual([]);
        yes = true;
        await it.press(page).click();
        if (own) await dialog.getByRole('button', { name: it.yes }).click();
        await says(page, it.says);
        expect(posted, 'sent once, and no word of a question that is still to be asked').toEqual([{ to: expect.stringMatching(it.to), fields: '' }]);
        expect(asked).toHaveLength(own ? 0 : 2);
      });
    }
  }
});

test.describe('leaving an organization, whatever its name', () => {
  const names = ['Boxworks', 'W'.repeat(60)];
  test.use({ holds: { organizations: names.map((name) => ({ name, members: [{ email: people.owner, role: 'owner' }, { email: people.admin, role: 'admin' }] })) } });

  for (const [javaScriptEnabled, path] of [[true, '/admin/organization'], [false, '/admin/organization'], [true, '/admin'], [false, '/admin']] as const) {
    const suspended = path === '/admin';
    test(`ORG-AC14, org.leave: the button ${suspended ? 'on the closed page of a suspended one ' : ''}is one line with its mark, and the yes is "Leave", with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, async ({ browserOf, hosted, allowStatus }) => {
      if (suspended) {
        allowStatus(403);
        for (const name of names) hosted.suspends(name);
      }
      const page = await (await browserOf(people.admin, { javaScriptEnabled })).newPage();
      for (const name of names) {
        await page.goto(hosted.at(name, path));
        const opens = button(page, /^Leave/);
        expect(withoutMarks((await opens.textContent())!).trim()).toBe(`Leave ${name}`);
        for (const width of [320, 390, 1280]) {
          await page.setViewportSize({ width, height: 900 });
          const is = await opens.evaluate((el) => {
            const [box, card, mark] = [el, el.closest('.card')!, el.querySelector('svg')!].map((one) => one.getBoundingClientRect());
            const text = document.createRange();
            text.selectNodeContents(el);
            const texts = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
            const lines: DOMRect[] = [];
            while (texts.nextNode()) if (texts.currentNode.textContent!.trim()) { text.selectNodeContents(texts.currentNode); lines.push(...text.getClientRects()); }
            const middle = ({ top, bottom }: { top: number; bottom: number }) => Math.round((top + bottom) / 2);
            const wrong: string[] = [];
            if (Math.max(...lines.map(middle)) - Math.min(...lines.map(middle)) > 4) wrong.push(`its words are on lines at ${[...new Set(lines.map(middle))]}`);
            if (Math.abs(middle(mark) - middle(lines[0])) > 4 || mark.right > lines[0].left + 1) wrong.push('its mark is not beside the first word');
            if (box.left < card.left + 10 || box.right > card.right - 10) wrong.push(`it is ${Math.round(box.left)} to ${Math.round(box.right)} in a card of ${Math.round(card.left)} to ${Math.round(card.right)}`);
            return wrong;
          });
          expect.soft(is, `"Leave ${name.slice(0, 10)}" at ${width} px`).toEqual([]);
        }
        await page.setViewportSize({ width: 390, height: 900 });
        await opens.click();
        const asked = javaScriptEnabled ? page.getByRole('dialog') : main(page);
        await expect.poll(async () => withoutMarks((await asked.getByRole('heading').first().textContent()) ?? '').trim()).toBe(`Leave ${name}?`);
        expect.soft((await asked.locator('.btn').allTextContents()).map((one) => withoutMarks(one).trim()), 'the two answers').toEqual(['Leave', 'Cancel']);
      }
    });
  }
});

test.describe('the page that asks, with the widest names there are', () => {
  const [name, wide] = ['W'.repeat(60), `${'w'.repeat(48)}@example.com`];
  test.use({ holds: { organizations: [{ name, members: [{ email: people.owner, role: 'owner' }, { email: wide, role: 'admin' }] }] }, javaScriptEnabled: false });

  test('ORG-AC33: the question is there in whole, at every width', async ({ browserOf, hosted }) => {
    for (const { who, path, press, asks } of [
      { who: people.owner, path: '/admin/members', press: (page: Page) => rowOf(page, wide).getByRole('button', { name: /remove/i }), asks: `Remove ${wide}?` },
      { who: wide, path: '/admin/organization', press: (page: Page) => button(page, /^Leave/), asks: `Leave ${name}?` },
    ]) {
      const page = await (await browserOf(who, { javaScriptEnabled: false })).newPage();
      await page.goto(hosted.at(name, path));
      await press(page).click();
      const heading = main(page).getByRole('heading', { level: 1 });
      await expect.poll(async () => withoutMarks((await heading.textContent()) ?? '').trim()).toBe(asks);
      for (const width of [320, 390, 768, 1280]) {
        await page.setViewportSize({ width, height: 900 });
        // Every line of it, and none below the edge of a box around it.
        const under = await heading.evaluate((el) => {
          const text = document.createRange();
          text.selectNodeContents(el);
          const end = Math.max(...[...text.getClientRects()].map((r) => r.bottom));
          let seen = Infinity;
          for (let box: Element | null = el; box; box = box.parentElement) if (getComputedStyle(box).overflowY !== 'visible' && box !== document.documentElement && box !== document.body) seen = Math.min(seen, box.getBoundingClientRect().bottom);
          return Math.round(end - seen);
        });
        expect.soft(under, `"${asks.slice(0, 20)}…" at ${width} px: px of the question that nobody sees`).toBeLessThanOrEqual(4);
      }
    }
  });
});
