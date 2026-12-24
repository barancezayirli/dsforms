import type { Page } from '@playwright/test';
import { appThatAsks } from './support/asks.ts';
import { expect, navigations, notAsked, ofAccounts, passphrase, test as ofTheService, type Hosted } from './support/hosted.ts';
import { keptMail, silentMail, type KeptMail } from './support/mailserver.ts';
import { main } from './support/parts.ts';
import { canBeWrong, wordsOf, wordsOfTheService, wordsOn } from './support/program.ts';
import { tabInto, tabTo } from './support/read.ts';
import { looksRight } from './support/state.ts';

// The accounts of the hosted service in a browser (ORG-R1 to R4): each state as it is drawn (auth.signup, auth.verify,
// auth.forgot, auth.reset, confirm.link, auth.login and settings.account), and the ways through them without a script
// and with the keyboard alone. What each page does is tested in hosted_*_test.go.

const test = ofTheService.extend<{ mail: KeptMail; signedIn: Page }>({
  mail: async ({}, use) => {
    const mail = await keptMail();
    await use(mail);
    await mail.stop();
  },
  hostedOptions: async ({ mail }, use) => use({ mail, env: { MCP_ENABLED: 'true', MCP_OAUTH: 'true' } }),
  signedIn: async ({ browserOf, hosted }, use) => {
    const page = await (await browserOf('ada@example.com')).newPage();
    await page.goto(hosted.at('Acme', '/admin/account'));
    await use(page);
  },
});

const [ada, newOne, moved] = ['ada@example.com', 'new@example.com', 'moved@example.com'];
const chosen = 'a passphrase of hers';

const heading = (page: Page, name: string) => expect(main(page).getByRole('heading', { name, exact: true })).toBeVisible();
const button = (page: Page, name: string) => main(page).getByRole('button', { name, exact: true });
const field = (page: Page, name: string) => main(page).getByLabel(name, { exact: true });

/** The address of the link in an email, on this service. */
async function linkIn(mail: KeptMail, hosted: Hosted, to: string, n = 1): Promise<string> {
  const { text } = await mail.letter(to, n);
  const link = text.split(/\s+/).find((word) => word.startsWith(hosted.url));
  if (!link) throw new Error(`no link to ${hosted.url} in ${JSON.stringify(text)}`);
  return link;
}

async function sendsTheSignUp(page: Page, email = newOne) {
  await page.goto('/signup');
  await field(page, 'Email').fill(email);
  await field(page, 'Password').fill(chosen);
  await main(page).getByText('I accept the').click({ position: { x: 4, y: 6 } }); // on its words, before the links in them
  await expect(main(page).getByRole('checkbox')).toBeChecked();
  await button(page, 'Create account').click();
}

async function signsUp(page: Page, email = newOne) {
  await sendsTheSignUp(page, email);
  await heading(page, 'Check your email');
}

/** Where the button of a state stands: how much narrower than its card's text, and how far below the text. Null where a field is between. */
const buttonOfTheState = (page: Page) =>
  main(page).evaluate((el) => {
    const [card, title, text, button] = ['.card', 'h1', '.card p', '.card .btn'].map((s) => [...el.querySelectorAll<HTMLElement>(s)].at(-1));
    if (!card || !title || !text || !button || card.querySelector('.field input')) return null;
    const { paddingLeft, paddingRight } = getComputedStyle(card);
    const [inside, at] = [card.clientWidth - parseFloat(paddingLeft) - parseFloat(paddingRight), button.getBoundingClientRect()];
    return { title: title.innerText, narrower: Math.round(inside - at.width), below: Math.round(at.top - text.getBoundingClientRect().bottom) };
  });

/** Lets a form be sent with what a browser would stop by itself, so that the service answers it. */
const sentAsItIs = (page: Page) =>
  main(page).evaluate((el) => {
    for (const form of el.querySelectorAll('form')) form.noValidate = true;
  });

/** Sends a form of the service until it is asked too often. */
async function untilTooMany(page: Page, to: string, form: Record<string, string>) {
  for (let n = 0; n < 50; n++) {
    if ((await page.request.post(to, { form, maxRedirects: 0 })).status() === 429) return;
  }
  throw new Error(`${to} was sent 50 times, and never too often`);
}

/** The card for another email on the page of the account: types both, and sends them. */
async function asksForAnotherEmail(page: Page, email: string, password: string) {
  const card = main(page).locator('form').filter({ has: page.getByRole('button', { name: 'Change email' }) });
  await card.getByLabel('Email', { exact: true }).fill(email);
  await card.getByLabel('Current password', { exact: true }).fill(password);
  await button(page, 'Change email').click();
}

test('ORG-AC1, ORG-AC34: signing up, each state of it as it is drawn', async ({ page, browser, hosted, mail }) => {
  test.slow(); // each of its states is looked at four times
  await page.goto('/signup');
  await heading(page, 'Create your account');
  await looksRight(page, 'auth.signup.1');

  // A browser stops an empty field by itself, so the mistakes are ones that it lets through.
  await sentAsItIs(page);
  await field(page, 'Email').fill('ada@boxworks');
  await field(page, 'Password').fill('short');
  await button(page, 'Create account').click();
  for (const wrong of ['This is not an email address.', 'Too short. Use at least 12 characters.', 'Accept the terms to go on.']) await expect(main(page)).toContainText(wrong);
  await expect(field(page, 'Email')).toHaveValue('ada@boxworks');
  await expect(field(page, 'Email')).toBeFocused();
  await looksRight(page, 'auth.signup.2');

  await signsUp(page);
  await expect(main(page)).toContainText(`We sent a link to ${newOne}. Open it to start. It works for 24 hours.`);
  await looksRight(page, 'auth.verify.1');

  const older = await linkIn(mail, hosted, newOne);
  await button(page, 'Send it again').click();
  await expect(main(page)).toContainText('Sent again. It can take a minute.');
  await expect(button(page, 'Send it again in 1 minute')).toBeDisabled();
  await looksRight(page, 'auth.verify.2');

  const link = await linkIn(mail, hosted, newOne, 2);
  const elsewhere = await (await browser.newContext({ baseURL: hosted.url })).newPage();
  await elsewhere.goto(link);
  await expect(field(elsewhere, 'Password')).toBeVisible();
  await looksRight(elsewhere, 'confirm.link.signup, in another browser');
  await elsewhere.context().close();

  await page.goto(link);
  await heading(page, 'Confirm your email');
  await expect(field(page, 'Password')).toHaveCount(0);
  await looksRight(page, 'confirm.link.signup');
  await button(page, 'Confirm').click();
  await heading(page, 'Your email is verified');
  expect(page.url()).not.toContain(link.split('/').at(-1));
  await looksRight(page, 'auth.verify.3');
  await main(page).getByRole('link', { name: 'Go on' }).click();
  await expect(main(page)).toContainText(/organization/i);
  await looksRight(page, 'nobody has asked them into an organization yet');

  await page.goto(older);
  await heading(page, 'This link is too old');
  await looksRight(page, 'auth.verify.4');
});

test('ORG-AC4: a new password, each state of it as it is drawn', async ({ page, hosted, mail }) => {
  test.slow();
  await page.goto('/admin/login');
  await expect(field(page, 'Email')).toBeVisible();
  await looksRight(page, 'auth.login on the service');
  await main(page).getByRole('link', { name: 'Forgot your password?' }).click();
  await heading(page, 'Forgot your password?');
  await looksRight(page, 'auth.forgot.1');
  await field(page, 'Email').fill(ada);
  await button(page, 'Send the link').click();
  await heading(page, 'Check your email');
  await looksRight(page, 'auth.forgot.2');

  const link = await linkIn(mail, hosted, ada);
  await page.goto(link);
  await heading(page, 'Choose a new password');
  await looksRight(page, 'auth.reset.1');
  await sentAsItIs(page);
  await field(page, 'New password').fill(chosen);
  await field(page, 'The same password again').fill('another one entirely');
  await button(page, 'Save password').click();
  await expect(main(page)).toContainText('The two passwords are not the same.');
  await looksRight(page, 'auth.reset.2');
  await field(page, 'New password').fill(chosen);
  await field(page, 'The same password again').fill(chosen);
  await button(page, 'Save password').click();
  await heading(page, 'Password saved');
  await looksRight(page, 'auth.reset.3');
  await main(page).getByRole('link', { name: 'Sign in' }).click();
  await field(page, 'Email').fill(ada);
  await field(page, 'Password').fill(chosen);
  await button(page, 'Log in').click();
  await expect(page).toHaveURL(new RegExp(hosted.at('Acme')));

  await page.goto(link);
  await heading(page, 'This link is too old');
  await looksRight(page, 'auth.reset.4');
});

test('ORG-AC6: another email, each state of it as it is drawn', async ({ signedIn: page, hosted, mail }) => {
  test.slow();
  await expect(field(page, 'Email')).toHaveValue(ada);
  await expect(main(page)).toContainText('We send a link to the new address first.');
  await looksRight(page, 'settings.account');
  // The menu leads there, by the name at its foot.
  await page.goto(hosted.at('Acme', '/admin/forms'));
  await page.getByRole('link', { name: ada }).click();
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme', '/admin/account')}$`));

  await asksForAnotherEmail(page, moved, passphrase);
  await expect(main(page)).toContainText(`Open the link we sent to ${moved} to finish.`);
  await looksRight(page, 'settings.account, when the link is on its way');

  await page.goto(await linkIn(mail, hosted, moved));
  await heading(page, 'Use this address from now on?');
  await expect(main(page)).toContainText(`You sign in with ${moved} instead of ${ada}. Your password stays the same.`);
  await looksRight(page, 'confirm.link.address');
  const link = page.url();
  await button(page, 'Use the new address').click();
  await heading(page, 'Your address was changed');
  await expect(main(page)).toContainText(`You sign in with ${moved} from now on.`);
  await looksRight(page, 'the address was changed');
  await page.goto(link);
  await heading(page, 'This link is too old');
  await looksRight(page, 'a link to an address, used before');
  expect((await mail.letter(ada)).subject).toBe('Your address was changed');
});

test('ORG-AC5: a wrong password, as whoever signs in sees it', async ({ page }) => {
  await page.goto('/admin/login');
  await field(page, 'Email').fill(ada);
  await field(page, 'Password').fill('a passphrase that is wrong');
  await button(page, 'Log in').click();
  for (const words of ['Invalid email or password.', 'Just signed up? Open the link in our email first.']) await expect(main(page)).toContainText(words);
  await looksRight(page, 'auth.login on the service, with a wrong password');
});

test('ORG-AC7: too many tries, as whoever waits sees it', async ({ page, allowStatus }) => {
  allowStatus(429);
  for (let n = 0; n < 50; n++) {
    await page.goto('/admin/login');
    await field(page, 'Email').fill(ada);
    await field(page, 'Password').fill('a passphrase that is wrong');
    const [answer] = await Promise.all([page.waitForResponse((r) => r.request().method() === 'POST'), button(page, 'Log in').click()]);
    await page.waitForLoadState();
    if (answer.status() === 429) break;
  }
  await expect(main(page).getByRole('link', { name: 'Forgot your password?' })).toBeVisible();
  await expect(main(page).locator('.notice')).toBeVisible();
  await looksRight(page, 'auth.login, slowed down');
});

test('ORG-AC6, ORG-AC7: what the page of the account refuses, as it is seen', async ({ signedIn: page, allowStatus }) => {
  test.slow();
  allowStatus(429);
  await sentAsItIs(page);
  await asksForAnotherEmail(page, 'moved@boxworks', 'a passphrase that is wrong');
  for (const wrong of ['This is not an email address.', 'This is not your current password.']) await expect(main(page)).toContainText(wrong);
  await expect(field(page, 'Email')).toHaveValue('moved@boxworks');
  await expect(field(page, 'Email')).toBeFocused();
  await looksRight(page, 'settings.account, with both of its email card wrong');

  const passwords = main(page).locator('form').filter({ has: page.getByRole('button', { name: 'Save password' }) });
  await sentAsItIs(page);
  await passwords.getByLabel('Current password', { exact: true }).fill('a passphrase that is wrong');
  await passwords.getByLabel('New password', { exact: true }).fill('short');
  await passwords.getByLabel('The same password again', { exact: true }).fill('another');
  await button(page, 'Save password').click();
  await expect(passwords.locator('[aria-invalid="true"]').first()).toBeFocused();
  await expect(field(page, 'Email'), 'the other card has the email there is').toHaveValue(ada);
  await looksRight(page, 'settings.account, with its password card wrong');

  const tooMany = main(page).getByText('Too many failed attempts. Try again in 15 minutes.');
  for (let n = 0; n < 50 && !(await tooMany.isVisible()); n++) await asksForAnotherEmail(page, moved, 'a passphrase that is wrong');
  await expect(tooMany).toBeVisible();
  await expect(field(page, 'Email')).toHaveValue(moved);
  await looksRight(page, 'settings.account, slowed down');
});

test('ORG-AC7: a sign-up and a new password asked for too often, as whoever waits sees it', async ({ page, allowStatus }) => {
  test.slow();
  allowStatus(429);
  await untilTooMany(page, '/signup', { email: newOne, password: chosen, terms: 'on' });
  await sendsTheSignUp(page);
  await expect(main(page)).toContainText('Too many emails were asked for. The newest one still works.');
  await expect(field(page, 'Email')).toHaveValue(newOne);
  await expect(main(page).getByRole('checkbox')).toBeChecked();
  await looksRight(page, 'auth.signup, slowed down');

  await untilTooMany(page, '/forgot', { email: ada });
  await page.goto('/forgot');
  await field(page, 'Email').fill(ada);
  await button(page, 'Send the link').click();
  await expect(main(page)).toContainText('Too many emails were asked for. If there is an account, the newest one still works.');
  await expect(field(page, 'Email')).toHaveValue(ada);
  await looksRight(page, 'auth.forgot, slowed down');
});

test('ORG-AC1: the email that could not be sent, and a wrong password on the page of a link, as they are seen', async ({ page, browser, hosted, mail }) => {
  test.slow();
  await signsUp(page);
  const link = await linkIn(mail, hosted, newOne);
  const elsewhere = await (await browser.newContext({ baseURL: hosted.url })).newPage();
  await elsewhere.goto(link);
  await field(elsewhere, 'Password').fill('a passphrase that is wrong');
  await button(elsewhere, 'Confirm').click();
  await expect(main(elsewhere)).toContainText('This is not the password.');
  await looksRight(elsewhere, 'confirm.link.signup, with the wrong password');
  await elsewhere.context().close();

  await mail.stop();
  await sendsTheSignUp(page, moved);
  await heading(page, 'The email was not sent'); // the page waited for that, and nobody opens it again
  await expect(main(page)).toContainText(`The email to ${moved} could not be sent. Try again in a moment.`);
  await expect(button(page, 'Send it again')).toBeEnabled();
  await looksRight(page, 'auth.verify, the email was not sent');
});

for (const javaScriptEnabled of [true, false]) {
  test.describe(`${javaScriptEnabled ? 'with' : 'without'} JavaScript`, () => {
    test.use({ javaScriptEnabled });

    test('ORG-AC15: whom an app asks and who has no account signs up, names an organization, and lets it in there', async ({ page, hosted, mail }) => {
      const { path } = await appThatAsks(hosted.url, 'Assistant', { redirect: `${hosted.url}/success`, scope: 'read write' });
      await page.goto(path);
      await main(page).getByRole('link', { name: 'Create an account' }).click();
      await field(page, 'Email').fill(newOne);
      await field(page, 'Password').fill(chosen);
      await main(page).getByRole('checkbox').check();
      await button(page, 'Create account').click();
      await page.goto(await linkIn(mail, hosted, newOne));
      await button(page, 'Confirm').click();
      await main(page).getByRole('link', { name: 'Go on' }).click();
      await field(page, 'Name').fill('Harbour');
      await button(page, 'Create organization').click();

      await expect(main(page).getByRole('heading', { level: 1 })).toContainText('Assistant');
      expect(new URL(page.url()).pathname + new URL(page.url()).search, 'the question as it was asked').toBe(path);
      await expect(main(page).getByLabel('Organization', { exact: true }).locator('option')).toHaveText(['Harbour']);
      await button(page, 'Allow').click();
      await page.waitForURL('**/success?*');
      expect(new URL(page.url()).searchParams.get('code'), 'the app gets a code').toBeTruthy();
      await page.goto('/admin');
      await expect(page, 'and it is led to once').toHaveURL(/\/o\/[^/]+\/admin$/);
    });
  });
}

/** Sentences of the service's own pages that no browser comes to, each with why. */
const unseen: Record<string, string> = {
  'Something went wrong': 'the data has to fail; hosted_untold_test.go and TestWhatCanNotBeReadIsNoOldLink make it fail',
  'Something went wrong and your email was not changed. Try again.': 'as the one before',
  'We are sending a link to':'the mail server has to be slow; the test after this one has one that is',
};

// An install shows none of this, so its lists leave it out (pages.spec.ts, no-script.spec.ts): this comes to all of it.
test('GRD-R11, ORG-AC34: every page, form and sentence that only the service has is come to', async ({ page, browser, browserOf, hosted, mail, allowStatus }) => {
  test.slow();
  allowStatus(429);
  const [asked, seen] = [navigations(page.context()), {} as Record<string, string>];
  /** Keeps what the page says, which is this template. */
  const look = async (template: string, on = page) => (seen[template] = (seen[template] ?? '') + (await wordsOn(on)));
  const buttons: { title: string; narrower: number; below: number }[] = [];
  const state = async (on = page) => {
    await look('account_state.html', on);
    const one = await buttonOfTheState(on);
    if (one) buttons.push(one);
  };

  // The question of an app, for somebody in an organization, with agents in the plan and without. Whoever is in none names
  // one first (organizations.spec.ts).
  const { path } = await appThatAsks(hosted.url, 'Assistant');
  const mia = await (await browserOf('mia@example.com')).newPage();
  for (const [agents, says] of [[true, 'What it may do'], [false, 'Agents are not in your plan']] as const) {
    hosted.allows({ agents });
    await mia.goto(path);
    await expect(main(mia)).toContainText(says);
    await look('oauth_consent.html', mia);
  }
  hosted.allows({ agents: true });

  await page.goto('/signup');
  await look('signup.html');
  await sentAsItIs(page);
  await button(page, 'Create account').click();
  await look('signup.html');
  await signsUp(page);
  await state();
  const older = await linkIn(mail, hosted, newOne);
  await button(page, 'Send it again').click();
  await state();
  const link = await linkIn(mail, hosted, newOne, 2);

  const elsewhere = await (await browser.newContext({ baseURL: hosted.url })).newPage();
  await elsewhere.goto(link);
  await sentAsItIs(elsewhere);
  await button(elsewhere, 'Confirm').click();
  await state(elsewhere);
  await elsewhere.context().close();
  await page.goto(link);
  await state();
  await button(page, 'Confirm').click();
  await heading(page, 'Your email is verified');
  await state();
  await main(page).getByRole('link', { name: 'Go on' }).click();
  await state();
  await page.goto(older);
  await state();

  // Two tabs that sign up: the older one is not the sign-up that this browser waits for.
  const twice = await browser.newContext({ baseURL: hosted.url });
  const [first, second] = [await twice.newPage(), await twice.newPage()];
  await signsUp(first, 'first@example.com');
  await signsUp(second, 'second@example.com');
  await button(first, 'Send it again').click();
  await expect(main(first)).toContainText('Another sign-up was started in this browser meanwhile.');
  await look('account_state.html', first);
  await twice.close();

  await page.context().clearCookies();
  await page.goto('/admin/login');
  await look('login.html');
  await field(page, 'Email').fill(ada);
  await field(page, 'Password').fill('a passphrase that is wrong');
  await button(page, 'Log in').click();
  await look('login.html');
  await page.goto('/forgot');
  await look('forgot.html');
  await sentAsItIs(page);
  await button(page, 'Send the link').click();
  await look('forgot.html');
  await field(page, 'Email').fill(ada);
  await button(page, 'Send the link').click();
  await state();
  const reset = await linkIn(mail, hosted, ada);
  await page.goto(reset);
  await look('reset.html');
  await sentAsItIs(page);
  await field(page, 'The same password again').fill(chosen);
  await button(page, 'Save password').click();
  await look('reset.html');
  await field(page, 'New password').fill(chosen);
  await field(page, 'The same password again').fill(chosen);
  await button(page, 'Save password').click();
  await state();
  await page.goto(reset);
  await state();

  await page.goto('/admin/login');
  await field(page, 'Email').fill(ada);
  await field(page, 'Password').fill(chosen);
  await button(page, 'Log in').click();
  await page.goto(hosted.at('Acme', '/admin/account'));
  await look('account.html');
  await sentAsItIs(page);
  await asksForAnotherEmail(page, 'moved@boxworks', 'a passphrase that is wrong');
  await look('account.html');
  await asksForAnotherEmail(page, moved, chosen);
  await look('account.html');
  const address = await linkIn(mail, hosted, moved);
  await page.goto(address);
  await state();
  await button(page, 'Use the new address').click();
  await state();
  await page.goto(address);
  await state();

  // Two invites in one browser, and the page of the one that it keeps no longer.
  for (const email of ['one@example.com', 'two@example.com']) {
    await page.goto(hosted.at('Acme', '/admin/members/invite'));
    await field(page, 'Email').fill(email);
    await button(page, 'Send invite').click();
    await expect(main(page)).toContainText('Invite sent to');
  }
  const invited = await browser.newContext({ baseURL: hosted.url });
  const [before, after] = [await invited.newPage(), await invited.newPage()];
  await before.goto(await linkIn(mail, hosted, 'one@example.com'));
  await invited.clearCookies();
  await after.goto(await linkIn(mail, hosted, 'two@example.com'));
  await sentAsItIs(before);
  await button(before, 'Create account and join').click();
  await expect(main(before)).toContainText('Another invite was opened in this browser meanwhile.');
  await look('invite.html', before);
  await invited.close();

  await untilTooMany(page, '/forgot', { email: ada });
  await page.goto('/forgot');
  await field(page, 'Email').fill(ada);
  await button(page, 'Send the link').click();
  await look('forgot.html');
  await mail.stop();
  await sendsTheSignUp(page, 'another@example.com');
  await heading(page, 'The email was not sent');
  await state();

  // One address too often, and then one computer.
  await untilTooMany(page, '/signup', { email: newOne, password: chosen, terms: 'on' });
  await sendsTheSignUp(page);
  await look('signup.html');
  for (let n = 0; (await page.request.post('/forgot', { form: { email: `eve${n}@example.com` } })).status() !== 429; n++) expect(n, 'addresses that one computer asks for').toBeLessThan(50);
  await page.goto('/forgot');
  await field(page, 'Email').fill('eve@example.com');
  await button(page, 'Send the link').click();
  await look('forgot.html');

  // A link that lost its end: no page leads there, and no form is sent there.
  for (const cut of ['/verify/', '/reset/', '/address/']) {
    await page.goto(cut);
    await heading(page, 'This link is too old');
    const answer = await page.request.post(cut);
    expect(await answer.text(), cut).toContain('This link is too old');
    asked.push({ method: 'POST', path: cut });
  }

  expect(buttons.filter((b) => b.narrower), 'buttons that are not as wide as the text of their card').toEqual([]);
  expect(new Set(buttons.map((b) => b.below)).size, `one gap above the button of every state: ${JSON.stringify(buttons)}`).toBe(1);

  const [opened, sent] = ['GET', 'POST'].map((method) => asked.filter((a) => a.method === method).map((a) => a.path));
  expect(notAsked(ofAccounts.pages, opened!), 'pages that nobody opened').toEqual([]);
  expect(notAsked(ofAccounts.posts, sent!), 'forms that nobody sent').toEqual([]);

  const saysAll = (file: string, words: string[], wrong: string[]) => {
    expect(words.filter((w) => !(seen[file] ?? '').includes(w)), `words of templates/${file} that were not seen`).toEqual([]);
    expect(wrong.filter((name) => !(seen[file] ?? '').includes(`${name}-error`)), `fields of templates/${file} that were never wrong`).toEqual([]);
  };
  for (const file of ofAccounts.templates.filter((f) => f !== 'icons_hosted.html')) saysAll(file, wordsOf(file), canBeWrong(file));
  for (const [file, { says, wrong = [] }] of Object.entries(ofAccounts.partsOf)) saysAll(file, says, wrong);
  const everything = Object.values(seen).join(' ');
  expect(wordsOfTheService(ofAccounts.sentences).filter((words) => !everything.includes(words) && !(words in unseen)), 'sentences of internal/hosted that were not seen').toEqual([]);
});

ofTheService.describe('with a mail server that says nothing', () => {
  const slow = ofTheService.extend({
    hostedOptions: async ({}, use) => {
      const mail = await silentMail();
      await use({ mail });
      await mail.stop();
    },
  });

  slow('ORG-AC7: the page to wait on, while the email is on its way', async ({ page }) => {
    slow.slow();
    await signsUp(page);
    await expect(main(page)).toContainText(`We are sending a link to ${newOne}. Open it to start. It works for 24 hours.`);
    await looksRight(page, 'auth.verify, on its way');
  });
});

test.describe('without a script', () => {
  test.use({ javaScriptEnabled: false });

  test('ORG-AC1, ORG-AC4: somebody signs up, and chooses a new password', async ({ page, hosted, mail }) => {
    await signsUp(page);
    await page.goto(await linkIn(mail, hosted, newOne));
    await button(page, 'Confirm').click();
    await heading(page, 'Your email is verified');

    await page.goto('/forgot');
    await field(page, 'Email').fill(newOne);
    await button(page, 'Send the link').click();
    await heading(page, 'Check your email');
    await page.goto(await linkIn(mail, hosted, newOne, 2));
    await field(page, 'New password').fill(`${chosen}, the second`);
    await field(page, 'The same password again').fill(`${chosen}, the second`);
    await button(page, 'Save password').click();
    await heading(page, 'Password saved');
  });
});

test('ORG-AC1: somebody signs up with the keyboard alone', async ({ page }) => {
  await page.goto('/signup');
  await tabTo(page, /^email$/i);
  await page.keyboard.type(newOne);
  await page.keyboard.press('Tab');
  await tabTo(page, /^password$/i);
  await page.keyboard.type(chosen);
  await page.keyboard.press('Tab');
  const box = main(page).getByRole('checkbox');
  await tabInto(page, box);
  await page.keyboard.press('Space');
  await expect(box).toBeChecked();
  await tabTo(page, /^Create account$/);
  await page.keyboard.press('Enter');
  await heading(page, 'Check your email');
});
