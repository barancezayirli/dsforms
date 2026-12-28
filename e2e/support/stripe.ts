// The Stripe of a test: an account of its own at the program that support/build.ts started (support/stripe/main.go), which
// answers as the real one was recorded to. Its pages have none of Stripe's look: they say what is asked for and take a card.
//
//   test.use({ sells: sold });
//   test('…', async ({ page, stripe }) => {
//     await button(page, 'Go on to payment').click();
//     await pays(page);               // or pays(page, 'is refused'), pays(page, 'the bank asks'), or leaves(page)
//   });
//
// It is noon on a 12th there and in the service, whatever day the test runs on, and `stripe.turnsTo` sets both clocks.
import type { Page } from '@playwright/test';
import { midMonth, startClock } from './clock.ts';
import { expect } from './test.ts';

/** The plans and extras as somebody sets them up in Stripe, by their names: the price each month in cents, and the settings. */
export type Sold = Record<string, { cents: number; settings: Record<string, string> }>;

const plan = (place: number, forms: number, users: number, submissions: number, emails: number, more = {}) =>
  ({ formward: 'plan', place: `${place}`, forms: `${forms}`, users: `${users}`, submissions: `${submissions}`, held_days: '14', emails: `${emails}`, agents: 'yes', ...more });

/** Three plans and an extra. They are made up. */
export const sold = {
  Start: { cents: 0, settings: plan(1, 5, 3, 1000, 0, { first: 'yes', agents: 'no' }) },
  Middle: { cents: 480_000, settings: plan(2, 20, 10, 10_000, 0) },
  Large: { cents: 960_000, settings: plan(3, 100, 50, 100_000, 5000) },
  Email: { cents: 240_000, settings: { formward: 'extra', place: '1', emails: '5000' } },
} satisfies Sold;

export interface AtStripe {
  /** What the service is set up with. */
  readonly key: string;
  readonly secret: string;
  /** The clock of it and of the service, and the file from which the service has it. */
  readonly clock: string;
  now(): Date;
  /** Sets both forward. What falls due at Stripe on the way is done: months are charged, what was noted begins. */
  turnsTo(day: Date): Promise<void>;
  /** The id of what is sold there, by its name. */
  product(name: string): string;
  /** One request of somebody who works in Stripe: `does('GET', 'subscriptions', 'limit', '10')`. */
  does(method: 'GET' | 'POST' | 'DELETE', path: string, ...form: string[]): Promise<any>;
  /** Gives something that is sold another price each month, in the place of the one it had. */
  costs(name: string, cents: number): Promise<void>;
  /** Has what matches go wrong until it is mended: "* *" is all, "POST /v1/checkout/sessions" one thing. */
  breaks(match: string, how: 'away' | 'fails' | 'busy'): Promise<void>;
  mends(match: string): Promise<void>;
  /** Takes the card of the one who pays away, as Stripe does when somebody removes it. */
  removesTheCard(): Promise<void>;
  /** What the service has asked so far: "POST /v1/customers". */
  asked(): Promise<string[]>;
  /** Tells the service all its news, as Stripe does soon after something happened. It tells nothing by itself. */
  tells(service: { url: string }): Promise<void>;
  /** Fails where the service asked for what was never tried with the real Stripe. The fixture calls it. */
  ends(): Promise<void>;
}

/** Makes an account in which this is sold. */
export async function startStripe(sells: Sold): Promise<AtStripe> {
  const at = process.env.E2E_STRIPE;
  if (!at) throw new Error('no Stripe: playwright.config.ts starts it before the run (support/build.ts)');
  const asks = async (path: string, body: unknown) => {
    const got = await fetch(`${at}/tests/${path}`, { method: 'POST', body: JSON.stringify(body) });
    if (!got.ok) throw new Error(`Stripe of the tests, ${JSON.stringify(body)}: ${got.status} ${await got.text()}`);
    return got.json();
  };
  const clock = startClock(midMonth());
  const { name, key, secret } = (await asks('new', { ahead: clock.ahead() })) as { name: string; key: string; secret: string };
  const [products, prices] = [new Map<string, string>(), new Map<string, string>()];
  for (const [called, one] of Object.entries(sells)) {
    const made = await asks(name, { do: 'sells', name: called, ...one });
    products.set(called, made.product);
    prices.set(called, made.price);
  }
  const does: AtStripe['does'] = async (method, path, ...form) => {
    const got = await asks(name, { do: 'does', method, path, form });
    if (got.error) throw new Error(`Stripe refuses ${method} ${path}: ${JSON.stringify(got.error)}`);
    return got;
  };
  const product = (of: string) => products.get(of) ?? (expect(of, 'one that is sold').toBe([...products.keys()].join(', ')) as never);
  return {
    key, secret, product, does,
    clock: clock.file,
    now: clock.now,
    turnsTo: async (day) => {
      clock.turnsTo(day);
      await asks(name, { do: 'turns', ahead: clock.ahead() });
    },
    costs: async (of, cents) => {
      const made = await does('POST', 'prices', 'product', product(of), 'currency', 'usd', 'unit_amount', `${cents}`, 'recurring[interval]', 'month', 'tax_behavior', 'inclusive');
      await does('POST', `prices/${prices.get(of)}`, 'active', 'false');
      prices.set(of, made.id);
    },
    breaks: async (match, how) => void (await asks(name, { do: 'breaks', match, how })),
    mends: async (match) => void (await asks(name, { do: 'mends', match })),
    removesTheCard: async () => {
      const [who] = (await does('GET', 'subscriptions', 'limit', '10')).data;
      await asks(name, { do: 'removes', customer: who.customer });
    },
    asked: () => asks(name, { do: 'asked' }),
    tells: async ({ url }) => void (await asks(name, { do: 'tells', to: `${url}/stripe/news` })),
    ends: async () => {
      clock.removes();
      expect(await asks(name, { do: 'ends' }), 'what was asked of Stripe as the real one never was').toEqual([]);
    },
  };
}

/** A page of Stripe: the payment page, an open invoice, or that of the card. */
export const atStripe = (page: Page, kind: 'payment' | 'invoice' | 'card' = 'payment') => page.locator(`main[data-stripe=${kind}]`);

/** The sums on it, as cents: what is taken now, and each month. */
export async function sums(page: Page): Promise<{ now: number; monthly: number }> {
  const read = async (mark: string) => Math.round(Number.parseFloat(await atStripe(page).locator(`[data-${mark}]`).innerText()) * 100);
  return { now: await read('sum'), monthly: await read('monthly') };
}

/** The first sum in dollars that is named in some words, in cents. */
export const cents = (words: string) => Math.round(Number.parseFloat(words.match(/\$([\d,]+(?:\.\d\d)?)/)?.[1]?.replace(/,/g, '') ?? 'NaN') * 100);

/** The sums that were paid, the oldest first. */
export const paid = async (stripe: AtStripe): Promise<number[]> => (await stripe.does('GET', 'invoices', 'limit', '10', 'status', 'paid')).data.map((one: { total: number }) => one.total).reverse();

const cards = { 'is charged': '4242', 'is refused': '0341', 'the bank asks': '3184', 'is none, but Link': 'link', 'is Link, and refused': 'link-poor', 'is disputed': '0259' };

/** Pays on the payment page that is open, or on that of an invoice; `on` says which of the two it has to be. From the first one Stripe leads back to the service. */
export async function pays(page: Page, how: keyof typeof cards = 'is charged', on?: 'payment' | 'invoice'): Promise<void> {
  await expect(on ? atStripe(page, on) : atStripe(page).or(atStripe(page, 'invoice'))).toBeVisible();
  await page.getByLabel('Card').selectOption(cards[how]);
  await page.getByRole('button', { name: 'Pay', exact: true }).click();
}

/** Chooses a card on the page of it that is open. It leads back by its link. */
export async function picks(page: Page, how: keyof typeof cards): Promise<void> {
  await expect(atStripe(page, 'card')).toBeVisible();
  await page.getByLabel('Card').selectOption(cards[how]);
  await page.getByRole('button', { name: 'Save card', exact: true }).click();
  await expect(page.getByRole('status')).toContainText('saved');
}

/** Has the one who pays, pay with another card from now on, in a tab of its own. */
export async function paysWith(page: Page, stripe: AtStripe, how: keyof typeof cards): Promise<void> {
  const [who] = (await stripe.does('GET', 'subscriptions', 'limit', '10')).data;
  const setting = await stripe.does('POST', 'billing_portal/configurations', 'features[payment_method_update][enabled]', 'true');
  const { url } = await stripe.does('POST', 'billing_portal/sessions', 'customer', who.customer, 'configuration', setting.id, 'return_url', 'https://forms.example/back');
  const tab = await page.context().newPage();
  await tab.goto(url);
  await picks(tab, how);
  await tab.close();
}

/** Only adds a card there, as whoever doesn't choose it for the plan does: the old one goes on paying. */
export async function adds(page: Page, how: keyof typeof cards): Promise<void> {
  await expect(atStripe(page, 'card')).toBeVisible();
  await page.getByLabel('Card').selectOption(cards[how]);
  await page.getByRole('button', { name: 'Only add it', exact: true }).click();
  await expect(page.getByRole('status')).toContainText('still paid with the other one');
}

/** Answers the bank, after `pays(page, 'the bank asks')`. */
export const saysToTheBank = (page: Page, yes: boolean) => page.getByRole('button', { name: yes ? 'Yes, it is me' : 'No', exact: true }).click();

/** Goes back by the link on the payment page, without paying. */
export const leaves = (page: Page) => page.getByRole('link', { name: 'Go back' }).click();
