import type { BrowserContextOptions, Page } from '@playwright/test';
import { expect, navigations, notAsked, ofChanging, test as ofTheService, type Holds } from './support/hosted.ts';
import { beside, button, fitsAcross, heading, main, notices, says, tabsTo } from './support/parts.ts';
import { wordsOf, wordsOfTheService, wordsOn } from './support/program.ts';
import { asksStripe, from1st, goesBackThere } from './support/service-pages.ts';
import { atStripe, cents, paid, pays, paysWith, picks, sold, type AtStripe } from './support/stripe.ts';

// Another plan for whoever pays already, in a browser (T24 of phase 3; planning/design/batch-8 and batch-2, plan.pay.change,
// plan.pay.down, plan.choose.unfit). What each sum is, several at once, a Stripe that is away, what stands beside a choice and
// who may do it is tested in hosted_change_test.go, hosted_change_twice_test.go and hosted_less_test.go. How each state looks
// is every-service-page.spec.ts. The clock here is the real one, so a sum is held against what Stripe took. Prices are made up.

// Nobody owns two organizations on the first plan.
const [ada, ben] = ['ada@example.com', 'ben@example.com'];
const forms = [1, 2, 3, 4, 5, 6, 7, 8].map((n) => ({ id: `boxworks-${n}`, name: `Quotes ${n}` }));
const team = [1, 2, 3, 4].map((n) => ({ email: `zz-${n}@example.com`, role: 'member' as const }));
const holds: Holds = {
  organizations: [
    { name: 'Acme', members: [{ email: ada, role: 'owner' }], forms: [{ id: 'acme-1', name: 'Quotes' }] },
    { name: 'Boxworks', members: [{ email: ben, role: 'owner' }, ...team], forms },
  ],
};
const test = ofTheService.extend<{ paying(options?: BrowserContextOptions, of?: string, extra?: boolean): Promise<Page> }>({
  sells: { ...sold, Large: { ...sold.Large, settings: { ...sold.Large.settings, held_days: '30' } } }, // more of everything than the others
  holds,
  // The page of the plans, of an organization that pays for the plan in the middle.
  paying: async ({ browserOf, hosted }, use) => use(async (options, of = 'Acme', extra = false) => {
    const page = await (await browserOf(of === 'Acme' ? ada : ben, options)).newPage();
    await page.goto(hosted.at(of, '/admin/plan/choose'));
    await opens(page, 'Middle', 'Upgrade');
    if (extra) await main(page).getByRole('checkbox', { name: /^Email/ }).check();
    await button(page, 'Go on to payment').click();
    await pays(page);
    await says(page, `${of} is on the Middle plan now.`);
    await page.goto(hosted.at(of, '/admin/plan/choose'));
    return page;
  }),
});

const [keep, confirm] = ['Keep my plan', 'Confirm the payment'];
const up = (page: Page) => main(page).getByRole('button', { name: /^Upgrade and pay \$/ });
const down = (page: Page) => main(page).getByRole('button', { name: /^Go down on \w+ 1$/ });

/** From the page of the plans to that of one of them. */
async function opens(page: Page, name: string, by: 'Upgrade' | 'Go down') {
  const card = main(page).locator('[data-plan]').filter({ has: page.getByRole('heading', { name, exact: true }) });
  await card.getByRole('link', { name: by }).click();
  await heading(page, by === 'Upgrade' ? `Upgrade to the ${name} plan` : `Go down to the ${name} plan`);
}

for (const javaScriptEnabled of [true, false]) {
  const how = javaScriptEnabled ? 'with a script' : 'without a script';

  test(`PAY-AC13, plan.pay.change: ${how}, to a bigger plan with the card that is known`, async ({ paying, stripe }) => {
    const page = await paying({ javaScriptEnabled });
    await opens(page, 'Large', 'Upgrade');
    expect(await beside(page, 'Every month')).toBe('$9,600.00, tax included');
    expect(await beside(page, 'Card')).toBe('Visa ending in 4242');
    const today = cents(await beside(page, 'Today'));
    expect(cents(await up(page).innerText()), 'the sum on the button').toBe(today);
    await up(page).click();
    await says(page, 'Acme is on the Large plan now.');
    expect((await paid(stripe)).slice(1), 'what was taken').toEqual([today]);
    expect((await stripe.does('GET', 'checkout/sessions', 'limit', '10')).data, 'one payment page, the first').toHaveLength(1);
  });

  test(`PAY-AC14, plan.pay.down: ${how}, to a smaller plan, and kept after all`, async ({ paying, stripe }) => {
    const page = await paying({ javaScriptEnabled });
    await opens(page, 'Start', 'Go down');
    await says(page, 'Nothing is paid today, and nothing is deleted.');
    await down(page).click();
    await says(page, 'Acme is on the Middle plan.');
    await expect(main(page)).toContainText('Start');
    await button(page, keep).click();
    await expect(button(page, keep)).toHaveCount(0);
    await says(page, 'Acme is on the Middle plan.');
    expect(await paid(stripe)).toHaveLength(1);
  });
}

test('PAY-AC24, PAY-AC13: the bank says no, and with another card it is paid once', async ({ paying, stripe }) => {
  const page = await paying();
  await paysWith(page, stripe, 'is refused');
  await opens(page, 'Large', 'Upgrade');
  await up(page).click();
  await expect(notices(page)).toContainText(['The bank said no to Visa ending in 0341']);
  await button(page, 'Use another card').click();
  await picks(page, 'is charged');
  await page.getByRole('link', { name: 'Go back' }).click();
  await heading(page, 'Upgrade to the Large plan');
  expect(await beside(page, 'Card')).toBe('Visa ending in 4242');
  await up(page).click();
  await says(page, 'Acme is on the Large plan now.');
  expect(await paid(stripe)).toHaveLength(2);
});

test('PAY-AC13: the bank wants to know who it is, and the way there is found again', async ({ paying, stripe, hosted }) => {
  const page = await paying();
  await paysWith(page, stripe, 'the bank asks');
  await opens(page, 'Large', 'Upgrade');
  await up(page).click();
  await expect(atStripe(page, 'invoice')).toBeVisible();
  await page.goto(hosted.at('Acme', '/admin/plan'));
  await says(page, 'Acme is on the Middle plan.');
  await button(page, confirm).click();
  await pays(page, 'is charged', 'invoice');
  await expect(page.locator('main')).toContainText('was paid');
  await stripe.tells(hosted); // the page of the plan asks Stripe nothing by itself
  await page.goto(hosted.at('Acme', '/admin/plan'));
  // The plan is theirs a moment before all of the change is done, and the page that says both looks again by itself.
  await expect(main(page).filter({ hasNot: page.getByRole('button', { name: confirm, exact: true }) })).toContainText('is on the Large plan', { timeout: 45_000 });
});

test('PAY-AC15: a button that is pressed twice, fast, is one payment', async ({ paying, stripe }) => {
  const page = await paying();
  await opens(page, 'Large', 'Upgrade');
  await up(page).dblclick();
  await expect(main(page)).toContainText('is on the Large plan', { timeout: 45_000 });
  expect(await paid(stripe)).toHaveLength(2);
});

test('PAY-AC6, plan.choose.unfit: what does not fit can not be chosen, and says how much is to go', async ({ paying }) => {
  const page = await paying(undefined, 'Boxworks');
  await opens(page, 'Start', 'Go down');
  await says(page, 'This does not fit in the Start plan yet.');
  await says(page, '8 forms, Start has 5');
  await says(page, '5 users, Start has 3');
  await expect(main(page).getByRole('link', { name: 'Open members' })).toHaveAttribute('href', /\/admin\/members$/);
  await says(page, /Delete 3 forms\. Export their messages first if you need them\./);
  await expect(down(page)).toBeDisabled();
  await main(page).getByRole('link', { name: 'Open forms' }).click();
  await expect(page).toHaveURL(/\/admin\/forms$/);
});

test('PAY-AC6, plan.choose.unfit: a line between the rows, and each button at the right edge, on a phone under its words', async ({ paying }) => {
  const page = await paying(undefined, 'Boxworks');
  await opens(page, 'Start', 'Go down');
  const all = main(page).getByRole('listitem').filter({ has: page.getByRole('link', { name: /^Open / }) });
  await expect(all, 'the forms and the users').toHaveCount(2);
  for (const width of [1280, 390, 320]) {
    await page.setViewportSize({ width, height: 900 });
    const is = await all.evaluateAll((rows) => rows.map((row) => {
      const [box, words, button] = [row, row.querySelector('strong')!.parentElement!, row.querySelector('a')!].map((el) => el.getBoundingClientRect());
      const [css, card] = [getComputedStyle(row), row.closest('.card')!];
      const line = (side: 'Top' | 'Bottom') => parseFloat(css[`border${side}Width`]) > 0 && css[`border${side}Style`] !== 'none' && !/, 0\)$|transparent/.test(css[`border${side}Color`]);
      return {
        lines: [line('Top'), line('Bottom')],
        // What the button, and the row with its line, keep free up to the inner edge of the card.
        toTheEdge: [button!.right, box!.right].map((right) => Math.round(card.getBoundingClientRect().right - parseFloat(getComputedStyle(card).paddingRight) - right)),
        beside: button!.left >= words!.right - 1 && button!.top < words!.bottom && button!.bottom > words!.top,
        under: button!.top >= words!.bottom,
      };
    }));
    const phone = width < 600;
    expect.soft(is.map(({ toTheEdge }) => toTheEdge), `${width} px: the buttons and the lines end at the inner edge of the card`).toEqual([[0, 0], [0, 0]]);
    expect.soft(is.map(({ beside, under }) => (beside ? 'beside' : under ? 'under' : 'over')), `${width} px: where the buttons stand by the words`).toEqual(phone ? ['under', 'under'] : ['beside', 'beside']);
    expect.soft([is[0]!.lines[0], is[0]!.lines[1] || is[1]!.lines[0], is[1]!.lines[1]], `${width} px: a line above, between and below`).toEqual([false, true, false]);
    await fitsAcross(page);
  }
});

test('PAY-AC13, PAY-AC14: at 320 px, by the keyboard alone, up, down and kept', async ({ paying }) => {
  const page = await paying({ viewport: { width: 320, height: 640 } });
  await tabsTo(page, /^Upgrade$/);
  await page.keyboard.press('Enter');
  await heading(page, 'Upgrade to the Large plan');
  await fitsAcross(page);
  await tabsTo(page, /^Upgrade and pay \$/);
  await page.keyboard.press('Enter');
  await says(page, 'Acme is on the Large plan now.');
  await fitsAcross(page);
  await tabsTo(page, /^Change plan$/);
  await page.keyboard.press('Enter');
  await heading(page, 'Choose a plan');
  await tabsTo(page, /^Go down$/);
  await page.keyboard.press('Enter');
  await heading(page, /^Go down to the /);
  await fitsAcross(page);
  await tabsTo(page, /^Go down on /);
  await page.keyboard.press('Enter');
  await expect(button(page, keep)).toBeVisible();
  await fitsAcross(page);
  await tabsTo(page, /^Keep my plan$/);
  await page.keyboard.press('Enter');
  await expect(button(page, keep)).toHaveCount(0);
});

test('PAY-AC12: no page of a change has a field to type in', async ({ paying, hosted }) => {
  const page = await paying();
  const typed = main(page).locator('input:not([type=hidden]), textarea, select, iframe');
  await opens(page, 'Large', 'Upgrade');
  await expect(typed).toHaveCount(0);
  await page.goto(hosted.at('Acme', '/admin/plan/choose'));
  await opens(page, 'Start', 'Go down');
  await expect(typed).toHaveCount(0);
});

test('GRD-R11: every address and every sentence of a change is come to', async ({ paying, hosted, stripe, allowStatus }) => {
  test.slow();
  for (const status of [502, 503]) allowStatus(status);
  const page = await paying(undefined, 'Boxworks', true);
  const asked = navigations(page.context());
  let seen = '';
  const look = async (at = page) => void (seen += await wordsOn(at));
  const plans = async () => {
    await page.goto(hosted.at('Boxworks', '/admin/plan/choose'));
    await look();
  };
  await plans();
  await opens(page, 'Start', 'Go down'); // it doesn't fit
  await look();
  await plans();
  await opens(page, 'Large', 'Upgrade');
  await look();
  await stripe.breaks('* *', 'away');
  await page.reload();
  await expect(main(page)).toContainText('Try again in a few minutes.');
  await look();
  await stripe.mends('* *');
  await page.reload();
  // Something else holds by the time she presses: it was cancelled for the 1st beside the page.
  const [subscription] = (await stripe.does('GET', 'subscriptions', 'limit', '10')).data;
  await stripe.does('POST', `subscriptions/${subscription.id}`, 'cancel_at_period_end', 'true');
  await up(page).click();
  await says(page, /Start plan/); // which it would have been then
  await look();
  await paysWith(page, stripe, 'is refused');
  await up(page).click();
  await expect(notices(page)).toContainText(['The bank said no']);
  await look();
  await button(page, 'Use another card').click();
  await picks(page, 'the bank asks');
  await page.getByRole('link', { name: 'Go back' }).click();
  await up(page).click();
  await expect(atStripe(page, 'invoice')).toBeVisible();
  await page.goBack();
  await page.goto(hosted.at('Boxworks', '/admin/plan'));
  await look();
  await page.goto(hosted.at('Boxworks', `/admin/plan/choose/${stripe.product('Large')}`));
  await look();
  await button(page, confirm).click();
  await pays(page, 'is charged', 'invoice');
  await expect(page.locator('main')).toContainText('was paid');
  await stripe.tells(hosted);
  await page.goto(hosted.at('Boxworks', '/admin/plan'));
  await expect(main(page)).toContainText('is on the Large plan', { timeout: 45_000 });
  await plans();
  await opens(page, 'Middle', 'Go down');
  await look();
  await down(page).click();
  await expect(button(page, keep)).toBeVisible();
  await look();
  await plans();
  await opens(page, 'Middle', 'Go down'); // what is noted is named
  await look();
  await page.goto(hosted.at('Boxworks', '/admin/plan'));
  await button(page, keep).click();
  await expect(button(page, keep)).toHaveCount(0);

  // Acme has all that there is, fits in the first plan, and has the stop of its extra noted at Stripe.
  const other = await paying(undefined, 'Acme', true);
  await opens(other, 'Large', 'Upgrade');
  await up(other).click();
  await says(other, 'Acme is on the Large plan now.');
  await noted(stripe, 'Large');
  await other.goto(hosted.at('Acme', '/admin/plan/choose'));
  await opens(other, 'Start', 'Go down');
  await look(other);
  await stripe.breaks('POST *', 'away');
  await down(other).click();
  await expect(main(other)).toContainText('Your change is being confirmed.');
  await look(other);
  await stripe.mends('POST *');
  await expect(main(other)).not.toContainText('Your change is being confirmed.', { timeout: 45_000 });
  await expect(button(other, keep)).toBeVisible();

  // The money of the bigger plan goes back, and the one from before is off sale: it is held for the 1st.
  await button(other, keep).click();
  await expect(button(other, keep)).toHaveCount(0);
  await other.goto(hosted.at('Acme', '/admin/plan/payment'));
  // Until Stripe has taken the plan from before, there is nothing to choose.
  await stripe.breaks('POST /v1/subscriptions/*', 'away');
  await goesBackThere({ page: other, stripe }, 'Middle');
  await other.goto(hosted.at('Acme', `/admin/plan/choose/${stripe.product('Start')}`));
  await says(other, 'Your plan is being put back. Try again in a few minutes.');
  await expect(up(other).or(down(other)), 'nothing is bought or left while it is put back').toHaveCount(0);
  await look(other);
  await stripe.mends('POST /v1/subscriptions/*');
  await other.goto(hosted.at('Acme', '/admin/plan/payment'));
  await asksStripe(other);
  await other.goto(hosted.at('Acme', '/admin/plan'));
  await says(other, 'Acme is on the Middle plan');
  for (const name of ['Large', 'Start'] as const) {
    await other.goto(hosted.at('Acme', `/admin/plan/choose/${stripe.product(name)}`));
    await says(other, from1st(stripe));
    await expect(up(other).or(down(other)), 'nothing is bought or left until then').toHaveCount(0);
    await look(other);
  }

  const of = (method: string) => asked.filter((a) => a.method === method).map((a) => a.path);
  expect(notAsked(ofChanging.posts, of('POST')), 'forms that nobody sent').toEqual([]);
  const words = [
    ...ofChanging.templates.map((file) => [`templates/${file}`, wordsOf(file)] as const),
    ...Object.entries(ofChanging.partsOf).map(([file, { says }]) => [`templates/${file}`, says] as const),
    ['internal/hosted', wordsOfTheService(ofChanging.sentences)] as const,
  ];
  for (const [file, all] of words) {
    expect.soft(all.length, `the words of ${file}`).toBeGreaterThan(0);
    expect.soft(all.filter((one) => !seen.includes(one) && !(one in unseen)), `words of ${file} that were not seen`).toEqual([]);
  }
  const known = words.flatMap(([, all]) => all);
  expect.soft(Object.keys(unseen).filter((one) => !known.includes(one) || seen.includes(one)), 'on the list of what is not seen, and said nowhere or seen').toEqual([]);
});

/** Has Stripe note for the next 1st that the newest subscription is for these alone from then on. */
async function noted(stripe: AtStripe, ...names: (keyof typeof sold)[]) {
  const [of] = (await stripe.does('GET', 'subscriptions', 'limit', '10')).data;
  const schedule = await stripe.does('POST', 'subscription_schedules', 'from_subscription', of.id);
  const [now] = schedule.phases;
  const prices = (all: string[], phase: number) => all.flatMap((id, n) => [`phases[${phase}][items][${n}][price]`, id, `phases[${phase}][items][${n}][quantity]`, '1']);
  const then = of.items.data.map((one: { price: { id: string; product: string } }) => one.price).filter((one: { product: string }) => names.some((name) => stripe.product(name) === one.product));
  await stripe.does('POST', `subscription_schedules/${schedule.id}`, 'end_behavior', 'release',
    'phases[0][start_date]', `${now.start_date}`, 'phases[0][end_date]', `${now.end_date}`, 'phases[0][proration_behavior]', 'none', ...prices(now.items.map((one: { price: string }) => one.price), 0),
    'phases[1][proration_behavior]', 'none', 'phases[1][duration][interval]', 'month', 'phases[1][duration][interval_count]', '1', ...prices(then.map((one: { id: string }) => one.id), 1));
}

/** Sentences that no browser comes to, each with why and with the Go test that asks for it. */
const unseen: Record<string, string> = Object.fromEntries(Object.entries({
  // The Go tests are in internal/hosted.
  'said only in the first hours of a month, and the clock here is the real one: TestInTheFirstHoursNothingElseIsChosen, TestWhatHasBegunCanNotBeKept, TestInTheFirstHoursWithNothingNoted': [
    'Your new month is just beginning. You can change the plan again from 11:00 UTC today.', 'Your new month has begun.', 'Go down now', 'From now',
  ],
  'said only after a month that was not paid has turned, and the clock here is the real one: TestWhileAMonthIsUnpaidThereIsNoChoice': [
    'A payment is missing. Until it is paid, nothing else can be chosen.',
  ],
  'said only where Stripe refuses what the service has checked before: TestStripeWillNotNoteIt': [
    'That could not be done. Your plan is as it was before. Try again in a few minutes.',
  ],
}).flatMap(([why, all]) => all.map((words) => [words, why])));
