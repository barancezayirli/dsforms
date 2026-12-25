import type { BrowserContextOptions, Page } from '@playwright/test';
import { expect, navigations, notAsked, ofPaying, test as ofTheService, type Holds } from './support/hosted.ts';
import { button, heading, main, notices, says } from './support/parts.ts';
import { wordsOf, wordsOfTheService, wordsOn } from './support/program.ts';
import { atStripe, leaves, pays, saysToTheBank, sold, sums } from './support/stripe.ts';

// Choosing a plan and paying for it in a browser (T22 of phase 3; planning/design/batch-8 and batch-2, plan.choose.three,
// plan.pay.first, .waits, .nothing, .closed, plan.choose.done). What each sum is, two at once, a Stripe that is away and who
// may do it is tested in hosted_pay_test.go and beside it. How each state looks is every-service-page.spec.ts. It is
// noon on a 12th here (support/clock.ts); a sum is held against the one on the next page, never a number. Prices are made up.

const [ada, mia] = ['ada@example.com', 'mia@example.com'];
const holds: Holds = {
  organizations: [
    { name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: mia, role: 'owner' }], forms: [{ id: 'acme-1', name: 'Quotes' }] },
    { name: 'Boxworks', members: [{ email: mia, role: 'owner' }, { email: ada, role: 'admin' }] },
  ],
};
const test = ofTheService.extend<{ opens(path?: string, email?: string, options?: BrowserContextOptions): Promise<Page> }>({
  sells: sold,
  holds,
  opens: async ({ browserOf, hosted }, use) => use(async (path = '/admin/plan', email = ada, options) => {
    const page = await (await browserOf(email, options)).newPage();
    await page.goto(hosted.at('Acme', path));
    return page;
  }),
});

const [toPay, waits] = ['Go on to payment', 'Your payment is being confirmed.'];

/** The box for the extra, whose label says what it costs too. */
const extra = (page: Page) => main(page).getByRole('checkbox', { name: /^Email, 5,000 a month/ });

/** The card of a plan on the page of the plans. */
const card = (page: Page, name: string) => main(page).locator('[data-plan]').filter({ has: page.getByRole('heading', { name, exact: true }) });

/** From the page of the plan to the one before the payment. */
async function chooses(page: Page, name = 'Middle') {
  await main(page).getByRole('link', { name: 'See plans' }).click();
  await heading(page, 'Choose a plan');
  await card(page, name).getByRole('link', { name: 'Upgrade' }).click();
  await heading(page, `Upgrade to the ${name} plan`);
}

/** What stands beside "Today", in cents. */
async function today(page: Page): Promise<number> {
  const words = await main(page).locator('.field-key', { hasText: /^\s*Today\s*$/ }).locator('xpath=following-sibling::*[1]').innerText();
  return cents(words);
}
const cents = (words: string) => Math.round(Number.parseFloat(words.match(/\$([\d,]+(?:\.\d\d)?)/)?.[1]?.replace(/,/g, '') ?? 'NaN') * 100);

for (const javaScriptEnabled of [true, false]) {
  const how = javaScriptEnabled ? 'with a script' : 'without a script';

  test(`PAY-AC7, PAY-R5: ${how}, from the plan to the payment page and back, with an extra ticked`, async ({ opens }) => {
    const page = await opens(undefined, ada, { javaScriptEnabled });
    await chooses(page);
    await extra(page).check();
    const words = await main(page).locator('label', { hasText: 'Email, 5,000 a month' }).innerText();
    const [plan, mail] = [await today(page), cents(words.slice(words.lastIndexOf('$')))];
    await button(page, toPay).click();
    await expect(atStripe(page)).toBeVisible();
    const asked = await sums(page);
    // The days left get fewer while somebody reads, and never more.
    expect(asked.now, 'today, on the payment page').toBeLessThanOrEqual(plan + mail);
    expect(asked.now).toBeGreaterThan((plan + mail) * 0.9 - 100);
    expect(asked.monthly, 'each month').toBe(480_000 + 240_000);
    await pays(page);
    await says(page, 'Acme is on the Middle plan now.');
    await says(page, '5,000 emails a month');
    await page.reload();
    await expect(main(page).getByRole('link', { name: 'Change plan' })).toBeVisible();
  });

  test(`PAY-AC8, plan.pay.waits: ${how}, back before Stripe's word`, async ({ opens, stripe }) => {
    const page = await opens(undefined, ada, { javaScriptEnabled });
    await chooses(page);
    await button(page, toPay).click();
    await expect(atStripe(page)).toBeVisible();
    await stripe.breaks('GET *', 'fails');
    await pays(page);
    await says(page, waits);
    await says(page, 'Acme is on the Start plan.');
    await expect(page.locator('body')).not.toContainText(/failed|nothing was paid|went wrong/i);
    await stripe.mends('GET *');
    if (javaScriptEnabled) {
      // By itself, and nobody presses anything. What is said once is said to them too (plan.choose.done).
      await expect(main(page)).toContainText('is on the Middle plan now.', { timeout: 45_000 });
    } else {
      // Read as it is there, however long that takes: the page after the one that says it says it no more.
      await expect(async () => {
        await page.reload();
        expect(await main(page).innerText()).toContain('is on the Middle plan now.');
      }).toPass({ timeout: 45_000 });
    }
    await expect(main(page)).not.toContainText(waits);
  });
}

test('PAY-AC7: a card that is refused, a bank that is told no, and then yes', async ({ opens, stripe, allowStatus }) => {
  allowStatus(402); // Stripe's page, of a card that was refused
  const page = await opens();
  await chooses(page);
  await button(page, toPay).click();
  await pays(page, 'is refused');
  await expect(page.getByRole('alert')).toContainText('refused');
  await pays(page, 'the bank asks');
  await saysToTheBank(page, false);
  await expect(page.getByRole('alert')).toContainText('refused');
  await pays(page, 'the bank asks');
  await saysToTheBank(page, true);
  await says(page, 'Acme is on the Middle plan now.');
  expect((await stripe.does('GET', 'subscriptions', 'limit', '10')).data).toHaveLength(1);
});

test('PAY-AC9, plan.pay.nothing: left, by its link and by the back of the browser, and paid after all', async ({ opens }) => {
  const page = await opens();
  await chooses(page);
  await button(page, toPay).click();
  await leaves(page);
  await expect(notices(page)).toHaveText([/^\s*Nothing was paid, and nothing changed\.\s*$/]);
  await heading(page, 'Choose a plan');
  await card(page, 'Middle').getByRole('link', { name: 'Upgrade' }).click();
  await button(page, toPay).click();
  await expect(atStripe(page)).toBeVisible();
  await page.goBack();
  await heading(page, 'Upgrade to the Middle plan');
  await button(page, toPay).click();
  await pays(page);
  await says(page, 'Acme is on the Middle plan now.');
});

test('PAY-AC9: a payment page that has run out leads back, and the same choice opens another', async ({ opens, stripe }) => {
  const page = await opens();
  await chooses(page);
  await button(page, toPay).click();
  await expect(atStripe(page)).toBeVisible();
  const [is] = (await stripe.does('GET', 'checkout/sessions', 'limit', '1')).data;
  await stripe.does('POST', `checkout/sessions/${is.id}/expire`);
  await page.reload();
  await expect(page.getByRole('alert')).toContainText('run out');
  await leaves(page);
  await expect(notices(page)).toContainText(['Nothing was paid']);
  await card(page, 'Middle').getByRole('link', { name: 'Upgrade' }).click();
  await button(page, toPay).click();
  await pays(page);
  await says(page, 'Acme is on the Middle plan now.');
});

test('PAY-AC15: two owners choose at once, and only the page that was opened later can be paid', async ({ opens, stripe }) => {
  const [one, other] = [await opens(), await opens('/admin/plan', mia)];
  await chooses(one, 'Middle');
  await chooses(other, 'Large');
  await button(one, toPay).click();
  await expect(atStripe(one)).toBeVisible();
  await button(other, toPay).click();
  await expect(atStripe(other)).toBeVisible();
  await one.reload();
  await expect(one.getByRole('alert')).toContainText('run out');
  await expect(one.getByRole('button', { name: 'Pay', exact: true })).toHaveCount(0);
  await pays(other);
  await says(other, 'Acme is on the Large plan now.');
  await leaves(one);
  await expect(main(one)).not.toContainText(/nothing was paid/i);
  expect((await stripe.does('GET', 'subscriptions', 'limit', '10')).data).toHaveLength(1);
});

test('PAY-AC15: a button that is pressed twice, fast, is one payment page', async ({ opens, stripe }) => {
  const page = await opens();
  await chooses(page);
  await button(page, toPay).dblclick();
  await pays(page);
  await says(page, 'Acme is on the Middle plan now.');
  expect((await stripe.does('GET', 'checkout/sessions', 'limit', '10')).data).toHaveLength(1);
  expect((await stripe.does('GET', 'customers', 'limit', '10')).data).toHaveLength(1);
});

test('PAY-AC10, plan.pay.closed: Stripe is away, and then it is not', async ({ opens, stripe, allowStatus }) => {
  for (const status of [502, 503]) allowStatus(status);
  const page = await opens();
  await chooses(page);
  await extra(page).check();
  await stripe.breaks('* *', 'away');
  await button(page, toPay).click();
  await expect(notices(page)).toHaveText([/The payment page does not open right now\. Nothing was paid\. Try again in a few minutes\./]);
  await button(page, 'Try again').click();
  await expect(notices(page)).toContainText(['does not open right now']);
  await stripe.mends('* *');
  await button(page, 'Try again').click();
  expect((await sums(page)).monthly, 'with what was ticked').toBe(480_000 + 240_000);
});

test('PAY-AC7: at 320 px, by the keyboard alone, to the payment page', async ({ opens }) => {
  const page = await opens(undefined, ada, { viewport: { width: 320, height: 640 } });
  const reaches = async (name: string | RegExp) => {
    for (let n = 0; n < 60; n++) {
      await page.keyboard.press('Tab');
      if (await page.evaluate(() => (document.activeElement as HTMLInputElement | null)?.labels?.[0]?.textContent ?? document.activeElement?.textContent ?? '').then((is) => (typeof name === 'string' ? is.trim() === name : name.test(is)))) return;
    }
    throw new Error(`Tab never comes to ${name}`);
  };
  const fits = async () => expect(await page.evaluate(() => document.documentElement.scrollWidth), 'nothing is scrolled sideways').toBeLessThanOrEqual(320);
  await fits();
  await reaches('See plans');
  await page.keyboard.press('Enter');
  await heading(page, 'Choose a plan');
  await fits();
  await reaches('Upgrade');
  await page.keyboard.press('Enter');
  await heading(page, 'Upgrade to the Middle plan');
  await fits();
  await reaches(/Email, 5,000 a month/);
  await page.keyboard.press('Space');
  await expect(extra(page)).toBeChecked();
  await reaches(toPay);
  await page.keyboard.press('Enter');
  expect((await sums(page)).monthly).toBe(480_000 + 240_000);
});

test('PAY-AC40: from a limit to the plans at 320 px, by the keyboard alone, and nobody else is led there', async ({ opens, browserOf, hosted }) => {
  const page = await opens('/admin/tokens', ada, { viewport: { width: 320, height: 640 } });
  const way = notices(page).getByRole('link', { name: 'See plans' });
  for (let n = 0; n < 60 && !(await way.evaluate((is) => is === document.activeElement)); n++) await page.keyboard.press('Tab');
  await expect(way, 'Tab comes to it').toBeFocused();
  await expect(main(page)).not.toContainText('Ask us for more');
  expect(await page.evaluate(() => document.documentElement.scrollWidth), 'nothing is scrolled sideways').toBeLessThanOrEqual(320);
  await page.keyboard.press('Enter');
  await heading(page, 'Choose a plan');

  const admin = await (await browserOf(ada)).newPage();
  await admin.goto(hosted.at('Boxworks', '/admin/tokens'));
  await expect(notices(admin)).toContainText([`${mia}, the owner, can change the plan.`]);
  await expect(notices(admin).getByRole('link')).toHaveCount(0);
});

test('PAY-AC11, plan.usage.admin: an admin sees the plan and whom to ask, and no price', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ada)).newPage();
  await page.goto(hosted.at('Boxworks', '/admin/plan'));
  await says(page, `${mia}, the owner, can change the plan.`);
  await expect(main(page)).not.toContainText(/See plans|Upgrade|\$/);
  await expect(main(page).locator('.btn')).toHaveCount(0);
});

test('plan.choose.three: what the plans cost stands on one line, beside the badge too', async ({ opens }) => {
  const page = await opens('/admin/plan/choose', ada, { viewport: { width: 1280, height: 900 } });
  await expect(main(page).getByText('your plan', { exact: true })).toBeVisible();
  // Name, price and "a month" are the three first lines, of one height on each card: so what it has begins on one line too.
  const cards = await main(page).locator('[data-plan]').evaluateAll((all) =>
    all.map((one) => ({ price: Math.round(one.querySelector('.price')!.getBoundingClientRect().bottom), has: Math.round(one.querySelector('li')!.getBoundingClientRect().top) })),
  );
  expect(cards.length, 'cards').toBeGreaterThan(2);
  for (const card of cards) expect(card, 'where the price ends and what it has begins, beside the first card').toEqual(cards[0]);
});

test('PAY-AC12: no page of paying has a field to type in', async ({ opens }) => {
  const page = await opens('/admin/plan/choose');
  const typed = main(page).locator('input:not([type=hidden], [type=checkbox]), textarea, select, iframe');
  await heading(page, 'Choose a plan');
  await expect(typed).toHaveCount(0);
  await card(page, 'Middle').getByRole('link', { name: 'Upgrade' }).click();
  await heading(page, 'Upgrade to the Middle plan');
  await expect(typed).toHaveCount(0);
});

test('GRD-R11: every address and every sentence of paying is come to', async ({ browserOf, hosted, stripe, allowStatus }) => {
  test.slow();
  for (const status of [502, 503]) allowStatus(status);
  const context = await browserOf(ada);
  const [asked, page] = [navigations(context), await context.newPage()];
  let seen = '';
  const look = async () => void (seen += await wordsOn(page));
  await page.goto(hosted.at('Acme', '/admin/plan'));
  await look();
  await chooses(page);
  await look();
  await stripe.breaks('* *', 'away');
  await button(page, toPay).click();
  await expect(notices(page)).toContainText(['does not open right now']);
  await look();
  await stripe.mends('* *');
  await button(page, 'Try again').click();
  await leaves(page);
  await expect(notices(page)).toContainText(['Nothing was paid']);
  await look();
  // The page that was left is still open, and can't be ended now.
  await card(page, 'Large').getByRole('link', { name: 'Upgrade' }).click();
  await stripe.breaks('* *', 'away');
  await button(page, toPay).click();
  await expect(notices(page)).toContainText(['does not open right now']);
  await look();
  await stripe.mends('* *');
  // A tab that stays open until the plan was paid for in the other one.
  const old = await context.newPage();
  await old.goto(hosted.at('Acme', '/admin/plan/choose'));
  await card(old, 'Middle').getByRole('link', { name: 'Upgrade' }).click();
  await heading(old, 'Upgrade to the Middle plan');
  // The price is another one by the time she presses.
  await page.goto(hosted.at('Acme', '/admin/plan/choose'));
  await card(page, 'Large').getByRole('link', { name: 'Upgrade' }).click();
  await stripe.costs('Large', 970_000);
  await button(page, toPay).click();
  await says(page, '$9,700.00');
  await look();
  await button(page, toPay).click();
  await expect(atStripe(page)).toBeVisible();
  await stripe.breaks('GET *', 'fails');
  await pays(page);
  await says(page, waits);
  await look();
  await stripe.mends('GET *');
  await expect(main(page)).toContainText('is on the Large plan', { timeout: 45_000 });
  await look();
  await page.goto(hosted.at('Acme', '/admin/plan/choose'));
  await look();
  await button(old, toPay).click();
  await expect(notices(old)).toContainText(['Acme already has a paid plan.']);
  seen += await wordsOn(old);

  const of = (method: string) => asked.filter((a) => a.method === method).map((a) => a.path);
  expect(notAsked(ofPaying.pages, of('GET')), 'pages that nobody opened').toEqual([]);
  expect(notAsked(ofPaying.posts, of('POST')), 'forms that nobody sent').toEqual([]);
  const words = [
    ...ofPaying.templates.map((file) => [`templates/${file}`, wordsOf(file)] as const),
    ...Object.entries(ofPaying.partsOf).map(([file, { says }]) => [`templates/${file}`, says] as const),
    ['internal/hosted', wordsOfTheService(ofPaying.sentences)] as const,
  ];
  for (const [file, all] of words) {
    expect.soft(all.length, `the words of ${file}`).toBeGreaterThan(0);
    expect.soft(all.filter((one) => !seen.includes(one) && !(one in unseen)), `words of ${file} that were not seen`).toEqual([]);
  }
});

/** Sentences that no browser comes to, each with why and with the Go test that asks for it. */
const unseen: Record<string, string> = {
  'Your payment is still being confirmed. This goes on by itself, and you can leave this page.': 'after a while alone: TestBackBeforeStripesWord',
};
