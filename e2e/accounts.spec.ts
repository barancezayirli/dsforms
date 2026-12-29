import type { Page } from '@playwright/test';
import { appThatAsks } from './support/asks.ts';
import { expect, navigations, notAsked, ofAccounts, passphrase, test as ofTheService } from './support/hosted.ts';
import { keptMail, silentMail, type KeptMail } from './support/mailserver.ts';
import { button, field, heading, main, notices } from './support/parts.ts';
import { acceptsTheTerms, asksForAnotherEmail, chosen, invites, linkTo, sendsTheSignUp, sentAsItIs, signsUp, untilTooMany } from './support/people.ts';
import { canBeWrong, wordsOf, wordsOfTheService, wordsOn } from './support/program.ts';
import { tabInto, tabTo } from './support/read.ts';
import { signsIn } from './support/signin.ts';
import { looksRight } from './support/state.ts';

// The accounts of the hosted service in a browser (ORG-R1 to R4): what each state says as it is drawn (auth.signup,
// auth.verify, auth.forgot, auth.reset, confirm.link, auth.login and settings.account), and the ways through them without
// a script and with the keyboard alone. How each looks is every-service-page.spec.ts, what it does hosted_*_test.go.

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

/** Where the button of a state stands: how much narrower than its card's text, and how far below the text. Null where a field is between. */
const buttonOfTheState = (page: Page) =>
  main(page).evaluate((el) => {
    const [card, title, text, button] = ['.card', 'h1', '.card p', '.card .btn'].map((s) => [...el.querySelectorAll<HTMLElement>(s)].at(-1));
    if (!card || !title || !text || !button || card.querySelector('.field input')) return null;
    const { paddingLeft, paddingRight } = getComputedStyle(card);
    const [inside, at] = [card.clientWidth - parseFloat(paddingLeft) - parseFloat(paddingRight), button.getBoundingClientRect()];
    return { title: title.innerText, narrower: Math.round(inside - at.width), below: Math.round(at.top - text.getBoundingClientRect().bottom) };
  });

test('ORG-AC1, ORG-AC34: signing up, each state of it as it is drawn', async ({ page, browser, hosted, mail }) => {
  test.slow(); // it is all of it, one state after another
  await page.goto('/signup');
  await heading(page, 'Create your account');

  // A browser stops an empty field by itself, so the mistakes are ones that it lets through.
  await sentAsItIs(page);
  await field(page, 'Email').fill('ada@boxworks');
  await field(page, 'Password').fill('short');
  await button(page, 'Create account').click();
  for (const wrong of ['This is not an email address.', 'Too short. Use at least 12 characters.', 'Accept the terms to go on.']) await expect(main(page)).toContainText(wrong);
  await expect(field(page, 'Email')).toHaveValue('ada@boxworks');
  await expect(field(page, 'Email')).toBeFocused();

  await signsUp(page, newOne);
  await expect(main(page)).toContainText(`We sent a link to ${newOne}. Open it to start. It works for 24 hours.`);

  const older = await linkTo(mail, hosted, newOne);
  await button(page, 'Send it again').click();
  await expect(main(page)).toContainText('Sent again. It can take a minute.');
  await expect(button(page, 'Send it again in 1 minute')).toBeDisabled();

  const link = await linkTo(mail, hosted, newOne, 2);
  const elsewhere = await (await browser.newContext({ baseURL: hosted.url })).newPage();
  await elsewhere.goto(link);
  await expect(field(elsewhere, 'Password')).toBeVisible();
  await elsewhere.context().close();

  await page.goto(link);
  await heading(page, 'Confirm your email');
  await expect(field(page, 'Password')).toHaveCount(0);
  await button(page, 'Confirm').click();
  await heading(page, 'Your email is verified');
  expect(page.url()).not.toContain(link.split('/').at(-1));
  await main(page).getByRole('link', { name: 'Go on' }).click();
  await expect(main(page)).toContainText(/organization/i);

  await page.goto(older);
  await heading(page, 'This link is too old');
});

test('ORG-AC4: a new password, each state of it as it is drawn', async ({ page, hosted, mail }) => {
  test.slow();
  await page.goto('/admin/login');
  await expect(field(page, 'Email')).toBeVisible();
  await main(page).getByRole('link', { name: 'Forgot your password?' }).click();
  await heading(page, 'Forgot your password?');
  await field(page, 'Email').fill(ada);
  await button(page, 'Send the link').click();
  await heading(page, 'Check your email');

  const link = await linkTo(mail, hosted, ada);
  await page.goto(link);
  await heading(page, 'Choose a new password');
  await sentAsItIs(page);
  await field(page, 'New password').fill(chosen);
  await field(page, 'The same password again').fill('another one entirely');
  await button(page, 'Save password').click();
  await expect(main(page)).toContainText('The two passwords are not the same.');
  await field(page, 'New password').fill(chosen);
  await field(page, 'The same password again').fill(chosen);
  await button(page, 'Save password').click();
  await heading(page, 'Password saved');
  await main(page).getByRole('link', { name: 'Sign in' }).click();
  await signsIn(page, ada, chosen);
  await expect(page).toHaveURL(new RegExp(hosted.at('Acme')));

  await page.goto(link);
  await heading(page, 'This link is too old');
});

test('ORG-AC6: another email, each state of it as it is drawn', async ({ signedIn: page, hosted, mail }) => {
  test.slow();
  await expect(field(page, 'Email')).toHaveValue(ada);
  await expect(main(page)).toContainText('We send a link to the new address first.');
  // The menu leads there, by the name at its foot.
  await page.goto(hosted.at('Acme', '/admin/forms'));
  await page.getByRole('link', { name: ada }).click();
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme', '/admin/account')}$`));

  await asksForAnotherEmail(page, moved, passphrase);
  await expect(main(page)).toContainText(`Open the link we sent to ${moved} to finish.`);

  await page.goto(await linkTo(mail, hosted, moved));
  await heading(page, 'Use this address from now on?');
  await expect(main(page)).toContainText(`You sign in with ${moved} instead of ${ada}. Your password stays the same.`);
  const link = page.url();
  await button(page, 'Use the new address').click();
  await heading(page, 'Your address was changed');
  await expect(main(page)).toContainText(`You sign in with ${moved} from now on.`);
  await page.goto(link);
  await heading(page, 'This link is too old');
  expect((await mail.letter(ada)).subject).toBe('Your address was changed');
});

test('ORG-AC5: a wrong password, as whoever signs in sees it', async ({ page }) => {
  await page.goto('/admin/login');
  await signsIn(page, ada, 'a passphrase that is wrong');
  for (const words of ['Invalid email or password.', 'Just signed up? Open the link in our email first.']) await expect(main(page)).toContainText(words);
  await expect(field(page, 'Email'), 'what was typed').toHaveValue(ada);
  await expect(field(page, 'Password')).toBeFocused();
  await expect(field(page, 'Password')).toHaveValue('');
  expect(new URL(page.url()).pathname + new URL(page.url()).search, 'nothing that was typed is in the address').toBe('/admin/login');
});

test('ORG-AC7: too many tries, as whoever waits sees it', async ({ page, allowStatus }) => {
  allowStatus(429);
  for (let n = 0; n < 50; n++) {
    await page.goto('/admin/login');
    const [answer] = await Promise.all([page.waitForResponse((r) => r.request().method() === 'POST'), signsIn(page, ada, 'a passphrase that is wrong')]);
    await page.waitForLoadState();
    if (answer.status() === 429) break;
  }
  await expect(main(page).getByRole('link', { name: 'Forgot your password?' })).toBeVisible();
  await expect(notices(page)).toBeVisible();
});

test('ORG-AC6, ORG-AC7: what the page of the account refuses, as it is seen', async ({ signedIn: page, allowStatus }) => {
  test.slow();
  allowStatus(429);
  await sentAsItIs(page);
  await asksForAnotherEmail(page, 'moved@boxworks', 'a passphrase that is wrong');
  for (const wrong of ['This is not an email address.', 'This is not your current password.']) await expect(main(page)).toContainText(wrong);
  await expect(field(page, 'Email')).toHaveValue('moved@boxworks');
  await expect(field(page, 'Email')).toBeFocused();

  const passwords = main(page).locator('form').filter({ has: page.getByRole('button', { name: 'Save password' }) });
  await sentAsItIs(page);
  await passwords.getByLabel('Current password', { exact: true }).fill('a passphrase that is wrong');
  await passwords.getByLabel('New password', { exact: true }).fill('short');
  await passwords.getByLabel('The same password again', { exact: true }).fill('another');
  await button(page, 'Save password').click();
  await expect(passwords.locator('[aria-invalid="true"]').first()).toBeFocused();
  await expect(field(page, 'Email'), 'the other card has the email there is').toHaveValue(ada);

  const tooMany = main(page).getByText('Too many failed attempts. Try again in 15 minutes.');
  for (let n = 0; n < 50 && !(await tooMany.isVisible()); n++) await asksForAnotherEmail(page, moved, 'a passphrase that is wrong');
  await expect(tooMany).toBeVisible();
  await expect(field(page, 'Email')).toHaveValue(moved);
});

test('ORG-AC7: a sign-up and a new password asked for too often, as whoever waits sees it', async ({ page, allowStatus }) => {
  test.slow();
  allowStatus(429);
  await untilTooMany(page, '/signup', { email: newOne, password: chosen, terms: 'on' });
  await sendsTheSignUp(page, newOne);
  await expect(main(page)).toContainText('Too many emails were asked for. The newest one still works.');
  await expect(field(page, 'Email')).toHaveValue(newOne);
  await expect(main(page).getByRole('checkbox')).toBeChecked();

  await untilTooMany(page, '/forgot', { email: ada });
  await page.goto('/forgot');
  await field(page, 'Email').fill(ada);
  await button(page, 'Send the link').click();
  await expect(main(page)).toContainText('Too many emails were asked for. If there is an account, the newest one still works.');
  await expect(field(page, 'Email')).toHaveValue(ada);
});

test('ORG-AC1: the email that could not be sent, and a wrong password on the page of a link, as they are seen', async ({ page, browser, hosted, mail }) => {
  test.slow();
  await signsUp(page, newOne);
  const link = await linkTo(mail, hosted, newOne);
  const elsewhere = await (await browser.newContext({ baseURL: hosted.url })).newPage();
  await elsewhere.goto(link);
  await field(elsewhere, 'Password').fill('a passphrase that is wrong');
  await button(elsewhere, 'Confirm').click();
  await expect(main(elsewhere)).toContainText('This is not the password.');
  await elsewhere.context().close();

  await mail.stop();
  await sendsTheSignUp(page, moved);
  await heading(page, 'The email was not sent'); // the page waited for that, and nobody opens it again
  await expect(main(page)).toContainText(`The email to ${moved} could not be sent. Try again in a moment.`);
  await expect(button(page, 'Send it again')).toBeEnabled();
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
      await page.goto(await linkTo(mail, hosted, newOne));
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
  'Something went wrong and your email was not changed. Try again.': 'the data has to fail; TestAnEmailThatCanNotBeChangedIsSaidToBeAsItWas makes it fail',
  'It worked for 7 days. Ask': 'a week has to pass; TestALinkThatNoLongerWorks lets it pass',
  'to send it again.': 'as the one before',
  'We are sending a link to':'the mail server has to be slow; the test after this one has one that is',
  'What was paid twice with a second subscription was not all given back.': 'the email to whoever runs the service, and no page has it: TestAMonthFailsAndWhatIsOwedCanNotBeGivenBack reads it',
  // The emails about a turn that was missed, and no page has their words. They go out after a month has turned with Stripe away, and the clock here is the real one.
  ...Object.fromEntries(['Your plan changes a month later', 'was to go down to', 'It goes down on', 'was to stop for', 'It stops on', 'We could not reach our payment provider in time, so', 'was charged as before.', 'now.', 'Write to',
    'and we will put this right.']
    .map((words) => [words, 'the email about a change that came too late: TestAChoiceThatStripeHearsOfTooLate reads all of it'])),
  ...Object.fromEntries(['Your plan could not be kept', 'chose before', 'to go on with a plan.', 'The plan has ended.', 'plan now.', 'You can choose a plan again on the page of your plan.', 'See your plan']
    .map((words) => [words, 'the email about a plan that was kept too late: TestAPlanThatIsKeptTooLate reads all of it'])),
  ...Object.fromEntries(['could not be kept', 'to keep', 'You can add it again on the page of your plan.']
    .map((words) => [words, 'the email about an extra that was kept too late: TestAnExtraThatIsKeptTooLateStaysOver reads all of it'])),
  ...Object.fromEntries(['was to stop on', 'It changes on', 'The plan that was chosen last could not be put back: it is on the', 'stopped as was noted before, and nothing is charged for it.']
    .map((words) => [words, 'the email about two choices that came too late: TestTwoChoicesThatCameTooLateAreToldInOneEmail reads all of it'])),
  // Why the email of a message was left out, as it is noted with its step.
  ...Object.fromEntries(['The address has not said yes', 'The address said no to these emails', 'The plan has no emails', 'The emails of the month are used up']
    .map((words) => [words, 'the note of a step, and no page has its words: TestWhyAnEmailIsLeftOut brings each about'])),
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
  await signsUp(page, newOne);
  await state();
  const older = await linkTo(mail, hosted, newOne);
  await button(page, 'Send it again').click();
  await state();
  const link = await linkTo(mail, hosted, newOne, 2);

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

  // The same link where nobody signed up: its button leads to the form, with what to do there. And the service before it is open.
  const stranger = await (await browser.newContext({ baseURL: hosted.url })).newPage();
  await stranger.goto(older);
  await button(stranger, 'Send a new link').click();
  await expect(main(stranger)).toContainText('Fill this in again with the same email, and we send you a new link.');
  await look('signup.html', stranger);
  hosted.isOpen(false);
  await stranger.goto('/signup');
  await expect(main(stranger)).toContainText("Formward isn't open for new accounts yet.");
  await look('account_state.html', stranger);
  hosted.isOpen(true);
  await stranger.context().close();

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
  await signsIn(page, ada, 'a passphrase that is wrong');
  await look('login.html');
  await page.goto('/forgot');
  await look('forgot.html');
  await sentAsItIs(page);
  await button(page, 'Send the link').click();
  await look('forgot.html');
  await field(page, 'Email').fill(ada);
  await button(page, 'Send the link').click();
  await state();
  const reset = await linkTo(mail, hosted, ada);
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
  await signsIn(page, ada, chosen);
  // Whoever is signed in and meets the service before it is open is led Home.
  hosted.isOpen(false);
  await page.goto('/signup');
  await expect(main(page).getByRole('link', { name: 'Back to Home' })).toBeVisible();
  await state();
  hosted.isOpen(true);
  await page.goto(hosted.at('Acme', '/admin/account'));
  await look('account.html');
  await sentAsItIs(page);
  await asksForAnotherEmail(page, 'moved@boxworks', 'a passphrase that is wrong');
  await look('account.html');
  await asksForAnotherEmail(page, moved, chosen);
  await look('account.html');
  const address = await linkTo(mail, hosted, moved);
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
  await before.goto(await linkTo(mail, hosted, 'one@example.com'));
  await invited.clearCookies();
  await after.goto(await linkTo(mail, hosted, 'two@example.com'));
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
  // The link that asks an address outside of the organization for its yes: the question, the yes, the link used.
  const outsider = 'sales@lind.example';
  await mia.goto(hosted.at('Acme', '/admin/forms/acme-form/edit'));
  await main(mia).getByLabel('Send an email to', { exact: true }).fill(outsider);
  await button(mia, 'Save changes').click();
  await mia.waitForURL(/\/edit$/);
  const asks = await linkTo(mail, hosted, outsider);
  const theirs = await (await browser.newContext({ baseURL: hosted.url })).newPage();
  await theirs.goto(asks);
  await state(theirs);
  await button(theirs, 'Yes, send them here').click();
  await heading(theirs, /^You get the new messages of/);
  await state(theirs);
  await theirs.goto(asks);
  await heading(theirs, 'This link is too old');
  await state(theirs);
  // And the link in the foot of its emails: the question, the no, a link that is cut, and one of somebody who joined since.
  await theirs.request.post('/f/acme-form', { form: { message: 'After the yes' }, headers: { 'X-Forwarded-For': '203.0.113.9', Accept: 'text/html' }, maxRedirects: 0 });
  const ends = await linkTo(mail, hosted, outsider, 2);
  await theirs.goto(ends);
  await state(theirs);
  await button(theirs, 'End these emails').click();
  await heading(theirs, 'You get no more emails');
  await state(theirs);
  allowStatus(404);
  await theirs.goto(ends.slice(0, -1));
  await heading(theirs, 'This link does not work');
  await state(theirs);
  await invites(page, hosted, 'Acme', outsider);
  const joins = await (await browser.newContext({ baseURL: hosted.url })).newPage();
  await joins.goto(await linkTo(mail, hosted, outsider, 3));
  await field(joins, 'Password').fill(chosen);
  await acceptsTheTerms(joins);
  await button(joins, 'Create account and join').click();
  await joins.waitForURL(/\/admin/);
  await joins.context().close();
  await theirs.goto(ends);
  await heading(theirs, /^You belong to/);
  await state(theirs);

  await mail.stop();
  const account = hosted.at('Acme', '/admin/account');
  await page.goto(account);
  await asksForAnotherEmail(page, 'late@example.com', chosen);
  await expect(async () => {
    if (!(await wordsOn(page)).includes('could not be sent')) await page.goto(account);
    expect(await wordsOn(page)).toContain('could not be sent');
  }).toPass({ timeout: 15_000 });
  await look('account.html');
  await sendsTheSignUp(page, 'another@example.com');
  await heading(page, 'The email was not sent');
  await state();

  // One address too often, and then one computer.
  await untilTooMany(page, '/signup', { email: newOne, password: chosen, terms: 'on' });
  await sendsTheSignUp(page, newOne);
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
  const sentences = wordsOfTheService(ofAccounts.sentences);
  expect(sentences.filter((words) => !everything.includes(words) && !(words in unseen)), 'sentences of internal/hosted that were not seen').toEqual([]);
  expect(Object.keys(unseen).filter((words) => !sentences.includes(words)), 'on the list of what is not seen, and said nowhere').toEqual([]);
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
    await signsUp(page, newOne);
    await expect(main(page)).toContainText(`We are sending a link to ${newOne}. Open it to start. It works for 24 hours.`);
    await looksRight(page, 'auth.verify, on its way');
  });
});

test.describe('without a script', () => {
  test.use({ javaScriptEnabled: false });

  test('ORG-AC1, ORG-AC4: somebody signs up, and chooses a new password', async ({ page, hosted, mail }) => {
    await signsUp(page, newOne);
    await page.goto(await linkTo(mail, hosted, newOne));
    await button(page, 'Confirm').click();
    await heading(page, 'Your email is verified');

    await page.goto('/forgot');
    await field(page, 'Email').fill(newOne);
    await button(page, 'Send the link').click();
    await heading(page, 'Check your email');
    await page.goto(await linkTo(mail, hosted, newOne, 2));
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
