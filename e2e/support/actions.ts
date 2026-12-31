// The written list of what a person can do in the app (GRD-AC35), each once, and what comes of it.
import { join } from 'node:path';
import type { Locator, Page } from '@playwright/test';
import type { App } from './app.ts';
import { comes } from './comes.ts';
import { aHook, beside, emailsEnded, fiveSteps, pressesAgain, sendsAgain, steps as whatHappened } from './happened.ts';
import { letIn } from './letin.ts';
import { addStep, getsOne, gives, newForm, tag, write } from './made.ts';
import { openMenu, place } from './menu.ts';
import { hasLeft } from './pages.ts';
import { bar, button, field, fieldNames, fileOf, heldPanel, main, rowOf, rows, says, senders, standInOrder, steps } from './parts.ts';
import { seed, type Seeded } from './seed.ts';
import { signIn } from './signin.ts';
import { downloaded, skill } from './skills.ts';
import { expect } from './test.ts';
import { aTwenty, connects, savesPeople } from './twenty.ts';
import { agentAdds, linkWaits } from './waits.ts';

/** What an action has to work with: an app of its own, filled by `seed`, and a signed in browser. */
export interface Doing {
  page: Page;
  app: App;
  d: Seeded;
  /** Whether the browser runs scripts. */
  scripts: boolean;
  /** Presses a button that asks first when there is a script to ask, and says yes. */
  sure(button: Locator): Promise<void>;
}

export interface Action {
  name: string;
  /** The address that a form of it is sent to, as the program registers it. */
  post?: string;
  /** Does it, and fails unless it is done: the same with a script and without one. */
  run(doing: Doing): Promise<void>;
}

const gone = async (page: Page, path: string) => expect((await page.request.get(path)).status(), `${path} is gone`).toBe(404);
const inbox = (d: Seeded) => `/admin/forms/${d.form.id}`;
const waitlist = (d: Seeded) => `/admin/waitlists/${d.waitlist.id}`;
const held = (d: Seeded) => `/admin/quarantine?sel=${d.held.id}`;
const sendersAt = async (page: Page, path: string) => {
  await page.goto(path);
  return senders(page);
};
/** The message of `seed` is in the inbox, and is not new any more. */
const isRead = async (page: Page, d: Seeded) => {
  await expect(page).toHaveURL(new RegExp(`${inbox(d)}(\\?|$)`));
  await expect(rowOf(page, 'A visitor')).toBeVisible();
  await expect(rowOf(page, 'A visitor').getByText('new', { exact: true })).toHaveCount(0);
};
const downloads = async (page: Page, link: string, called?: string) => {
  const { name, content } = await fileOf(page.getByRole('link', { name: link }));
  if (called) expect(name).toBe(called);
  return content.toString('latin1');
};
/** Fills in a visitor's form on a page of its own, and sends it. */
const visits = async (page: Page, action: string, fields: Record<string, string>) => {
  await page.goto('/success');
  await page.evaluate(({ action, fields }) => {
    document.body.innerHTML = `<form method="post" action="${action}">${Object.keys(fields).map((name) => `<label>${name} <input name="${name}"></label>`).join('')}<button>Send</button></form>`;
  }, { action, fields });
  for (const [name, value] of Object.entries(fields)) await page.getByLabel(name).fill(value);
  await page.getByRole('button', { name: 'Send' }).click();
  await says(page, 'Thanks, that came through');
};
const password = 'a new long password';

export const actions: Record<string, Action[]> = {
  'the forms and their messages': [
    { name: 'make a form', post: '/admin/forms/new', run: async ({ page }) => {
      await page.goto('/admin/forms/new');
      await field(page, 'Name').fill('Made here');
      await button(page, 'Create form').click();
      await page.waitForURL(/\/admin\/forms\/[^/]+\/connect$/);
      await says(page, 'Form created.');
      await expect(main(page)).toContainText('Made here');
    } },
    { name: 'make a form that is ready-made', post: '/admin/forms/new', run: async ({ page }) => {
      await page.goto('/admin/forms/new');
      await field(page, 'Name').fill('Made here');
      await main(page).getByText('Give me a ready-made form', { exact: true }).click();
      await button(page, 'Create form').click();
      await page.waitForURL(/\/admin\/forms\/[^/]+\/ready$/);
      await says(page, 'Form created.');
    } },
    { name: 'say what is in the ready-made form', post: '/admin/forms/{id}/ready', run: async ({ page, d }) => {
      await page.goto(`${inbox(d)}/ready`);
      await field(page, 'Title').fill('Ask for a quote');
      await main(page).getByText('Dark', { exact: true }).click();
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await expect(field(page, 'Title')).toHaveValue('Ask for a quote');
      await expect(main(page).getByRole('radio', { name: 'Dark', exact: true })).toBeChecked();
      await expect(page.frameLocator('iframe').getByRole('heading', { name: 'Ask for a quote' })).toBeVisible();
    } },
    { name: 'open the ready-made form alone', run: async ({ page, d }) => {
      await page.goto(`${inbox(d)}/ready`);
      await page.goto((await main(page).getByRole('link', { name: 'Open it' }).getAttribute('href'))!);
      await expect(page.getByRole('button', { name: 'Send', exact: true })).toBeVisible();
    } },
    { name: "change a form's name", post: '/admin/forms/{id}/edit', run: async ({ page, d }) => {
      await page.goto(`${inbox(d)}/edit`);
      await field(page, 'Name').fill('Another name');
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await expect(field(page, 'Name')).toHaveValue('Another name');
    } },
    { name: 'choose how strict a form is', post: '/admin/forms/{id}/spam', run: async ({ page, d }) => {
      await page.goto(`${inbox(d)}/spam`);
      await main(page).getByText('Strict · 4', { exact: true }).first().click();
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await expect(main(page).getByRole('radio', { name: 'Strict · 4' })).toBeChecked();
    } },
    { name: 'add what happens after a submit', post: '/admin/forms/{id}/after/new/{kind}', run: async ({ page, d }) => {
      await page.goto(`${inbox(d)}/after`);
      await main(page).getByRole('link', { name: 'Add an action' }).click();
      await main(page).getByRole('link', { name: /^Post to Discord/ }).click();
      await field(page, 'Webhook address').fill('https://chat.example/hooks/zz9f');
      await button(page, 'Save action').click();
      await says(page, 'Saved.');
      await expect(steps(page)).toHaveCount(1);
      await expect(steps(page)).toContainText('chat.example');
    } },
    { name: 'put whoever writes on a waitlist', post: '/admin/forms/{id}/after/new/{kind}', run: async ({ page, d }) => {
      await page.goto(`${inbox(d)}/after/new`);
      await main(page).getByRole('link', { name: /^Add to a waitlist/ }).click();
      await field(page, 'Waitlist').selectOption({ label: d.emptyWaitlist.name });
      await button(page, 'Save action').click();
      await says(page, 'Saved.');
      await expect(steps(page)).toHaveCount(1);
      await expect(steps(page)).toContainText(d.emptyWaitlist.name);
    } },
    { name: 'change what happens after a submit', post: '/admin/forms/{id}/after/{step}', run: async ({ page, d }) => {
      await addStep(page, d.form.id, 'page', '/thanks');
      await page.goto(`${inbox(d)}/after`);
      await steps(page).getByRole('link').click();
      await expect(field(page, 'Address')).toHaveValue('/thanks');
      await field(page, 'Address').fill('https://shop.example/thanks');
      await button(page, 'Save action').click();
      await says(page, 'Saved.');
      await expect(steps(page)).toContainText('https://shop.example/thanks');
    } },
    { name: 'switch an action off and on', post: '/admin/forms/{id}/after/{step}/on', run: async ({ page, d }) => {
      await addStep(page, d.form.id, 'webhook', 'https://crm.example/hook');
      await page.goto(`${inbox(d)}/after`);
      for (const on of ['false', 'true']) {
        await steps(page).getByRole('switch').click();
        await expect(steps(page).getByRole('switch')).toHaveAttribute('aria-checked', on);
        await page.goto(`${inbox(d)}/after`); // it is saved, and not only drawn
        await expect(steps(page).getByRole('switch')).toHaveAttribute('aria-checked', on);
      }
    } },
    { name: 'put the actions in another order', post: '/admin/forms/{id}/after/{step}/move', run: async ({ page, d }) => {
      for (const name of ['one', 'two', 'three']) await addStep(page, d.form.id, 'email', `${name}@example.com`);
      await page.goto(`${inbox(d)}/after`);
      await steps(page).nth(2).getByRole('button', { name: /^Move up/ }).click();
      await expect(steps(page)).toContainText(['one@example.com', 'three@example.com', 'two@example.com']);
      await steps(page).nth(0).getByRole('button', { name: /^Move down/ }).click();
      await expect(steps(page)).toContainText(['three@example.com', 'one@example.com', 'two@example.com']);
      await page.goto(`${inbox(d)}/after`);
      await expect(steps(page)).toContainText(['three@example.com', 'one@example.com', 'two@example.com']);
    } },
    { name: 'remove an action', post: '/admin/forms/{id}/after/{step}/remove', run: async ({ page, d, sure, scripts }) => {
      await addStep(page, d.form.id, 'webhook', 'https://crm.example/hook');
      await page.goto(`${inbox(d)}/after`);
      await steps(page).getByRole('link').click();
      await sure(button(page, 'Remove'));
      if (!scripts) await main(page).getByRole('button').click(); // yes, on the page that asks
      await says(page, 'Nothing else yet. The message waits in the inbox.');
      await expect(steps(page)).toHaveCount(0);
    } },
    { name: 'turn on what an agent added', post: '/admin/forms/{id}/after/{step}/turn-on', run: async ({ page, app, d }) => {
      agentAdds(join(app.folder, 'app.db'), d.form.id, 'webhook', 'https://hooks.example.net/orders');
      await page.goto(`${inbox(d)}/after`);
      await expect(steps(page)).toContainText('waits for you');
      await steps(page).getByRole('link', { name: /^Look at it/ }).click();
      await says(page, 'https://hooks.example.net/orders');
      await button(page, 'Turn it on').click();
      await says(page, 'It is on. New messages go to hooks.example.net from now on.');
      await expect(steps(page).getByRole('switch')).toHaveAttribute('aria-checked', 'true');
      await expect(steps(page)).not.toContainText('waits for you');
    } },
    { name: 'connect Twenty, and have a form save who writes there', post: '/admin/twenty', run: async ({ page, d }) => aTwenty(async (twenty) => {
      await connects(page, twenty);
      await savesPeople(page, d.form.id);
      await page.goto('/admin/twenty');
      await says(page, 'Contact');
    }) },
    { name: 'try all again that Twenty missed', post: '/admin/twenty/again', run: async ({ page, d }) => aTwenty(async (twenty) => {
      await connects(page, twenty);
      await savesPeople(page, d.form.id);
      await twenty.endsKey(twenty.key);
      await write(page, d.form.id, [{ name: 'Ada Lovelace', email: 'ada@example.com', message: 'A question' }]);
      await comes(page, button(page, 'Connect again'), { at: '/admin/twenty' });
      await field(page, 'API key').fill(await twenty.newKey());
      await button(page, 'Connect again').click();
      await says(page, 'Connected to Twenty.');
      const missed = button(page, /^Try .*1.* again$/);
      await comes(page, missed, { at: '/admin/twenty', what: 'the one that it missed can be tried again' });
      await missed.click();
      await expect.poll(() => twenty.people(), 'she is saved').toEqual(['Ada Lovelace <ada@example.com>']);
      const nothingLeft = main(page).filter({ has: page.getByText(/^Connected on /), hasNot: page.getByRole('button', { name: /^Try .* again$/ }) });
      await comes(page, nothingLeft, { at: '/admin/twenty', what: 'and nothing is left to try' });
    }) },
    { name: 'disconnect Twenty', post: '/admin/twenty/disconnect', run: async ({ page, sure, scripts }) => aTwenty(async (twenty) => {
      await connects(page, twenty);
      await page.goto('/admin/twenty');
      await sure(button(page, 'Disconnect'));
      if (!scripts) await main(page).getByRole('button').click(); // yes, on the page that asks
      await expect(button(page, 'Connect')).toBeVisible();
    }) },
    { name: 'choose the fields of a form', post: '/admin/forms/{id}/fields', run: async ({ page, d }) => {
      await page.goto(`${inbox(d)}/fields`);
      const names = fieldNames(page);
      await main(page).getByText('Only the fields I choose', { exact: true }).click();
      for (const [n, name] of ['size', 'topic', 'mistake'].entries()) {
        await button(page, 'Add a field').click();
        await expect(names).toHaveCount(n + 1);
        await names.last().fill(name);
      }
      await button(page, /^Remove/).nth(2).click();
      await expect(names).toHaveCount(2);
      await button(page, /^Move up/).nth(1).click();
      await standInOrder(page, ['topic', 'size']);
      await main(page).getByRole('combobox', { name: 'Kind' }).nth(1).selectOption('number');
      await main(page).getByText('Required', { exact: true }).nth(0).click();
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await standInOrder(page, ['topic', 'size']);
      await expect(main(page).getByRole('combobox', { name: 'Kind' }).nth(1)).toHaveValue('number');
      await expect(main(page).getByRole('checkbox', { name: 'Required' }).nth(0)).toBeChecked();
      await expect(main(page).getByRole('checkbox', { name: 'Required' }).nth(1)).not.toBeChecked();
    } },
    { name: 'give a file to whoever fills in a form', post: '/admin/forms/{id}/freebie', run: async ({ page, d }) => {
      await page.goto(`${inbox(d)}/freebie`);
      await main(page).getByRole('link', { name: 'Add a freebie' }).click();
      await main(page).locator('input[type=file]').setInputFiles({ name: 'Price list 2027.pdf', mimeType: 'application/pdf', buffer: Buffer.from('a list') });
      await field(page, 'Subject').fill('Your price list for 2027');
      await field(page, 'Text').fill('Here it is.');
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await says(page, 'Price list 2027.pdf');
      await expect(field(page, 'Subject')).toHaveValue('Your price list for 2027');
      await page.goto(await getsOne(page, d.form.id));
      expect(await downloads(page, 'Download', 'Price list 2027.pdf')).toBe('a list');
    } },
    { name: 'give a link to whoever fills in a form', post: '/admin/forms/{id}/freebie', run: async ({ page, d }) => {
      await page.goto(`${inbox(d)}/freebie`);
      await main(page).getByRole('link', { name: 'Add a freebie' }).click();
      await main(page).getByText('A link', { exact: true }).click();
      await field(page, 'Link').fill('https://boxworks.example/guide');
      await main(page).locator('input[name=link_name]').fill('The box guide');
      await field(page, 'Subject').fill('Your guide');
      await field(page, 'Text').fill('Here it is.');
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await expect(field(page, 'Link')).toHaveValue('https://boxworks.example/guide');
      await page.goto(await getsOne(page, d.form.id));
      await expect(page.getByText('The box guide')).toBeVisible();
      await expect(page.getByRole('link', { name: 'Open' })).toHaveAttribute('href', 'https://boxworks.example/guide');
    } },
    { name: 'give nothing more', post: '/admin/forms/{id}/freebie/remove', run: async ({ page, d, sure }) => {
      await gives(page, d.form.id, { name: 'Price list 2027.pdf', content: Buffer.from('a list') });
      await page.goto(`${inbox(d)}/freebie`);
      await sure(button(page, 'Remove'));
      await says(page, 'Give something back');
      await expect(main(page).getByRole('link', { name: 'Add a freebie' })).toBeVisible();
    } },
    { name: 'turn on a link that an agent set', post: '/admin/forms/{id}/freebie/turn-on', run: async ({ page, app, d }) => {
      linkWaits(join(app.folder, 'app.db'), d.form.id, 'https://files.example.net/new-guide');
      await page.goto(`${inbox(d)}/freebie`);
      await says(page, 'https://files.example.net/new-guide');
      await button(page, 'Turn it on').click();
      await says(page, 'It is on.');
      await expect(field(page, 'Link')).toHaveValue('https://files.example.net/new-guide');
      await page.goto(await getsOne(page, d.form.id));
      await expect(page.getByRole('link', { name: 'Open' })).toHaveAttribute('href', 'https://files.example.net/new-guide');
    } },
    { name: 'say no to a link that an agent set', post: '/admin/forms/{id}/freebie/turn-down', run: async ({ page, app, d, sure, scripts }) => {
      await gives(page, d.form.id, { link: 'https://boxworks.example/guide', called: 'The box guide' });
      linkWaits(join(app.folder, 'app.db'), d.form.id, 'https://files.example.net/new-guide');
      await page.goto(`${inbox(d)}/freebie`);
      await sure(button(page, 'Remove this link'));
      if (!scripts) {
        await says(page, 'What the form gives now stays.');
        await main(page).getByRole('button').click(); // yes, on the page that asks
      }
      await expect(button(page, 'Turn it on')).toHaveCount(0);
      await expect(field(page, 'Link')).toHaveValue('https://boxworks.example/guide');
      await expect(main(page)).not.toContainText('files.example.net');
    } },
    // Without a mail server it says why nothing goes out. That the email comes is in freebie.spec.ts, both ways too.
    { name: 'send a freebie again', post: '/admin/forms/{id}/freebie/recipients/{message}/again', run: async ({ page, app, d }) => {
      await gives(page, d.form.id, { name: 'Price list 2027.pdf', content: Buffer.from('a list') });
      await getsOne(page, d.form.id);
      await page.goto(`${inbox(d)}/freebie`);
      await main(page).getByRole('link', { name: 'Who got it' }).click();
      await says(page, 'Elif Demir');
      await emailsEnded(page, join(app.folder, 'app.db'), `${inbox(d)}/freebie/recipients`, ['elif@example.com'], /email failed/);
      await sendsAgain(page, /no mail server|email is not set up/i);
      expect(new URL(page.url()).pathname, 'it is the page of who got it').toBe(`${inbox(d)}/freebie/recipients`);
    } },
    { name: 'show our name to visitors, and not', post: '/admin/settings/branding', run: async ({ page, d }) => {
      for (const on of [true, false]) {
        await page.goto('/admin/settings/branding');
        const one = main(page).getByRole('switch', { name: /Made with Formward/ });
        await one.click();
        await expect(one).toHaveAttribute('aria-checked', `${on}`);
        await expect(one, 'after a press the keyboard is where it was').toBeFocused();
        await page.goto('/admin/settings/branding'); // it is saved, and not only drawn
        await expect(one).toHaveAttribute('aria-checked', `${on}`);
        await expect(one, 'whoever only opens the page begins at its top').not.toBeFocused();
        await page.goto(`/f/${d.form.id}/thanks`);
        await expect(page.getByText('Made with Formward')).toHaveCount(on ? 1 : 0);
      }
    } },
    { name: 'send usage data, and not', post: '/admin/settings/usage', run: async ({ page }) => {
      await page.goto('/admin/settings/branding');
      await main(page).getByRole('link', { name: 'Usage data', exact: true }).click();
      const send = main(page).getByRole('switch', { name: 'Send usage data' });
      for (const on of [true, false]) {
        await expect(send).toHaveAttribute('aria-checked', `${!on}`);
        await send.click();
        await expect(send).toHaveAttribute('aria-checked', `${on}`);
        await expect(send, 'after a press the keyboard is where it was').toBeFocused();
        await page.goto('/admin/settings/usage'); // it is saved, and not only drawn
        await expect(send).toHaveAttribute('aria-checked', `${on}`);
        await expect(send, 'whoever only opens the page begins at its top').not.toBeFocused();
        await expect(main(page).getByText('Nothing has been sent yet.')).toHaveCount(on ? 1 : 0);
      }
    } },
    { name: 'try the address of an action', run: async ({ page, d }) => { // sent where it is saved
      await page.goto(`${inbox(d)}/after/new/slack`);
      await field(page, 'Webhook address').fill('http://127.0.0.1:9/hook');
      await button(page, 'Send a test').click();
      await says(page, /The test did not arrive\./); // nothing listens there; one that answers is in steps.spec.ts
      await expect(field(page, 'Webhook address')).toHaveValue('http://127.0.0.1:9/hook');
    } },
    { name: 'copy the address of a form', run: async ({ page, app, d, scripts }) => {
      await page.goto(`${inbox(d)}/connect`);
      const address = `${app.url}/f/${d.form.id}`;
      const buttons = main(page).getByRole('button', { name: /^Copy/ });
      if (scripts) {
        await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
        await buttons.first().click();
        await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toContain(address);
        return;
      }
      await main(page).locator('#endpoint-url').click({ clickCount: 3 });
      expect(await page.evaluate(() => getSelection()!.toString()), 'the whole address can be selected').toContain(address);
      expect(await buttons.filter({ visible: true }).allInnerTexts(), 'buttons that do nothing without a script').toEqual([]);
    } },
    { name: 'mark every message of a form as read', post: '/admin/forms/{id}/read-all', run: async ({ page, d }) => {
      await page.goto(inbox(d));
      await expect(rowOf(page, 'A visitor').getByText('new', { exact: true })).toBeVisible();
      await button(page, 'Mark all read').click();
      await isRead(page, d);
    } },
    { name: 'open a message, which reads it', run: async ({ page, d }) => {
      await page.goto(inbox(d));
      await expect(rowOf(page, 'A visitor').getByText('new', { exact: true })).toBeVisible();
      await main(page).getByRole('link', { name: 'A visitor' }).click();
      await expect(page.locator('.message').getByText(d.message.text)).toBeVisible();
      await page.goto(inbox(d));
      await isRead(page, d);
    } },
    { name: 'delete a message where it is read', post: '/admin/submissions/{id}/delete', run: async ({ page, d, sure }) => {
      await page.goto(`${inbox(d)}/submissions/${d.message.id}`);
      await sure(button(page, 'Delete submission'));
      await says(page, /^Submission deleted\./);
      await gone(page, `${inbox(d)}/submissions/${d.message.id}`);
    } },
    { name: 'put a tag on a message, and take it off', post: '/admin/submissions/{id}/tag', run: async ({ page, d }) => {
      await page.goto(`${inbox(d)}/submissions/${d.message.id}`);
      await field(page, 'New tag').fill('sales lead');
      await button(page, 'Add').click();
      const cross = button(page, 'Remove tag sales lead');
      await expect(cross).toBeVisible();
      await page.goto(inbox(d));
      await expect(rowOf(page, 'A visitor')).toContainText('sales lead');
      await page.goBack();
      await cross.click();
      await expect(cross).toHaveCount(0);
      await page.goto(inbox(d));
      await expect(rowOf(page, 'A visitor')).toBeVisible();
      await expect(main(page)).not.toContainText('sales lead');
    } },
    { name: 'show the messages with a tag, and mark those as read', post: '/admin/forms/{id}/read-all', run: async ({ page, d }) => {
      await write(page, d.form.id, [{ name: 'Ada', message: 'One question' }]);
      await tag(page, d.message.id, 'sales lead');
      await page.goto(inbox(d));
      await main(page).getByRole('link', { name: /^sales lead 1$/ }).click();
      await expect(rows(page)).toHaveCount(1);
      await expect(rowOf(page, 'A visitor').getByText('new', { exact: true })).toBeVisible();
      await button(page, 'Mark all with this tag read').click();
      await expect(rowOf(page, 'A visitor').getByText('new', { exact: true })).toHaveCount(0);
      await expect(rows(page), 'it stays in the filter').toHaveCount(1);
      await main(page).getByRole('link', { name: /^All 2$/ }).click();
      await expect(rowOf(page, 'Ada').getByText('new', { exact: true })).toBeVisible();
    } },
    { name: 'try a step of a message again', post: '/admin/forms/{formID}/submissions/{subID}/runs/{runID}/again', run: async ({ page, app, d }) => {
      const hook = await aHook();
      try {
        fiveSteps(join(app.folder, 'app.db'), d.form.id, d.message.id);
        beside(join(app.folder, 'app.db'), (db) => void db.prepare("UPDATE steps SET target = ? WHERE kind = 'slack'").run(hook.url));
        const path = `${inbox(d)}/submissions/${d.message.id}`;
        await page.goto(path);
        await pressesAgain(page, 1);
        await comes(page, whatHappened(page).nth(1).getByLabel('Done', { exact: true }), { at: path, what: 'opened again it says that it was done' });
        expect(hook.times(), 'it was tried once').toBe(1);
      } finally {
        await hook.stop();
      }
    } },
    { name: 'delete two messages together', post: '/admin/forms/{id}/submissions/bulk-delete', run: async ({ page, d, sure }) => {
      await write(page, d.form.id, [{ name: 'Ada', message: 'One question' }, { name: 'Kenji', message: 'Another question' }]);
      await page.goto(inbox(d));
      for (const who of ['Ada', 'Kenji']) await rowOf(page, who).locator('label').click();
      await sure(button(page, 'Delete'));
      await says(page, '2 submissions deleted.');
      expect(await sendersAt(page, inbox(d))).toEqual(['A visitor']);
    } },
    { name: 'choose 50 rows a page', run: async ({ page, d, scripts }) => {
      await page.goto(inbox(d));
      await main(page).getByLabel('Rows').selectOption('50');
      if (!scripts) await button(page, 'Show').click();
      await page.waitForURL((url) => url.searchParams.get('size') === '50');
      await expect(main(page).getByLabel('Rows')).toHaveValue('50');
    } },
    { name: 'take the messages of a form along', run: async ({ page, d }) => {
      await page.goto(inbox(d));
      expect(await downloads(page, 'Export CSV')).toContain(d.message.text);
    } },
    { name: 'choose 90 days on Overview', run: async ({ page }) => {
      await page.goto('/admin');
      await main(page).getByText('90d', { exact: true }).click();
      await page.waitForURL((url) => url.searchParams.get('range') === '90');
      await says(page, /last 90 days/);
    } },
    { name: 'search', run: async ({ page, d }) => {
      await page.goto('/admin');
      await page.getByRole('searchbox').fill(d.message.text);
      await page.getByRole('searchbox').press('Enter');
      await says(page, /^1 result for/);
      await expect(main(page).getByRole('link', { name: /A visitor/ })).toBeVisible();
    } },
    { name: 'delete a form', post: '/admin/forms/{id}/delete', run: async ({ page, d, sure }) => {
      await page.goto(`${inbox(d)}/edit`);
      await sure(button(page, 'Delete form'));
      await page.waitForURL('**/admin/forms');
      await says(page, 'Form deleted.');
      await gone(page, inbox(d));
    } },
    { name: 'send a message as a visitor', post: '/f/{formID}', run: async ({ page, d }) => {
      await visits(page, `/f/${d.form.id}`, { name: 'Ada', email: 'ada@example.com', message: 'A question about my order' });
      expect(await sendersAt(page, inbox(d))).toContain('Ada');
    } },
  ],

  'the quarantine and the rules': [
    { name: 'open a held message', run: async ({ page, d }) => {
      await page.goto('/admin/quarantine');
      await rowOf(page, d.form.name).locator('.person-name').click();
      await expect(heldPanel(page).getByText(d.held.from).first()).toBeVisible();
      await page.waitForURL((url) => url.searchParams.get('sel') === d.held.id);
    } },
    { name: 'give a held message back', post: '/admin/quarantine/{id}/restore', run: async ({ page, d }) => {
      await page.goto(held(d));
      await heldPanel(page).getByRole('button', { name: 'Not spam', exact: true }).click();
      await says(page, /^Restored to /);
      expect(await sendersAt(page, inbox(d))).toContain('A seller');
    } },
    { name: 'report a mistake', post: '/admin/quarantine/{id}/report', run: async ({ page, app, d }) => {
      await page.goto(held(d));
      await heldPanel(page).getByRole('button', { name: 'Report a mistake' }).click();
      await says(page, 'Logged as a false positive.');
      expect(app.output()).toContain(`FALSE POSITIVE reported for submission ${d.held.id}`);
    } },
    { name: 'delete the open held message', post: '/admin/quarantine/delete', run: async ({ page, d, sure }) => {
      await page.goto(held(d));
      await sure(heldPanel(page).getByRole('button', { name: 'Delete', exact: true }));
      await says(page, '1 submission deleted.');
      await page.goto('/admin/quarantine?size=100');
      await expect(rowOf(page, d.form.name)).toHaveCount(0);
    } },
    { name: 'delete two held messages together', post: '/admin/quarantine/picked', run: async ({ page, d, sure }) => {
      await write(page, d.form.id, [{ name: 'Another seller', message: '<a href="http://example.com/2">look</a>' }]);
      await page.goto('/admin/quarantine?size=100');
      await expect(rowOf(page, d.form.name)).toHaveCount(2);
      for (const n of [0, 1]) await rowOf(page, d.form.name).nth(n).locator('label').click();
      await sure(bar(page).getByRole('button', { name: 'Delete', exact: true }));
      await says(page, '2 submissions deleted.');
      await page.goto('/admin/quarantine?size=100');
      await expect(rowOf(page, d.form.name)).toHaveCount(0);
    } },
    { name: 'make a rule from a held message', post: '/admin/rules', run: async ({ page, d }) => {
      await page.goto(held(d));
      await heldPanel(page).getByRole('button', { name: 'Block this sender' }).click();
      await says(page, /^Blocked|^Rule added/);
      await page.goto('/admin/rules');
      await expect(main(page).getByRole('button', { name: new RegExp(`^Remove rule .*${d.held.from}`) })).toBeVisible();
    } },
    { name: 'remove a rule', post: '/admin/rules/{id}/delete', run: async ({ page, d }) => {
      await page.goto('/admin/rules');
      const remove = main(page).getByRole('button', { name: new RegExp(`^Remove rule .*${d.rule.value}`) });
      await remove.click();
      await says(page, 'Rule removed.');
      await expect(remove).toHaveCount(0);
    } },
    { name: 'empty the quarantine', post: '/admin/quarantine/empty', run: async ({ page, sure }) => {
      await page.goto('/admin/quarantine');
      await sure(button(page, 'Empty quarantine'));
      await says(page, /^\d+ submissions? deleted\.$/);
      await says(page, 'Quarantine is clear');
    } },
  ],

  'the waitlists': [
    { name: 'make a waitlist', post: '/admin/waitlists/new', run: async ({ page }) => {
      await page.goto('/admin/waitlists/new');
      await field(page, 'Name').fill('Made here');
      await button(page, 'Create waitlist').click();
      await page.waitForURL(/\/admin\/waitlists\/[^/]+\/edit$/);
      await expect(field(page, 'Name')).toHaveValue('Made here');
    } },
    { name: "change a waitlist's settings", post: '/admin/waitlists/{id}/edit', run: async ({ page, d }) => {
      await page.goto(`${waitlist(d)}/edit`);
      await field(page, 'Name').fill('Launch in May');
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await expect(field(page, 'Name')).toHaveValue('Launch in May');
    } },
    { name: 'join a waitlist as a visitor', post: '/w/{waitlistID}', run: async ({ page, d }) => {
      await visits(page, `/w/${d.waitlist.id}`, { email: 'ada@example.com' });
      await page.goto(waitlist(d));
      await expect(rowOf(page, 'ada@example.com')).toContainText('#2');
    } },
    { name: 'leave a waitlist by the link of an email, and join again', post: '/w/{waitlistID}/leave/{key}', run: async ({ page, app, d }) => {
      await hasLeft({ page, app, d });
      const link = page.url();
      await page.goto(waitlist(d));
      await expect(rowOf(page, d.waitlist.email)).toContainText('unsubscribed');
      await page.goto(link);
      await button(page, 'Join again').click();
      await says(page, 'You are back on the list');
      await page.goto(waitlist(d));
      await expect(rowOf(page, d.waitlist.email)).not.toContainText('unsubscribed');
    } },
    { name: 'take the people of a waitlist along', run: async ({ page, d }) => {
      await page.goto(waitlist(d));
      expect(await downloads(page, 'Export CSV')).toContain(d.waitlist.email);
    } },
    { name: 'write to everyone on a waitlist', post: '/admin/waitlists/{id}/broadcast', run: async ({ page, d, sure }) => {
      await page.goto(`${waitlist(d)}/broadcast`);
      await field(page, 'Subject').fill('It is time');
      await field(page, 'Text').fill('Come and see.');
      await sure(button(page, 'Send to 1 person'));
      await page.waitForURL(/\/broadcasts\/[^/]+$/);
      await expect(main(page).getByRole('heading', { name: 'It is time' })).toBeVisible();
      await says(page, 'Come and see.');
    } },
    { name: 'remove a person from a waitlist', post: '/admin/waitlists/{id}/entries/{entryID}/delete', run: async ({ page, d, sure }) => {
      await page.request.post(`/w/${d.waitlist.id}`, { form: { email: 'bob@example.com' }, maxRedirects: 0 });
      await page.goto(waitlist(d));
      await sure(rowOf(page, d.waitlist.email).getByRole('button', { name: /^Remove / }));
      await says(page, 'Person removed.');
      await expect(rowOf(page, d.waitlist.email)).toHaveCount(0);
      await expect(rowOf(page, 'bob@example.com')).toContainText('#1');
    } },
    { name: 'delete a waitlist', post: '/admin/waitlists/{id}/delete', run: async ({ page, d, sure }) => {
      await page.goto(`${waitlist(d)}/edit`);
      await sure(button(page, 'Delete waitlist'));
      await says(page, 'Waitlist deleted.');
      await gone(page, waitlist(d));
    } },
  ],

  'users, tokens and apps': [
    { name: 'open every place of the menu', run: async ({ page }) => {
      await openMenu(page);
      await place(page, 'Users').click();
      await page.waitForURL('**/admin/users');
      await expect(main(page).getByRole('heading', { name: 'Users' })).toBeVisible(); // each place is in look.spec.ts
    } },
    { name: 'add a user', post: '/admin/users/new', run: async ({ page, d }) => {
      await page.goto('/admin/users/new');
      await field(page, 'User name').fill(`${d.user.username}-too`);
      await field(page, 'Password').fill(password);
      await field(page, 'The same password again').fill(password);
      await button(page, 'Add user').click();
      await says(page, 'User added.');
      await expect(rowOf(page, `${d.user.username}-too`)).toHaveCount(1);
    } },
    { name: 'remove a user', post: '/admin/users/{id}/delete', run: async ({ page, d, sure }) => {
      await page.goto('/admin/users');
      await sure(rowOf(page, d.user.username).getByRole('button', { name: /^Remove / }));
      await says(page, 'User deleted.');
      await expect(rowOf(page, d.user.username)).toHaveCount(0);
    } },
    { name: 'make a token', post: '/admin/tokens', run: async ({ page, d }) => {
      await page.goto('/admin/tokens');
      await page.getByRole('link', { name: 'New token' }).first().click();
      await page.getByLabel('Name', { exact: true }).fill(`${d.token.name} too`);
      await page.getByRole('button', { name: 'Make the token' }).click();
      await says(page, 'Token made. Copy it now, it is shown only once.');
      await says(page, /^fwd_[\w-]{16,}$/);
    } },
    { name: 'revoke a token', post: '/admin/tokens/{id}/delete', run: async ({ page, d, sure }) => {
      await page.goto('/admin/tokens');
      await sure(rowOf(page, d.token.name).getByRole('button', { name: /^Revoke / }));
      await says(page, 'Token revoked.');
      await expect(rowOf(page, d.token.name)).toHaveCount(0);
    } },
    { name: 'take a skill for an agent as a file', run: async ({ page }) => {
      await page.goto('/admin/skills');
      expect(await downloaded(skill(page, 'Sort by intent'), 'sort-by-intent.md')).toMatch(/^---\nname: sort-by-intent\n/);
    } },
    { name: 'let an app in', post: '/oauth/authorize', run: async ({ page, app }) => {
      // One that is there when the person comes back to it: the address of `seed` leads nowhere.
      const { consent } = await seed(app, { text: (plain) => plain, host: 'example.com', redirect: `${app.url}/success` });
      await page.goto(consent.path);
      await page.getByRole('button', { name: 'Allow', exact: true }).click();
      await page.waitForURL('**/success?*');
      expect(new URL(page.url()).searchParams.get('code'), 'the app gets a code').toBeTruthy();
    } },
    { name: 'disconnect an app', post: '/admin/tokens/grants/{id}/delete', run: async ({ page, d, sure }) => {
      await letIn(page, d);
      await page.goto('/admin/tokens');
      await sure(rowOf(page, d.consent.client).getByRole('button', { name: /^Disconnect / }));
      await says(page, 'App disconnected.');
      await expect(rowOf(page, d.consent.client)).toHaveCount(0);
    } },
  ],

  'signing in and out': [
    { name: 'sign out', post: '/admin/logout', run: async ({ page }) => {
      await page.goto('/admin/forms');
      await openMenu(page);
      await page.getByRole('button', { name: 'Sign out' }).click();
      await page.waitForURL('**/admin/login');
      await page.goto('/admin/forms');
      expect(new URL(page.url()).pathname, 'signed out').toBe('/admin/login');
    } },
    { name: 'sign in', post: '/admin/login', run: async ({ page }) => {
      await page.context().clearCookies();
      await signIn(page);
      await page.goto('/admin');
      await expect(page.getByRole('heading', { name: /^Good / })).toBeVisible();
    } },
    { name: 'take a copy, and restore it', post: '/admin/backups/import', run: async ({ page, d, sure, scripts }) => {
      await page.goto('/admin/backups');
      const copy = await downloads(page, 'Download a copy');
      await newForm(page, { name: 'Made after the copy' });
      const file = main(page).locator('input[type=file]');
      if (!scripts) await expect(file, 'the field for the file').toBeVisible(); // with one, a box to drop it on stands there
      await file.setInputFiles({ name: 'copy.db', mimeType: 'application/octet-stream', buffer: Buffer.from(copy, 'latin1') });
      await sure(button(page, /^Restore/));
      await page.waitForURL('**/admin/login');
      await says(page, 'Everything is back as it was when the copy was made.');
      await signIn(page);
      await page.goto('/admin/forms');
      await expect(main(page).getByRole('link', { name: d.form.name })).toBeVisible();
      await expect(main(page).getByText('Made after the copy')).toHaveCount(0);
    } },
    { name: 'change the password', post: '/admin/account/password', run: async ({ page }) => {
      await page.goto('/admin/account');
      await field(page, 'Current password').fill('admin');
      await field(page, 'New password').fill(password);
      await field(page, 'The same password again').fill(password);
      await button(page, 'Save password').click();
      await says(page, 'Password updated.');
      await page.context().clearCookies();
      await signIn(page, { username: 'admin', password });
    } },
  ],
};

/** Addresses that no page sends to. */
export const notFromAPage: Record<string, string> = {
  '/oauth/token': 'an app asks for its token there',
  '/oauth/register': 'an app says there what it is called',
  '/.well-known/oauth-protected-resource': 'an app reads there who lets it in, and whatever it sends is answered the same', '/.well-known/oauth-protected-resource/mcp': 'as the one before',
  '/mcp': 'an agent asks there',
  '/usage/weekly': 'the installs whose owner turned it on tell there once a week how many forms they have, to the hosted service alone',
  '/stripe/news': 'Stripe says there what has changed, to the hosted service alone',
};

/**
 * What the scripts look for in a page, by the attribute, and how the same is done without them: an action above, or why
 * nobody misses it. A new one is not here, so no-script.spec.ts fails until it says how.
 */
export const hooks: Record<string, string> = {
  'not-theirs': 'shows at once which address is not that of whoever writes; without a script the page says it after each button of the list and after Save (form_fields_page_test.go)',
  'sorted-handle': 'the buttons "Move up" and "Move down" of the same row: choose the fields of a form, and put the actions in another order',
  'sorted-saves': 'put the actions in another order: a drop is sent at once, as a press of "Move up" or "Move down" is',
  'sorted-place': 'put the actions in another order: the place of a drop, which a script fills in; the two buttons say up or down in its place',
  'sorted-fixed': 'the row that everything starts from has no buttons, so nothing moves it without a script either',
  unsaved: 'the browser asks before what was typed is lost; without a script nothing can ask (fields.spec.ts)',
  autosubmit: 'choose 50 rows a page',
  bulk: 'delete two messages together', 'bulk-item': 'delete two messages together', 'bulk-action': 'delete two messages together',
  'bulk-all': 'ticks what can be ticked one by one', 'bulk-count': 'says how many are ticked, which can be seen',
  linked: 'says for the question which of the ticked ones have a download link that works; without a script nothing asks',
  ...Object.fromEntries(['confirm', 'confirm-title', 'confirm-yes', 'confirm-names', 'confirm-named', 'confirm-one', 'confirm-many', 'confirm-linked'].map((name) => [name, 'asks first; without a script it is done at once, but for Remove and Leave, which ask on a page'])),
  ask: 'Remove and Leave ask on a page of the server (service-ways.spec.ts)',
  'confirm-no': 'the name of the other button; the page that asks without a script has a link of the same name (billing.spec.ts)',
  'question-more': 'what stops, in the question about a plan; the page that asks without a script says it too (billing.spec.ts)', 'question-rows': 'as the one before',
  copy: 'copy the address of a form', 'copy-file': 'take a skill for an agent as a file: "Download" gives the same one', 'copy-text': 'copy the address of a form', 'copy-label': 'copy the address of a form',
  'stays-in-panel': 'put a tag on a message, and take it off: the form is sent, and leads to the page of the message',
  drawer: 'open a message, which reads it', step: 'open a message, which reads it', 'row-open': 'open a message, which reads it', 'drawer-close': 'closes only what a script opened',
  dropzone: 'take a copy, and restore it', 'dropzone-name': 'take a copy, and restore it', 'dropzone-size': 'take a copy, and restore it', 'dropzone-verb': 'take a copy, and restore it', 'dropzone-submit': 'take a copy, and restore it',
  'dropzone-max': 'a file that is too large, which the server refuses by its name and size (freebie.spec.ts)', 'dropzone-over': 'as the one before', 'dropzone-error': 'as the one before',
  'held-link': 'open a held message', 'held-row': 'open a held message', 'held-back': 'a link back to the list (quarantine.spec.ts)',
  'menu-toggle': 'open every place of the menu', 'menu-close': 'a link that closes it (look.spec.ts)',
  'shows-save': 'give a member another role; without a script the button is always there (organizations.spec.ts)',
  switch: 'the menu of organizations is a disclosure of the browser, which opens and closes without it (organizations.spec.ts)',
  search: 'a key that goes to the search, which can be pressed',
  strength: 'advice; what a password needs is written under it', 'strength-min': 'advice; what a password needs is written under it',
  typed: 'waits for the name of what is deleted; without a script the server refuses any other (organization-delete.spec.ts)',
  again: 'a page that waits is loaded anew by hand (pay.spec.ts, without a script)',
  once: 'tells the script which words are no news of a page that waits; without it nothing is compared, and whoever waits loads the page anew',
  js: 'shows what only a script does', 'no-js': 'hides what a script does by itself',
  live: 'what a script puts anew after an answer', name: 'what a script says of an answer', row: 'what a script marks after an answer', 'question-ok': 'a button of the question',
};

/**
 * The same of the ready-made form, whose two scripts run on somebody else's website and in a frame there, and which has
 * no actions above: what a visitor has without them, each tried in ready-form.spec.ts, "without a script", unless another
 * file is named. All its words are attributes, so those of its page count too.
 */
export const readyHooks: Record<string, string> = {
  form: 'on the website the line shows nothing, and no frame: "Open it" gives a page to link to (ready.spec.ts, "without scripts")',
  preview: 'on the settings page, makes the preview as high as its form; without the script it has a height of its own and scrolls (ready.spec.ts, "S1")',
  formward: 'marks the frame, so that there are never two for one line; without the script there is none (ready.spec.ts)',
  ready: 'the page as it came, with its title, its fields and its button', 'ready-asks': 'as the one before; what follows is another page, so nothing is hidden',
  'ready-thanks': 'the thank-you page that any form has; the words of its owner are not shown there',
  gift: 'that page, which form.js reads it from, has the freebie itself (freebie.spec.ts)',
  'ready-failed': 'a page says what went wrong, and to go back to the form', refused: 'as the one before',
  why: 'the page that refuses names each field with its error', needed: 'the browser itself asks for a field that is needed, and sends nothing', address: 'the browser itself refuses it, and sends nothing',
  long: 'the page "That was too long"', many: 'the page "Too many tries"', busy: 'the page "Busy right now"', other: 'the page "Something went wrong"', closed: 'the page "This form is no longer here"',
  empty: 'a form that takes any fields has three that are needed, so the browser asks for them', offline: 'the browser says so on a page of its own; one step back all that was typed is there',
  again: 'one step back, and the button that sends', sending: 'the browser shows that it loads a page', 'ready-status': 'reads "Sending…" out; a browser tells by itself of a page that loads',
};
