import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { join } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import type { Dialog, Page } from '@playwright/test';
import { comes } from './support/comes.ts';
import { expectNoSidewaysScroll, phone, wide } from './support/expect.ts';
import { startHosted, test as onTheService, two } from './support/hosted.ts';
import { addStep, newForm, newWaitlist, stepsOf, write } from './support/made.ts';
import { keptMail } from './support/mailserver.ts';
import { button, field, heading, main, notices, says, steps, tabsTo } from './support/parts.ts';
import { linkTo } from './support/people.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';
import { agentAdds } from './support/waits.ts';

// What happens after a submit (T34 of phase 4; planning/design/batch-3, form.actions and form.action): what only a
// browser shows. What is saved, sent and refused is in form_steps_test.go and beside it, every state of the pages in
// support/pages.ts, and that each thing is done with a script and without one in support/actions.ts.

/** A server that answers each message as it is told to, and keeps what it got, for as long as `use` runs. */
async function aChat(use: (chat: { at: string; got: string[]; answers: (status: number) => void }) => Promise<void>): Promise<void> {
  const got: string[] = [];
  let status = 200;
  const server = createServer((req, res) => {
    let body = '';
    req.on('data', (part) => (body += part));
    req.on('end', () => {
      got.push(`${req.method} ${req.url} ${body}`);
      if (req.url === '/moved') res.writeHead(302, { location: '/there' }).end();
      else res.writeHead(status).end();
    });
  });
  await new Promise<void>((ready) => server.listen(0, '127.0.0.1', ready));
  try {
    await use({ at: `http://127.0.0.1:${(server.address() as AddressInfo).port}`, got, answers: (is) => { status = is; } });
  } finally {
    server.closeAllConnections();
    await new Promise((closed) => server.close(closed));
  }
}

const path = (page: Page) => new URL(page.url()).pathname;
/** What each step of the list says, from top to bottom, by a word of each. */
const inOrder = (page: Page, words: string[]) => expect(steps(page), 'the steps, from top to bottom').toContainText(words);

for (const javaScriptEnabled of [true, false]) {
  for (const size of [wide, phone]) {
    test.describe(`with JavaScript ${javaScriptEnabled ? 'on' : 'off'}, at ${size.width}`, () => {
      test.use({ ...inOwnApp, javaScriptEnabled, viewport: size });

      test('ACT-R3, form.action.webhook, worked: an address is picked, tried, saved and found in the list', async ({ page }) => {
        await aChat(async ({ at, got }) => {
          await signIn(page);
          const id = await newForm(page, { name: 'Quote request' });
          await page.goto(`/admin/forms/${id}/after`);
          await says(page, 'Nothing else yet. The message waits in the inbox.');
          await main(page).getByRole('link', { name: 'Add an action' }).click();
          await main(page).getByRole('link', { name: /^Send to a webhook/ }).click();
          await field(page, 'Address').fill(`${at}/in/zz9f3k`);
          await button(page, 'Send a test').click();
          await says(page, /The test arrived\. The address answered in \d+\.\d seconds?\./);
          await expect(field(page, 'Address'), 'what was typed stays').toHaveValue(`${at}/in/zz9f3k`);
          expect(got, 'one test, to what was typed').toHaveLength(1);
          expect(got[0]).toContain('POST /in/zz9f3k');
          expect(got[0]).toContain('This is a test from Formward');
          expect(await stepsOf(page, id), 'and nothing is saved').toEqual([]);

          await button(page, 'Save action').click();
          await says(page, 'Saved.');
          expect(path(page)).toBe(`/admin/forms/${id}/after`);
          await inOrder(page, ['9f3k']);
          await expect(steps(page).first(), 'the address is not shown whole').not.toContainText('/in/');
          expect(got, 'saving sends nothing').toHaveLength(1);
        });
      });

      test('ACT-AC3, form.action.failed: an answer that is no success is said by its number, and one that sends us on is to be checked', async ({ page }) => {
        await aChat(async ({ at, got, answers }) => {
          await signIn(page);
          const id = await newForm(page, { name: 'Quote request' });
          await page.goto(`/admin/forms/${id}/after/new/webhook`);
          answers(404);
          await field(page, 'Address').fill(`${at}/gone`);
          await button(page, 'Send a test').click();
          await says(page, 'The test did not arrive. The address answered 404, not found. Check it and try again.');
          await expect(field(page, 'Address')).toHaveValue(`${at}/gone`);
          answers(200);
          await field(page, 'Address').fill(`${at}/moved`);
          await button(page, 'Send a test').click();
          await says(page, /The address answered by sending us on, so check that the message arrived\./);
          expect(got.map((one) => one.split(' ').slice(0, 2).join(' '))).toEqual(['POST /gone', 'POST /moved', 'GET /there']);
        });
      });

      test('ACT-AC3, form.action.page: a page of your own is chosen, then ours again', async ({ page }) => {
        await signIn(page);
        const id = await newForm(page, { name: 'Quote request' });
        await page.goto(`/admin/forms/${id}/after/new/page`);
        await main(page).getByText('A page of your own', { exact: true }).click();
        await field(page, 'Address').fill('https://shop.example/thanks');
        await button(page, 'Save action').click();
        await says(page, 'Saved.');
        await inOrder(page, ['https://shop.example/thanks']);
        await steps(page).getByRole('link').click();
        await expect(main(page).getByRole('radio', { name: 'A page of your own' })).toBeChecked();
        await main(page).getByText('Our thank-you page', { exact: true }).click();
        await button(page, 'Save action').click();
        await says(page, 'Saved.');
        await expect(main(page)).not.toContainText('shop.example');
      });

      test('ACT-AC21, ACT-R11, form.action.waitlist: a waitlist is chosen by its name, and whoever writes is on it', async ({ page }) => {
        await signIn(page);
        const id = await newForm(page, { name: 'Quote request' });
        await page.goto(`/admin/forms/${id}/after/new`);
        await main(page).getByRole('link', { name: /^Add to a waitlist/ }).click();
        await main(page).locator('a[href="/admin/waitlists/new"]').click(); // there is none yet
        await expect.poll(() => path(page), 'the page leads to making one').toBe('/admin/waitlists/new');
        const first = await newWaitlist(page, { name: 'Workshop places' });
        const second = await newWaitlist(page, { name: 'Spring open day' });

        await page.goto(`/admin/forms/${id}/after/new/waitlist`);
        await says(page, "The person gets a position, and that list's confirmation email.");
        await expect(button(page, 'Send a test'), 'a waitlist has no test').toHaveCount(0);
        await field(page, 'Waitlist').selectOption({ label: 'Spring open day' });
        await button(page, 'Save action').click();
        await says(page, 'Saved.');
        await inOrder(page, ['Spring open day']);
        await steps(page).getByRole('link').click();
        await expect(field(page, 'Waitlist')).toHaveValue(second);

        await write(page, id, [{ name: 'Lena Marsh', email: 'lena@example.com', message: 'Is there a place left?' }]);
        await comes(page, 'lena@example.com', { at: `/admin/waitlists/${second}`, what: 'she is on the list that was chosen' });
        await page.goto(`/admin/waitlists/${first}`);
        await heading(page, 'Workshop places');
        await expect(main(page)).not.toContainText('lena@example.com');
      });

      test('ACT-R3: a step is moved, switched off and on, and removed, and the page keeps its width', async ({ page }) => {
        await signIn(page);
        const id = await newForm(page, { name: 'Quote request' });
        for (const [kind, target] of [['slack', `https://${'w'.repeat(60)}.example.com/${'x'.repeat(200)}aaaa`], ['webhook', 'https://crm.example/bbbb'], ['email', `${'n'.repeat(60)}@example.com`]] as const) {
          await addStep(page, id, kind, target);
        }
        await page.goto(`/admin/forms/${id}/after`);
        await expect(steps(page)).toHaveCount(3);
        if (javaScriptEnabled) await expectNoSidewaysScroll(page);
        await steps(page).nth(2).getByRole('button', { name: /^Move up/ }).click();
        await inOrder(page, ['aaaa', 'nnnn', 'bbbb']);
        await steps(page).nth(0).getByRole('switch').click();
        await expect(steps(page).nth(0).getByRole('switch')).toHaveAttribute('aria-checked', 'false');
        await expect(steps(page).nth(0).getByText('off', { exact: true })).toBeVisible();
        await steps(page).nth(2).getByRole('link').click();
        await button(page, 'Remove').click();
        const asked = javaScriptEnabled ? page.getByRole('dialog').or(page.getByRole('alertdialog')) : main(page);
        await expect(asked.getByRole('button', { name: 'Cancel' }).or(asked.getByRole('link', { name: 'Cancel' })), 'it asks first').toBeVisible();
        expect(await stepsOf(page, id), 'and nothing is removed yet').toHaveLength(3);
        if (javaScriptEnabled) await asked.locator('[data-question-ok]').click();
        else await asked.getByRole('button').click();
        await inOrder(page, ['aaaa', 'nnnn']);
        await expect(steps(page)).toHaveCount(2);
      });
    });
  }
}

for (const javaScriptEnabled of [true, false]) {
  test.describe(`for a tag, and what waits for a person, with JavaScript ${javaScriptEnabled ? 'on' : 'off'}, on a phone`, () => {
    test.use({ ...inOwnApp, javaScriptEnabled, viewport: phone });

    test('TAG-R3, TAG-AC4, form.action.tag: a chat is saved for one tag, and the list says so', async ({ page }) => {
      await signIn(page);
      const id = await newForm(page, { name: 'Quote request' });
      await page.goto(`/admin/forms/${id}/after/new/slack`);
      const [every, tagged] = [main(page).getByRole('radio', { name: /^Every message/ }), main(page).getByRole('radio', { name: /^Only messages with a tag/ })];
      await expect(every, 'a new one is for every message').toBeChecked();
      await field(page, 'Webhook address').fill('https://hooks.example.com/services/zz9f3k');
      await tagged.check();
      await button(page, 'Save action').click();
      await says(page, 'Type a tag, or choose "Every message".');
      await expect(tagged, 'what was picked stays').toBeChecked();
      await expect(field(page, 'Webhook address')).toHaveValue('https://hooks.example.com/services/zz9f3k');
      await field(page, 'Tag').fill('sales lead');
      await button(page, 'Save action').click();
      await says(page, 'Saved.');
      await expect(steps(page)).toContainText('only with the tag');
      await expect(steps(page)).toContainText('sales lead');
      if (javaScriptEnabled) await expectNoSidewaysScroll(page);
    });

    test('TAG-AC9, form.action.waiting: the whole of a long address can be read before it is turned on', async ({ page, ownApp }) => {
      await signIn(page);
      const id = await newForm(page, { name: 'Quote request' });
      const long = `https://hooks.example.net/${'orders-'.repeat(60)}end`;
      agentAdds(join(ownApp.folder, 'app.db'), id, 'webhook', long);
      await page.goto(`/admin/forms/${id}/after`);
      await says(page, long);
      if (javaScriptEnabled) await expectNoSidewaysScroll(page);
      await main(page).getByRole('link', { name: /^Look at it/ }).click();
      await says(page, long);
      if (javaScriptEnabled) {
        await expectNoSidewaysScroll(page);
        // Nothing of it is cut off, which its words alone would not tell.
        const cut = await main(page).getByText('orders-end').last().evaluate((el) => {
          for (let at: Element | null = el; at && at.tagName !== 'MAIN'; at = at.parentElement) {
            const style = getComputedStyle(at);
            if ((style.overflow !== 'visible' || style.textOverflow === 'ellipsis') && (at.scrollWidth > at.clientWidth + 1 || at.scrollHeight > at.clientHeight + 1)) return at.outerHTML.slice(0, 200);
          }
          return '';
        });
        expect(cut, 'the address is cut off in').toBe('');
      }
      await button(page, 'Turn it on').click();
      await says(page, 'It is on. New messages go to hooks.example.net from now on.');
      expect(path(page)).toBe(`/admin/forms/${id}/after`);
    });
  });
}

test.describe('with a script', () => {
  test.use(inOwnApp);

  test('ACT-R3: everything is done with the keyboard alone', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Quote request' });
    const presses = async (name: string | RegExp, key = 'Enter') => {
      await page.locator('body').evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
      await main(page).evaluate((el) => { el.tabIndex = -1; el.focus(); }); // from the top of the page itself
      await tabsTo(page, name);
      await page.keyboard.press(key);
    };
    for (const name of ['one', 'two']) {
      await page.goto(`/admin/forms/${id}/after`);
      await presses(/^Add an action/);
      await expect(main(page).getByText('What should happen after a submit?')).toBeVisible();
      await presses(/^Send an email/);
      await field(page, 'To').focus();
      await page.keyboard.type(`${name}@example.com`);
      await presses(/^Save action/);
      await says(page, 'Saved.');
    }
    await inOrder(page, ['one@example.com', 'two@example.com']);
    await presses(/^Move down/);
    await inOrder(page, ['two@example.com', 'one@example.com']);
    await steps(page).nth(0).getByRole('switch').focus();
    await page.keyboard.press('Space');
    await expect(steps(page).nth(0).getByRole('switch')).toHaveAttribute('aria-checked', 'false');
    await steps(page).nth(0).getByRole('link').focus();
    await page.keyboard.press('Enter');
    await presses(/^Remove$/);
    const question = page.getByRole('dialog').or(page.getByRole('alertdialog'));
    await expect(question.locator('[data-question-ok]')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(question).toBeHidden();
    expect(await stepsOf(page, id), 'Escape removes nothing').toHaveLength(2);
    await presses(/^Remove$/);
    await question.locator('[data-question-ok]').focus();
    await page.keyboard.press('Enter');
    await expect(steps(page)).toHaveCount(1);
    await inOrder(page, ['one@example.com']);
  });

  for (const size of [wide, phone]) {
    test.describe(`at ${size.width}`, () => {
      test.use({ viewport: size });

      /** Takes the last step by its handle and lays it down over the first. */
      const dragsLastUp = async (page: Page) => {
        const handles = main(page).locator('[data-sorted-handle]').filter({ visible: true });
        await expect(handles, 'each step has a handle').toHaveCount(3);
        await steps(page).nth(1).evaluate((el) => el.scrollIntoView({ block: 'center', behavior: 'instant' })); // the mouse reaches only what is in sight
        const [from, to] = [(await handles.last().boundingBox())!, (await steps(page).first().boundingBox())!];
        const x = from.x + from.width / 2;
        await page.mouse.move(x, from.y + from.height / 2);
        await page.mouse.down();
        await page.mouse.move(x, (from.y + to.y) / 2, { steps: 5 });
        await page.mouse.move(x, to.y + 2, { steps: 5 });
        await page.mouse.up();
      };
      const three = async (page: Page) => {
        await signIn(page);
        const id = await newForm(page, { name: 'Quote request' });
        for (const name of ['one', 'two', 'three']) await addStep(page, id, 'email', `${name}@example.com`);
        await page.goto(`/admin/forms/${id}/after`);
        return { id, was: await stepsOf(page, id) };
      };

      test('ACT-R3: a step is dragged to another place, and stays there', async ({ page }) => {
        const { id, was } = await three(page);
        await dragsLastUp(page);
        await inOrder(page, ['three@example.com', 'one@example.com', 'two@example.com']);
        await expect.poll(() => stepsOf(page, id), 'the order that is saved').toEqual([was[2], was[0], was[1]]);
        expect(path(page), 'the link under the mouse is not followed').toBe(`/admin/forms/${id}/after`);
        await page.reload();
        await inOrder(page, ['three@example.com', 'one@example.com', 'two@example.com']);
      });

      test('ACT-R3, GRD-AC26: a place that could not be saved is not shown as if it were', async ({ page, ownApp, allowStatus }) => {
        const { id, was } = await three(page);
        allowStatus(500);
        const db = new DatabaseSync(join(ownApp.folder, 'app.db'), { timeout: 5_000 });
        db.exec("CREATE TRIGGER no_moves BEFORE UPDATE OF place ON steps BEGIN SELECT RAISE(ABORT, 'zz-disk'); END");
        db.close();
        let sent = 0;
        page.on('request', (r) => { if (r.method() === 'POST') sent++; });
        await dragsLastUp(page);
        await expect.poll(() => sent, 'the new place is sent').toBeGreaterThan(0);
        // It says so, or shows the list as it is.
        const honest = async () => (await page.getByText(/went wrong|not saved|try again/i).filter({ visible: true }).count()) > 0 || /one@[\s\S]*two@[\s\S]*three@/.test((await steps(page).allInnerTexts()).join('\n'));
        await expect.poll(honest, 'the page says that it was not saved, or shows the saved order').toBe(true);
        expect(await stepsOf(page, id)).toEqual(was);
      });
    });
  }

  test('ACT-R3, E64: what is typed on the page of a step is asked about before it is lost, also after a test, and not once it is saved', async ({ page }) => {
    await aChat(async ({ at }) => {
      await signIn(page);
      const id = await newForm(page, { name: 'Quote request' });
      const asked: string[] = [];
      page.on('dialog', (dialog: Dialog) => { asked.push(dialog.type()); return dialog.dismiss(); });
      const here = `/admin/forms/${id}/after/new/webhook`;
      const leaves = () => page.getByRole('link', { name: 'All actions' }).click({ noWaitAfter: true });
      await page.goto(here);
      await leaves();
      await expect.poll(() => path(page), 'nothing typed, and it leads on').toBe(`/admin/forms/${id}/after`);
      expect(asked, 'nothing was typed').toEqual([]);

      await page.goto(here);
      await field(page, 'Address').fill(`${at}/typed`);
      await leaves();
      await expect.poll(() => asked, 'asked before it is lost').toEqual(['beforeunload']);
      await button(page, 'Send a test').click();
      await says(page, /The test arrived\./);
      expect(asked, 'a test loses nothing, so it asks nothing').toHaveLength(1);
      await leaves();
      await expect.poll(() => asked.length, 'after the test it is still not saved').toBe(2);
      await expect(field(page, 'Address'), 'and it stays').toHaveValue(`${at}/typed`);

      await button(page, 'Save action').click();
      await says(page, 'Saved.');
      expect(asked, 'saving asks nothing').toHaveLength(2);
      await main(page).getByRole('link', { name: 'Connect', exact: true }).click();
      await expect.poll(() => path(page), 'saved, and it leads on').toBe(`/admin/forms/${id}/connect`);
      expect(asked).toHaveLength(2);
    });
  });

  test('ACT-AC3, ACT-R11: a waitlist that is chosen and not saved is asked about before it is lost', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Quote request' });
    const first = await newWaitlist(page, { name: 'Workshop places' });
    const second = await newWaitlist(page, { name: 'Spring open day' });
    const step = await addStep(page, id, 'waitlist', first);
    const asked: string[] = [];
    page.on('dialog', (dialog: Dialog) => { asked.push(dialog.type()); return dialog.dismiss(); });
    await page.goto(`/admin/forms/${id}/after/${step}`);
    await field(page, 'Waitlist').selectOption(second);
    await page.getByRole('link', { name: 'All actions' }).click({ noWaitAfter: true });
    await expect.poll(() => asked, 'asked before it is lost').toEqual(['beforeunload']);
    await expect(field(page, 'Waitlist'), 'and it stays').toHaveValue(second);
    await button(page, 'Save action').click();
    await says(page, 'Saved.');
    expect(asked, 'saving asks nothing').toHaveLength(1);
  });

  test('GRD-AC26: tried after the sign-in has ended, it goes to the sign-in page and says nothing of the test', async ({ page, context }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Quote request' });
    await page.goto(`/admin/forms/${id}/after/new/webhook`);
    await field(page, 'Address').fill('https://hooks.example/never-asked');
    await context.clearCookies();
    await button(page, 'Send a test').click();
    await expect(page.getByLabel('Password'), 'the sign-in page').toBeVisible();
    expect(path(page)).toBe('/admin/login');
    await expect(page.getByText(/did not arrive|test arrived/)).toHaveCount(0);
  });

  test('ACT-AC3: the first field that is wrong has the focus', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Quote request' });
    await page.goto(`/admin/forms/${id}/after/new/slack`);
    await field(page, 'Webhook address').fill('hooks.example.com');
    await button(page, 'Save action').click();
    await says(page, /Start the address with https:\/\//);
    await expect(field(page, 'Webhook address')).toBeFocused();
    await expect(field(page, 'Webhook address')).toHaveValue('hooks.example.com');
  });

  test('TAG-AC4: with a tag that is none the focus is at the tag, unless the address is wrong too', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Quote request' });
    await page.goto(`/admin/forms/${id}/after/new/slack`);
    await main(page).getByRole('radio', { name: /^Only messages with a tag/ }).check();
    await field(page, 'Tag').fill('<b>');
    await field(page, 'Webhook address').fill('hooks.example.com');
    await button(page, 'Save action').click();
    await expect(field(page, 'Tag')).toHaveAttribute('aria-invalid', 'true');
    await expect(field(page, 'Webhook address')).toBeFocused();
    await field(page, 'Webhook address').fill('https://hooks.example.com/services/zz9f3k');
    await button(page, 'Save action').click();
    await expect(field(page, 'Tag')).toBeFocused();
    await expect(field(page, 'Tag')).toHaveValue('<b>');
  });

  test('TAG-AC9: an action is looked at and turned on with the keyboard alone', async ({ page, ownApp }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Quote request' });
    agentAdds(join(ownApp.folder, 'app.db'), id, 'webhook', 'https://hooks.example.net/orders');
    await page.goto(`/admin/forms/${id}/after`);
    await tabsTo(page, /^Look at it/);
    await page.keyboard.press('Enter');
    await says(page, 'https://hooks.example.net/orders');
    await tabsTo(page, 'Turn it on');
    await page.keyboard.press('Enter');
    await says(page, 'It is on. New messages go to hooks.example.net from now on.');
  });
});

for (const javaScriptEnabled of [true, false]) {
  for (const size of [wide, phone]) {
    onTheService(`ACT-R3, ACT-AC3, ACT-R5: on the service, with JavaScript ${javaScriptEnabled ? 'on' : 'off'}, at ${size.width}: an admin adds a chat, an address inside is refused, and a member sees none of it`, async ({ browserOf, hosted, allowStatus }) => {
      const page = await (await browserOf('mia@example.com', { javaScriptEnabled, viewport: size })).newPage(); // an admin
      const list = hosted.at('Acme', '/admin/forms/acme-form/after');
      await page.goto(list);
      const had = await steps(page).count();
      await main(page).getByRole('link', { name: 'Add an action' }).click();
      await main(page).getByRole('link', { name: /^Post to Slack/ }).click();
      await field(page, 'Webhook address').fill('http://127.0.0.1:9/zz-inside');
      await button(page, 'Send a test').click();
      await expect(field(page, 'Webhook address')).toHaveAttribute('aria-invalid', 'true');
      await expect(field(page, 'Webhook address')).toHaveValue('http://127.0.0.1:9/zz-inside');
      await expect(main(page)).not.toContainText(/did not arrive|test arrived/);
      await field(page, 'Webhook address').fill('https://hooks.example.com/services/zz9f3k');
      await button(page, 'Save action').click();
      await expect(notices(page)).toContainText([/Saved\./]);
      expect(path(page)).toBe(list);
      await expect(steps(page)).toHaveCount(had + 1);
      await expect(steps(page).last()).toContainText('9f3k');
      await expect(steps(page).last()).not.toContainText('services');
      if (javaScriptEnabled) await expectNoSidewaysScroll(page);

      hosted.becomes('mia@example.com', 'Acme', 'member');
      allowStatus(403);
      await page.goto(list);
      await expect(main(page).getByRole('heading', { name: 'This page is for owners and admins' })).toBeVisible();
      expect(await page.content(), 'nothing of the address, in the source either').not.toMatch(/9f3k|hooks\.example/);
    });
  }
}

for (const javaScriptEnabled of [true, false]) {
  test(`ACT-R3, ORG-AC36, GRD-AC35: on the service, with JavaScript ${javaScriptEnabled ? 'on' : 'off'}: the link of an address is sent again from the page of its action, and its yes ends the asking`, async ({ browser }) => {
    const stranger = 'sales@lind.example';
    const mail = await keptMail();
    const hosted = await startHosted(two, { mail });
    try {
      const signedIn = await browser.newContext({ baseURL: hosted.url, javaScriptEnabled });
      await signedIn.addCookies([{ name: 'formward_session', value: hosted.session('ada@example.com'), url: hosted.url, httpOnly: true, sameSite: 'Lax' }]);
      const page = await signedIn.newPage();
      await page.goto(hosted.at('Acme', '/admin/forms/acme-form/after/new/email'));
      await field(page, 'To').fill(stranger);
      await button(page, 'Save action').click();
      await says(page, 'Saved.');
      const first = await linkTo(mail, hosted, stranger);

      await steps(page).filter({ hasText: stranger }).getByRole('link').click();
      const here = path(page);
      await button(page, 'Send the link again').click();
      await says(page, `We sent a link to ${stranger}.`);
      expect(path(page), 'the page of the action again').toBe(here);
      const again = await linkTo(mail, hosted, stranger, 2);
      expect(again, 'another link than the first').not.toBe(first);

      const theirs = await (await browser.newContext({ baseURL: hosted.url, javaScriptEnabled })).newPage();
      await theirs.goto(again);
      await theirs.getByRole('button', { name: 'Yes, send them here', exact: true }).click();
      await heading(theirs, /^You get the new messages of/);
      await page.goto(here);
      await expect(field(page, 'To')).toHaveValue(stranger);
      await expect(button(page, /^Send the link/), 'with no link out it would read "Send the link"').toHaveCount(0);
      await expect(main(page)).not.toContainText('gets no emails yet');
    } finally {
      await hosted.stop();
      await mail.stop();
    }
  });
}
