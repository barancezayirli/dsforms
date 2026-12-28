import type { BrowserContextOptions, Locator, Page } from '@playwright/test';
import { navigations, notAsked, ofFailing, test as ofTheService, expect, type Holds } from './support/hosted.ts';
import { pixels } from './support/drawn.ts';
import { button, heading, main, notices, says } from './support/parts.ts';
import { wordsOf, wordsOfTheService, wordsOn } from './support/program.ts';
import { focused, tabInto } from './support/read.ts';
import { asksStripe, failsThere, isDisputedThere } from './support/service-pages.ts';
import { atStripe, leaves, pays, picks, saysToTheBank, sold, type AtStripe } from './support/stripe.ts';

// A payment that failed, in a browser (T27 of phase 3; planning/design/batch-2 and batch-8, plan.failed.notice, .pay and
// .fixed): from the notice to Stripe's page of the card and back to "Payment received", with and without a script and by the
// keyboard. Each day, who may do it, two at once and a Stripe that is away is tested in hosted_failed_test.go and
// internal/hosted. How each state looks is every-service-page.spec.ts.

const [ada, mia] = ['ada@example.com', 'mia@example.com'];
const holds: Holds = {
  organizations: [
    { name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: mia, role: 'owner' }], forms: [{ id: 'acme-1', name: 'Quotes' }] },
    { name: 'Boxworks', members: [{ email: mia, role: 'owner' }, { email: ada, role: 'admin' }] },
  ],
};
const [other, same] = ['Pay with another card', 'Try this card again'];
const refusedAgain = 'The bank said no again. Nothing was charged.';
const received = 'Payment received. Thank you, nothing else to do.';

const test = ofTheService.extend<{ opens(path?: string, email?: string, options?: BrowserContextOptions): Promise<Page>; failing(options?: BrowserContextOptions, how?: Parameters<typeof failsThere>[1]): Promise<Page> }>({
  sells: sold,
  holds,
  opens: async ({ browserOf, hosted }, use) => use(async (path = '/admin/forms', email = ada, options) => {
    const page = await (await browserOf(email, options)).newPage();
    await page.goto(hosted.at('Acme', path));
    return page;
  }),
  /** The page that puts it right, for whoever paid for the second plan and the extra, and whose next month failed. */
  failing: async ({ opens, hosted, stripe }, use) => use(async (options, how) => {
    const page = await opens('/admin/plan/choose', ada, options);
    await main(page).getByRole('link', { name: 'Upgrade' }).first().click();
    for (const one of await main(page).getByRole('checkbox').all()) await one.check();
    await button(page, 'Go on to payment').click();
    await pays(page);
    await says(page, 'Acme is on the Middle plan now.');
    await page.goto(hosted.at('Acme', '/admin/plan/payment'));
    await failsThere({ page, stripe }, how);
    return page;
  }),
});

const day = (n: number, stripe: AtStripe) => new Date(Date.UTC(stripe.now().getUTCFullYear(), stripe.now().getUTCMonth(), n)).toLocaleDateString('en-US', { month: 'long', day: 'numeric', timeZone: 'UTC' });
const ofIt = (page: Page) => notices(page).filter({ hasText: 'did not go through' });
/** The ends of the cards that were asked for money, the last one first. */
const asked = async (stripe: AtStripe) => (await stripe.does('GET', 'charges', 'limit', '20')).data.map((one: { paid: boolean; payment_method_details: { card?: { last4: string } } }) => `${one.payment_method_details.card?.last4}${one.paid ? '' : ' no'}`);

for (const javaScriptEnabled of [true, false]) {
  test(`PAY-AC26, PAY-AC28, plan.failed.pay: ${javaScriptEnabled ? 'with' : 'without'} a script, from the notice to another card and to "Payment received"`, async ({ failing, opens, hosted, stripe }) => {
    const page = await failing({ javaScriptEnabled });
    await page.goto(hosted.at('Acme', '/admin/forms'));
    await expect(ofIt(page)).toHaveCount(1);
    await expect(ofIt(page)).toContainText(`The payment of ${day(1, stripe)} did not go through. Fix it before ${day(15, stripe)}.`);
    const hers = await opens('/admin/forms', mia);
    await expect(ofIt(hers)).toBeVisible();
    await page.goto(hosted.at('Boxworks', '/admin/forms'));
    await expect(ofIt(page)).toHaveCount(0);

    await page.goto(hosted.at('Acme', '/admin/forms'));
    await ofIt(page).getByRole('link', { name: 'Fix payment' }).click();
    await heading(page, 'Fix your payment');
    await expect(ofIt(page), 'the page says it all itself').toHaveCount(0);
    await says(page, `The bank said no to Visa ending in 0341 on ${day(1, stripe)}.`);

    await button(page, same).click();
    await heading(page, 'Fix your payment');
    await says(page, 'The bank said no to Visa ending in 0341');
    await expect(notices(page).filter({ hasText: refusedAgain }), 'Q1: the press is answered').toHaveCount(1);
    expect(await asked(stripe)).toEqual(['0341 no', '0341 no', '4242']);
    await page.reload();
    await heading(page, 'Fix your payment');
    await expect(notices(page), 'Q1: it is said once').toHaveCount(0);

    await button(page, other).click();
    await expect(atStripe(page, 'card')).toBeVisible();
    await page.goBack();
    await button(page, other).click();
    await picks(page, 'is charged');
    await leaves(page);
    await heading(page, 'Payment and invoices');
    await expect(notices(page).filter({ hasText: received })).toHaveCount(1);
    await page.reload();
    await expect(notices(page).filter({ hasText: received }), 'it is said once').toHaveCount(0);
    await page.goto(hosted.at('Acme', '/admin/forms'));
    await expect(ofIt(page)).toHaveCount(0);
    await hers.reload();
    await expect(ofIt(hers)).toHaveCount(0);
    expect(await asked(stripe)).toEqual(['4242', '0341 no', '0341 no', '4242']);
  });
}

test('design E33: what the bank wants confirmed is confirmed at Stripe', async ({ failing, hosted }) => {
  const page = await failing({}, 'the bank asks');
  await expect(button(page, same)).toHaveCount(0);
  await main(page).getByRole('button', { name: /confirm/i }).click();
  await expect(atStripe(page, 'invoice')).toBeVisible();
  await pays(page, 'the bank asks');
  await saysToTheBank(page, true);
  await expect(page.getByRole('button', { name: 'Yes, it is me' })).toHaveCount(0);
  await page.goto(hosted.at('Acme', '/admin/plan/payment'));
  await asksStripe(page);
  await expect(notices(page)).toHaveCount(0);
});

test('PAY-AC28: at 320 px, by the keyboard alone', async ({ failing, hosted }) => {
  const page = await failing({ viewport: { width: 320, height: 640 } });
  const fits = async () => expect(await page.evaluate(() => document.documentElement.scrollWidth), 'nothing is scrolled sideways').toBeLessThanOrEqual(320);
  await page.goto(hosted.at('Acme', '/admin/forms'));
  await fits();
  const link = ofIt(page).getByRole('link', { name: 'Fix payment' });
  await tabInto(page, link);
  await expect(link).toBeInViewport({ ratio: 1 });
  expect((await focused(page)).shown, 'the ring is there').toBe(true);
  await page.keyboard.press('Enter');
  await heading(page, 'Fix your payment');
  await fits();
  await tabInto(page, button(page, same));
  await page.keyboard.press('Enter');
  await heading(page, 'Fix your payment');
  await tabInto(page, button(page, other));
  await expect(button(page, other), 'the window follows the focus').toBeInViewport({ ratio: 1 });
  await page.keyboard.press('Enter');
  await expect(atStripe(page, 'card')).toBeVisible();
});

for (const width of [1280, 390]) {
  test(`T27 G3: at ${width} px the buttons stand as far under what is above them as on the page of paying`, async ({ failing, hosted, opens }) => {
    const under = (one: Locator) => one.evaluate((el) => {
      const row = el.closest('.cluster')!;
      return Math.round(row.getBoundingClientRect().top - row.previousElementSibling!.getBoundingClientRect().bottom);
    });
    const options = { viewport: { width, height: 900 } };
    const paying = await opens('/admin/plan/choose', ada, options);
    await main(paying).getByRole('link', { name: 'Upgrade' }).first().click();
    const there = await under(button(paying, 'Go on to payment'));
    expect(there, 'there is a gap on the page of paying').toBeGreaterThan(0);
    const page = await failing(options);
    await page.goto(hosted.at('Acme', '/admin/plan/fix'));
    expect(await under(button(page, other))).toBe(there);
  });
}

for (const [colorScheme, dot] of [['light', [0x2f, 0x9b, 0xe0]], ['dark', [0x56, 0xb0, 0xea]]] as const) {
  for (const width of [1280, 320]) {
    test(`plan.failed.pay, Q2: ${colorScheme}, at ${width} px, what happens next is a list with a dot before each day`, async ({ failing, stripe }) => {
      const page = await failing({ colorScheme, viewport: { width, height: 1400 } });
      const days = main(page).getByRole('list').filter({ hasText: 'We try again' });
      await expect(days, 'it is one list').toHaveCount(1);
      expect(await days.evaluate((el) => el.tagName), 'its order counts').toBe('OL');
      await expect(days.getByRole('listitem').locator('strong')).toHaveText([day(1, stripe), day(8, stripe), day(15, stripe)]);

      // As drawn: 9 px round, 6 px under the top of its entry, and the words 22 px from its side.
      const entries = await days.getByRole('listitem').evaluateAll((all) => all.map((li) => {
        const words = document.createRange();
        words.selectNodeContents(li);
        const { left, top } = li.getBoundingClientRect();
        return { x: Math.round(left), y: Math.round(top), words: Math.round(Math.min(...[...words.getClientRects()].map((one) => one.left)) - left) };
      }));
      expect(entries.map((one) => one.words)).toEqual([22, 22, 22]);
      const seen = await pixels(page, entries.map(({ x, y }) => ({ x, y, width: 20, height: 21 })));
      for (const [i, square] of seen.entries()) {
        const marked = square.flatMap((c, at) => (c.every((v, n) => Math.abs(v - dot[n]!) <= 6) ? [[at % 20, Math.floor(at / 20)] as const] : []));
        const [xs, ys] = [marked.map(([x]) => x), marked.map(([, y]) => y)];
        expect.soft(marked.length, `the dot of day ${i + 1} is there, and round: 64 px of a circle of 9, 81 of a square`).toBeGreaterThan(35);
        expect.soft(marked.length, `the dot of day ${i + 1} is round`).toBeLessThan(75);
        for (const [is, drawn] of [[Math.min(...xs), 0], [Math.max(...xs), 8], [Math.min(...ys), 6], [Math.max(...ys), 14]] as const) expect.soft(Math.abs(is - drawn), `the dot of day ${i + 1}: a side at ${is}, drawn at ${drawn}`).toBeLessThanOrEqual(1);
      }
    });
  }
}

test('GRD-R11: every address and every sentence of a payment that failed is come to', async ({ failing, opens, hosted, stripe, allowStatus }) => {
  test.slow();
  for (const status of [502, 503]) allowStatus(status);
  const page = await failing();
  const sent = navigations(page.context());
  let seen = '';
  const look = async () => void (seen += await wordsOn(page));
  const fix = hosted.at('Acme', '/admin/plan/fix');
  await page.goto(fix);
  await look();
  await page.goto(hosted.at('Acme', '/admin/forms'));
  await look();
  await page.goto(fix);
  await button(page, same).click();
  await says(page, refusedAgain);
  await look();
  await stripe.breaks('* *', 'away');
  for (const one of [other, same]) {
    await button(page, one).click();
    await says(page, 'right now');
    await look();
  }
  await stripe.mends('* *');

  // The bank wants to be asked, and then to be paid back.
  const turns = async (how: Parameters<typeof picks>[1]) => {
    await page.goto(hosted.at('Acme', '/admin/plan/payment'));
    await failsThere({ page, stripe }, how);
    await look();
    await page.goto(hosted.at('Acme', '/admin/forms'));
    await look();
    await page.goto(fix);
  };
  const pay = async () => {
    await button(page, other).click();
    await picks(page, 'is charged');
    await leaves(page);
    await says(page, received);
    await look();
  };
  await pay();
  await turns('the bank asks');
  await main(page).getByRole('button', { name: /confirm/i }).click();
  await expect(atStripe(page, 'invoice')).toBeVisible();
  // Back without confirming: the bank has refused no card yet, so the first that it refuses is said without "again".
  await page.goto(fix);
  await button(page, other).click();
  await picks(page, 'is refused');
  await leaves(page);
  await says(page, 'The bank said no. Nothing was charged.');
  await look();
  await pay();
  await page.goto(hosted.at('Acme', '/admin/plan/payment'));
  await asksStripe(page);
  await page.goto(fix); // with nothing to be put right it leads on
  await heading(page, 'Payment and invoices');
  // Without a card there is only the way to another one.
  await turns('is refused');
  await stripe.removesTheCard();
  await page.goto(hosted.at('Acme', '/admin/plan/payment'));
  await asksStripe(page);
  await page.goto(fix);
  await look();
  await pay();
  await turns('is disputed');
  const [dispute] = (await stripe.does('GET', 'disputes')).data;
  await stripe.does('POST', `disputes/${dispute.id}`, 'evidence[uncategorized_text]', 'winning_evidence');
  await page.goto(hosted.at('Acme', '/admin/plan/payment'));
  await asksStripe(page);
  // Of a change alone it is said what goes: a bigger plan, and an extra beside the plan of another organization.
  const hers = await opens('/admin/plan/choose', mia);
  await hers.goto(hosted.at('Boxworks', '/admin/plan/choose'));
  await main(hers).getByRole('link', { name: 'Upgrade' }).first().click();
  await button(hers, 'Go on to payment').click();
  await pays(hers);
  await says(hers, 'Boxworks is on the Middle plan now.');
  for (const [on, name, change] of [[page, 'Acme', 'a bigger plan'], [hers, 'Boxworks', 'an extra']] as const) {
    await on.goto(hosted.at(name, '/admin/plan/payment'));
    await isDisputedThere({ page: on, stripe }, change);
    seen += await wordsOn(on);
    await on.goto(hosted.at(name, '/admin/forms'));
    seen += await wordsOn(on);
  }
  const [last] = (await stripe.does('GET', 'disputes', 'limit', '10')).data.slice(1); // the one of Acme
  await stripe.does('POST', `disputes/${last.id}`, 'evidence[uncategorized_text]', 'winning_evidence');
  await page.goto(hosted.at('Acme', '/admin/plan/payment'));
  await asksStripe(page);
  // A button of a page that is open since before the two weeks were over.
  await turns('is refused');
  await stripe.turnsTo(new Date(stripe.now().getTime() + 14 * 24 * 3600_000));
  await button(page, same).click();
  await says(page, 'Your plan has ended.');
  await look();

  expect(notAsked(ofFailing.pages, sent.filter((one) => one.method === 'GET').map((one) => one.path)), 'addresses that nobody came to').toEqual([]);
  expect(notAsked(ofFailing.posts, sent.filter((one) => one.method === 'POST').map((one) => one.path)), 'forms that nobody sent').toEqual([]);
  const wanted = [...ofFailing.templates.flatMap((file) => wordsOf(file)), ...wordsOfTheService(ofFailing.sentences)];
  expect(wanted.length, 'the search finds them').toBeGreaterThan(8);
  expect(wanted.filter((one) => !seen.includes(one)), 'words that no page here showed').toEqual([]);
});
