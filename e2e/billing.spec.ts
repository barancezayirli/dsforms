import { readFileSync } from 'node:fs';
import type { BrowserContextOptions, Page } from '@playwright/test';
import { expect, navigations, notAsked, ofBilling, test as ofTheService, type Holds, type Hosted } from './support/hosted.ts';
import { button, heading, main, rows, says } from './support/parts.ts';
import { wordsOf, wordsOfTheService, wordsOn } from './support/program.ts';
import { focused, tabInto } from './support/read.ts';
import { asksStripe } from './support/service-pages.ts';
import { adds, atStripe, leaves, pays, picks, sold, type AtStripe } from './support/stripe.ts';

// Payment and invoices in a browser (T26 of phase 3; planning/design/batch-2 and batch-8, plan.billing.free, .extra and
// .cancelled): an invoice as a file, another card, and the way out with its question. Each sum and day, who may do it, two at
// once and a Stripe that is away is tested in hosted_billing_test.go and beside it. How each state looks is
// every-service-page.spec.ts. It is noon on a 12th here, unless a test turns the clock.

const [ada, mia] = ['ada@example.com', 'mia@example.com'];
const holds: Holds = {
  organizations: [
    { name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: mia, role: 'owner' }], forms: [{ id: 'acme-1', name: 'Quotes' }] },
    { name: 'Boxworks', members: [{ email: mia, role: 'owner' }, { email: ada, role: 'admin' }] },
  ],
};
const [change, cancel, keep, toMe] = ['Change on the payment page', 'Cancel the plan', 'Keep the plan', 'Send them to me'];

const test = ofTheService.extend<{ opens(path?: string, email?: string, options?: BrowserContextOptions): Promise<Page>; paying(options?: BrowserContextOptions): Promise<Page> }>({
  sells: { ...sold, Middle: { ...sold.Middle, settings: { ...sold.Middle.settings, twenty: 'yes', freebie: 'yes', own_name: 'yes' } } }, // so that each thing stops
  holds,
  opens: async ({ browserOf, hosted }, use) => use(async (path = '/admin/plan/payment', email = ada, options) => {
    const page = await (await browserOf(email, options)).newPage();
    await page.goto(hosted.at('Acme', path));
    return page;
  }),
  /** The page of whoever has just paid for the second plan and the extra. */
  paying: async ({ opens, hosted }, use) => use(async (options) => {
    const page = await opens('/admin/plan/choose', ada, options);
    await main(page).getByRole('link', { name: 'Upgrade' }).first().click();
    for (const one of await main(page).getByRole('checkbox').all()) await one.check();
    await button(page, 'Go on to payment').click();
    await pays(page);
    await says(page, 'Acme is on the Middle plan now.');
    await main(page).getByRole('link', { name: 'Payment and invoices' }).click();
    await expect(page).toHaveURL(hosted.url + hosted.at('Acme', '/admin/plan/payment'));
    await heading(page, 'Payment and invoices');
    return page;
  }),
});

/** The last day of the month there, as the page says it. */
const lastDay = (stripe: AtStripe) => {
  const now = stripe.now();
  return new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + 1, 0)).toLocaleDateString('en-US', { month: 'long', day: 'numeric', timeZone: 'UTC' });
};

/** The subscription as Stripe has it, or nothing. */
const atTheirs = async (stripe: AtStripe) => (await stripe.does('GET', 'subscriptions', 'limit', '10')).data[0];
const cardOf = async (stripe: AtStripe) => (await stripe.does('GET', `payment_methods/${(await atTheirs(stripe)).default_payment_method}`)).card.last4;

test('PAY-AC23, plan.billing.extra: an invoice is a file, and its address at Stripe stands nowhere', async ({ paying }) => {
  const page = await paying();
  await says(page, 'Middle plan and Email, $7,200.00 every month.');
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page)).toContainText('paid');
  const [was, long] = [page.url(), await page.evaluate(() => history.length)];
  const [file] = await Promise.all([page.waitForEvent('download'), rows(page).getByRole('link', { name: /PDF/ }).click()]);
  expect(file.suggestedFilename()).toMatch(/^Invoice-.+\.pdf$/);
  expect(readFileSync(await file.path(), 'latin1')).toMatch(/^%PDF/);
  expect(page.url(), 'the page stays').toBe(was);
  expect(await page.evaluate(() => history.length), 'what the browser remembers').toBe(long);
  expect(await page.content()).not.toContain(new URL(file.url()).pathname);
});

test('PAY-AC24: another card, chosen for the plan and only added', async ({ paying, stripe }) => {
  const page = await paying();
  const [ends, none] = [(last: string) => expect(main(page)).toContainText(`ending in ${last}`), /changed|updated|saved|new card is/i];
  await ends('4242');
  await expect(main(page)).toContainText(/choose.*for the plan.*save/is);

  await button(page, change).click();
  await adds(page, 'the bank asks');
  await leaves(page);
  await heading(page, 'Payment and invoices');
  await ends('4242');
  await expect(main(page)).not.toContainText(none);
  expect(await cardOf(stripe), 'at Stripe it is paid with').toBe('4242');

  await button(page, change).click();
  await picks(page, 'the bank asks');
  await leaves(page);
  await ends('3184');
  expect(await cardOf(stripe), 'at Stripe it is paid with').toBe('3184');

  await button(page, change).click();
  await expect(atStripe(page, 'card')).toBeVisible();
  await page.goBack();
  await heading(page, 'Payment and invoices');
  await ends('3184');
});

for (const javaScriptEnabled of [true, false]) {
  test(`PAY-AC25, plan.billing.cancelled: ${javaScriptEnabled ? 'with' : 'without'} a script, asked, cancelled and kept`, async ({ paying, stripe }) => {
    const page = await paying({ javaScriptEnabled });
    const stops = async () => (await atTheirs(stripe)).cancel_at_period_end;
    const box = javaScriptEnabled ? page.getByRole('dialog') : main(page);
    const no = box.getByRole(javaScriptEnabled ? 'button' : 'link', { name: keep, exact: true });
    await says(page, `You keep the plan and its extras until ${lastDay(stripe)}.`);

    await button(page, cancel).click();
    await expect(box).toContainText('Cancel the plan?');
    await expect(box).toContainText(`until ${lastDay(stripe)}`);
    await expect(box).toContainText('nothing is deleted');
    const named = [/emails? stop/i, /agents stop/i, /\bTwenty stops/, /freebie stops/i, /Formward name shows again/];
    for (const one of named) await expect(box, 'ACT-R23: what stops is named').toContainText(one);
    if (javaScriptEnabled) { // what a screen reader says as the box opens
      const told = await box.evaluate((el) => ['aria-labelledby', 'aria-describedby'].flatMap((by) => (el.getAttribute(by) ?? '').split(/\s+/).filter(Boolean))
        .map((id) => document.getElementById(id)?.textContent ?? `nothing has the id ${id}`).join(' '));
      for (const one of [/Cancel the plan\?/, /nothing is deleted/, ...named]) expect.soft(told, 'ACT-R23: the box is announced with what stops').toMatch(one);
      expect(told).not.toContain('nothing has the id');
    }
    await expect(box.getByRole('button', { name: 'Cancel', exact: true }), 'beside "Cancel the plan" nobody knows what it does').toHaveCount(0);
    expect(await stops(), 'before a yes').toBe(false);
    await no.click();
    await heading(page, 'Payment and invoices');
    await expect(button(page, cancel)).toBeVisible();
    expect(await stops(), 'after a no').toBe(false);

    await button(page, cancel).click();
    await box.getByRole('button', { name: cancel, exact: true }).click();
    await says(page, `Your plan ends on ${lastDay(stripe)}.`);
    await expect(button(page, cancel)).toHaveCount(0);
    expect(await stops(), 'after a yes').toBe(true);

    await button(page, keep).click();
    await expect(button(page, cancel)).toBeVisible();
    await expect(main(page)).not.toContainText('Your plan ends on');
    expect(await stops(), 'kept').toBe(false);
  });
}

test('PAY-AC25: two owners, and what each page that was open says when its button is pressed', async ({ paying, opens, stripe }) => {
  const [one, other] = [await paying(), await opens(undefined, mia)];
  const cancels = async (page: Page) => {
    await button(page, cancel).click();
    await page.getByRole('dialog').getByRole('button', { name: cancel, exact: true }).click();
  };
  await cancels(one);
  await says(one, 'Your plan ends on');
  await cancels(other);
  await says(other, 'Your plan ends on');
  await button(one, keep).click();
  await expect(button(one, cancel)).toBeVisible();
  await button(other, keep).click();
  await expect(button(other, cancel)).toBeVisible();
  expect((await atTheirs(stripe)).cancel_at_period_end).toBe(false);
});

test('PAY-AC25: at 320 px, by the keyboard alone', async ({ paying, stripe }) => {
  const page = await paying({ viewport: { width: 320, height: 640 } });
  const fits = async () => expect(await page.evaluate(() => document.documentElement.scrollWidth), 'nothing is scrolled sideways').toBeLessThanOrEqual(320);
  await fits();
  await tabInto(page, button(page, cancel));
  await expect(button(page, cancel), 'the window follows the focus').toBeInViewport({ ratio: 1 });
  await page.keyboard.press('Enter');
  await expect(page.getByRole('dialog').getByRole('button', { name: keep, exact: true }), 'Enter alone cancels nothing').toBeFocused();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toBeHidden();
  await expect(button(page, cancel)).toBeFocused();
  expect((await focused(page)).shown, 'the ring is there').toBe(true);
  await page.keyboard.press('Enter');
  await tabInto(page, page.getByRole('dialog').getByRole('button', { name: cancel, exact: true }));
  await page.keyboard.press('Enter');
  await says(page, 'Your plan ends on');
  await fits();
  await tabInto(page, button(page, keep));
  await page.keyboard.press('Enter');
  await expect(button(page, cancel)).toBeVisible();
  expect((await atTheirs(stripe)).cancel_at_period_end).toBe(false);
});

test('PAY-R4, plan.billing.free: whoever never paid', async ({ opens }) => {
  const page = await opens('/admin/plan');
  await main(page).getByRole('link', { name: 'Payment and invoices' }).click();
  await heading(page, 'Payment and invoices');
  await says(page, 'Nothing to pay');
  await expect(main(page).getByRole('button')).toHaveCount(0);
  await main(page).getByRole('link', { name: 'See plans' }).click();
  await heading(page, 'Choose a plan');
});

test('PAY-AC12: no page of payment has a field to type in', async ({ paying }) => {
  const page = await paying();
  await expect(main(page).locator('input:not([type=hidden]), textarea, select, iframe')).toHaveCount(0);
});

/** A bigger plan that the bank wants confirmed: the page is left at the bank. */
const asksTheBank = async (page: Page, hosted: Hosted) => {
  await button(page, change).click();
  await picks(page, 'the bank asks');
  await leaves(page);
  await page.goto(hosted.at('Acme', '/admin/plan/choose'));
  await main(page).getByRole('link', { name: 'Upgrade' }).first().click();
  await button(page, /^Upgrade and pay /).click();
  await expect(atStripe(page, 'invoice')).toBeVisible();
};

test('PAY-AC29: all of the running month is paid back, and the page says that the plan is over', async ({ paying, stripe }) => {
  const page = await paying();
  const [one] = (await stripe.does('GET', 'invoices', 'limit', '10')).data;
  const [through] = (await stripe.does('GET', 'invoice_payments', 'invoice', one.id)).data;
  await stripe.does('POST', 'refunds', 'payment_intent', through.payment.payment_intent);
  await asksStripe(page);
  await says(page, 'Acme is on the Start plan.');
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page)).toContainText('paid back');
  await expect(main(page).getByRole('link', { name: 'See plans' })).toBeVisible();
  for (const gone of [cancel, keep, change]) await expect(button(page, gone)).toHaveCount(0);
  expect(await atTheirs(stripe), 'nothing goes on at Stripe').toBeUndefined();
});

for (const [where, path] of Object.entries({ plan: '/admin/plan', payment: '/admin/plan/payment' })) {
  test(`PAY-AC13, design E33: the page of the ${where} shows by itself that the bank was answered in another tab, and takes nobody out of what they are at`, async ({ paying, stripe, hosted }) => {
    const page = await paying();
    await asksTheBank(page, hosted);
    const theirs = page.url();

    // The page stays open for two minutes by its own clock, which nobody waits for.
    await page.clock.install();
    await page.goto(hosted.at('Acme', path));
    await says(page, 'Your bank wants you to confirm the payment.');
    const confirms = button(page, 'Confirm the payment');
    await confirms.focus();
    for (let n = 0; n < 8; n++) await page.clock.runFor(15_000);
    await expect(confirms, 'whoever is at a button by the keyboard stays there while nothing has changed').toBeFocused();
    if (where === 'payment') {
      await button(page, cancel).click();
      for (let n = 0; n < 8; n++) await page.clock.runFor(15_000);
      await expect(page.getByRole('dialog'), 'a question that is open stays').toBeVisible();
      await page.getByRole('dialog').getByRole('button', { name: keep, exact: true }).click();
      await expect(page.getByRole('dialog')).toHaveCount(0);
    }

    const tab = await page.context().newPage();
    await tab.goto(theirs);
    await pays(tab, 'is charged', 'invoice');
    await expect(tab.locator('main')).toContainText('was paid');
    await stripe.tells(hosted);
    await expect.poll(async () => {
      await page.clock.runFor(5_000);
      return main(page).innerText();
    }, { message: 'the page shows it, and nobody pressed anything', timeout: 45_000 }).toContain('Large');
    await expect(confirms).toHaveCount(0);
  });
}

test('PAY-AC13: a page that waits asks again where there is no answer, and is loaded anew where it is refused', async ({ paying, hosted, allowStatus }) => {
  for (const status of [403, 404]) allowStatus(status);
  const page = await paying();
  await asksTheBank(page, hosted);
  await page.clock.install();
  const plan = hosted.at('Acme', '/admin/plan');
  for (const refused of [403, 404]) {
    await page.goto(plan);
    await says(page, 'Your bank wants you to confirm the payment.');
    // What the page asks by itself is answered here: not at all, then by a server in trouble, then by a refusal.
    await page.evaluate((status) => {
      const w = window as unknown as { asked: number };
      w.asked = 0;
      window.fetch = async () => {
        w.asked++;
        if (w.asked === 1) throw new TypeError('no answer');
        return new Response('', { status: w.asked < 4 ? 500 : status });
      };
    }, refused);
    await page.route(plan, (route) => route.fulfill({ status: refused, contentType: 'text/html', body: `<main>Refused with ${refused}</main>` }));
    // Once every five seconds, however long the answer is trouble: an organization's pages ask Stripe only so often.
    await page.clock.runFor(14_000);
    const asked = await page.evaluate(() => (window as unknown as { asked: number }).asked);
    expect([1, 2], `it asked ${asked} times in 14 seconds`).toContain(asked);
    // It goes on asking and the page stays, until it is refused: then whoever waits reads what is so.
    await expect.poll(async () => {
      await page.clock.runFor(5_000);
      return page.locator('main').innerText().catch(() => '');
    }).toBe(`Refused with ${refused}`);
    await page.unroute(plan);
  }
});

test('PAY-R16, phase 3 end P2: whoever loads the page too often reads it as with Stripe away, and has the real one by itself', async ({ paying, hosted }) => {
  const page = await paying();
  const [at, missing] = [hosted.at('Acme', '/admin/plan/payment'), "Your invoices can't be shown now."];
  await expect(rows(page)).toHaveCount(1);
  // One more load is allowed each second, and this computer may take longer than that to open the page: then once more.
  await expect(async () => {
    const often = await Promise.all(Array.from({ length: 60 }, () => page.request.get(at)));
    expect(new Set(often.map((one) => one.status())), 'each of them is answered').toEqual(new Set([200]));
    await page.goto(at);
    await expect(main(page)).toContainText(missing, { timeout: 1_000 });
  }).toPass({ timeout: 10_000 });
  await heading(page, 'Payment and invoices');
  await expect(rows(page), 'the page has its invoices again, and nobody pressed anything').toHaveCount(1, { timeout: 12_000 });
  await expect(main(page)).not.toContainText(missing);
});

test('GRD-R11: every address and every sentence of payment and invoices is come to', async ({ paying, opens, hosted, stripe, allowStatus }) => {
  test.slow();
  for (const status of [502, 503]) allowStatus(status);
  const page = await opens();
  const asked = navigations(page.context());
  let seen = await wordsOn(page);
  const look = async (which = page) => void (seen += await wordsOn(which));
  const payment = hosted.at('Acme', '/admin/plan/payment');
  const own = await paying();
  const sent = navigations(own.context());
  await look(own);

  // Another owner reads where the receipts go, and has them sent to her.
  const hers = await opens(undefined, mia);
  const herWay = navigations(hers.context());
  await look(hers);
  await button(hers, toMe).click();
  await expect(main(hers)).toContainText(mia);
  await expect(button(hers, toMe)).toHaveCount(0);
  await look(hers);

  // A smaller plan is noted for the 1st, and taken back.
  await own.goto(hosted.at('Acme', '/admin/plan/choose'));
  await main(own).getByRole('link', { name: 'Go down' }).first().click();
  await button(own, /^Go down on /).click();
  await expect(button(own, 'Keep my plan')).toBeVisible();
  await own.goto(payment);
  await says(own, /from [A-Z][a-z]+ 1, \$/);
  await look(own);
  await button(own, cancel).click();
  await expect(own.getByRole('dialog')).toContainText(/The change to the .* plan is dropped\./);
  seen += await own.getByRole('dialog').innerText();
  await own.getByRole('dialog').getByRole('button', { name: keep, exact: true }).click();
  await expect(own.getByRole('dialog')).toHaveCount(0);
  await own.goto(hosted.at('Acme', '/admin/plan'));
  await button(own, 'Keep my plan').click();
  await expect(button(own, 'Keep my plan')).toHaveCount(0);
  await own.goto(payment);

  // What became of each invoice: a part comes back, one that the bank refused, and one that was closed. All of it comes back
  // below, once its month is over: all of the running one would end the plan.
  const paid = async () => (await stripe.does('GET', 'invoices', 'limit', '10')).data;
  const [one] = await paid();
  const [through] = (await stripe.does('GET', 'invoice_payments', 'invoice', one.id)).data;
  await stripe.does('POST', 'refunds', 'payment_intent', through.payment.payment_intent, 'amount', '300');
  await own.reload();
  await says(own, 'partly paid back');
  await look(own);
  await button(own, change).click();
  await picks(own, 'the bank asks');
  await leaves(own);
  await look(own);
  const is = await atTheirs(stripe);
  await own.goto(hosted.at('Acme', '/admin/plan/choose'));
  await main(own).getByRole('link', { name: 'Upgrade' }).first().click();
  await button(own, /^Upgrade and pay /).click();
  await expect(atStripe(own, 'invoice')).toBeVisible();
  await own.goto(payment);
  await says(own, 'not paid');
  await says(own, 'Your bank wants you to confirm the payment.');
  await look(own);
  await stripe.does('POST', `invoices/${(await paid()).find((i: { status: string }) => i.status === 'open').id}/void`);
  await own.reload();
  await says(own, 'closed');
  await look(own);

  // Stripe is away, for each button and for a file.
  const [file] = await rows(own).getByRole('link', { name: /PDF/ }).all();
  const address = (await file!.getAttribute('href'))!;
  await Promise.all([own.waitForEvent('download'), file!.click()]);
  await stripe.breaks('* *', 'away');
  await own.goto(address);
  await look(own);
  await button(own, change).click();
  await says(own, 'does not open right now');
  await look(own);
  await button(own, cancel).click();
  seen += await own.getByRole('dialog').innerText();
  await own.getByRole('dialog').getByRole('button', { name: cancel, exact: true }).click();
  await says(own, 'right now');
  await look(own);
  await stripe.mends('* *');

  // What was pressed meanwhile is written down, and shows.
  await own.goto(payment);
  await button(own, keep).click();
  await expect(button(own, cancel)).toBeVisible();
  await button(own, cancel).click();
  await own.getByRole('dialog').getByRole('button', { name: cancel, exact: true }).click();
  await says(own, 'Your plan ends on');
  await look(own);
  // In the first hours of a month Stripe hasn't taken it yet, and an end holds at once.
  await button(own, keep).click();
  await expect(button(own, cancel)).toBeVisible();
  const [year, month] = [stripe.now().getUTCFullYear(), stripe.now().getUTCMonth()];
  await stripe.turnsTo(new Date(Date.UTC(year, month + 1, 1, 3)));
  await own.reload();
  await look(own);
  await button(own, cancel).click();
  seen += await own.getByRole('dialog').innerText();
  await expect(own.getByRole('dialog'), 'nothing is left to be kept until a day').not.toContainText('until');
  await own.getByRole('dialog').getByRole('button', { name: keep, exact: true }).click();
  await stripe.turnsTo(new Date(Date.UTC(year, month + 1, 12, 12)));
  await stripe.tells(hosted);
  await expect.poll(async () => {
    await own.goto(payment);
    return main(own).getByText('Open', { exact: true }).count();
  }, 'the bank was never answered, so the month is open').toBe(1);
  await stripe.does('POST', 'refunds', 'payment_intent', through.payment.payment_intent);
  await own.reload();
  await expect(main(own)).not.toContainText('partly');
  await expect(rows(own).filter({ hasText: 'paid back' })).toHaveCount(1);
  await look(own);
  await button(own, cancel).click();
  await own.getByRole('dialog').getByRole('button', { name: cancel, exact: true }).click();
  await says(own, `Your plan ends on ${lastDay(stripe)}.`);
  await look(own);
  await own.goto(hosted.at('Acme', '/admin/plan'));
  await look(own);
  // It is ended there while a page is still open with the way back. Whoever comes back from Stripe sees it at once.
  await own.goto(payment);
  await expect(button(own, keep)).toBeVisible();
  await page.reload();
  await button(page, change).click();
  await expect(atStripe(page, 'card')).toBeVisible();
  await stripe.does('DELETE', `subscriptions/${is.id}`);
  await leaves(page);
  await says(page, 'is on the Start plan');
  await look();
  await button(own, keep).click();
  await says(own, 'has ended');
  await look(own);

  const of = (method: string) => [...asked, ...sent, ...herWay].filter((a) => a.method === method).map((a) => a.path);
  expect(notAsked(ofBilling.pages, of('GET')), 'pages that nobody opened').toEqual([]);
  expect(notAsked(ofBilling.posts, of('POST')), 'forms that nobody sent').toEqual([]);
  const words = [
    ...ofBilling.templates.map((file) => [`templates/${file}`, wordsOf(file)] as const),
    ...Object.entries(ofBilling.partsOf).map(([file, { says }]) => [`templates/${file}`, says] as const),
    ['internal/hosted', wordsOfTheService(ofBilling.sentences)] as const,
  ];
  for (const [file, all] of words) {
    expect.soft(all.length, `the words of ${file}`).toBeGreaterThan(0);
    expect.soft(all.filter((one) => !seen.includes(one) && !(one in unseen)), `words of ${file} that were not seen`).toEqual([]);
  }
});

/** Sentences that no browser comes to, each with why and with the Go test that asks for it. */
const unseen: Record<string, string> = {
  'No invoices yet': 'the first payment has an invoice (PAY-D16): TestThreeKindsOfNothing',
};
