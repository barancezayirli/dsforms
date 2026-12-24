// The ways of people through the hosted service, as a browser goes them: signing up, the link of an email, an invite.
// accounts.spec.ts, organizations.spec.ts and the list of its pages (service-pages.ts) go them by these.
import type { Page } from '@playwright/test';
import { expect, type Hosted } from './hosted.ts';
import type { KeptMail } from './mailserver.ts';
import { withoutMarks } from './naming.ts';
import { main } from './parts.ts';

/** The password that whoever is new chooses. */
export const chosen = 'a passphrase of hers';

export const button = (page: Page, name: string | RegExp) => main(page).getByRole('button', { name, exact: typeof name === 'string' });
export const field = (page: Page, name: string) => main(page).getByLabel(name, { exact: true });

/** Waits for words on the page, however a name in them is set apart. */
export const says = (page: Page, words: string) =>
  expect.poll(async () => withoutMarks(await main(page).innerText()).replace(/\s+/g, ' '), 'what the page says').toContain(words);

/** Lets a form be sent with what a browser would stop by itself, so that the service answers it. */
export const sentAsItIs = (page: Page) =>
  main(page).evaluate((el) => {
    for (const form of el.querySelectorAll('form')) form.noValidate = true;
  });

/** Accepts the terms by the words beside the box, before the links in them. */
export const acceptsTheTerms = (page: Page) => main(page).getByText('I accept the').click({ position: { x: 4, y: 6 } });

/** The address of the link in the nth email to somebody, on this service. */
export async function linkTo(mail: KeptMail, hosted: Hosted, to: string, n = 1): Promise<string> {
  const { text } = await mail.letter(to, n);
  const link = text.split(/\s+/).find((word) => word.startsWith(hosted.url));
  if (!link) throw new Error(`no link to ${hosted.url} in ${JSON.stringify(text)}`);
  return link;
}

/** Sends the sign-up, and does not wait for what comes of it. */
export async function sendsTheSignUp(page: Page, email: string) {
  await page.goto('/signup');
  await field(page, 'Email').fill(email);
  await field(page, 'Password').fill(chosen);
  await acceptsTheTerms(page);
  await expect(main(page).getByRole('checkbox')).toBeChecked();
  await button(page, 'Create account').click();
}

export async function signsUp(page: Page, email: string) {
  await sendsTheSignUp(page, email);
  await expect(main(page).getByRole('heading', { name: 'Check your email', exact: true })).toBeVisible();
}

export async function signsIn(page: Page, email: string, password: string) {
  await field(page, 'Email').fill(email);
  await field(page, 'Password').fill(password);
  await button(page, 'Sign in').click();
}

/** Asks for the link to a new password. */
export async function forgets(page: Page, email: string) {
  await page.goto('/forgot');
  await field(page, 'Email').fill(email);
  await button(page, 'Send the link').click();
}

/** Types a new password on the page of its link, twice, and saves it. */
export async function saves(page: Page, password: string, again = password) {
  await field(page, 'New password').fill(password);
  await field(page, 'The same password again').fill(again);
  await button(page, 'Save password').click();
}

/** The card for another email on the page of the account: types both, and sends them. */
export async function asksForAnotherEmail(page: Page, email: string, password: string) {
  const card = main(page).locator('form').filter({ has: page.getByRole('button', { name: 'Change email' }) });
  await card.getByLabel('Email', { exact: true }).fill(email);
  await card.getByLabel('Current password', { exact: true }).fill(password);
  await button(page, 'Change email').click();
}

/** Sends a form of the service until it is asked too often. */
export async function untilTooMany(page: Page, to: string, form: Record<string, string>) {
  for (let n = 0; n < 50; n++) {
    if ((await page.request.post(to, { form, maxRedirects: 0 })).status() === 429) return;
  }
  throw new Error(`${to} was sent 50 times, and never too often`);
}

/** Sends an invite from the page for it. */
export async function invites(page: Page, hosted: Hosted, organization: string, email: string, role = 'Member') {
  await page.goto(hosted.at(organization, '/admin/members/invite'));
  await field(page, 'Email').fill(email);
  await main(page).getByText(role, { exact: true }).click();
  await button(page, 'Send invite').click();
}

/** Says yes to the question over the page. */
export const saysYes = (page: Page, name: RegExp) => page.getByRole('dialog').getByRole('button', { name }).click();
