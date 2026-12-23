import type { Page } from '@playwright/test';
import { tooPale } from './support/drawn.ts';
import { expectAccessible, expectFitForAFinger, expectNoSidewaysScroll, narrow, wide } from './support/expect.ts';
import { expect, passphrase, test as ofTheService, type Hosted } from './support/hosted.ts';
import { byKeyboard } from './support/keyboard.ts';
import { keptMail, type KeptMail } from './support/mailserver.ts';
import { main } from './support/parts.ts';
import { tabTo, themeOf } from './support/read.ts';

// The accounts of the hosted service in a browser (ORG-R1 to R4): each state as it is drawn (auth.signup, auth.verify,
// auth.forgot, auth.reset, confirm.link, auth.login and settings.account), and the ways through them without a script
// and with the keyboard alone. What each page does is tested in hosted_*_test.go.

const test = ofTheService.extend<{ mail: KeptMail; signedIn: Page }>({
  mail: async ({}, use) => {
    const mail = await keptMail();
    await use(mail);
    await mail.stop();
  },
  hostedOptions: async ({ mail }, use) => use({ mail }),
  signedIn: async ({ browserOf, hosted }, use) => {
    const page = await (await browserOf('ada@example.com')).newPage();
    await page.goto(hosted.at('Acme', '/admin/account'));
    await use(page);
  },
});

const [ada, newOne, moved] = ['ada@example.com', 'new@example.com', 'moved@example.com'];
const chosen = 'a passphrase of hers';

/** Fails on what is wrong with the state that is open, light and dark, in the narrowest window and in a wide one. */
async function looksRight(page: Page, state: string) {
  for (const size of [narrow, wide]) {
    await page.setViewportSize(size);
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme });
      await test.step(`${state}, ${size.width} px, ${colorScheme}`, async () => {
        expect(await themeOf(page)).toBe(colorScheme);
        await expectNoSidewaysScroll(page);
        await expectAccessible(page, { contrast: false });
        expect(await tooPale(page), 'too pale').toEqual([]);
      });
    }
    if (size === narrow) await expectFitForAFinger(main(page), { atLeast: 1 });
    else expect(await byKeyboard(page, 'main'), `${state}, by keyboard`).toEqual([]);
  }
}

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

async function signsUp(page: Page, email = newOne) {
  await page.goto('/signup');
  await field(page, 'Email').fill(email);
  await field(page, 'Password').fill(chosen);
  await main(page).getByText('I accept the').click({ position: { x: 4, y: 6 } }); // on its words, before the links in them
  await expect(main(page).getByRole('checkbox')).toBeChecked();
  await button(page, 'Create account').click();
  await heading(page, 'Check your email');
}

test('ORG-AC1, ORG-AC34: signing up, each state of it as it is drawn', async ({ page, browser, hosted, mail }) => {
  test.slow(); // each of its states is looked at four times
  await page.goto('/signup');
  await heading(page, 'Create your account');
  await looksRight(page, 'auth.signup.1');

  // A browser stops an empty field by itself, so the mistakes are ones that it lets through.
  await main(page).locator('form').evaluate((form: HTMLFormElement) => (form.noValidate = true));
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
  await main(page).locator('form').evaluate((form: HTMLFormElement) => (form.noValidate = true));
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

  const card = main(page).locator('form').filter({ has: page.getByRole('button', { name: 'Change email' }) });
  await card.getByLabel('Email', { exact: true }).fill(moved);
  await card.getByLabel('Current password', { exact: true }).fill(passphrase);
  await button(page, 'Change email').click();
  await expect(main(page)).toContainText(`Open the link we sent to ${moved} to finish.`);
  await looksRight(page, 'settings.account, when the link is on its way');

  await page.goto(await linkIn(mail, hosted, moved));
  await heading(page, 'Use this address from now on?');
  await expect(main(page)).toContainText(`You sign in with ${moved} instead of ${ada}. Your password stays the same.`);
  await looksRight(page, 'confirm.link.address');
  await button(page, 'Use the new address').click();
  await expect(main(page)).toContainText(moved);
  expect((await mail.letter(ada)).subject).toBe('Your address was changed');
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
  for (let n = 0; n < 5 && !(await box.evaluate((el) => el === document.activeElement)); n++) await page.keyboard.press('Tab');
  await expect(box).toBeFocused();
  await page.keyboard.press('Space');
  await expect(box).toBeChecked();
  await tabTo(page, /^Create account$/);
  await page.keyboard.press('Enter');
  await heading(page, 'Check your email');
});
