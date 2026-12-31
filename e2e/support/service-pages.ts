import { rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import type { Locator, Page } from '@playwright/test';
import { usesTool } from './asks.ts';
import { comes } from './comes.ts';
import { desk } from './expect.ts';
import { beside, emailsEnded, fiveSteps, saysAllFive, sendsAgain } from './happened.ts';
import { emptyForAMember, expect, nothingYet, passphrase, type Holds, type Hosted } from './hosted.ts';
import { getsOne, gives } from './made.ts';
import type { KeptMail } from './mailserver.ts';
import { menuButton } from './menu.ts';
import type { State } from './pages.ts';
import { bar, button, field, fills, heading, heldPanel, main, notices, rowOf, rows, says, steps, switcher } from './parts.ts';
import { acceptsTheTerms, asksForAnotherEmail, chosen, forgets, invites, linkTo, saves, sendsTheSignUp, sentAsItIs, signsUp, untilTooMany } from './people.ts';
import { allows, asksToBeLetIn, asksToRunIt, letsRunIt } from './question.ts';
import { signsIn } from './signin.ts';
import { adds, atStripe, leaves as leavesUnpaid, pays, paysWith, picks, sold, type AtStripe, type Sold } from './stripe.ts';
import type { Allows } from './test.ts';
import { agentAdds, formBuilder } from './waits.ts';

// The pages of the hosted service in every state they can be in, each with the longest name and email there are: 60 letters
// without a blank (ORG-AC33). every-service-page.spec.ts looks at each, and holds the list to the templates, to the
// addresses that the program registers, to the titles in its code and to the drawings. A new page or state goes in here.

/** What a state has to work with, on a service of its own. */
export interface Here extends Pick<Allows, 'allowStatus'> {
  /** Signed in as whoever the state is for. */
  page: Page;
  hosted: Hosted;
  mail: KeptMail;
  /** Where `sells` says what is sold there. */
  stripe: AtStripe;
  /** Another browser, in which somebody else is signed in, or nobody. */
  as(email?: string): Promise<Page>;
}

export interface ServiceState extends Pick<State, 'widths' | 'frame' | 'again'> {
  name: string;
  template: string;
  /** Its drawing in planning/design, or why there is none of its own. */
  drawn: string | { not: string };
  /** Who is signed in. Without one, nobody is. */
  who?: string;
  /** What is in the folder, where that is not `world`. */
  holds?: Holds;
  /** Settings of the service beside those of every state, where the state is of others. */
  env?: Record<string, string>;
  /** What is sold in Stripe, where the state is one of paying. */
  sells?: Sold;
  path?: string | ((h: Hosted) => string);
  act?: (here: Here) => Promise<unknown>;
  /** What lies under something open, as a selector. */
  except?: string;
  /** The size of a computer that it is drawn at, where that is not 1280 px. */
  largest?: typeof desk;
}

const sixty = (name: string) => `${name}${'vonhohenlohelangenburgschillingsfuerst'.repeat(2)}`.slice(0, 48) + '@example.com';
/** Who there is. The admin of the first organization owns the second one. */
export const people = { owner: sixty('wilhelmina'), admin: sixty('maximilian'), member: sixty('bartholomea'), alone: sixty('zebulon'), newcomer: sixty('konstantinopoulou') };
const { owner, admin, member, alone, newcomer } = people;
export const first = 'Donaudampfschifffahrtselektrizitaetenhauptbetriebswerkbauunterbeamte'.slice(0, 60);
export const second = 'Rindfleischetikettierungsueberwachungsaufgabenuebertragungsgesetz'.slice(0, 60);

export const form = { id: 'long-form', name: 'Quotes', messages: ['The first one', 'The second one'], held: ['An offer', 'Another offer'] };
export const list = { id: 'long-list', name: 'Launch', people: ['one@list.example', 'two@list.example'] };
const team = [{ email: owner, role: 'owner' as const }, { email: admin, role: 'admin' as const }, { email: member, role: 'member' as const }];
export const world: Holds = {
  organizations: [
    { name: first, members: team, forms: [form], waitlists: [list] },
    { name: second, members: [{ email: admin, role: 'owner' }, { email: member, role: 'member' }] },
  ],
  alone: [alone],
};
/** What is sold, with a first plan of one form. */
const oneForm: Sold = { ...sold, Start: { ...sold.Start, settings: { ...sold.Start.settings, forms: '1' } } };
/** What is sold, with a fourth and a fifth plan and a second extra: names of 60 letters without a blank, and the highest price there is. */
const longNames: Sold = {
  ...sold,
  [first]: { cents: 99_999_999, settings: { ...sold.Large.settings, place: '4', forms: '1000000', submissions: '1000000000', emails: '1000000000', twenty: 'yes', freebie: 'yes', own_name: 'yes' } },
  [second]: { cents: 1_234_567, settings: { ...sold.Large.settings, place: '5' } },
  [`${second.slice(0, 59)}x`]: { cents: 99_999_999, settings: { ...sold.Email.settings, place: '2', forms: '1000000', users: '1000000', submissions: '1000000000' } },
};
/** The one way to more on the page is the plans. */
const leadsToThePlans = async ({ page }: Here) => {
  await expect(main(page).getByRole('link', { name: 'See plans' })).toHaveCount(1);
  await expect(main(page).getByRole('link', { name: 'Ask us for more' })).toHaveCount(0);
};
/** The one way to more on the page is the extra. */
const leadsToEmail = async ({ page }: Here) => {
  await expect(main(page).getByRole('link', { name: 'Add email' })).toHaveCount(1);
  await expect(main(page).getByRole('link', { name: /See plans|Ask us for more/ })).toHaveCount(0);
};
const tellsWhoCan = async ({ page }: Here) => {
  await says(page, `${owner}, the owner, can change the plan.`);
  await expect(main(page).getByRole('link', { name: 'See plans' })).toHaveCount(0);
};
/** The same, with other limits. */
const with_ = (limits: Holds['limits'], more: Partial<Holds['organizations'][number]> = {}): Holds => ({ ...world, limits, organizations: world.organizations.map((o, n) => (n ? o : { ...o, ...more })) });
/** Of the first organization. */
const at = (path: string) => (h: Hosted) => h.at(first, path);

const notice = (page: Page, words: string | RegExp): Promise<void> => expect(notices(page).filter({ hasText: words }).first()).toBeVisible();
/** Has the form give a file, and opens where that is chosen. */
const givesOne = (words: string) => async ({ page, hosted }: Here) => {
  const section = at(`/admin/forms/${form.id}/freebie`)(hosted);
  await gives(page, form.id, { name: 'Price list 2027.pdf', content: Buffer.alloc(1800 * 1024, 'a line of the price list\n') }, undefined, section);
  await page.goto(section);
  await says(page, words);
};
/** Six lines, one of them long, made up. */
export const postalAddress = ['Boxworks B.V.', 'c/o Wilhelmina Doe', 'Flat 3, 2nd floor', `1 ${'Sample'.repeat(20)} Street`, '00000 Exampletown', 'Nowhereland'].join('\n');
/** The first email of an organization to a waitlist, on the page to write one. */
const writesTheFirst = async (page: Page) => {
  await fills(page, { Subject: 'The doors are open', Text: 'Come in.', 'Postal address': postalAddress });
  await button(page, /^Send to/).click();
  await page.getByRole('dialog').getByRole('button', { name: /^Send/ }).click();
  await page.waitForURL(/\/broadcasts\/[^/]+$/);
};
const nameSwitch = (page: Page) => main(page).getByRole('switch', { name: /Made with Formward/ });
/** To the page that asks for the new terms, in the place of this one of the first organization. */
const isToAccept = async ({ page, hosted, mail, allowStatus }: Here, wanted: string) => {
  allowStatus(403);
  await hosted.areToAccept(mail);
  await page.goto(at(wanted)(hosted));
  await heading(page, 'Our terms have changed');
};
const isWrong = (page: Page, n: number) => expect(main(page).locator('.field-error')).toHaveCount(n);
const question = (page: Page) => expect(page.getByRole('dialog').getByRole('button', { name: 'Cancel' })).toBeVisible();

/** Suspends the first organization, and opens a page of it. */
const toASuspended = async ({ page, hosted, allowStatus }: Here, path: string) => {
  allowStatus(403);
  hosted.suspends(first);
  await page.goto(at(path)(hosted));
  await heading(page, `${first} is suspended`);
};

/** A form with the longest name, one that nobody wrote to, and one whose messages all wait for room, beside the one there is. */
const itsForms = with_(undefined, { forms: [form, { id: 'long-name', name: second, messages: ['The only one'] }, { id: 'long-none', name: 'Never used' }, { id: 'long-waits', name: first, waits: [{ daysAgo: 1, many: 7 }] }] });
/** The button of the list that deletes this form. */
export const deletesForm = (page: Page, id: string) => main(page).locator(`form[action$="/admin/forms/${id}/delete"]`).getByRole('button', { name: 'Delete form' });
/** From the closed page to the list of its forms, each of which can be deleted. */
const toItsForms = async (here: Here) => {
  await toASuspended(here, '/admin/forms');
  await expect(here.page.getByRole('link', { name: 'Delete a form', exact: true })).toBeVisible();
  await here.page.getByRole('link', { name: 'Delete a form', exact: true }).click();
  await heading(here.page, 'Delete a form');
  await says(here.page, 'Quotes');
};
/** Presses the button of this form, and says yes. */
const deletesTheForm = async (page: Page, id: string) => {
  await deletesForm(page, id).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete form', exact: true }).click();
  await notice(page, 'Form deleted.');
};

/** The same, to its "Leave". */
const toItsLeave = async (here: Here) => {
  await toASuspended(here, '/admin');
  await expect(button(here.page, /^Leave/)).toBeVisible();
};

/** To the page before the payment, of the first plan that costs something. */
const toThePlan = async ({ page, hosted }: Here) => {
  await page.goto(at('/admin/plan/choose')(hosted));
  await main(page).getByRole('link', { name: 'Upgrade' }).first().click();
  await expect(button(page, 'Go on to payment')).toBeVisible();
};
/** And on to the payment page. */
const toThePayment = async (here: Here) => {
  await toThePlan(here);
  await button(here.page, 'Go on to payment').click();
  await expect(atStripe(here.page)).toBeVisible();
};

/** Pays for the second plan, with each extra where that is said, and goes back to the plans. */
const toThePlansAgain = async (here: Here, extras = false) => {
  await toThePlan(here);
  if (extras) for (const one of await main(here.page).getByRole('checkbox').all()) await one.check();
  await button(here.page, 'Go on to payment').click();
  await pays(here.page);
  await says(here.page, /plan now\.$/);
  await here.page.goto(at('/admin/plan/choose')(here.hosted));
};
/** And from there to the page of a bigger one or a smaller one. */
const toAnother = async (here: Here, which: 'Upgrade' | 'Go down', { card, extras }: { card?: 'is refused' | 'the bank asks'; extras?: boolean } = {}) => {
  await toThePlansAgain(here, extras);
  if (card) await paysWith(here.page, here.stripe, card);
  await main(here.page).getByRole('link', { name: which }).first().click();
  await heading(here.page, which === 'Upgrade' ? /^Upgrade to the / : /^Go down to the /);
};
/** Looks at a bigger plan while Stripe is away. */
const whileStripeIsAway = async (here: Here) => {
  for (const status of [502, 503]) here.allowStatus(status);
  await toAnother(here, 'Upgrade');
  await here.stripe.breaks('* *', 'away');
  await here.page.reload();
  await notice(here.page, 'Try again in a few minutes.');
  // It stays away: the page asks again by itself, and would be loaded anew while it is looked at.
};
const upgrades = (page: Page) => main(page).getByRole('button', { name: /^Upgrade and pay / });
const goesUp = async ({ page }: Here) => upgrades(page).click();
const goesDown = async ({ page }: Here) => main(page).getByRole('button', { name: /^Go down on / }).click();
/** Pays for the second plan, with each extra where that is said, and opens the page of payment and invoices. */
const toTheInvoices = async (here: Here, { extras = false, how = 'is charged' as Parameters<typeof pays>[1] } = {}) => {
  await toThePlan(here);
  if (extras) for (const one of await main(here.page).getByRole('checkbox').all()) await one.check();
  await button(here.page, 'Go on to payment').click();
  await pays(here.page, how);
  await says(here.page, /plan now\.$/);
  await here.page.goto(at('/admin/plan/payment')(here.hosted));
  await expect(button(here.page, 'Cancel the plan')).toBeVisible();
};
/** Three o'clock on the 1st: the month before is over, and the new one isn't charged yet. */
const toTheFirstHours = async ({ stripe, page }: Here) => {
  await stripe.turnsTo(new Date(Date.UTC(stripe.now().getUTCFullYear(), stripe.now().getUTCMonth() + 1, 1, 3)));
  await page.reload();
};
/** Cancels it there, and says yes to the question. */
const cancels = async ({ page }: Here) => {
  await button(page, 'Cancel the plan').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Cancel the plan' }).click();
  await expect(button(page, 'Keep the plan')).toBeVisible();
};
/** What a page says beside its lines, such as "Next payment". */
const term = (page: Page, name: string) => main(page).getByText(name, { exact: true });
/** Pays, and then the bank says no to the next month, which is open from then on. */
const toAnUnpaidMonth = async (here: Here) => {
  await toTheInvoices(here);
  await paysWith(here.page, here.stripe, 'is refused');
  const now = here.stripe.now();
  await here.stripe.turnsTo(new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + 1, 1, 12)));
  // The mark of the way back from the card has the page ask Stripe how it stands.
  await comes(here.page, term(here.page, 'Open'), { at: `${at('/admin/plan/payment')(here.hosted)}?from=card`, within: 45_000 });
};
/** The plan is ended at Stripe while its page of the card is open. Whoever comes back from there sees it at once. */
const endsThere = async ({ stripe, page }: Here) => {
  await button(page, 'Change on the payment page').click();
  await expect(atStripe(page, 'card')).toBeVisible();
  const [is] = (await stripe.does('GET', 'subscriptions', 'limit', '1')).data;
  await stripe.does('DELETE', `subscriptions/${is.id}`);
  await leavesUnpaid(page);
  await expect(main(page).getByRole('link', { name: 'See plans' })).toBeVisible();
};

/** Has the service ask Stripe how it stands, from the page of payment and invoices: back from the page of the card it does. News alone is looked at within a minute. */
export const asksStripe = async (page: Page) => {
  await button(page, 'Change on the payment page').click();
  await expect(atStripe(page, 'card')).toBeVisible();
  await leavesUnpaid(page);
  await heading(page, 'Payment and invoices');
  // An organization's pages ask Stripe only so often. One that got no turn says so, and looks again by itself.
  await expect(main(page).getByText("Your invoices can't be shown now.")).toHaveCount(0, { timeout: 30_000 });
};
/** The next month there is paid with such a card. It is an hour after Stripe tried to take it, and the service knows. */
export const failsThere = async ({ stripe, page }: Pick<Here, 'stripe' | 'page'>, how: Parameters<typeof picks>[1] = 'is refused') => {
  await button(page, 'Change on the payment page').click();
  await picks(page, how);
  await leavesUnpaid(page);
  await stripe.turnsTo(new Date(Date.UTC(stripe.now().getUTCFullYear(), stripe.now().getUTCMonth() + 1, 1, 12)));
  await asksStripe(page);
  await page.goto(new URL('fix', page.url()).href);
  await heading(page, how === 'is disputed' ? 'Your payment is disputed' : 'Fix your payment');
};
/** The bigger plan or the extra is bought with a card whose payment is disputed, and the service knows. It begins at payment and invoices, and ends on the page that says what happens. */
export const isDisputedThere = async ({ stripe, page }: Pick<Here, 'stripe' | 'page'>, change: 'a bigger plan' | 'an extra') => {
  const billing = page.url();
  await button(page, 'Change on the payment page').click();
  await picks(page, 'is disputed');
  await leavesUnpaid(page);
  await page.goto(new URL('choose', billing).href);
  if (change === 'an extra') await main(page).locator('[data-extra]').getByRole('link', { name: 'Add' }).first().click();
  else await main(page).getByRole('link', { name: 'Upgrade' }).first().click();
  await (change === 'an extra' ? addsIt(page) : upgrades(page)).click();
  await expect(page).toHaveURL(/\/admin\/plan$/);
  await page.goto(billing);
  await asksStripe(page);
  await page.goto(new URL('fix', billing).href);
  await heading(page, 'Your payment is disputed');
};
/** The bigger plan was bought, and its money went back in Stripe by hand. The one from before isn't sold any more, so Stripe has it again only from the next 1st, and the service knows. It begins and ends at payment and invoices. */
export const goesBackThere = async ({ stripe, page }: Pick<Here, 'stripe' | 'page'>, former: string) => {
  const [last] = (await stripe.does('GET', 'charges', 'limit', '1')).data;
  await stripe.does('POST', 'refunds', 'payment_intent', last.payment_intent);
  await stripe.does('POST', `products/${stripe.product(former)}`, 'active', 'false');
  await asksStripe(page);
};
/** What a page of a plan or of an extra says then: the sentence with the day of the next 1st. */
export const from1st = (stripe: AtStripe) => {
  const next = new Date(Date.UTC(stripe.now().getUTCFullYear(), stripe.now().getUTCMonth() + 1, 1));
  return `You can change the plan again from ${next.toLocaleDateString('en-US', { month: 'long', day: 'numeric', timeZone: 'UTC' })}.`;
};
const whileHeld = async (here: Here, path: string) => {
  await toAnother(here, 'Upgrade');
  await goesUp(here);
  await says(here.page, /is on the Large plan now\.$/);
  await here.page.goto(at('/admin/plan/payment')(here.hosted));
  await goesBackThere(here, 'Middle');
  await here.page.goto(at(path)(here.hosted));
  await says(here.page, from1st(here.stripe));
};
/** Such a page, after somebody has paid for a plan and an extra. */
const toTheFailed = async (here: Here, how?: Parameters<typeof failsThere>[1]) => {
  await toTheInvoices(here, { extras: true });
  await failsThere(here, how);
};
/** To the page of the extra, for whoever pays for a plan already. */
const toTheExtra = async (here: Here, card?: 'is refused' | 'the bank asks') => {
  await toThePlansAgain(here);
  if (card) await paysWith(here.page, here.stripe, card);
  await main(here.page).locator('[data-extra]').getByRole('link', { name: 'Add' }).first().click();
  await expect(addsIt(here.page)).toBeVisible();
};
const addsIt = (page: Page) => main(page).getByRole('button', { name: /^Add and pay \$/ });
/** Pays for a plan and the extra, and goes to the page of the plan. */
const withTheExtra = async (here: Here) => {
  await toThePlansAgain(here, true);
  await here.page.goto(at('/admin/plan')(here.hosted));
  await expect(stopsIt(here.page)).toBeVisible();
};
const stopsIt = (page: Page) => main(page).locator('[data-extra]').getByRole('button', { name: 'Stop', exact: true }).first();
const saysYes = (page: Page) => page.getByRole('button', { name: /^Stop on \w+ \d+$/ });

/** Types into the fields by their labels and presses a button; the browser stops nothing by itself. */
const sends = async (page: Page, fields: Record<string, string>, press: string) => {
  await sentAsItIs(page);
  await fills(page, fields);
  await button(page, press).click();
};
/** Sends messages to the form as its visitors do, each from a computer of its own. */
const writes = async ({ page, hosted }: Here, messages: string[]) => {
  for (const [n, message] of messages.entries()) {
    const sent = await page.request.post(`${hosted.url}/f/${form.id}`, { form: { message }, headers: { 'X-Forwarded-For': `203.0.113.${n + 1}`, Accept: 'text/html' }, maxRedirects: 0 });
    expect(sent.status(), 'the message is taken').toBe(302);
  }
};
/** Opens the menu of the organizations; on a phone the drawer it stands in comes first, to its place. */
export const opensTheMenu = async (page: Page) => {
  const opens = switcher(page).locator('summary');
  if (!(await opens.isVisible())) await menuButton(page).click();
  await expect.poll(async () => (await opens.boundingBox())?.x ?? -1, 'the menu is in its place').toBeGreaterThanOrEqual(0);
  await expect.poll(() => page.locator('.sidebar').evaluate((el) => el.getAnimations().length), 'the menu glides still').toBe(0);
  await opens.click();
  await expect(switcher(page).getByRole('link', { name: 'New organization' })).toBeVisible();
};
/** Has an agent of whoever is signed in ask for a deletion, of an organization by its name or of an account by its email, and opens the page of the question. */
export const asksToDelete = async (here: Pick<Here, 'page' | 'hosted'>, whom: string, reason = 'They asked for it by email.') => {
  const { page, hosted } = here;
  const token = await letsRunIt(here, 'Claude', 'Ask to delete');
  const uses = <T>(name: string, args: Record<string, unknown>) => usesTool<T>(hosted.url, token, name, args, '/service');
  const what = whom.includes('@') ? 'account' : 'organization';
  const id = what === 'account' ? (await uses<{ accounts: { id: string }[] }>('find_accounts', { find: whom })).accounts[0]!.id : hosted.id(whom);
  const { page: link } = await uses<{ page: string }>('ask_to_delete', { what, id, reason });
  await page.goto(link);
  return link;
};
/** Says yes on that page, which takes the password. */
export const deletesIt = async (page: Page, password = passphrase) => {
  await fills(page, { 'Your password': password });
  await button(page, /^Delete (everything|the account)$/).click();
};
/** An invite from the owner, and the page of its link in this browser. */
const invited = async ({ as, hosted, mail, page }: Here, email: string, role?: string) => {
  const from = await as(owner);
  await invites(from, hosted, first, email, role);
  await says(from, `Invite sent to ${email}.`);
  const link = await linkTo(mail, hosted, email);
  await page.goto(link);
  return link;
};
const stranger = sixty('aurelia');
/** The owner types an address of nobody in the organization into a form, in a browser of their own or this one. */
const saysWhere = async (page: Page, hosted: Hosted) => {
  await page.goto(hosted.at(first, `/admin/forms/${form.id}/edit`));
  await sends(page, { 'Send an email to': stranger }, 'Save changes');
  await says(page, `Saved. We sent a link to ${stranger}.`); // The next page would break off the save.
};
const asksStranger = async ({ page, hosted }: Here) => {
  await saysWhere(page, hosted);
  await page.goto(hosted.at(first, `/admin/forms/${form.id}/edit`));
  await notice(page, `${stranger} gets no emails yet.`);
};
/** Opens the link that the stranger got, in this browser, in which nobody is signed in. */
const opensItsLink = async ({ as, hosted, mail, page }: Here) => {
  await saysWhere(await as(owner), hosted);
  const link = await linkTo(mail, hosted, stranger);
  await page.goto(link);
  return link;
};

/** The stranger says yes, a message comes, and the link in the foot of its email is opened in this browser. */
const opensItsEnd = async (here: Here) => {
  await opensItsLink(here);
  await button(here.page, 'Yes, send them here').click();
  await heading(here.page, /^You get the new messages of/);
  await here.page.request.post(`/f/${form.id}`, { form: { message: 'After the yes' }, headers: { 'X-Forwarded-For': '203.0.113.9', Accept: 'text/html' }, maxRedirects: 0 });
  const link = await linkTo(here.mail, here.hosted, stranger, 2);
  await here.page.goto(link);
  return link;
};
const endsThem = async (here: Here) => {
  await opensItsEnd(here);
  await button(here.page, 'End these emails').click();
  await heading(here.page, 'You get no more emails');
};
/** Not drawn: the owner is shown a picture of each (T45 of phase 4). */
const asLeaving = { not: 'the shape of the page that leaves a waitlist' };

/** Picks what is held and says that it is no spam. */
const noSpam = (many: number) => async ({ page }: Here) => {
  const all = rows(page);
  for (let n = 0; n < many; n++) await all.nth(n).locator('label').click();
  await bar(page).getByRole('button', { name: 'Not spam', exact: true }).click();
  await expect(notices(page).first()).toBeVisible();
};

/**
 * Sends a form as a browser without a script does: nothing was asked, and the page that asks answers, at the address
 * that the form sends to. What it asks can stand on the page before it too, so that alone doesn't say that it is there.
 */
const sendsUnasked = async (page: Page, form: Locator, asks: string | RegExp) => {
  const to = await form.evaluate((f: HTMLFormElement) => new URL(f.action).pathname);
  expect(new URL(page.url()).pathname, 'the page before the question has another address').not.toBe(to);
  await form.evaluate((f: HTMLFormElement) => f.submit());
  await page.waitForURL((url) => url.pathname === to);
  await says(page, asks);
};

/** Leaves the organization, and says yes to the question. */
const leaves = async (page: Page) => {
  await button(page, /^Leave/).click();
  await page.getByRole('dialog').getByRole('button', { name: /^Leave/ }).click();
  await notice(page, 'You left');
};

const data = at('/admin/organization/data');
/** Writes into the database of the running service, for what is over at once or takes days. */
const writesDown = (hosted: Hosted, sql: string, ...values: string[]) => {
  const db = new DatabaseSync(join(hosted.folder, 'hosted', 'service.db'), { timeout: 5_000 });
  db.prepare(sql).run(...values);
  db.close();
};
/** Asks for an export that is not done while anybody looks. */
const isMade = async (page: Page, hosted: Hosted, press: string) => {
  hosted.neverEndsItsFile(first);
  await button(page, press).click();
  await says(page, 'Preparing.');
};
/** Presses for an export and waits until there is what the press leads to. The page can be left meanwhile. */
const prepares = async (page: Page, press: string, leadsTo: Locator) => {
  await button(page, press).click();
  await comes(page, leadsTo, { within: 30_000 });
};
const exported = (page: Page) => prepares(page, 'Prepare the export', main(page).getByRole('link', { name: 'Download', exact: true }));
/** Has a first file made, on the page of the data, and then new ones until it is said that there were too many. */
export const tooOften = async (page: Page) => {
  const [tooMany, again, there] = [main(page).getByText(/Too many [a-z ]+\. Try again later\./), button(page, 'Prepare a new one'), page.url()];
  await exported(page);
  for (let n = 0; n < 5; n++) {
    await again.click();
    await page.waitForLoadState();
    if (await tooMany.isVisible()) break;
    await comes(page, again, { at: there, within: 30_000 });
  }
  await expect(tooMany).toBeVisible();
};

const removal = at('/admin/account/delete');
const mine = (page: Page) => page.getByRole('button', { name: 'Delete my account', exact: true });
/** Types a password into the question and answers it; the box is over the page. */
const answersWith = async (page: Page, password: string) => {
  await page.getByLabel('Your password', { exact: true }).fill(password);
  await mine(page).click();
};
const wrongly = async ({ page }: Here) => {
  await answersWith(page, 'a passphrase that is wrong');
  await says(page, 'This is not your current password.');
};
const removalOfAll = at('/admin/organization/delete');
/** The field for the name of the organization, over the page. */
const itsName = (page: Page) => page.getByRole('dialog').getByRole('textbox', { name: /^Type .* to go on$/ });
/** Deletes an organization, from the question that is open. */
const goes = async (page: Page, name: string) => {
  await itsName(page).fill(name);
  await page.getByRole('button', { name: 'Delete everything', exact: true }).click();
  await heading(page, new RegExp(`${name}.? is deleted$`));
};
/** An address as long as one may be, 254 signs. */
const longest = `${'a'.repeat(64)}@${['b', 'c', 'd'].map((one) => one.repeat(61)).join('.')}.com`;
/** Two organizations that both have only this owner. */
const ownsBoth: Holds = { ...world, organizations: world.organizations.map((o) => ({ ...o, members: [{ email: owner, role: 'owner' as const }] })) };

const theMenu = { template: 'base.html', except: 'nav[data-live="menu"]' }; // which the open list lies over
/** The menu of the organizations at its two places: over the page's own menu, and in the drawer of a phone. */
const menuStates = (name: string, drawn: string, who: string, before?: (here: Here) => Promise<unknown>): ServiceState[] =>
  [{ widths: [1280, 768], frame: true as const }, { widths: [390, 320], again: true as const }].map((where) => ({
    ...theMenu, ...where, name: `${name}, ${where.frame ? 'beside the page' : 'on a phone'}`, drawn, who, path: at('/admin/members'),
    act: async (here) => {
      // Once, though the menu is opened again at each width.
      if (before && !(await switcher(here.page).locator('.tag').count())) {
        await before(here);
        await here.page.reload();
      }
      await opensTheMenu(here.page);
    },
  }));

/** `nothingYet`, with these names. */
const nothing: Holds = { organizations: nothingYet.organizations.map((o, n) => ({ ...o, name: [first, second][n]!, members: [{ email: owner, role: 'owner' }, { email: member, role: 'member' }] })) };
const noAgents = with_({ agents: false });
/** With forms that write to somebody, who is asked about with their names when they go. */
const tells = (email: string) => with_({}, { forms: [1, 2, 3, 4].map((n) => ({ id: `tells-${n}`, name: `Quotes number ${n}`, tells: [email] })) });
const full = with_({ messages: 1 });
const waitsLong = [{ daysAgo: 27, many: 9 }, { daysAgo: 1, many: 15 }, { daysAgo: 0, many: 18 }];
const waiting = with_({ messages: 5 }, { forms: [{ ...form, waits: waitsLong }], waitlists: [{ ...list, waits: [{ daysAgo: 2, many: 7 }] }] });
/** Of the same shape as one that is drawn. */
const like = (what: string) => ({ not: `the box or line of "${what}" on another page` });
const words = (what: string) => ({ not: `the page of "${what}" with another sentence` });

export const ofTheService: ServiceState[] = [
  // The website, for whoever is not signed in (LCH-AC1).
  { name: 'the website, home', template: 'web_home.html', path: '/', drawn: 'web.home.page', frame: true, largest: desk },
  { name: 'the website, your own server', template: 'web_selfhost.html', path: '/self-hosting', drawn: 'web.selfhost.page', frame: true, largest: desk },
  { name: 'the website, the prices', template: 'web_pricing.html', path: '/pricing', sells: sold, drawn: 'web.pricing.month', frame: true, largest: desk },
  { name: 'the website, the prices of many plans with long names', template: 'web_pricing.html', path: '/pricing', sells: longNames, drawn: like('web.pricing.month'), frame: true, largest: desk },
  { name: 'the website, the price of one plan alone', template: 'web_pricing.html', path: '/pricing', sells: { Start: sold.Start }, drawn: like('web.pricing.month'), frame: true, largest: desk },
  { name: 'the website, before there are plans', template: 'web_pricing.html', path: '/pricing', drawn: words('web.pricing.month'), frame: true, largest: desk },
  ...([['terms', '/terms'], ['privacy', '/privacy'], ['use', '/acceptable-use'], ['data', '/data']] as const).map(([name, path]) => (
    { name: `the website, a legal page: ${name}`, template: 'web_legal.html', path, drawn: `web.legal.${name}`, frame: true, largest: desk })),
  { name: 'the website, the page to say no to being counted', template: 'web_dontcount.html', path: '/privacy/dont-count', drawn: { not: 'a title, two sentences and one button on the website' }, frame: true, largest: desk },
  { name: 'the website, the page to say no, where visits are counted', template: 'web_dontcount.html', path: '/privacy/dont-count', env: { OPENPANEL_URL: 'http://127.0.0.1:9', OPENPANEL_CLIENT_ID: 'zz_made_up', OPENPANEL_CLIENT_SECRET: 'zz_made_up_too' }, drawn: { not: 'the same page with its other sentence' }, frame: true, largest: desk },
  { name: 'the website, after saying no to being counted', template: 'web_dontcount.html', path: '/privacy/dont-count', drawn: { not: 'the same page without its button' }, frame: true, largest: desk, act: async ({ page }) => {
    await page.getByRole('main').getByRole('button', { name: "Don't count my visits" }).click();
    await page.getByRole('heading', { name: "Your visits aren't counted" }).waitFor();
  } },
  { name: 'the website, its header and its footer', template: 'parts.html', path: '/self-hosting', drawn: 'web.selfhost.page', frame: true, largest: desk },

  // Signing up, and the link of its email.
  { name: 'sign up', template: 'signup.html', path: '/signup', drawn: 'auth.signup.empty' },
  { name: 'sign up, with mistakes', template: 'signup.html', path: '/signup', drawn: 'auth.signup.errors', act: async ({ page }) => {
    await sends(page, { Email: 'ada@boxworks', Password: 'short' }, 'Create account');
    await isWrong(page, 3);
  } },
  { name: 'sign up, asked too often', template: 'signup.html', path: '/signup', drawn: { not: 'an error over the fields of "auth.signup.errors"' }, act: async ({ page, allowStatus }) => {
    allowStatus(429);
    await untilTooMany(page, '/signup', { email: newcomer, password: chosen, terms: 'on' });
    await sendsTheSignUp(page, newcomer);
    await notice(page, 'Too many emails were asked for.');
  } },
  { name: 'sign up, after a link that is too old', template: 'signup.html', path: '/verify/', drawn: { not: 'a line over the fields of "auth.signup.empty"' }, act: async ({ page }) => {
    await button(page, 'Send a new link').click();
    await says(page, 'Fill this in again with the same email, and we send you a new link.');
  } },
  { name: 'sign up, before the service is open', template: 'account_state.html', drawn: words('auth.verify.old'), act: async ({ page, hosted }) => {
    hosted.isOpen(false);
    await page.goto('/signup');
    await says(page, "Formward isn't open for new accounts yet.");
  } },
  { name: 'wait for the email', template: 'account_state.html', drawn: 'auth.verify.waiting', act: ({ page }) => signsUp(page, newcomer) },
  { name: 'wait for the email, sent again', template: 'account_state.html', drawn: 'auth.verify.again', act: async ({ page }) => {
    await signsUp(page, newcomer);
    await button(page, 'Send it again').click();
    await notice(page, 'Sent again.');
  } },
  { name: 'wait for the email, another sign-up meanwhile', template: 'account_state.html', drawn: { not: 'an error over the page of "auth.verify.waiting"' }, act: async ({ page }) => {
    await signsUp(page, newcomer);
    await signsUp(await page.context().newPage(), 'another@example.com');
    await button(page, 'Send it again').click();
    await notice(page, 'Another sign-up was started');
  } },
  { name: 'the email was not sent', template: 'account_state.html', drawn: words('auth.verify.waiting'), act: async ({ page, mail }) => {
    await mail.stop();
    await sendsTheSignUp(page, newcomer);
    await heading(page, 'The email was not sent');
  } },
  { name: 'confirm the email', template: 'account_state.html', drawn: 'confirm.link.signup', act: async ({ page, hosted, mail }) => {
    await signsUp(page, newcomer);
    await page.goto(await linkTo(mail, hosted, newcomer));
    await heading(page, 'Confirm your email');
  } },
  { name: 'confirm the email in another browser', template: 'account_state.html', drawn: { not: '"confirm.link.signup" with a field for the password' }, act: async ({ page, as, hosted, mail }) => {
    await signsUp(await as(), newcomer);
    await page.goto(await linkTo(mail, hosted, newcomer));
    await expect(field(page, 'Password')).toBeVisible();
  } },
  { name: 'confirm the email with a wrong password', template: 'account_state.html', drawn: { not: '"confirm.link.signup" with a field for the password, which is wrong' }, act: async ({ page, as, hosted, mail }) => {
    await signsUp(await as(), newcomer);
    await page.goto(await linkTo(mail, hosted, newcomer));
    await sends(page, { Password: 'a passphrase that is wrong' }, 'Confirm');
    await isWrong(page, 1);
  } },
  { name: 'the email is confirmed', template: 'account_state.html', drawn: 'auth.verify.done', act: async ({ page, hosted, mail }) => {
    await signsUp(page, newcomer);
    await page.goto(await linkTo(mail, hosted, newcomer));
    await button(page, 'Confirm').click();
    await heading(page, 'Your email is verified');
  } },
  { name: 'a link to confirm that is too old', template: 'account_state.html', path: '/verify/', drawn: 'auth.verify.old', act: ({ page }) => heading(page, 'This link is too old') },

  // New terms, asked for in the place of the page that somebody wanted (LCH-AC5).
  { name: 'new terms, for an owner', template: 'terms.html', who: owner, holds: { ...world, earlier: [owner] }, drawn: 'terms.changed', act: async (here) => {
    await isToAccept(here, '/admin/forms');
    await expect(main(here.page).getByRole('link', { name: 'Export everything', exact: true })).toBeVisible();
  } },
  { name: 'new terms, for a member', template: 'terms.html', who: member, holds: { ...world, earlier: [member] }, drawn: { not: '"terms.changed" without the export, which is for owners' }, act: async (here) => {
    await isToAccept(here, '/admin/forms');
    await expect(main(here.page).getByRole('link', { name: 'Export everything', exact: true })).toHaveCount(0);
  } },
  { name: 'new terms, without a tick', template: 'terms.html', who: owner, holds: { ...world, earlier: [owner] }, drawn: { not: '"terms.changed" with the error of the box in "auth.signup.errors"' }, act: async (here) => {
    await isToAccept(here, '/admin/forms');
    await sends(here.page, {}, 'Go on');
    await says(here.page, 'Accept the terms to go on.');
    await isWrong(here.page, 1);
  } },

  // Signing in, and a new password.
  { name: 'sign in', template: 'login.html', path: '/admin/login', drawn: { not: '"auth.signin", drawn as batch 1 has it, with the two links of the service' } },
  { name: 'sign in, refused', template: 'login.html', path: '/admin/login', drawn: like('auth.signin'), act: async ({ page }) => {
    await signsIn(page, owner, 'a passphrase that is wrong');
    await notice(page, 'Invalid email or password.');
  } },
  { name: 'sign in, too many wrong tries', template: 'login.html', path: '/admin/login', drawn: like('auth.signin'), act: async ({ page, allowStatus }) => {
    allowStatus(429);
    await untilTooMany(page, '/admin/login', { username: owner, password: 'a passphrase that is wrong' });
    await signsIn(page, owner, 'a passphrase that is wrong');
    await notice(page, 'Too many failed attempts.');
  } },
  { name: 'forgot', template: 'forgot.html', path: '/forgot', drawn: 'auth.forgot.empty' },
  { name: 'forgot, with a mistake', template: 'forgot.html', path: '/forgot', drawn: { not: '"auth.forgot.empty" with an error at its field, as in "auth.signup.errors"' }, act: async ({ page }) => {
    await sends(page, { Email: 'ada@boxworks' }, 'Send the link');
    await isWrong(page, 1);
  } },
  { name: 'forgot, asked too often', template: 'forgot.html', path: '/forgot', drawn: { not: '"auth.forgot.empty" with an error over its field' }, act: async ({ page, allowStatus }) => {
    allowStatus(429);
    await untilTooMany(page, '/forgot', { email: owner });
    await forgets(page, owner);
    await notice(page, 'Too many emails were asked for.');
  } },
  { name: 'forgot, the link is on its way', template: 'account_state.html', drawn: 'auth.forgot.sent', act: async ({ page }) => {
    await forgets(page, owner);
    await heading(page, 'Check your email');
  } },
  ...([['', undefined, 'auth.reset.empty'], [', with mistakes', ['short', 'another'], 'auth.reset.errors']] as const).map(([name, types, drawn]): ServiceState => ({
    name: `a new password${name}`, template: 'reset.html', drawn, act: async ({ page, hosted, mail }) => {
      await forgets(page, owner);
      await page.goto(await linkTo(mail, hosted, owner));
      await heading(page, 'Choose a new password');
      if (!types) return;
      await sentAsItIs(page);
      await saves(page, types[0], types[1]);
      await expect(main(page).locator('.field-error').first()).toBeVisible();
      await sentAsItIs(page);
      await saves(page, chosen, 'another');
      await says(page, 'The two passwords are not the same.');
    },
  })),
  { name: 'a new password, too short', template: 'reset.html', drawn: { not: '"auth.reset.errors", at the other field' }, act: async ({ page, hosted, mail }) => {
    await forgets(page, owner);
    await page.goto(await linkTo(mail, hosted, owner));
    await sentAsItIs(page);
    await saves(page, 'short');
    await says(page, 'Too short.');
  } },
  { name: 'the new password is saved', template: 'account_state.html', drawn: 'auth.reset.done', act: async ({ page, hosted, mail }) => {
    await forgets(page, owner);
    await page.goto(await linkTo(mail, hosted, owner));
    await saves(page, chosen);
    await heading(page, 'Password saved');
  } },
  { name: 'a link to a new password that is too old', template: 'account_state.html', path: '/reset/', drawn: 'auth.reset.old', act: ({ page }) => heading(page, 'This link is too old') },

  // The account, and another email.
  { name: 'account', template: 'account.html', who: owner, path: at('/admin/account'), drawn: 'settings.account.hosted' },
  { name: 'account, of whoever runs the service, with an agent, in a suspended organization', template: 'account.html', who: owner, drawn: { not: 'the page of a suspended organization with the card of "settings.tokens" for the agents' }, act: async (here) => {
    await letsRunIt(here, 'Assistant'.repeat(8));
    await toASuspended(here, '/admin');
    await here.page.goto(here.hosted.at(first, '/admin/account'));
    await expect(button(here.page, /^Disconnect /)).toHaveCount(1);
  } },
  { name: 'account, of whoever runs the service, with two agents', template: 'account.html', who: owner, path: at('/admin/account'), drawn: { not: '"settings.account.hosted" with the connected apps of "settings.tokens" as a card of its own' }, act: async (here) => {
    for (const client of ['Claude', 'Assistant'.repeat(8)]) await letsRunIt(here, client);
    await here.page.goto(here.hosted.at(first, '/admin/account'));
    await expect(button(here.page, /^Disconnect /)).toHaveCount(2);
  } },
  { name: 'account, another email with mistakes', template: 'account.html', who: owner, path: at('/admin/account'), drawn: 'settings.account.errors', act: async ({ page }) => {
    await sentAsItIs(page);
    await asksForAnotherEmail(page, 'moved@boxworks', 'a passphrase that is wrong');
    await isWrong(page, 2);
  } },
  { name: 'account, another password with mistakes', template: 'account.html', who: owner, path: at('/admin/account'), drawn: 'settings.account.errors', act: async ({ page }) => {
    await sentAsItIs(page);
    const card = main(page).locator('form').filter({ has: page.getByRole('button', { name: 'Save password' }) });
    for (const [label, value] of [['Current password', 'a passphrase that is wrong'], ['New password', 'short'], ['The same password again', 'another']] as const) await card.getByLabel(label, { exact: true }).fill(value);
    await button(page, 'Save password').click();
    await expect(card.locator('.field-error').first()).toBeVisible();
  } },
  { name: 'account, another email is asked for', template: 'account.html', who: owner, path: at('/admin/account'), drawn: { not: 'the line of "settings.account.done" with another sentence' }, act: async ({ page }) => {
    await asksForAnotherEmail(page, newcomer, passphrase);
    await notice(page, 'Open the link we sent to');
  } },
  { name: 'account, the password is saved', template: 'account.html', who: owner, path: at('/admin/account'), drawn: 'settings.account.done', act: async ({ page }) => {
    const card = main(page).locator('form').filter({ has: page.getByRole('button', { name: 'Save password' }) });
    await card.getByLabel('Current password', { exact: true }).fill(passphrase);
    await saves(page, chosen);
    await expect(notices(page)).toBeVisible();
  } },
  { name: 'account, too many wrong tries', template: 'account.html', who: owner, path: at('/admin/account'), drawn: { not: 'an error over the cards of "settings.account.errors"' }, act: async ({ page, allowStatus }) => {
    allowStatus(429);
    const tooMany = main(page).getByText('Too many failed attempts.');
    for (let n = 0; n < 50 && !(await tooMany.isVisible()); n++) await asksForAnotherEmail(page, newcomer, 'a passphrase that is wrong');
    await expect(tooMany).toBeVisible();
  } },
  ...([
    ['confirm another email', 'confirm.link.address', false, 'Use this address from now on?'],
    ['the email was changed', words('auth.verify.done'), true, 'Your address was changed'],
  ] as const).map(([name, drawn, press, title]): ServiceState => ({
    name, template: 'account_state.html', drawn, who: owner, path: at('/admin/account'), act: async ({ page, hosted, mail }) => {
      await asksForAnotherEmail(page, newcomer, passphrase);
      await page.goto(await linkTo(mail, hosted, newcomer));
      if (press) await button(page, 'Use the new address').click();
      await heading(page, title);
    },
  })),
  { name: 'a link to another email that is too old', template: 'account_state.html', path: '/address/', drawn: words('auth.verify.old'), act: ({ page }) => heading(page, 'This link is too old') },

  // Making an organization.
  { name: 'the first organization', template: 'organization_name.html', who: alone, path: '/admin', drawn: 'org.create.first' },
  { name: 'the first organization, of whoever runs the service, with an agent', template: 'organization_name.html', who: alone, path: '/admin', env: { SERVICE_OWNER: alone }, drawn: { not: '"org.create.first" with the card of the agents below it' }, act: async (here) => {
    await letsRunIt(here, 'Claude');
    await here.page.goto(here.hosted.url + '/admin');
    await expect(button(here.page, 'Disconnect Claude')).toHaveCount(1);
  } },
  { name: 'the first organization, with a mistake', template: 'organization_name.html', who: alone, path: '/admin', drawn: 'org.create.first-error', act: async ({ page }) => {
    await sends(page, { Name: '' }, 'Create organization');
    await isWrong(page, 1);
  } },
  { name: 'the first organization, with invites that wait', template: 'organization_name.html', who: alone, drawn: { not: 'the invites that wait beside "org.create.first"' }, act: async (here) => {
    for (const [who, organization] of [[owner, first], [admin, second]] as const) {
      const from = await here.as(who);
      await invites(from, here.hosted, organization, alone);
      await says(from, 'Invite sent to');
    }
    await here.page.goto('/admin');
    await expect(main(here.page).getByRole('link', { name: 'See the invite' })).toHaveCount(2);
  } },
  { name: 'the first organization, after leaving the last one', template: 'organization_name.html', who: alone, holds: { ...world, organizations: [{ ...world.organizations[0]!, members: [...team, { email: alone, role: 'member' }] }], alone: [] }, path: at('/admin/organization'), drawn: { not: 'the line of "org.leave.done" over "org.create.first"' }, act: ({ page }) => leaves(page) },
  { name: 'another organization', template: 'organization_new.html', who: owner, path: at('/admin/organizations/new'), drawn: 'org.create.another' },
  { name: 'another organization, with a mistake', template: 'organization_new.html', who: owner, path: at('/admin/organizations/new'), drawn: { not: '"org.create.another" with the error of "org.create.first-error"' }, act: async ({ page }) => {
    await sends(page, { Name: 'www.harbour' }, 'Create organization');
    await isWrong(page, 1);
  } },
  { name: 'another organization, with a free one already', template: 'organization_new.html', who: owner, path: at('/admin/organizations/new'), drawn: { not: 'the box of "limit.reached.shapes", with "You have a free organization already."' }, act: async ({ page, hosted }) => {
    await field(page, 'Name').fill('Harbour');
    await button(page, 'Create organization').click();
    await expect(switcher(page).locator('summary')).toContainText('Harbour');
    await page.goto(hosted.at(first, '/admin/organizations/new'));
    await notice(page, 'You have a free organization already.');
  } },
  ...menuStates('the menu of somebody in one organization', 'org.switch.one', owner),
  ...menuStates('the menu of somebody in two', 'org.switch.several', admin),
  ...menuStates('the menu with an invite', 'org.switch.invite', alone, async (here) => {
    const from = await here.as(admin);
    await invites(from, here.hosted, second, alone);
    await says(from, 'Invite sent to');
  }).map((s) => ({ ...s, holds: { ...world, organizations: [{ ...world.organizations[0]!, members: [...team, { email: alone, role: 'admin' as const }] }, world.organizations[1]!], alone: [] } })),

  // The organization and leaving it.
  { name: 'the organization, for its only owner', template: 'organization.html', who: owner, path: at('/admin/organization'), drawn: 'org.leave.owner' },
  { name: 'the organization, for one of its owners', template: 'organization.html', who: admin, path: at('/admin/organization'), drawn: 'org.settings.owner', act: async ({ page, hosted }) => {
    hosted.becomes(admin, first, 'owner');
    await page.reload();
    await says(page, 'You are an owner.');
  } },
  { name: 'the organization, for an admin', template: 'organization.html', who: admin, path: at('/admin/organization'), drawn: 'org.settings.admin' },
  { name: 'the organization, for a member', template: 'organization.html', who: member, path: at('/admin/organization'), drawn: 'org.settings.member' },
  { name: 'the organization, for a member, with owners whose emails need two lines on a phone', template: 'organization.html', who: member, path: at('/admin/organization'), drawn: { not: '"org.settings.member" with longer emails' },
    holds: { organizations: [{ name: first, members: [...['konstantina.papadopoulou', 'bartholomew.featherstone', 'maximilian.hohenstein'].map((one) => ({ email: `${one}@example.com`, role: 'owner' as const })), { email: member, role: 'member' }] }] }, act: ({ page }) => says(page, 'maximilian.hohenstein@example.com') },
  { name: 'the organization, with a mistake', template: 'organization.html', who: owner, path: at('/admin/organization'), drawn: { not: '"org.settings.owner" with the error of "org.create.first-error"' }, act: async ({ page }) => {
    await sends(page, { Name: 'www.harbour' }, 'Save changes');
    await isWrong(page, 1);
  } },
  { name: 'the question before leaving', template: 'organization.html', who: admin, path: at('/admin/organization'), drawn: 'org.leave.admin', act: async ({ page }) => {
    await button(page, /^Leave/).click();
    await question(page);
  } },
  { name: 'home of the other one, after leaving', template: 'home.html', who: admin, path: at('/admin/organization'), drawn: 'org.leave.done', act: ({ page }) => leaves(page) },

  // Everything of the organization as one file.
  { name: 'the data, ready to ask', template: 'organization.html', who: owner, path: data, drawn: 'org.export.ready' },
  { name: 'the data, being made', template: 'organization.html', who: owner, path: data, drawn: 'org.export.making', act: async ({ page, hosted }) => {
    await isMade(page, hosted, 'Prepare the export');
    await says(page, 'Preparing. We email');
  } },
  { name: 'the data, being made for one who is no owner any more', template: 'organization.html', who: owner, path: data, drawn: { not: '"org.export.making" without the words about an email: nobody gets one' }, act: async ({ page, hosted, as }) => {
    hosted.becomes(admin, first, 'owner');
    const other = await as(admin);
    await other.goto(data(hosted));
    await isMade(other, hosted, 'Prepare the export');
    hosted.becomes(admin, first, 'admin');
    await page.reload();
    await says(page, 'Preparing. You can leave this page.');
  } },
  { name: 'the data, ready', template: 'organization.html', who: owner, path: data, drawn: 'org.export.done', act: ({ page }) => exported(page) },
  { name: 'the data, ready while a new one is made', template: 'organization.html', who: owner, path: data, drawn: { not: '"org.export.done" with the line of "org.export.making"' }, act: async ({ page, hosted }) => {
    await exported(page);
    await isMade(page, hosted, 'Prepare a new one');
    await says(page, 'Preparing. We email');
  } },
  { name: 'the data, failed', template: 'organization.html', who: owner, path: data, drawn: 'org.export.failed', act: async ({ page, hosted }) => {
    // No folder can be made where a file stands.
    const folder = join(hosted.folder, 'hosted', 'exports');
    rmSync(folder, { recursive: true, force: true });
    writeFileSync(folder, '');
    await prepares(page, 'Prepare the export', button(page, 'Try again'));
  } },
  { name: 'the data, a new one failed and the old one is there', template: 'organization.html', who: owner, path: data, drawn: { not: '"org.export.failed" with the file of "org.export.done"' }, act: async ({ page, hosted }) => {
    await exported(page);
    writesDown(hosted, "INSERT INTO exports (id, organization_id, user_id, asked_at, state) SELECT 'by-hand', organization_id, user_id, asked_at, 'failed' FROM exports");
    await page.reload();
    await says(page, 'The export stopped halfway.');
  } },
  { name: 'the data, asked for too often', template: 'organization.html', who: owner, path: data, drawn: { not: '"org.export.done" with the line that says so' }, act: async ({ page, allowStatus }) => {
    allowStatus(429);
    await tooOften(page);
    await expect(main(page).getByRole('link', { name: 'Download', exact: true })).toBeVisible();
  } },
  { name: 'the data, after the last day of the file', template: 'organization.html', who: owner, path: data, drawn: { not: '"org.export.ready" again' }, act: async ({ page, hosted }) => {
    await exported(page);
    writesDown(hosted, "UPDATE exports SET until = '2000-01-01 00:00:00'");
    await page.goto(hosted.at(first, '/admin/organization/data/file')); // An old link leads to the page.
    await expect(button(page, 'Prepare the export')).toBeVisible();
  } },
  { name: 'the organization, for an admin of two owners', template: 'organization.html', who: admin, path: at('/admin/organization'), drawn: { not: '"org.settings.admin" with two owners' }, act: ({ page }) => says(page, 'The owners are'),
    holds: { ...world, organizations: [{ ...world.organizations[0]!, members: [...team, { email: alone, role: 'owner' }] }, world.organizations[1]!], alone: [] } },

  // Deleting the organization.
  { name: 'delete the organization', template: 'organization.html', who: owner, path: removalOfAll, drawn: 'org.delete.confirm', act: ({ page }) => says(page, '1 form and 4 messages') },
  { name: 'delete the organization, asked on the tab', template: 'organization.html', who: owner, path: data, drawn: { not: '"org.delete.confirm", laid over the page by the script' }, act: async ({ page }) => {
    const opens = main(page).getByRole('link', { name: 'Delete organization', exact: true });
    await opens.click();
    await expect(itsName(page)).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(page).toHaveURL(/\/admin\/organization\/data$/);
    await opens.click();
    await expect(page.getByRole('dialog')).toBeVisible();
  } },
  { name: 'delete the organization, with another name typed', template: 'organization.html', who: owner, path: removalOfAll, drawn: { not: '"org.delete.confirm" with an error at its field' }, act: async ({ page }) => {
    await page.getByRole('dialog').locator('form').evaluate((f: HTMLFormElement) => f.submit()); // as without a script
    await says(page, 'This is not the name of the organization.');
  } },
  { name: 'delete the organization, while a plan is paid', template: 'organization.html', who: owner, sells: sold, drawn: 'org.delete.paid', act: async (here) => {
    await toThePayment(here);
    await pays(here.page);
    await here.page.goto(removalOfAll(here.hosted));
    await says(here.page, 'Cancel it, then you can delete the organization at any time.');
    await expect(main(here.page).getByRole('link', { name: 'Open payment', exact: true })).toHaveAttribute('href', at('/admin/plan')(here.hosted));
  } },
  { name: 'delete the organization, after its plan was cancelled', template: 'organization.html', who: owner, sells: sold, drawn: { not: '"org.delete.confirm" with a sentence about the month that is paid' }, act: async (here) => {
    await toThePayment(here);
    await pays(here.page);
    const [one] = (await here.stripe.does('GET', 'subscriptions', 'limit', '10')).data;
    await here.stripe.does('POST', `subscriptions/${one.id}`, 'cancel_at_period_end', 'true');
    await here.stripe.tells(here.hosted);
    await comes(here.page, 'The rest of the month you paid for is not paid back.', { at: removalOfAll(here.hosted), within: 90_000 });
  } },
  { name: 'the organization is deleted', template: 'account_state.html', who: admin, path: (h) => h.at(second, '/admin/organization/delete'), drawn: 'org.delete.done', act: async ({ page }) => {
    await goes(page, second);
    await says(page, `Go to ${first}`);
  } },
  { name: 'the organization is deleted, and there is no other', template: 'account_state.html', who: owner, path: removalOfAll, drawn: { not: '"org.delete.done" with "Go on"' }, act: async ({ page }) => {
    await goes(page, first);
    await says(page, 'Go on');
  } },

  // A suspended organization, whatever page of it is opened.
  ...([
    ['its owner', owner, 'org.suspended.owner', `We sent the reason to ${owner}.`],
    ['an admin', admin, { not: '"org.suspended.member", which is of everybody but an owner' }, `Ask ${owner}, the owner, what happened.`],
    ['a member', member, 'org.suspended.member', `Ask ${owner}, the owner, what happened.`],
  ] as const).map(([name, who, drawn, says_]): ServiceState => ({
    name: `the organization is suspended, for ${name}`, template: 'account_state.html', drawn, who, act: async (here) => {
      await toASuspended(here, '/admin/forms');
      await says(here.page, says_);
      await says(here.page, 'Its forms do not accept messages for now. The suspension itself deletes nothing.');
      await expect(here.page.getByText('A reason for its owner alone')).toHaveCount(0);
      for (const its of ['Write to us', 'Export everything', 'Delete organization']) await expect(here.page.getByRole('link', { name: its, exact: true }), its).toHaveCount(who === owner ? 1 : 0);
      await expect(here.page.getByRole('link', { name: 'Delete a form', exact: true }), 'for whoever may delete its forms').toHaveCount(who === member ? 0 : 1);
      await expect(button(here.page, /^Leave/), 'the way to leave, which only an only owner has not').toHaveCount(who === owner ? 0 : 1);
      await expect(here.page.getByRole('link', { name: 'Change organization', exact: true })).toBeVisible();
      await expect(here.page.getByRole('link', { name: 'Sign out', exact: true }).or(here.page.getByRole('button', { name: 'Sign out', exact: true }))).toBeVisible();
    },
  })),
  { name: 'the organization is suspended, for one of its owners', template: 'account_state.html', who: admin, drawn: { not: '"org.suspended.owner" with the button of "org.leave.admin"' }, act: async (here) => {
    here.hosted.becomes(admin, first, 'owner');
    await toItsLeave(here);
    await expect(here.page.getByRole('link', { name: 'Delete organization', exact: true })).toBeVisible();
  } },
  { name: 'the question before leaving a suspended organization', template: 'account_state.html', who: member, drawn: { not: '"org.leave.admin" over "org.suspended.member"' }, act: async (here) => {
    await toItsLeave(here);
    await button(here.page, /^Leave/).click();
    await question(here.page);
  } },
  { name: 'the page that asks before leaving a suspended organization', template: 'ask.html', who: member, drawn: { not: 'the words of "org.leave.admin" on a page, for a browser without a script' }, act: async (here) => {
    await toItsLeave(here);
    await sendsUnasked(here.page, here.page.locator('form[data-confirm]'), `Leave ${first}?`);
  } },
  { name: 'the export of a suspended organization, in a frame without the menu', template: 'base.html', who: owner, frame: true, drawn: { not: '"org.suspended", whose frame it has' }, act: async (here) => {
    await toASuspended(here, '/admin');
    await here.page.getByRole('link', { name: 'Export everything', exact: true }).click();
    await says(here.page, 'is suspended.');
    await expect(here.page.getByRole('link', { name: 'Go back', exact: true })).toBeVisible();
    await expect(here.page.getByRole('navigation')).toHaveCount(0);
  } },
  { name: 'the forms of a suspended organization, to delete one', template: 'suspended_forms.html', who: admin, holds: itsForms, drawn: { not: 'the list of "forms" as cards, in the frame of "org.suspended"' }, act: async (here) => {
    await toItsForms(here);
    for (const id of [form.id, 'long-name', 'long-none', 'long-waits']) await expect(deletesForm(here.page, id), id).toBeVisible();
    for (const words of ['4 messages', '1 message', '0 messages, 7 waiting', 'is suspended.']) await says(here.page, words);
    await expect(here.page.getByRole('navigation')).toHaveCount(0);
  } },
  { name: 'the question before a form of a suspended organization is deleted', template: 'suspended_forms.html', who: owner, holds: itsForms, drawn: { not: 'the question of "form.settings" over the list' }, act: async (here) => {
    await toItsForms(here);
    await deletesForm(here.page, 'long-name').click();
    await question(here.page);
    await expect(here.page.getByRole('dialog')).toContainText('Its 1 submission goes with it, and the address stops working. This cannot be undone.');
  } },
  { name: 'a form of a suspended organization is deleted', template: 'suspended_forms.html', who: owner, holds: itsForms, drawn: { not: 'the list with the line that says so' }, act: async (here) => {
    await toItsForms(here);
    await deletesTheForm(here.page, 'long-name');
    await expect(deletesForm(here.page, 'long-name')).toHaveCount(0);
    await expect(deletesForm(here.page, form.id)).toBeVisible();
  } },
  { name: 'a suspended organization has no form left', template: 'suspended_forms.html', who: owner, drawn: { not: 'the shared part of what is empty, in the frame of "org.suspended"' }, act: async (here) => {
    await toItsForms(here);
    await deletesTheForm(here.page, form.id);
    await says(here.page, 'No forms');
  } },
  { name: 'the page that asks before a form of a suspended organization is deleted', template: 'ask.html', who: admin, holds: itsForms, drawn: { not: 'the question of "form.settings" on a page, for a browser without a script' }, act: async (here) => {
    await toItsForms(here);
    await sendsUnasked(here.page, main(here.page).locator('form[action$="/admin/forms/long-form/delete"]'), 'Its 4 submissions go with it, and the address stops working. This cannot be undone.');
  } },
  { name: 'delete a suspended organization', template: 'organization.html', who: owner, drawn: { not: '"org.delete.confirm" of one that is suspended' }, act: async (here) => {
    await toASuspended(here, '/admin');
    await here.page.getByRole('link', { name: 'Delete organization', exact: true }).click();
    await says(here.page, '1 form and 4 messages');
    await expect(itsName(here.page)).toBeVisible();
  } },

  // Deleting one's account.
  { name: 'delete your account', template: 'delete_fields.html', who: member, path: removal, drawn: 'account.delete.confirm' },
  { name: 'delete your account, asked on the page of the account', template: 'delete_fields.html', who: member, path: at('/admin/account'), drawn: { not: '"account.delete.confirm", laid over the page by the script' }, act: async ({ page }) => {
    await page.getByRole('link', { name: 'Delete my account', exact: true }).click();
    await expect(page.getByRole('dialog').getByLabel('Your password', { exact: true })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(page).toHaveURL(/\/admin\/account$/);
    await page.getByRole('link', { name: 'Delete my account', exact: true }).click();
    await expect(page.getByRole('dialog')).toBeVisible();
  } },
  { name: 'delete your account, with the longest address', template: 'delete_fields.html', who: longest, path: removal, drawn: { not: '"account.delete.confirm" for an address of 254 signs' },
    holds: { ...world, organizations: [{ ...world.organizations[0]!, members: [...team, { email: longest, role: 'member' }] }, world.organizations[1]!] } },
  { name: 'delete your account, with a wrong password', template: 'delete_fields.html', who: member, path: removal, drawn: { not: '"account.delete.confirm" with an error at its field' }, act: wrongly },
  { name: 'delete your account, too many wrong tries', template: 'delete_fields.html', who: member, path: removal, drawn: { not: 'an error over the field of "account.delete.confirm"' }, act: async ({ page, allowStatus }) => {
    allowStatus(429);
    const tooMany = page.getByText('Too many failed attempts.');
    for (let n = 0; n < 50 && !(await tooMany.isVisible()); n++) await answersWith(page, 'a passphrase that is wrong');
    await expect(tooMany).toBeVisible();
  } },
  { name: 'delete your account, in no organization', template: 'delete_fields.html', who: alone, path: '/admin/account/delete', drawn: { not: '"account.delete.confirm" on a bare page' } },
  { name: 'delete your account, in no organization, with a wrong password', template: 'delete_fields.html', who: alone, path: '/admin/account/delete', drawn: { not: '"account.delete.confirm" on a bare page, with an error at its field' }, act: wrongly },
  { name: 'delete your account, the only owner', template: 'delete_fields.html', who: owner, path: removal, drawn: 'account.delete.owner' },
  { name: 'delete your account, the only owner of two', template: 'delete_fields.html', who: owner, path: removal, drawn: { not: '"account.delete.owner" for two organizations' }, holds: ownsBoth },
  { name: 'the account is deleted', template: 'account_state.html', who: member, path: removal, drawn: { not: 'the page of "auth.verify.done" with another sentence' }, act: async ({ page }) => {
    await answersWith(page, passphrase);
    await heading(page, 'Your account is deleted');
  } },

  // Its people.
  { name: 'the members', template: 'members.html', who: owner, path: at('/admin/members'), drawn: 'org.members.several', act: async (here) => {
    await invites(here.page, here.hosted, first, newcomer, 'Admin');
    await here.page.goto(here.hosted.at(first, '/admin/members')); // without what was said of it
    await says(here.page, 'Invites waiting');
  } },
  { name: 'the members, for an admin, who has no word in an invite to be an owner', template: 'members.html', who: admin, path: at('/admin/members'), drawn: { not: '"org.members.several" without the buttons that are an owner\'s' }, act: async ({ page, as, hosted }) => {
    const from = await as(owner);
    await invites(from, hosted, first, newcomer, 'Owner');
    await says(from, 'Invite sent to');
    await page.reload();
    await says(page, newcomer);
    await expect(button(page, 'Take back')).toHaveCount(0);
  } },
  { name: 'the members, only one', template: 'members.html', who: owner, path: at('/admin/members'), drawn: 'org.members.only', holds: { organizations: [{ name: first, members: [team[0]!] }] } },
  { name: 'the members, an invite was sent', template: 'members.html', who: owner, drawn: 'org.invite.sent', act: async ({ page, hosted }) => {
    await invites(page, hosted, first, newcomer);
    await notice(page, 'Invite sent to');
  } },
  { name: 'the members, the email of an invite was not sent', template: 'members.html', who: owner, path: at('/admin/members'), drawn: { not: 'an error over "org.members.several"' }, act: async ({ page, hosted }) => {
    await invites(page, hosted, first, `${newcomer.split('@')[0]}@refused.example`);
    await comes(page, 'could not be sent.', { at: hosted.at(first, '/admin/members') });
  } },
  { name: 'the members, another role is picked', template: 'members.html', who: owner, path: at('/admin/members'), drawn: { not: '"org.members.several" with "Save" beside the choice' }, act: async ({ page }) => {
    await rowOf(page, member).getByRole('combobox').selectOption({ label: 'Admin' });
    await expect(rowOf(page, member).getByRole('button', { name: /save/i })).toBeVisible();
  } },
  { name: 'the members, a role was changed', template: 'members.html', who: owner, path: at('/admin/members'), drawn: 'org.members.changed', act: async ({ page }) => {
    await rowOf(page, member).getByRole('combobox').selectOption({ label: 'Admin' });
    await rowOf(page, member).getByRole('button', { name: /save/i }).click();
    await notice(page, 'is now an admin.');
  } },
  { name: 'the question before somebody is removed', template: 'members.html', who: owner, path: at('/admin/members'), drawn: 'org.members.remove', act: async ({ page }) => {
    await rowOf(page, member).getByRole('button', { name: /remove/i }).click();
    await question(page);
  } },
  { name: 'the page that asks before somebody is removed', template: 'ask.html', who: owner, path: at('/admin/members'), drawn: { not: 'the words of "org.members.remove" on a page, for a browser without a script' }, holds: tells(member), act: async ({ page }) => {
    await sendsUnasked(page, rowOf(page, member).locator('form[data-confirm]'), `Remove ${member}?`);
  } },
  { name: 'the page that asks before leaving', template: 'ask.html', who: admin, path: at('/admin/organization'), drawn: { not: 'the words of "org.leave.admin" on a page, for a browser without a script' }, holds: tells(admin), act: async ({ page }) => {
    await sendsUnasked(page, page.locator('form[data-confirm]'), `Leave ${first}?`);
  } },
  { name: 'the members, somebody was removed whose address was on forms', template: 'members.html', who: owner, path: at('/admin/members'), drawn: { not: 'the line of "org.members.changed" with another sentence' },
    holds: tells(member), act: async ({ page }) => {
      await rowOf(page, member).getByRole('button', { name: /remove/i }).click();
      await page.getByRole('dialog').getByRole('button', { name: /^Remove/ }).click();
      await notice(page, 'was removed.');
    } },
  { name: 'the members, every place is taken', template: 'members.html', who: owner, path: at('/admin/members'), drawn: 'org.members.limit', holds: with_({ users: 3 }) },
  { name: 'the members, for who is no owner any more', template: 'members.html', who: admin, path: at('/admin/members'), drawn: { not: 'the line of "role.no.action" over "org.members.several"' }, act: async ({ page, as, hosted }) => {
    const from = await as(owner);
    await invites(from, hosted, first, newcomer, 'Owner');
    await says(from, 'Invite sent to');
    hosted.becomes(admin, first, 'owner');
    await page.reload();
    await expect(button(page, 'Take back')).toBeVisible();
    hosted.becomes(admin, first, 'admin');
    await button(page, 'Take back').click();
    await notice(page, 'Only an owner can do this.');
  } },
  { name: 'invite', template: 'members_invite.html', who: owner, path: at('/admin/members/invite'), drawn: 'org.invite.empty' },
  { name: 'invite, with mistakes', template: 'members_invite.html', who: owner, path: at('/admin/members/invite'), drawn: 'org.invite.errors', act: async ({ page }) => {
    await main(page).getByRole('radio').evaluateAll((all) => all.forEach((one) => ((one as HTMLInputElement).checked = false)));
    await sends(page, { Email: 'ada@boxworks' }, 'Send invite');
    await isWrong(page, 2);
  } },
  { name: 'invite, asked too often', template: 'members_invite.html', who: owner, path: at('/admin/members/invite'), drawn: { not: 'an error over "org.invite.empty"' }, act: async ({ page, hosted, allowStatus }) => {
    allowStatus(429);
    const tooMany = main(page).getByText('Too many invites were sent.');
    for (let n = 0; n < 20 && !(await tooMany.isVisible()); n++) {
      await invites(page, hosted, first, newcomer);
      await page.waitForLoadState();
    }
    await expect(tooMany).toBeVisible();
  } },
  { name: 'invite, every place is taken', template: 'members_invite.html', who: owner, path: at('/admin/members/invite'), drawn: like('org.members.limit'), holds: with_({ users: 3 }) },
  { name: 'invite, the last place was taken meanwhile', template: 'members_invite.html', who: owner, path: at('/admin/members/invite'), drawn: like('org.members.limit'), act: async ({ page, hosted }) => {
    hosted.allows({ users: 3 });
    await field(page, 'Email').fill(newcomer);
    await button(page, 'Send invite').click();
    await expect(field(page, 'Email')).not.toBeEditable();
  } },

  // An invite, for whom it is.
  { name: 'an invite, for who is signed in', template: 'invite.html', who: alone, drawn: 'org.accept.in', act: (here) => invited(here, alone) },
  { name: 'an invite, for somebody new', template: 'invite.html', drawn: 'org.accept.new', act: (here) => invited(here, newcomer) },
  { name: 'an invite, for somebody new, with mistakes', template: 'invite.html', drawn: { not: '"org.accept.new" with the errors of "auth.signup.errors"' }, act: async (here) => {
    await invited(here, newcomer);
    await sends(here.page, { Password: 'short' }, 'Create account and join');
    await isWrong(here.page, 2);
  } },
  { name: 'an invite, for an account that is not signed in', template: 'invite.html', drawn: { not: '"org.accept.in" with "Sign in" in place of its two answers' }, act: async (here) => {
    await invited(here, alone);
    await expect(main(here.page).getByRole('link', { name: 'Sign in' })).toBeVisible();
  } },
  { name: 'an invite, for another account', template: 'invite.html', who: member, drawn: 'org.accept.other', act: async (here) => {
    await invited(here, alone);
    await heading(here.page, 'This invite is for someone else');
  } },
  { name: 'an invite, another one was opened meanwhile', template: 'invite.html', drawn: { not: 'an error over "org.accept.new"' }, act: async (here) => {
    const { page, as, hosted, mail } = here;
    await invited(here, newcomer);
    const from = await as(owner);
    await invites(from, hosted, first, 'another@example.com');
    await says(from, 'Invite sent to another@example.com.');
    await page.context().clearCookies();
    await (await page.context().newPage()).goto(await linkTo(mail, hosted, 'another@example.com'));
    await sentAsItIs(page);
    await button(page, 'Create account and join').click();
    await notice(page, 'Another invite was opened');
  } },
  { name: 'an invite that no longer works', template: 'account_state.html', path: '/invite/nothing', drawn: 'org.accept.old', act: ({ page }) => heading(page, 'This invite no longer works') },
  { name: 'an invite to where every place is taken', template: 'account_state.html', who: alone, drawn: 'org.accept.full', act: async (here) => {
    await invited(here, alone);
    here.hosted.allows({ users: 3 });
    await button(here.page, 'Join').click();
    await heading(here.page, /has no free place/);
  } },
  { name: 'an invite to where one is already', template: 'account_state.html', who: alone, drawn: words('auth.verify.done'), act: async (here) => {
    await invited(here, alone);
    here.hosted.fills(first, alone);
    await button(here.page, 'Join').click();
    await heading(here.page, /^You are in/);
  } },

  // The plan and its limits.
  { name: 'the plan', template: 'plan.html', who: owner, path: at('/admin/plan'), drawn: 'plan.usage.far' },
  { name: 'the plan, for an admin', template: 'plan.html', who: admin, path: at('/admin/plan'), drawn: { not: '"plan.usage.far" with whom to ask in place of the button' } },
  { name: 'the plan, a few are left', template: 'plan.html', who: owner, path: at('/admin/plan'), drawn: 'plan.usage.near', holds: with_({ messages: 10, forms: 1 }), act: async (here) => {
    await writes(here, ['one', 'two', 'three', 'four', 'five', 'six', 'seven', 'eight']);
    await here.page.reload();
    await notice(here.page, 'left this month');
  } },
  { name: 'the plan, more than there is place for', template: 'plan.html', who: owner, path: at('/admin/plan'), drawn: 'plan.usage.over', holds: with_({ messages: 1, forms: 1 }), act: async (here) => {
    here.hosted.allows({ messages: 1, forms: 1, users: 2 }); // a plan gets smaller, and nobody is sent away
    await writes(here, ['one', 'two', 'three']);
    await here.page.reload();
    await notice(here.page, 'are waiting');
  } },
  { name: 'the plan, with an exception', template: 'plan.html', who: owner, path: at('/admin/plan'), drawn: 'plan.usage.exception', holds: with_({ forms: 5, messages: 1000, emails: 0 }), act: async ({ page, hosted }) => {
    hosted.excepts(first, { forms: 8, messages: 1200 }, 400);
    await page.reload();
    await notice(page, '8 forms instead of 5');
  } },
  // Choosing a plan and paying (T22 of phase 3).
  { name: 'the plan, with others on sale', template: 'plan.html', who: owner, sells: sold, path: at('/admin/plan'), drawn: { not: '"plan.usage.far" with "See plans" in place of the button' } },
  { name: 'the plan, for an admin where others are on sale', template: 'plan.html', who: admin, sells: sold, path: at('/admin/plan'), drawn: 'plan.usage.admin' },
  { name: 'the plan, a payment is being confirmed', template: 'plan.html', who: owner, sells: sold, drawn: 'plan.pay.waits', act: async (here) => {
    await toThePayment(here);
    await here.stripe.breaks('GET *', 'fails');
    await pays(here.page);
    await notice(here.page, 'Your payment is being confirmed.');
  } },
  { name: 'the plan, just paid', template: 'plan.html', who: owner, sells: sold, holds: { ...world, limits: { messages: 0 }, organizations: world.organizations.map((o, n) => (n ? o : { ...o, forms: [{ ...form, waits: [{ daysAgo: 1, many: 42 }] }] })) }, drawn: 'plan.choose.done', act: async (here) => {
    await toThePayment(here);
    await pays(here.page);
    await notice(here.page, 'Your 42 waiting messages are in the inbox.');
  } },
  { name: 'the plans', template: 'plan_choose.html', who: owner, sells: sold, path: at('/admin/plan/choose'), drawn: 'plan.choose.three' },
  { name: 'the plans, five of them, and names of 60 letters', template: 'plan_choose.html', who: owner, path: at('/admin/plan/choose'), drawn: words('plan.choose.three'),
    sells: { ...sold, [second]: sold.Middle, 'خطة كبيرة جدا للشركات التي ترسل كثيرا': { ...sold.Middle, cents: 99_999_999 }, [first]: sold.Email } },
  { name: 'the plans, one alone and no extra', template: 'plan_choose.html', who: owner, path: at('/admin/plan/choose'), drawn: words('plan.choose.three'), sells: { Start: sold.Start } },
  { name: 'the plans, left without paying', template: 'plan_choose.html', who: owner, sells: sold, drawn: 'plan.pay.nothing', act: async (here) => {
    await toThePayment(here);
    await leavesUnpaid(here.page);
    await notice(here.page, 'Nothing was paid, and nothing changed.');
  } },
  { name: 'before the payment page', template: 'plan_pay.html', who: owner, sells: sold, drawn: 'plan.pay.first', act: toThePlan },
  // What two pages say of the card stands in parts.html, so one of these is of that.
  { name: 'before the payment page, with a name of 60 letters', template: 'parts.html', who: owner, sells: { Start: sold.Start, [second]: sold.Middle, [first]: sold.Email }, drawn: words('plan.pay.first'), act: toThePlan },
  { name: 'the payment page does not open', template: 'plan_pay.html', who: owner, sells: sold, drawn: 'plan.pay.closed', act: async (here) => {
    for (const status of [502, 503]) here.allowStatus(status);
    await toThePlan(here);
    await here.stripe.breaks('* *', 'away');
    await button(here.page, 'Go on to payment').click();
    await notice(here.page, 'The payment page does not open right now.');
    await here.stripe.mends('* *');
  } },
  // Another plan, for whoever pays (T24 of phase 3).
  { name: 'the plans, for whoever pays for one', template: 'plan_choose.html', who: owner, sells: sold, drawn: words('plan.choose.three'), act: async (here) => {
    await toThePlansAgain(here);
    await expect(main(here.page).getByRole('link', { name: 'Go down' })).toBeVisible();
  } },
  { name: 'a bigger plan', template: 'plan_change.html', who: owner, sells: sold, drawn: 'plan.pay.change', act: (here) => toAnother(here, 'Upgrade') },
  { name: 'a bigger plan, with names of 60 letters', template: 'plan_change.html', who: owner, sells: { ...sold, [second]: { ...sold.Middle, cents: 99_999_999 }, [first]: sold.Email }, drawn: words('plan.pay.change'), act: async (here) => {
    await toAnother(here, 'Upgrade', { extras: true });
    await here.page.goto(here.hosted.at(first, `/admin/plan/choose/${here.stripe.product(second)}`));
    await heading(here.page, `Upgrade to the ${second} plan`);
  } },
  { name: 'a bigger plan, and the bank said no', template: 'plan_change.html', who: owner, sells: sold, drawn: words('plan.pay.change'), act: async (here) => {
    await toAnother(here, 'Upgrade', { card: 'is refused' });
    await goesUp(here);
    await notice(here.page, 'The bank said no');
  } },
  { name: 'a bigger plan, that the bank wants confirmed', template: 'plan_change.html', who: owner, sells: sold, drawn: words('plan.pay.change'), act: async (here) => {
    await toAnother(here, 'Upgrade', { card: 'the bank asks' });
    const url = here.page.url();
    await goesUp(here);
    await expect(atStripe(here.page, 'invoice')).toBeVisible();
    await here.page.goto(url);
    await notice(here.page, 'Your bank wants you to confirm the payment');
  } },
  { name: 'a bigger plan, without a card', template: 'plan_change.html', who: owner, sells: sold, drawn: words('plan.pay.change'), act: async (here) => {
    await toAnother(here, 'Upgrade');
    await here.stripe.removesTheCard();
    await goesUp(here);
    await notice(here.page, 'There is no card for this plan any more.');
    await expect(button(here.page, 'Use another card')).toBeVisible();
  } },
  { name: 'a bigger plan, and Stripe is away', template: 'plan_change.html', who: owner, sells: sold, drawn: words('plan.pay.closed'), act: whileStripeIsAway },
  { name: 'a sum that can not be asked for, as two pages say it', template: 'parts.html', who: owner, sells: sold, drawn: words('plan.pay.closed'), act: whileStripeIsAway },
  { name: 'a bigger plan, that waits for the 1st since a payment went back', template: 'plan_change.html', who: owner, sells: sold, drawn: { not: '"plan.pay.change" with the sentence of the 1st in the place of the sum and the button' },
    act: (here) => whileHeld(here, `/admin/plan/choose/${here.stripe.product('Large')}`) },
  { name: 'a smaller plan', template: 'plan_down.html', who: owner, sells: sold, drawn: 'plan.pay.down', act: (here) => toAnother(here, 'Go down') },
  { name: 'a smaller plan, with what stays and what stops', template: 'plan_down.html', who: owner, sells: { ...sold, [first]: sold.Email }, drawn: words('plan.pay.down'), act: (here) => toAnother(here, 'Go down', { extras: true }) },
  { name: 'a smaller plan that does not fit yet', template: 'plan_down.html', who: owner, sells: sold, drawn: 'plan.choose.unfit', act: (here) => toAnother(here, 'Go down'),
    holds: with_(undefined, { forms: [form, ...[2, 3, 4, 5, 6, 7, 8].map((n) => ({ id: `long-form-${n}`, name: `Quotes ${n}` }))] }) },
  { name: 'the plan, with a smaller one noted', template: 'plan.html', who: owner, sells: sold, drawn: { not: '"plan.pay.down" as it is noted, on the page of the plan' }, act: async (here) => {
    await toAnother(here, 'Go down');
    await goesDown(here);
    await expect(button(here.page, 'Keep my plan')).toBeVisible();
  } },
  // Payment and invoices (T26 of phase 3).
  { name: 'payment and invoices, never paid', template: 'plan_billing.html', who: owner, sells: sold, path: at('/admin/plan/payment'), drawn: 'plan.billing.free' },
  { name: 'payment and invoices, with an extra', template: 'plan_billing.html', who: owner, sells: sold, drawn: 'plan.billing.extra', act: (here) => toTheInvoices(here, { extras: true }) },
  { name: 'payment and invoices, with names of 60 letters and paid by Link', template: 'plan_billing.html', who: owner, sells: { Start: sold.Start, [second]: { ...sold.Middle, cents: 99_999_999 }, [first]: sold.Email }, drawn: words('plan.billing.extra'),
    act: (here) => toTheInvoices(here, { extras: true, how: 'is none, but Link' }) },
  { name: 'payment and invoices, for another owner than the one who paid', template: 'plan_billing.html', who: admin, sells: sold, drawn: words('plan.billing.extra'),
    holds: { ...world, organizations: world.organizations.map((o, n) => (n ? o : { ...o, members: team.map((one) => (one.email === admin ? { ...one, role: 'owner' as const } : one)) })) }, act: async (here) => {
      await toTheInvoices({ ...here, page: await here.as(owner) });
      await here.page.goto(at('/admin/plan/payment')(here.hosted));
      await expect(button(here.page, 'Send them to me')).toBeVisible();
    } },
  { name: 'the question before the plan is cancelled', template: 'plan_billing.html', who: owner, sells: sold, drawn: { not: 'the box of the other questions, over "plan.billing.extra"' }, act: async (here) => {
    await toTheInvoices(here, { extras: true });
    await button(here.page, 'Cancel the plan').click();
    await expect(here.page.getByRole('dialog').getByRole('button', { name: 'Keep the plan' })).toBeVisible();
  } },
  { name: 'the question before the plan is cancelled, in the first hours of a month', template: 'plan_billing.html', who: owner, sells: sold, drawn: { not: 'the box of the other questions, with the end that holds at once' }, act: async (here) => {
    await toTheInvoices(here);
    await toTheFirstHours(here);
    await button(here.page, 'Cancel the plan').click();
    await expect(here.page.getByRole('dialog').getByRole('button', { name: 'Keep the plan' })).toBeVisible();
  } },
  { name: 'the page that asks before the plan is cancelled', template: 'ask.html', who: owner, sells: sold, drawn: { not: 'the words of the question before the plan is cancelled on a page, for a browser without a script' }, act: async (here) => {
    await toTheInvoices(here);
    await sendsUnasked(here.page, here.page.locator('form[data-confirm]'), 'Cancel the plan?');
  } },
  { name: 'the page that asks before the plan is cancelled, with its extras', template: 'ask.html', who: owner, sells: sold, drawn: { not: 'the same words, which name the extras too' }, act: async (here) => {
    await toTheInvoices(here, { extras: true });
    await sendsUnasked(here.page, here.page.locator('form[data-confirm]'), 'You keep the plan and its extras until');
  } },
  { name: 'the page that asks before the plan is cancelled, in the first hours of a month', template: 'ask.html', who: owner, sells: sold, drawn: { not: 'the same words, with the end that holds at once' }, act: async (here) => {
    await toTheInvoices(here);
    await toTheFirstHours(here);
    await sendsUnasked(here.page, here.page.locator('form[data-confirm]'), 'The plan ends at once.');
  } },
  { name: 'the page that asks before the plan is cancelled, with a smaller plan noted', template: 'ask.html', who: owner, sells: sold, drawn: { not: 'the same words, with what becomes of the note' }, act: async (here) => {
    await toAnother(here, 'Go down', { extras: true }); // else it is the first plan, which is to cancel
    await goesDown(here);
    await expect(button(here.page, 'Keep my plan')).toBeVisible();
    await here.page.goto(at('/admin/plan/payment')(here.hosted));
    await sendsUnasked(here.page, here.page.locator('form[data-confirm]'), /The change to the .* plan is dropped\./);
  } },
  { name: 'payment and invoices, cancelled', template: 'plan_billing.html', who: owner, sells: sold, drawn: 'plan.billing.cancelled', act: async (here) => {
    await toTheInvoices(here, { extras: true });
    await cancels(here);
  } },
  { name: 'the plan, cancelled', template: 'plan.html', who: owner, sells: sold, drawn: { not: '"plan.usage.far" with the last day of the plan' }, act: async (here) => {
    await toTheInvoices(here);
    await cancels(here);
    await here.page.goto(at('/admin/plan')(here.hosted));
    await expect(main(here.page).getByRole('link', { name: 'Payment and invoices' })).toBeVisible();
  } },
  { name: 'payment and invoices, after the plan', template: 'plan_billing.html', who: owner, sells: sold, drawn: words('plan.billing.free'), act: async (here) => {
    await toTheInvoices(here);
    await endsThere(here);
  } },
  { name: 'payment and invoices, with a smaller plan noted', template: 'plan_billing.html', who: owner, sells: sold, drawn: { not: '"plan.billing.extra" with what comes on the 1st under what is' }, act: async (here) => {
    await toAnother(here, 'Go down', { extras: true });
    await goesDown(here);
    await expect(button(here.page, 'Keep my plan')).toBeVisible();
    await here.page.goto(at('/admin/plan/payment')(here.hosted));
    await says(here.page, /from [A-Z][a-z]+ 1, \$/);
  } },
  { name: 'payment and invoices, while the bank wants a payment confirmed', template: 'plan_billing.html', who: owner, sells: sold, drawn: { not: '"plan.billing.extra" under the notice of "plan.pay.waits"' }, act: async (here) => {
    await toAnother(here, 'Upgrade', { card: 'the bank asks' });
    await goesUp(here);
    await expect(atStripe(here.page, 'invoice')).toBeVisible();
    await here.page.goto(at('/admin/plan/payment')(here.hosted));
    await notice(here.page, 'Your bank wants you to confirm the payment');
  } },
  { name: 'payment and invoices, a month is unpaid', template: 'plan_billing.html', who: owner, sells: sold, drawn: { not: '"plan.billing.extra" with what is open above the next payment' }, act: (here) => toAnUnpaidMonth(here) },
  { name: 'payment and invoices, cancelled in a month that is unpaid', template: 'plan_billing.html', who: owner, sells: sold, drawn: { not: '"plan.billing.cancelled" with what is open above the next payment' }, act: async (here) => {
    await toAnUnpaidMonth(here);
    await cancels(here);
    await expect(term(here.page, 'Open')).toBeVisible();
  } },
  { name: 'payment and invoices, while a cancellation is being confirmed', template: 'plan_billing.html', who: owner, sells: sold, drawn: { not: '"plan.billing.extra" under the notice of "plan.pay.waits"' }, act: async (here) => {
    await toTheInvoices(here);
    await here.stripe.breaks('* *', 'away');
    await button(here.page, 'Cancel the plan').click();
    await here.page.getByRole('dialog').getByRole('button', { name: 'Cancel the plan' }).click();
    await notice(here.page, 'is being confirmed');
  } },
  { name: 'payment and invoices, a card was only added', template: 'plan_billing.html', who: owner, sells: sold, drawn: words('plan.billing.extra'), act: async (here) => {
    await toTheInvoices(here);
    await button(here.page, 'Change on the payment page').click();
    await adds(here.page, 'is charged');
    await leavesUnpaid(here.page);
    await expect(button(here.page, 'Change on the payment page')).toBeVisible();
  } },
  { name: 'payment and invoices, and Stripe is away', template: 'plan_billing.html', who: owner, sells: sold, drawn: words('plan.billing.extra'), act: async (here) => {
    await toTheInvoices(here);
    await here.stripe.breaks('* *', 'away');
    await button(here.page, 'Change on the payment page').click();
    await notice(here.page, 'does not open right now');
    await says(here.page, "can't be shown now");
    // It stays away: the page asks again by itself, and would be loaded anew while it is looked at.
  } },
  // A payment that failed (T27 of phase 3).
  { name: 'forms, with a payment that failed', template: 'dashboard.html', who: owner, sells: sold, drawn: 'plan.failed.notice', act: async (here) => {
    await toTheFailed(here);
    await here.page.goto(at('/admin/forms')(here.hosted));
    await notice(here.page, 'did not go through');
  } },
  { name: 'a payment to be put right', template: 'plan_fix.html', who: owner, sells: sold, drawn: 'plan.failed.pay', act: (here) => toTheFailed(here) },
  { name: 'a payment to be put right, by Link and with a name of 60 letters', template: 'plan_fix.html', who: owner, sells: { [second]: { ...sold.Start }, Middle: { ...sold.Middle, cents: 99_999_999 }, [first]: sold.Email }, drawn: words('plan.failed.pay'), act: (here) => toTheFailed(here, 'is Link, and refused') },
  { name: 'a payment to be put right, once it was tried again', template: 'plan_fix.html', who: owner, sells: sold, drawn: words('plan.failed.pay'), act: async (here) => {
    await toTheFailed(here);
    await here.stripe.turnsTo(new Date(here.stripe.now().getTime() + 8 * 24 * 3600_000));
    await here.page.reload();
    await expect(main(here.page)).not.toContainText('We try again');
  } },
  { name: 'a payment to be put right, and the bank said no again', template: 'plan_fix.html', who: owner, sells: sold, drawn: words('plan.failed.pay'), act: async (here) => {
    await toTheFailed(here);
    await button(here.page, 'Try this card again').click();
    await notice(here.page, 'The bank said no again. Nothing was charged.');
  } },
  { name: 'a payment to be put right, without a card', template: 'plan_fix.html', who: owner, sells: sold, drawn: words('plan.failed.pay'), act: async (here) => {
    await toTheFailed(here);
    await here.stripe.removesTheCard();
    await here.page.goto(at('/admin/plan/payment')(here.hosted));
    await asksStripe(here.page);
    await here.page.goto(at('/admin/plan/fix')(here.hosted));
    await says(here.page, 'There is no card for this plan any more.');
    await expect(main(here.page).getByRole('button')).toHaveCount(1);
  } },
  { name: 'a payment to be put right, and Stripe is away', template: 'plan_fix.html', who: owner, sells: sold, drawn: words('plan.failed.pay'), act: async (here) => {
    await toTheFailed(here);
    await here.stripe.breaks('* *', 'away');
    await button(here.page, 'Pay with another card').click();
    await notice(here.page, 'right now');
    await here.stripe.mends('* *');
  } },
  { name: 'a payment that the bank wants confirmed', template: 'plan_fix.html', who: owner, sells: sold, drawn: { not: '"plan.failed.pay" with one button, which leads to where it is confirmed' }, act: (here) => toTheFailed(here, 'the bank asks') },
  { name: 'a payment that is disputed', template: 'plan_fix.html', who: owner, sells: sold, drawn: { not: '"plan.failed.pay" with words of its own and no button, since nothing is to be paid' }, act: (here) => toTheFailed(here, 'is disputed') },
  { name: 'a bigger plan whose payment is disputed', template: 'plan_fix.html', who: owner, sells: sold, drawn: { not: '"plan.failed.pay" without a button, and with the plan that they go back to' }, act: async (here) => {
    await toTheInvoices(here);
    await isDisputedThere(here, 'a bigger plan');
    await says(here.page, /goes back to the Middle plan\. Email stops\. Nothing is deleted\.$/);
  } },
  { name: 'an extra whose payment is disputed', template: 'plan_fix.html', who: owner, sells: sold, drawn: { not: '"plan.failed.pay" without a button, and with the extra that stops' }, act: async (here) => {
    await toTheInvoices(here);
    await isDisputedThere(here, 'an extra');
    await says(here.page, 'Email stops, and the Middle plan stays. Nothing is deleted.');
  } },
  { name: 'forms, with an extra whose payment is disputed', template: 'dashboard.html', who: owner, sells: sold, drawn: { not: '"plan.failed.notice" with what stops, and when' }, act: async (here) => {
    await toTheInvoices(here);
    await isDisputedThere(here, 'an extra');
    await here.page.goto(at('/admin/forms')(here.hosted));
    await notice(here.page, /is disputed\. All works until \w+ \d+, then Email stops\./);
  } },
  { name: 'forms, with a payment that is disputed', template: 'dashboard.html', who: owner, sells: sold, drawn: { not: '"plan.failed.notice" with words of its own' }, act: async (here) => {
    await toTheFailed(here, 'is disputed');
    await here.page.goto(at('/admin/forms')(here.hosted));
    await notice(here.page, /disputed?/);
  } },
  { name: 'payment and invoices, once it is put right', template: 'plan_billing.html', who: owner, sells: sold, drawn: 'plan.failed.fixed', act: async (here) => {
    await toTheFailed(here);
    await button(here.page, 'Pay with another card').click();
    await picks(here.page, 'is charged');
    await leavesUnpaid(here.page);
    await notice(here.page, 'Payment received. Thank you, nothing else to do.');
  } },
  { name: 'the plan, while the bank wants a payment confirmed', template: 'base.html', who: owner, sells: sold, drawn: like('plan.pay.waits'), act: async (here) => {
    await toAnother(here, 'Upgrade', { card: 'the bank asks' });
    await goesUp(here);
    await expect(atStripe(here.page, 'invoice')).toBeVisible();
    await here.page.goto(here.hosted.at(first, '/admin/plan'));
    await notice(here.page, 'Your bank wants you to confirm the payment');
  } },
  // An extra beside a plan (T25 of phase 3).
  { name: 'the plan, with an extra on sale', template: 'parts.html', who: owner, sells: sold, path: at('/admin/plan'), drawn: 'plan.extra.off' },
  { name: 'an extra, for whoever pays', template: 'plan_extra.html', who: owner, sells: sold, drawn: 'plan.extra.add', act: (here) => toTheExtra(here) },
  { name: 'an extra, on the first plan', template: 'plan_extra.html', who: owner, sells: sold, drawn: { not: '"plan.extra.add" with the sentences and the button of "plan.pay.first"' }, act: async ({ page, hosted, stripe }) => {
    await page.goto(at(`/admin/plan/extras/${stripe.product('Email')}`)(hosted));
    await expect(button(page, 'Go on to payment')).toBeVisible();
  } },
  { name: 'an extra, with a name of 60 letters', template: 'plan_extra.html', who: owner, sells: { ...sold, Email: { ...sold.Email, settings: { ...sold.Email.settings, place: '9' } }, [first]: { ...sold.Email, cents: 99_999_999 } }, drawn: words('plan.extra.add'), act: (here) => toTheExtra(here) },
  { name: 'an extra, and the bank said no', template: 'plan_extra.html', who: owner, sells: sold, drawn: words('plan.extra.add'), act: async (here) => {
    await toTheExtra(here, 'is refused');
    await addsIt(here.page).click();
    await notice(here.page, 'The bank said no');
  } },
  { name: 'an extra, and Stripe is away', template: 'plan_extra.html', who: owner, sells: sold, drawn: words('plan.pay.closed'), act: async (here) => {
    for (const status of [502, 503]) here.allowStatus(status);
    await toTheExtra(here);
    await here.stripe.breaks('* *', 'away');
    await here.page.reload();
    await notice(here.page, 'Try again in a few minutes.');
    // It stays away: the page asks again by itself, and would be loaded anew while it is looked at.
  } },
  { name: 'an extra, while the bank wants the payment confirmed', template: 'plan_extra.html', who: owner, sells: sold, drawn: { not: '"plan.extra.add" with the notice and the button of "plan.pay.waits"' }, act: async (here) => {
    await toTheExtra(here, 'the bank asks');
    await addsIt(here.page).click();
    await expect(atStripe(here.page, 'invoice')).toBeVisible();
    await here.page.goto(at(`/admin/plan/extras/${here.stripe.product('Email')}`)(here.hosted));
    await notice(here.page, 'Your bank wants you to confirm the payment');
  } },
  { name: 'an extra, for a plan that ends', template: 'plan_extra.html', who: owner, sells: sold, drawn: { not: 'the sentence of a plan that ends, with "Keep my plan"' }, act: async (here) => {
    await toAnother(here, 'Go down');
    await goesDown(here);
    await expect(button(here.page, 'Keep the plan').or(button(here.page, 'Keep my plan')).first()).toBeVisible();
    await here.page.goto(at(`/admin/plan/extras/${here.stripe.product('Email')}`)(here.hosted));
    await expect(button(here.page, 'Keep my plan')).toBeVisible();
  } },
  { name: 'an extra, that waits for the 1st since a payment went back', template: 'plan_extra.html', who: owner, sells: sold, drawn: { not: '"plan.extra.add" with the sentence of the 1st in the place of the sum and the button' },
    act: (here) => whileHeld(here, `/admin/plan/extras/${here.stripe.product('Email')}`) },
  { name: 'an extra that ends, on its page', template: 'plan_extra.html', who: owner, sells: sold, drawn: { not: '"plan.extra.ending" on the page of the extra' }, act: async (here) => {
    await withTheExtra(here);
    await stopsIt(here.page).click();
    await saysYes(here.page).click();
    await expect(button(here.page, 'Keep it')).toBeVisible();
    await here.page.goto(at(`/admin/plan/extras/${here.stripe.product('Email')}`)(here.hosted));
    await expect(button(here.page, 'Keep it')).toBeVisible();
  } },
  { name: 'the plan, with an extra just added', template: 'plan.html', who: owner, sells: sold, drawn: 'plan.extra.added', act: async (here) => {
    await toTheExtra(here);
    await addsIt(here.page).click();
    await notice(here.page, 'Email is on.');
  } },
  { name: 'the plan, with an extra', template: 'parts.html', who: owner, sells: sold, drawn: 'plan.extra.on', act: withTheExtra },
  { name: 'the plan, with two extras, and a name of 60 letters', template: 'plan.html', who: owner, sells: { ...sold, [first]: { cents: 99_999_999, settings: { formward: 'extra', place: '2', forms: '5', users: '5', submissions: '5000' } } }, drawn: words('plan.extra.on'), act: withTheExtra },
  { name: 'the plan, whether an extra is to stop', template: 'plan.html', who: owner, sells: sold, drawn: 'plan.extra.stop', act: async (here) => {
    await withTheExtra(here);
    await stopsIt(here.page).click();
    await expect(here.page.getByRole('dialog').getByRole('button', { name: 'Keep email', exact: true })).toBeVisible();
  } },
  { name: 'the page that asks before an extra is stopped', template: 'ask.html', who: owner, sells: sold, drawn: { not: 'the words of "plan.extra.stop" on a page, for a browser without a script' }, act: async (here) => {
    await withTheExtra(here);
    await sendsUnasked(here.page, main(here.page).locator('[data-extra] form[data-confirm]').first(), 'Stop email?');
  } },
  { name: 'the page that asks before an extra is stopped, in the first hours of a month', template: 'ask.html', who: owner, sells: sold, drawn: { not: 'the words of "plan.extra.stop" with the end that holds at once' }, act: async (here) => {
    await withTheExtra(here);
    await toTheFirstHours(here);
    await sendsUnasked(here.page, main(here.page).locator('[data-extra] form[data-confirm]').first(), 'so it stops now');
  } },
  { name: 'the plans, with an extra that is on', template: 'plan_choose.html', who: owner, sells: sold, drawn: words('plan.extra.on'), act: async (here) => {
    await toThePlansAgain(here, true);
    await expect(stopsIt(here.page)).toBeVisible();
  } },
  { name: 'the plans, with an extra that ends', template: 'plan_choose.html', who: owner, sells: sold, drawn: words('plan.extra.ending'), act: async (here) => {
    await withTheExtra(here);
    await stopsIt(here.page).click();
    await saysYes(here.page).click();
    await expect(button(here.page, 'Keep it')).toBeVisible();
    await here.page.goto(at('/admin/plan/choose')(here.hosted));
    await expect(button(here.page, 'Keep it')).toBeVisible();
  } },
  { name: 'the plan, with an extra that ends', template: 'parts.html', who: owner, sells: sold, drawn: 'plan.extra.ending', act: async (here) => {
    await withTheExtra(here);
    await stopsIt(here.page).click();
    await saysYes(here.page).click();
    await expect(button(here.page, 'Keep it')).toBeVisible();
  } },
  { name: 'the plan, with every email of the month used', template: 'plan.html', who: owner, sells: sold, drawn: 'plan.extra.over', act: async (here) => {
    await withTheExtra(here);
    here.hosted.uses(first, 5000);
    await here.page.reload();
    await notice(here.page, 'New messages still arrive in the inbox.');
  } },
  { name: 'form settings, without email where it is sold', template: 'form_edit.html', who: owner, sells: sold, path: at(`/admin/forms/${form.id}/edit`), drawn: 'form.notify.extra', act: leadsToEmail },
  { name: 'form settings, without email where it is sold, for an admin', template: 'form_edit.html', who: admin, sells: sold, path: at(`/admin/forms/${form.id}/edit`), drawn: { not: '"form.notify.extra" with the sentence of "plan.usage.admin"' }, act: tellsWhoCan },
  { name: 'new form, without email where it is sold', template: 'form_new.html', who: owner, sells: sold, path: at('/admin/forms/new'), drawn: words('form.notify.extra'), act: leadsToEmail },
  { name: 'waitlist settings, without email where it is sold', template: 'waitlist_edit.html', who: owner, sells: sold, path: at(`/admin/waitlists/${list.id}/edit`), drawn: { not: '"waitlist.write.plan" beside the fields, with "Add email"' }, act: leadsToEmail },
  // A limit where a plan is sold that has more (T23 of phase 3): an owner is led to the plans, and anybody else reads who can change it.
  { name: 'forms, with every form there may be, where a plan has more', template: 'dashboard.html', who: owner, sells: oneForm, path: at('/admin/forms'), drawn: { not: '"limit.reached.shapes" with "See plans" in place of "Ask us for more"' }, act: leadsToThePlans },
  { name: 'forms, with every form there may be, for an admin where a plan has more', template: 'dashboard.html', who: admin, sells: oneForm, path: at('/admin/forms'), drawn: { not: '"limit.reached.shapes" with the sentence of "plan.usage.admin"' }, act: tellsWhoCan },
  { name: 'new form, with every form there may be, where a plan has more', template: 'form_new.html', who: owner, sells: oneForm, path: at('/admin/forms/new'), drawn: { not: '"form.new.limit" with "See plans" in place of "Ask us for more"' }, act: leadsToThePlans },
  { name: 'the members, every place is taken, where a plan has more', template: 'members.html', who: owner, sells: sold, path: at('/admin/members'), drawn: { not: '"org.members.limit" with "See plans" in place of "Ask us for more"' }, act: leadsToThePlans },
  { name: 'invite, every place is taken, where a plan has more', template: 'members_invite.html', who: owner, sells: sold, path: at('/admin/members/invite'), drawn: { not: '"org.members.limit" with "See plans" in place of "Ask us for more"' }, act: leadsToThePlans },
  { name: 'new email, with a plan that has none, where email is sold', template: 'broadcast_new.html', who: owner, sells: sold, path: at(`/admin/waitlists/${list.id}/broadcast`), drawn: { not: '"waitlist.write.plan" with "Add email" in place of "Ask us for more"' }, act: leadsToEmail },
  { name: 'tokens, with a plan that has no agents, where another has', template: 'tokens.html', who: owner, sells: sold, path: at('/admin/tokens'), drawn: { not: '"settings.tokens.plan" with "See plans" in place of "Ask us for more"' }, act: leadsToThePlans },
  { name: 'tokens, with a plan that has no agents, for a member where another has', template: 'tokens.html', who: member, sells: sold, path: at('/admin/tokens'), drawn: { not: '"settings.tokens.plan" with the sentence of "plan.usage.admin"' }, act: tellsWhoCan },
  { name: 'form, while some wait, where a plan has more', template: 'form_detail.html', who: owner, sells: sold, holds: waiting, path: at(`/admin/forms/${form.id}`), drawn: { not: '"limit.waiting.close" with "See plans" in place of "Ask us for more"' }, act: leadsToThePlans },
  { name: 'another organization, with a free one already, where a plan is sold', template: 'organization_new.html', who: owner, sells: sold, path: at('/admin/organizations/new'), drawn: { not: 'the box of "limit.reached.shapes", with "You have a free organization already: …" and "See plans"' }, act: async (here) => {
    // Theirs is on the first plan as soon as Stripe is set up, so none more has to be made.
    await notice(here.page, new RegExp(`You have a free organization already: \u2068?${first}\u2069?\\.`));
    await leadsToThePlans(here);
  } },
  { name: 'new form, with every form there may be', template: 'form_new.html', who: owner, path: at('/admin/forms/new'), drawn: 'form.new.limit', holds: with_({ forms: 1 }) },
  { name: 'new form, the last place was taken meanwhile', template: 'form_new.html', who: owner, path: at('/admin/forms/new'), drawn: 'form.new.limit', act: async ({ page, hosted }) => {
    await field(page, 'Name').fill('One too many');
    hosted.allows({ forms: 1 });
    await main(page).getByRole('button', { name: /create/i }).click();
    await notice(page, 'You use 1 of 1 form');
  } },
  { name: 'new form, with a plan that has no emails', template: 'form_new.html', who: owner, path: at('/admin/forms/new'), drawn: like('limit.reached.shapes'), holds: with_({ emails: 0 }) },
  // Which addresses are taken is a rule of the service's own: an install takes this one, whose domain is one word (T30).
  ...([['new form', 'form_new.html', '/admin/forms/new', 'Create form', 'form.new.errors'], ['form settings', 'form_edit.html', `/admin/forms/${form.id}/edit`, 'Save changes', 'form.settings.errors']] as const).map(([name, template, path, press, drawn]): ServiceState => ({
    name: `${name}, an address that is none`, template, who: owner, path: at(path), drawn: { not: `"${drawn}" with the error at the address alone` }, act: async ({ page }) => {
      await sends(page, { Name: 'Quotes', 'Send an email to': 'sales@lind' }, press);
      await isWrong(page, 1);
      await says(page, 'This is not an email address.');
    },
  })),
  // An address outside of the organization (T17): it says yes before a message goes to it.
  { name: 'form settings, an address that has not said yes', template: 'form_edit.html', who: owner, path: at(`/admin/forms/${form.id}/edit`), drawn: 'form.notify.waits', act: (here) => asksStranger(here) },
  { name: 'form settings, an address that no link has gone to', template: 'form_edit.html', who: owner, path: at('/admin/forms/tells-1/edit'), drawn: words('form.notify.waits'), holds: tells(stranger), act: ({ page }) => notice(page, 'gets no emails yet') },
  { name: 'form settings, an address that no link can go to', template: 'form_edit.html', who: owner, path: at('/admin/forms/tells-1/edit'), drawn: words('form.notify.waits'), holds: tells('sales@lind'), act: ({ page }) => notice(page, 'No email can be sent to this address. Check that it is written in full.') },
  { name: 'form settings, an address that got its emails for today', template: 'form_edit.html', who: owner, path: at(`/admin/forms/${form.id}/edit`), drawn: words('form.notify.waits'), act: async (here) => {
    await saysWhere(here.page, here.hosted);
    for (const said of [`We sent a link to ${stranger}.`, `We sent a link to ${stranger}.`, 'This address got its emails for today. Try again tomorrow.']) {
      await here.page.goto(at(`/admin/forms/${form.id}/edit`)(here.hosted)); // Without what the last press said.
      await button(here.page, 'Send the link again').click();
      await says(here.page, said);
    }
  } },
  { name: 'the question whether an address gets the messages', template: 'account_state.html', drawn: 'confirm.link.notify', act: async (here) => {
    await opensItsLink(here);
    await expect(button(here.page, 'Yes, send them here')).toBeVisible();
  } },
  { name: 'the address said yes', template: 'account_state.html', drawn: 'confirm.link.notify.done', act: async (here) => {
    await opensItsLink(here);
    await button(here.page, 'Yes, send them here').click();
    await heading(here.page, /^You get the new messages of/);
  } },
  // The link in the foot of its emails (T45 of phase 4).
  { name: 'the question whether the emails end', template: 'account_state.html', drawn: asLeaving, act: async (here) => {
    await opensItsEnd(here);
    await heading(here.page, 'End these emails?');
  } },
  { name: 'the emails have ended', template: 'account_state.html', drawn: asLeaving, act: endsThem },
  { name: 'a link that ends no emails', template: 'account_state.html', drawn: asLeaving, act: async ({ page, allowStatus }) => {
    allowStatus(404);
    await page.goto(`/notify/end/${'a'.repeat(43)}`);
    await heading(page, 'This link does not work');
  } },
  { name: 'the link of somebody who belongs to the organization by now', template: 'account_state.html', drawn: asLeaving, act: async (here) => {
    const link = await opensItsEnd(here);
    const [from, joins] = [await here.as(owner), await here.as()];
    await invites(from, here.hosted, first, stranger);
    await says(from, `Invite sent to ${stranger}.`);
    await joins.goto(await linkTo(here.mail, here.hosted, stranger, 3));
    await field(joins, 'Password').fill(chosen);
    await acceptsTheTerms(joins);
    await button(joins, 'Create account and join').click();
    await joins.waitForURL(/\/admin/);
    await here.page.goto(link);
    await heading(here.page, /^You belong to/);
  } },
  { name: 'form settings, an address that said no', template: 'form_edit.html', who: owner, drawn: words('form.notify.waits'), act: async (here) => {
    await endsThem({ ...here, page: await here.as() });
    await here.page.goto(at(`/admin/forms/${form.id}/edit`)(here.hosted));
    await notice(here.page, `${stranger} said no to these emails.`);
    await expect(button(here.page, 'Send the link')).toBeVisible();
  } },
  { name: 'form after a submit, an address that said no', template: 'form_edit.html', who: owner, drawn: { not: '"form.actions.failing" with "said no to these emails" in the row, and no notice' }, act: async (here) => {
    await endsThem({ ...here, page: await here.as() });
    await here.page.goto(at(`/admin/forms/${form.id}/after`)(here.hosted));
    const row = steps(here.page).filter({ hasText: stranger });
    await expect(row).toContainText(`${stranger} said no to these emails`);
    await expect(row).toContainText('failing');
  } },
  { name: 'a link to the messages that was used', template: 'account_state.html', drawn: words('auth.verify.old'), act: async (here) => {
    const link = await opensItsLink(here);
    await button(here.page, 'Yes, send them here').click();
    await heading(here.page, /^You get the new messages of/);
    await here.page.goto(link);
    await heading(here.page, 'This link is too old');
  } },
  { name: 'form settings, with a plan that has no emails', template: 'form_edit.html', who: owner, path: at(`/admin/forms/${form.id}/edit`), drawn: like('limit.reached.shapes'), holds: with_({ emails: 0 }) },
  // What a form gives (T41 of phase 4).
  { name: 'form freebie, a file', template: 'form_edit.html', who: owner, path: at('/admin/forms'), drawn: 'form.freebie.file', act: givesOne('The visitor gets it on the thank-you page and by email.') },
  { name: 'form freebie, with a plan that has no emails', template: 'form_edit.html', who: owner, path: at('/admin/forms'), drawn: 'form.freebie.plan', holds: with_({ emails: 0 }), act: givesOne('Email is not in your plan, so the freebie shows only on the thank-you page.') },
  { name: 'form freebie, that a plan has no more', template: 'form_edit.html', who: owner, path: at('/admin/forms'), drawn: { not: 'a line over "form.freebie.file": "A freebie is not in your plan", and what is kept' }, act: async (here) => {
    await givesOne('The freebie')(here);
    here.hosted.allows({ freebie: false });
    await here.page.reload();
    await says(here.page, /A freebie is not in your plan/);
    await says(here.page, 'Price list 2027.pdf');
  } },
  // The name before visitors (T44 of phase 4). The first has every tab of the settings, a part that these pages share.
  { name: 'the name before visitors, shown', template: 'parts.html', who: owner, path: at('/admin/settings/branding'), drawn: 'settings.branding.hosted', act: ({ page }) => expect(nameSwitch(page)).toHaveAttribute('aria-checked', 'true') },
  { name: 'the name before visitors, for an admin', template: 'branding.html', who: admin, path: at('/admin/settings/branding'), drawn: { not: '"settings.branding.hosted" without the tab "Data", which an owner alone has' }, act: ({ page }) => expect(nameSwitch(page)).toBeEnabled() },
  { name: 'the name before visitors, taken off', template: 'branding.html', who: owner, path: at('/admin/settings/branding'), drawn: { not: '"settings.branding.hosted" with the switch and the words of "settings.branding.off"' }, act: async ({ page }) => {
    await nameSwitch(page).click();
    await expect(nameSwitch(page)).toHaveAttribute('aria-checked', 'false');
    await says(page, 'You can close this page.');
  } },
  { name: 'the name before visitors, that the plan does not let go', template: 'branding.html', who: owner, path: at('/admin/settings/branding'), drawn: 'settings.branding.plan', holds: with_({ ownName: false }), act: async ({ page }) => {
    await says(page, 'Taking the name off is not in your plan');
    await expect(nameSwitch(page)).toBeDisabled();
    await expect(nameSwitch(page)).toHaveAttribute('aria-checked', 'true');
  } },
  // Who got it (T42 of phase 4). It is drawn as at an install, and the service has a reason more why nothing goes out.
  { name: 'who got the freebie, sent again when the plan has none', template: 'recipients.html', who: owner, path: at('/admin/forms'), drawn: { not: '"form.recipients.failed" with "Not in your plan" on the line' }, act: async (here) => {
    await givesOne('The freebie')(here);
    await getsOne(here.page, form.id);
    const list = at(`/admin/forms/${form.id}/freebie/recipients`)(here.hosted);
    await emailsEnded(here.page, join(here.hosted.folder, 'hosted', 'orgs', `${here.hosted.id(first)}.db`), list, ['elif@example.com'], /email failed/);
    here.hosted.allows({ freebie: false });
    await sendsAgain(here.page, /not in your plan/i);
  } },
  { name: 'form freebie, that a plan does not have', template: 'form_edit.html', who: owner, path: at(`/admin/forms/${form.id}/freebie`), drawn: { not: '"form.freebie.none" with "A freebie is not in your plan"' }, holds: with_({ freebie: false }), act: ({ page }) => says(page, /A freebie is not in your plan/) },
  { name: 'waitlist settings, with a plan that has no emails', template: 'waitlist_edit.html', who: owner, path: at(`/admin/waitlists/${list.id}/edit`), drawn: like('limit.reached.shapes'), holds: with_({ emails: 0 }) },
  { name: 'forms, with every form there may be', template: 'dashboard.html', who: admin, path: at('/admin/forms'), drawn: 'limit.reached.shapes', holds: with_({ forms: 1 }) },
  { name: 'forms, while some wait', template: 'dashboard.html', who: owner, path: at('/admin/forms'), drawn: like('limit.waiting.some'), holds: waiting },
  { name: 'home, while some wait', template: 'home.html', who: owner, path: at('/admin'), drawn: like('limit.waiting.some'), holds: waiting },
  { name: 'form, while some wait and go soon', template: 'form_detail.html', who: owner, path: at(`/admin/forms/${form.id}`), drawn: 'limit.waiting.close', holds: waiting },
  { name: 'form, while some wait', template: 'form_detail.html', who: owner, path: at(`/admin/forms/${form.id}`), drawn: 'limit.waiting.some', holds: full, act: async (here) => {
    await writes(here, ['one', 'two', 'three']);
    await here.page.reload();
    await notice(here.page, 'are waiting');
  } },
  { name: 'form, while some wait, for a member', template: 'form_detail.html', who: member, path: at(`/admin/forms/${form.id}`), drawn: 'limit.reached.member', holds: waiting },
  { name: 'form, after more room', template: 'form_detail.html', who: owner, path: at(`/admin/forms/${form.id}`), drawn: 'limit.waiting.released', holds: with_({}, { forms: [{ ...form, tells: [owner], waits: [{ daysAgo: 1, many: 5 }], cameIn: 5 }] }), act: ({ page }) => notice(page, 'moved to your inbox') },
  { name: 'waitlist, while some wait', template: 'waitlist_detail.html', who: owner, path: at(`/admin/waitlists/${list.id}`), drawn: 'limit.waiting.waitlist', holds: waiting },
  { name: 'new email, with a plan that has none', template: 'broadcast_new.html', who: owner, path: at(`/admin/waitlists/${list.id}/broadcast`), drawn: 'waitlist.write.plan', holds: with_({ emails: 0 }) },
  { name: 'new email, the first one', template: 'broadcast_new.html', who: owner, path: at(`/admin/waitlists/${list.id}/broadcast`), drawn: 'waitlist.write.address', act: async ({ page }) => {
    await expect(field(page, 'Postal address')).toHaveValue('');
    await expect(main(page)).toContainText('It goes on after you leave this page.');
  } },
  { name: 'new email, the postal address left empty', template: 'broadcast_new.html', who: owner, path: at(`/admin/waitlists/${list.id}/broadcast`), drawn: 'waitlist.write.address.errors', act: async ({ page }) => {
    await fills(page, { Subject: 'Places open on Monday', Text: 'Hello, the first places open on Monday at nine.', 'Postal address': '   ' });
    await button(page, 'Send to 2 people').click();
    await says(page, 'Type the address people can write to.');
    await isWrong(page, 1);
  } },
  { name: 'new email, with everything wrong', template: 'broadcast_new.html', who: owner, path: at(`/admin/waitlists/${list.id}/broadcast`), drawn: { not: '"waitlist.write.address.errors" with a reason at each field, and a long line in the address' }, act: async ({ page }) => {
    await fills(page, { Subject: '   ', Text: '   ', 'Postal address': 'a'.repeat(500) });
    await button(page, 'Send to 2 people').click();
    await says(page, 'The address is too long: at most 300 characters.');
    await isWrong(page, 3);
  } },
  { name: 'new email, once an address is kept', template: 'broadcast_new.html', who: owner, path: at(`/admin/waitlists/${list.id}/broadcast`), drawn: { not: '"waitlist.write.address" with the address in its field' }, act: async ({ page, hosted }) => {
    await writesTheFirst(page);
    await page.goto(at(`/admin/waitlists/${list.id}/broadcast`)(hosted));
    await expect(field(page, 'Postal address')).toHaveValue(postalAddress);
  } },
  { name: 'email to a waitlist, on its way', template: 'broadcast_detail.html', who: owner, path: at(`/admin/waitlists/${list.id}/broadcast`), drawn: 'waitlist.sent.sending', holds: with_({}, { waitlists: [{ ...list, people: ['one@silent.example', 'two@silent.example'] }] }), act: async ({ page }) => {
    await writesTheFirst(page);
    await expect(main(page).getByText('It goes on.')).toBeVisible();
  } },
  { name: 'rules', template: 'rules.html', who: owner, path: at('/admin/rules'), drawn: { not: '"spam.rules" with the sentence of the service on the threshold' } },

  // Held messages and a full month.
  { name: 'quarantine, one is no spam and waits', template: 'quarantine.html', who: owner, path: at('/admin/quarantine'), drawn: 'limit.release.one', holds: with_({ messages: 0 }), act: noSpam(1) },
  { name: 'quarantine, two are no spam and one waits', template: 'quarantine.html', who: owner, path: at('/admin/quarantine'), drawn: 'limit.release.many', holds: full, act: noSpam(2) },
  { name: 'quarantine, a hidden message', template: 'quarantine.html', who: owner, path: at('/admin/quarantine'), drawn: 'limit.release.hidden', holds: full, act: async (here) => {
    await writes(here, ['one', 'two'].map((text) => `[url=http://example.com]look[/url] ${text}`));
    const { page } = here;
    await page.reload();
    await expect(rows(page)).toHaveCount(4);
    const hidden = heldPanel(page).getByText('Text and sender are hidden');
    for (let n = 0; n < 4 && !(await hidden.isVisible()); n++) {
      const link = rows(page).nth(n).getByRole('link').first();
      await page.goto((await link.getAttribute('href'))!);
    }
    await expect(hidden).toBeVisible();
  } },
  { name: 'quarantine, for a member', template: 'quarantine.html', who: member, path: at('/admin/quarantine'), drawn: { not: '"spam.quarantine" without what deletes and blocks' } },

  // Agents.
  { name: 'tokens, with a plan that has no agents', template: 'tokens.html', who: owner, path: at('/admin/tokens'), drawn: 'settings.tokens.plan', holds: noAgents },
  { name: 'tokens, with a plan that has no agents, for a member', template: 'tokens.html', who: member, path: at('/admin/tokens'), drawn: { not: '"settings.tokens.plan" with whom to ask in place of the button' }, holds: noAgents },
  { name: 'skills', template: 'skills.html', who: owner, path: at('/admin/skills'), drawn: 'settings.skills.on' },
  { name: 'skills, for a member', template: 'skills.html', who: member, path: at('/admin/skills'), drawn: { not: '"settings.skills.on" with who can help in place of the buttons of what only owners and admins do' } },
  { name: 'skills, with a plan that has no agents', template: 'skills.html', who: owner, path: at('/admin/skills'), drawn: { not: '"settings.skills.off" with the box of "settings.tokens.plan"' }, holds: noAgents },
  { name: 'skills, with a plan that has no agents, for a member', template: 'skills.html', who: member, path: at('/admin/skills'), drawn: { not: '"settings.skills.off" with the box of "settings.tokens.plan", and whom to ask in place of its button' }, holds: noAgents },
  { name: 'an app asks, of somebody in two organizations', template: 'oauth_consent.html', who: admin, path: at('/admin'), drawn: 'settings.approve.org', act: (here) => asksToBeLetIn(here) },
  { name: 'an app asks, with mistakes', template: 'oauth_consent.html', who: admin, path: at('/admin'), drawn: { not: '"settings.approve.errors" with the choice of "settings.approve.org"' }, act: async (here) => {
    await asksToBeLetIn(here);
    await main(here.page).getByRole('checkbox', { name: /^Read / }).uncheck();
    await main(here.page).getByText('Only the ones I choose').click();
    await main(here.page).getByRole('button', { name: 'Allow', exact: true }).click();
    await expect(main(here.page).locator('.field-error').first()).toBeVisible();
  } },
  { name: 'an app asks, with a plan that has no agents', template: 'oauth_consent.html', who: admin, path: at('/admin'), drawn: like('settings.tokens.plan'), holds: noAgents, act: (here) => asksToBeLetIn(here) },

  // An agent of whoever runs the service (T66 of phase 6).
  { name: 'an agent asks to run the service', template: 'service_approve.html', who: owner, drawn: 'service.approve', act: (here) => asksToRunIt(here) },
  { name: 'an agent with a long name asks to run the service, and nothing is ticked', template: 'service_approve.html', who: owner, drawn: { not: '"service.approve" with what is wrong, as "settings.approve.errors" says it' }, act: async (here) => {
    await asksToRunIt(here, 'Assistant'.repeat(8));
    for (const right of await main(here.page).getByRole('checkbox').all()) await right.uncheck();
    await allows(here.page);
    await expect(main(here.page).getByText('Pick at least one thing it may do.')).toBeVisible();
  } },
  { name: 'an agent asks to run the service, and the password is wrong', template: 'service_approve.html', who: owner, drawn: { not: '"service.approve" with what is wrong at its field, as "org.create.first-error" says it' }, act: async (here) => {
    await asksToRunIt(here);
    await allows(here.page, 'another');
    await says(here.page, 'This is not your current password.');
  } },
  { name: 'an agent asks to run the service, after too many wrong passwords', template: 'service_approve.html', who: owner, drawn: { not: '"service.approve" under the line of "auth.login.locked"' }, act: async (here) => {
    here.allowStatus(429);
    await untilTooMany(here.page, '/admin/login', { username: owner, password: 'a passphrase that is wrong' });
    await asksToRunIt(here);
    await allows(here.page);
    await says(here.page, 'Too many failed attempts.');
  } },
  // It asks for a deletion, and whoever runs the service says yes or no (T68 of phase 6).
  { name: 'a deletion that an agent asks for, of an organization', template: 'service_delete.html', who: owner, drawn: 'service.delete.org', act: async (here) => {
    await asksToDelete(here, first);
    await heading(here.page, `Delete ${first}?`);
  } },
  { name: 'a deletion that an agent asks for, of a suspended organization, with a long reason', template: 'service_delete.html', who: owner, drawn: 'service.delete.suspended', act: async (here) => {
    here.hosted.suspends(second);
    await asksToDelete(here, second, `${'It sent spam to people who never asked. '.repeat(11)}${'x'.repeat(60)}`);
    await says(here.page, /Since [A-Z][a-z]+ \d/);
  } },
  { name: 'a deletion that an agent asks for, and the password is wrong', template: 'service_delete.html', who: owner, drawn: 'service.delete.errors', act: async (here) => {
    await asksToDelete(here, first);
    await deletesIt(here.page, 'another');
    await says(here.page, 'This is not your current password.');
  } },
  { name: 'a deletion that an agent asks for, and the reason changed while its page was open', template: 'service_delete.html', who: owner, drawn: 'service.delete.changed', act: async (here) => {
    await asksToDelete(here, first);
    const other = await here.as(owner);
    await asksToDelete({ page: other, hosted: here.hosted }, first, 'It sent spam again.');
    await deletesIt(here.page);
    await says(here.page, 'The reason was changed while this page was open. Read it again before you decide.');
  } },
  { name: 'a deletion that an agent asks for, after too many wrong passwords', template: 'service_delete.html', who: owner, drawn: 'service.delete.locked', act: async (here) => {
    here.allowStatus(429);
    await asksToDelete(here, first);
    await untilTooMany(here.page, '/admin/login', { username: owner, password: 'a passphrase that is wrong' });
    await deletesIt(here.page);
    await says(here.page, 'Too many failed attempts.');
  } },
  { name: 'a deletion that an agent asks for, of an account', template: 'service_delete.html', who: owner, drawn: 'service.delete.account', act: async (here) => {
    await asksToDelete(here, member);
    await heading(here.page, `Delete the account of ${member}?`);
  } },
  { name: 'a deletion that an agent asks for, of an only owner', template: 'service_delete.html', who: owner, drawn: 'service.delete.owner', act: async (here) => {
    // It isn't asked for while they are an only owner, so they become one after the question.
    const members = (query: string) => beside(join(here.hosted.folder, 'hosted', 'service.db'), (db) => { db.prepare(query).run(here.hosted.id(second), member); });
    members("INSERT OR REPLACE INTO members (organization_id, user_id, role, since) SELECT ?, id, 'owner', '2027-01-01 00:00:00' FROM users WHERE username = ?");
    await asksToDelete(here, admin);
    members('DELETE FROM members WHERE organization_id = ? AND user_id = (SELECT id FROM users WHERE username = ?)');
    await here.page.reload();
    await heading(here.page, `${second} needs an owner first`);
  } },
  { name: 'a deletion that an agent asks for, while a plan is paid', template: 'service_delete.html', who: owner, sells: sold, drawn: 'service.delete.paid', act: async (here) => {
    await toThePayment(here);
    await pays(here.page);
    await asksToDelete(here, first);
    await heading(here.page, 'Cancel the plan first');
  } },
  { name: 'a deletion that an agent asked for, done', template: 'service_delete.html', who: owner, drawn: 'service.delete.done', act: async (here) => {
    await asksToDelete(here, second);
    await deletesIt(here.page);
    await heading(here.page, `${second} is deleted`);
  } },
  { name: 'a deletion that an agent asked for, done, of an account', template: 'service_delete.html', who: owner, drawn: 'service.delete.done.account', act: async (here) => {
    await asksToDelete(here, member);
    await deletesIt(here.page);
    await heading(here.page, `The account of ${member} is deleted`);
  } },
  { name: 'a deletion that an agent asked for, and nothing goes', template: 'service_delete.html', who: owner, drawn: 'service.delete.kept', act: async (here) => {
    await asksToDelete(here, first);
    await button(here.page, 'Keep it').click();
    await heading(here.page, 'Nothing was deleted');
  } },
  { name: 'a deletion that an agent asked for, of whoever runs the service by now', template: 'service_delete.html', who: owner, drawn: 'service.delete.runs', act: async (here) => {
    await asksToDelete(here, member);
    // As after SERVICE_OWNER was set to them: the question is about whoever looks at it.
    beside(join(here.hosted.folder, 'hosted', 'service.db'), (db) => { db.prepare('UPDATE deletions_asked SET about = (SELECT id FROM users WHERE username = ?)').run(owner); });
    await here.page.reload();
    await heading(here.page, 'This account runs the service');
    await says(here.page, 'It is never deleted this way.');
  } },
  { name: 'a deletion that an agent asked for, and nobody answered for a day', template: 'service_delete.html', who: owner, drawn: 'service.delete.old', act: async (here) => {
    await asksToDelete(here, first);
    beside(join(here.hosted.folder, 'hosted', 'service.db'), (db) => { db.exec("UPDATE deletions_asked SET until = '2026-01-01 00:00:00'"); });
    await here.page.reload();
    await heading(here.page, 'This question is closed');
    await says(here.page, 'It was answered already, or it is older than a day.');
  } },
  { name: 'a deletion that an agent asked for, answered with a no', template: 'service_delete.html', who: owner, drawn: 'service.delete.old.no', act: async (here) => {
    const link = await asksToDelete(here, first);
    await button(here.page, 'Keep it').click();
    await heading(here.page, 'Nothing was deleted');
    await here.page.goto(link);
    await heading(here.page, 'This question is closed');
    await says(here.page, 'Nothing was deleted.');
  } },
  { name: 'a deletion that an agent asked for, answered with a yes', template: 'service_delete.html', who: owner, drawn: 'service.delete.old.yes', act: async (here) => {
    const link = await asksToDelete(here, member);
    await deletesIt(here.page);
    await here.page.goto(link);
    await heading(here.page, 'This question is closed');
    await says(here.page, 'It was deleted.');
  } },
  { name: 'a deletion that an agent asked for, and it is not there any more', template: 'service_delete.html', who: owner, drawn: 'service.delete.gone', act: async (here) => {
    const link = await asksToDelete(here, second);
    const theirs = await here.as(admin);
    await theirs.goto(here.hosted.at(second, '/admin/organization/delete'));
    await goes(theirs, second);
    await here.page.goto(link);
    await heading(here.page, 'There is nothing left to delete');
  } },

  // Who may not.
  { name: 'a page that is not for a member', template: 'role_no.html', who: member, path: '/', drawn: 'role.no.page', act: async ({ page, hosted, allowStatus }) => {
    allowStatus(403);
    await page.goto(hosted.at(first, `/admin/forms/${form.id}/edit`));
    await heading(page, 'This page is for owners and admins');
  } },
  ...emptyForAMember.map((empty): ServiceState => ({
    name: `${empty.template} with nothing in it, for a member`, template: empty.template, who: member, path: (h) => h.at(empty.in === 'Cargo' ? first : second, empty.path),
    drawn: { not: 'the empty page of phase 1 with the sentences for a member' }, holds: nothing,
  })),
  { name: 'message, what each of its steps did', template: 'submission_detail.html', who: member, path: at(`/admin/forms/${form.id}/submissions/${form.id}-1`), drawn: { not: 'as at an install (message-light.png and message-dark.png of batch-1)' }, act: async ({ page, hosted }) => {
    fiveSteps(join(hosted.folder, 'hosted', 'orgs', `${hosted.id(first)}.db`), form.id, `${form.id}-1`, { hosted: true });
    await page.reload();
    await saysAllFive(page);
  } },
  // What an agent added, which a member reads and cannot turn on (T52 of phase 5).
  { name: 'an action that waits for a person, for a member', template: 'form_step_waits.html', who: member, drawn: 'form.action.waiting.no', act: async ({ page, hosted }) => {
    const id = agentAdds(join(hosted.folder, 'hosted', 'orgs', `${hosted.id(first)}.db`), form.id, 'webhook', 'https://hooks.example.net/orders');
    await page.goto(at(`/admin/forms/${form.id}/after/${id}/turn-on`)(hosted));
    await says(page, 'Nothing goes there yet. An owner or an admin of your organization can turn it on.');
    await says(page, 'hooks.example.net, ends in ders');
    expect(await page.content(), 'not the whole address, in the source either').not.toContain('/orders');
    await says(page, formBuilder);
    await expect(main(page).getByRole('button')).toHaveCount(0);
  } },
  { name: 'an action that waits for a person, an address that said nothing yet', template: 'form_edit.html', who: owner, drawn: words('form.notify.waits'), act: async ({ page, hosted }) => {
    agentAdds(join(hosted.folder, 'hosted', 'orgs', `${hosted.id(first)}.db`), form.id, 'email', stranger);
    await page.goto(at(`/admin/forms/${form.id}/after`)(hosted));
    await steps(page).getByRole('link', { name: /^Look at it/ }).click();
    await button(page, 'Turn it on').click();
    await notice(page, 'It is on.');
    await notice(page, `We sent a link to ${stranger}`);
  } },
  { name: 'form, a member may not delete', template: 'form_detail.html', who: admin, path: at(`/admin/forms/${form.id}`), drawn: 'role.no.action', act: async ({ page, hosted }) => {
    hosted.becomes(admin, first, 'member');
    await rows(page).first().getByRole('button', { name: /^Delete/ }).click();
    await page.getByRole('dialog').getByRole('button', { name: /^Delete/ }).click();
    await notice(page, 'Nothing was deleted.');
  } },
];
