import type { BrowserContextOptions, Page } from '@playwright/test';
import { expect, navigations, notAsked, ofExtras, test as ofTheService, type Holds } from './support/hosted.ts';
import { beside, button, fitsAcross, heading, main, notices, says, tabsTo } from './support/parts.ts';
import { wordsOf, wordsOfTheService, wordsOn } from './support/program.ts';
import { atStripe, cents, paid, pays, paysWith, picks, sold, sums } from './support/stripe.ts';

// Email beside a plan, in a browser (T25 of phase 3; planning/design/batch-8, plan.extra.* and form.notify.extra). What each sum
// is, several at once, a Stripe that is away, what else is noted for the 1st and who may do it is tested in hosted_extras_test.go,
// hosted_extras_stop_test.go, hosted_extras_twice_test.go and hosted_no_email_test.go. How each state looks is
// every-service-page.spec.ts. The clock here is the real one, so a sum is held against what Stripe took. Prices are made up.

const [ada, mia] = ['ada@example.com', 'mia@example.com'];
const holds: Holds = {
  organizations: [{
    name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: mia, role: 'admin' }],
    forms: [{ id: 'acme-1', name: 'Quotes' }], waitlists: [{ id: 'acme-list', name: 'Launch', people: ['one@list.example', 'two@list.example'] }],
  }],
};
const test = ofTheService.extend<{ opens(path?: string, options?: BrowserContextOptions, plan?: boolean): Promise<Page> }>({
  sells: sold,
  holds,
  // A page of Acme, which pays for the plan in the middle where that is asked for.
  opens: async ({ browserOf, hosted, stripe }, use) => use(async (path = '/admin/plan', options, plan = false) => {
    const page = await (await browserOf(ada, options)).newPage();
    if (plan) {
      await page.goto(hosted.at('Acme', `/admin/plan/choose/${stripe.product('Middle')}`));
      await button(page, toPay).click();
      await pays(page);
      await says(page, 'Acme is on the Middle plan now.');
    }
    await page.goto(hosted.at('Acme', path));
    return page;
  }),
});

const [toPay, keep] = ['Go on to payment', 'Keep it'];
const isOn = 'Email is on. New messages are sent to the address of each form.';
const row = (page: Page) => main(page).locator('[data-extra]').filter({ hasText: 'Email' });
const stop = (page: Page) => row(page).getByRole('button', { name: 'Stop', exact: true });
const adds = (page: Page) => main(page).getByRole('button', { name: /^Add and pay \$/ });
/** The yes, in the box of the question or on the page of it. */
const yes = (page: Page) => page.getByRole('button', { name: /^Stop on \w+ \d+$/ });
const toTheExtra = async (page: Page) => {
  await row(page).getByRole('link', { name: 'Add', exact: true }).click();
  await heading(page, 'Add email');
};

for (const javaScriptEnabled of [true, false]) {
  const how = javaScriptEnabled ? 'with a script' : 'without a script';

  test(`PAY-AC16, PAY-AC21, form.notify.extra: ${how}, from a form without email to the payment page, on the first plan`, async ({ opens }) => {
    const page = await opens('/admin/forms/acme-1/edit', { javaScriptEnabled });
    await expect(notices(page).filter({ hasText: 'No emails are sent about new messages' })).toHaveCount(1);
    await main(page).getByRole('link', { name: 'Add email' }).click();
    await heading(page, 'Add email');
    expect(await beside(page, 'Extra')).toBe('Email, 5,000 a month');
    expect(await beside(page, 'Every month')).toBe('$2,400.00, tax included');
    const today = cents(await beside(page, 'Today'));
    await button(page, toPay).click();
    await expect(atStripe(page)).toBeVisible();
    const asked = await sums(page);
    // The days left get fewer while somebody reads, and never more.
    expect(asked.now, 'today, on the payment page').toBeLessThanOrEqual(today);
    expect(asked.now).toBeGreaterThan(today * 0.9 - 100);
    expect(asked.monthly, 'each month').toBe(240_000);
    await pays(page);
    await says(page, isOn);
    await says(page, 'Acme is on the Start plan.');
    await says(page, '5,000 emails a month');
  });

  test(`PAY-AC16, plan.extra.add, .stop, .ending: ${how}, beside a plan, stopped and kept after all`, async ({ opens, stripe }) => {
    const page = await opens(undefined, { javaScriptEnabled }, true);
    await toTheExtra(page);
    expect(await beside(page, 'Card')).toBe('Visa ending in 4242');
    const today = cents(await beside(page, 'Today'));
    expect(cents(await adds(page).innerText()), 'the sum on the button').toBe(today);
    await adds(page).click();
    await says(page, isOn);
    const all = await paid(stripe);
    expect(all.slice(1), 'what was taken').toEqual([today]);

    await stop(page).click();
    await expect(yes(page)).toBeVisible();
    await expect(page.locator('body')).toContainText('no emails go out about new messages or to your waitlists');
    if (javaScriptEnabled) { // the other button names what stays
      await page.getByRole('dialog').getByRole('button', { name: 'Keep email', exact: true }).click();
      await expect(page.getByRole('dialog')).toHaveCount(0);
      await expect(row(page)).not.toContainText('until');
      await stop(page).click();
    }
    await yes(page).click();
    await expect(row(page)).toContainText(/until \w+ \d+/);
    await says(page, '5,000 emails a month');
    await button(page, keep).click();
    await expect(stop(page)).toBeVisible();
    await expect(button(page, keep)).toHaveCount(0);
    expect(await paid(stripe), 'to stop and to keep it costs nothing').toEqual(all);
  });
}

test('PAY-AC16: the bank says no to the extra, and with another card it is paid once', async ({ opens, stripe }) => {
  const page = await opens(undefined, undefined, true);
  await paysWith(page, stripe, 'is refused');
  await toTheExtra(page);
  await adds(page).click();
  await expect(notices(page)).toContainText(['The bank said no to Visa ending in 0341']);
  await button(page, 'Use another card').click();
  await picks(page, 'is charged');
  await page.getByRole('link', { name: 'Go back' }).click();
  await heading(page, 'Add email');
  expect(await beside(page, 'Card')).toBe('Visa ending in 4242');
  await adds(page).click();
  await says(page, isOn);
  expect(await paid(stripe)).toHaveLength(2);
});

test('PAY-AC15, PAY-AC16: a button that is pressed twice, fast, adds one extra', async ({ opens, stripe }) => {
  const page = await opens(undefined, undefined, true);
  await toTheExtra(page);
  await adds(page).dblclick();
  await expect(stop(page)).toBeVisible({ timeout: 45_000 });
  expect(await paid(stripe)).toHaveLength(2);
});

test('PAY-AC16: at 320 px, by the keyboard alone, added, stopped and kept', async ({ opens }) => {
  const page = await opens(undefined, { viewport: { width: 320, height: 640 } }, true);
  await fitsAcross(page);
  await tabsTo(page, 'Add');
  await page.keyboard.press('Enter');
  await heading(page, 'Add email');
  await fitsAcross(page);
  await tabsTo(page, /^Add and pay \$/);
  await page.keyboard.press('Enter');
  await says(page, isOn);
  await fitsAcross(page);
  await tabsTo(page, 'Stop');
  await page.keyboard.press('Enter');
  await expect(yes(page)).toBeVisible();
  await fitsAcross(page);
  await tabsTo(page, /^Stop on /);
  await page.keyboard.press('Enter');
  await expect(button(page, keep)).toBeVisible();
  await fitsAcross(page);
  await tabsTo(page, keep);
  await page.keyboard.press('Enter');
  await expect(stop(page)).toBeVisible();
});

test('PAY-AC12: the page of an extra has no field to type in', async ({ opens }) => {
  const page = await opens(undefined, undefined, true);
  await toTheExtra(page);
  await expect(main(page).locator('input:not([type=hidden]), textarea, select, iframe')).toHaveCount(0);
});

test('PAY-AC21, PAY-AC11: whoever can not change the plan is not led to the extra', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(mia)).newPage();
  for (const path of ['/admin/forms/acme-1/edit', '/admin/forms/new', '/admin/waitlists/acme-list/edit', '/admin/waitlists/acme-list/broadcast']) {
    await page.goto(hosted.at('Acme', path));
    await says(page, `${ada}, the owner, can change the plan.`);
    await expect(main(page).getByRole('link', { name: 'Add email' }), path).toHaveCount(0);
  }
});

test('GRD-R11: every address and every sentence of an extra is come to', async ({ opens, hosted, stripe, allowStatus }) => {
  test.slow();
  for (const status of [502, 503]) allowStatus(status);
  const page = await opens();
  const asked = navigations(page.context());
  let seen = '';
  const look = async () => void (seen += await wordsOn(page));
  const itsPage = hosted.at('Acme', `/admin/plan/extras/${stripe.product('Email')}`);
  await look();
  await toTheExtra(page); // on the first plan
  await look();
  await stripe.breaks('* *', 'away');
  await button(page, toPay).click();
  await expect(main(page)).toContainText('Try again in a few minutes.');
  await look();
  await stripe.mends('* *');
  await page.goto(hosted.at('Acme', `/admin/plan/choose/${stripe.product('Middle')}`));
  await button(page, toPay).click();
  await pays(page);
  await says(page, 'Acme is on the Middle plan now.');
  await page.goto(itsPage); // for whoever pays
  await look();
  await stripe.breaks('* *', 'away');
  await page.reload();
  await expect(main(page)).toContainText('Try again in a few minutes.');
  await look();
  await stripe.mends('* *');
  await paysWith(page, stripe, 'is refused');
  await page.goto(itsPage);
  await adds(page).click();
  await expect(notices(page)).toContainText(['The bank said no']);
  await look();
  await button(page, 'Use another card').click();
  await picks(page, 'the bank asks');
  await page.getByRole('link', { name: 'Go back' }).click();
  await adds(page).click();
  await expect(atStripe(page, 'invoice')).toBeVisible();
  await page.goto(itsPage);
  await look();
  await page.goto(hosted.at('Acme', '/admin/plan'));
  await button(page, 'Confirm the payment').click();
  await pays(page, 'is charged', 'invoice');
  await expect(page.locator('main')).toContainText('was paid');
  await stripe.tells(hosted); // a page that is opened asks Stripe nothing
  await page.goto(hosted.at('Acme', '/admin/plan'));
  await expect(stop(page)).toBeVisible({ timeout: 45_000 });
  await look();
  await stop(page).click();
  await expect(yes(page)).toBeVisible();
  seen += await page.getByRole('dialog').innerText();
  await yes(page).click();
  await expect(button(page, keep)).toBeVisible();
  await look();
  await button(page, keep).click();
  await expect(stop(page)).toBeVisible();
  hosted.uses('Acme', 5000);
  await page.reload();
  await look();

  const of = (method: string) => asked.filter((a) => a.method === method).map((a) => a.path);
  expect(notAsked(ofExtras.pages, of('GET')), 'pages that nobody opened').toEqual([]);
  expect(notAsked(ofExtras.posts, of('POST')), 'forms that nobody sent').toEqual([]);
  const words = [
    ...ofExtras.templates.map((file) => [`templates/${file}`, wordsOf(file)] as const),
    ...Object.entries(ofExtras.partsOf).map(([file, { says }]) => [`templates/${file}`, says] as const),
    ['internal/hosted', wordsOfTheService(ofExtras.sentences)] as const,
  ];
  for (const [file, all] of words) {
    expect.soft(all.length, `the words of ${file}`).toBeGreaterThan(0);
    expect.soft(all.filter((one) => !seen.includes(one) && !(one in unseen)), `words of ${file} that were not seen`).toEqual([]);
  }
});

/** Sentences that no browser comes to, each with why and with the Go test that asks for it. */
const unseen: Record<string, string> = {
  'Your plan ends on': 'only for a plan that ends: TestAnExtraBesideAPlanThatChanges',
  'Keep my plan': 'only for a plan that ends: TestAnExtraBesideAPlanThatChanges',
  'Email is on. New messages are sent to the address of each form.': 'said once, seen by the tests above and by TestEmailIsAddedToTheFirstPlan',
  'is on.': 'an extra of another kind: TestTwoExtrasHaveARowEach',
  'From now on': 'the first hours of a month: TestAnExtraIsStoppedInTheFirstHours',
  'Stop now': 'the first hours of a month: TestAnExtraIsStoppedInTheFirstHours',
  'Your new month has not been charged yet, so it stops now and nothing is paid for it.': 'the first hours of a month: TestAnExtraIsStoppedInTheFirstHours',
  'could not be kept': 'the email when Stripe was away over midnight: TestAnExtraThatIsKeptInTimeWhileStripeIsAway',
  'chose before': 'the email when Stripe was away over midnight: TestAnExtraThatIsKeptInTimeWhileStripeIsAway',
  'to keep': 'the email when Stripe was away over midnight: TestAnExtraThatIsKeptInTimeWhileStripeIsAway',
  'See your plan': 'the email when Stripe was away over midnight: TestAnExtraThatIsKeptInTimeWhileStripeIsAway',
};
