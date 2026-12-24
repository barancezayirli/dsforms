import type { Page } from '@playwright/test';
import { contrast } from './support/drawn.ts';
import { expect, navigations, notAsked, ofThePlan, test as ofTheService, type Holds } from './support/hosted.ts';
import { place } from './support/menu.ts';
import { withoutMarks } from './support/naming.ts';
import { main } from './support/parts.ts';
import { wordsOf, wordsOfTheService, wordsOn } from './support/program.ts';
import { looksRight } from './support/state.ts';

// The page of the plan in a browser (ORG-R16): each state as it is drawn in planning/design/batch-2 (plan.usage.far, .near,
// .over, .exception). What the numbers are, and who may see them, is tested in internal/hosted/plan_test.go and
// hosted_plan_test.go. The numbers are made up.

const [ada, mia] = ['ada@example.com', 'mia@example.com'];
const form = (n: number, more = {}) => ({ id: `acme-${n}`, name: `Acme ${n}`, ...more });
const holds: Holds = {
  limits: { forms: 5, users: 3, messages: 1000, waitlistMail: false },
  organizations: [
    { name: 'Acme', members: [{ email: ada, role: 'owner' }], forms: [form(1), form(2)],
      waitlists: [{ id: 'acme-list', name: 'Acme launch', people: ['one@acme.example'] }] },
    { name: 'Boxworks', members: [{ email: mia, role: 'owner' }, { email: ada, role: 'admin' }], forms: [{ id: 'box-1', name: 'Boxes' }] },
  ],
};
const test = ofTheService.extend<{ open(email: string, organization?: string): Promise<Page> }>({
  holds,
  open: async ({ browserOf, hosted }, use) => use(async (email, organization = 'Acme') => {
    const page = await (await browserOf(email)).newPage();
    await page.goto(hosted.at(organization, '/admin/plan'));
    return page;
  }),
});

const notices = (page: Page) => main(page).locator('.notice');
/** Waits for words on the page, however a name in them is set apart. */
const says = (page: Page, words: string) =>
  expect.poll(async () => withoutMarks(await main(page).innerText()).replace(/\s+/g, ' '), 'what the page says').toContain(words);
/** Has as many messages come to the first form as are said, each from a computer of its own. */
const come = async (page: Page, url: string, many: number) => {
  for (let n = 1; n <= many; n++) await page.request.post(`${url}/f/acme-1`, { form: { message: `Number ${n}` }, headers: { 'X-Forwarded-For': `203.0.113.${n}`, Accept: 'text/html' }, maxRedirects: 0 });
};

/** The bars of the messages, the forms and the users: how full each is, and how far it stands out from what is behind it. */
async function bars(page: Page): Promise<{ full: number; out: number }[]> {
  const all = await main(page).locator('.meter').evaluateAll((meters) => meters.map((meter) => {
    const bar = meter.firstElementChild!;
    let behind: Element = meter.parentElement!;
    const paint = (el: Element) => (getComputedStyle(el).backgroundColor.match(/[\d.]+/g) ?? []).map(Number);
    while (paint(behind)[3] === 0 && behind.parentElement) behind = behind.parentElement;
    return { full: bar.getBoundingClientRect().width / meter.getBoundingClientRect().width, bar: paint(bar), behind: paint(behind) };
  }));
  return all.map(({ full, bar, behind }) => ({ full: Math.round(full * 100), out: contrast(bar, behind) }));
}

test('ORG-R16, plan.usage.far: what is used and what the plan has, from the menu', async ({ open, hosted }) => {
  const page = await open(ada);
  await page.goto(hosted.at('Acme'));
  await expect(place(page, 'Plan')).toBeVisible();
  await place(page, 'Plan').click();
  await expect(main(page).getByRole('heading', { name: 'Plan', exact: true })).toBeVisible();
  await says(page, 'Acme is on the Other plan.');
  await says(page, '0 of 1,000');
  await says(page, '2 of 5');
  await says(page, '1 of 3, you');
  await expect(notices(page)).toHaveCount(0);
  expect((await bars(page)).map(({ full }) => full)).toEqual([0, 40, 33]);
  await expect(main(page).getByRole('listitem').filter({ hasText: 'Emails to waitlists' })).toContainText('not included');
  await expect(main(page).getByRole('link', { name: 'Ask us for more' })).toHaveAttribute('href', 'mailto:hello@forms.example?subject=Acme');
  await expect(page.locator('body')).not.toContainText(/See plans|Agent skills|upgrade/i);
  await looksRight(page, 'plan.usage.far');
});

test('ORG-AC20, plan.usage.near: a few are left, and a full row of forms is no alarm', async ({ open, hosted }) => {
  hosted.allows({ messages: 10, forms: 2 });
  const page = await open(ada);
  await come(page, hosted.url, 8);
  await page.reload();
  await expect(notices(page)).toHaveText([/^\s*2 submissions left this month\./]);
  await says(page, '8 of 10');
  await says(page, '2 of 2');
  const [messages, forms] = await bars(page);
  expect([messages!.full, forms!.full]).toEqual([80, 100]);
  expect(forms!.out, 'a full bar is as light as one that is not').toBeCloseTo(messages!.out, 2);
  await looksRight(page, 'plan.usage.near');
});

test('ORG-AC20, plan.usage.over: more than there is place for is said as it is, and its bar stands out', async ({ open, hosted }) => {
  hosted.allows({ messages: 1, forms: 1 });
  const page = await open(ada);
  await come(page, hosted.url, 3);
  await page.reload();
  await expect(notices(page)).toHaveText([/^\s*2 messages are waiting/]);
  await expect(notices(page).getByRole('link', { name: 'Ask us for more' })).toBeVisible();
  await says(page, '2 of 1');
  await says(page, '1 of 3, you');
  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme });
    const [messages, forms, users] = await bars(page);
    expect([messages!.full, forms!.full], 'none is wider than its row').toEqual([100, 100]);
    for (const [what, bar] of [['messages', messages], ['forms', forms]] as const) expect(bar!.out, `${what}, ${colorScheme}`).toBeGreaterThan(users!.out * 1.5);
  }
  await looksRight(page, 'plan.usage.over');
});

test('ORG-AC17, plan.usage.exception: what was agreed is there at the next look, and in no other organization', async ({ open, hosted }) => {
  const [page, other] = [await open(ada), await open(mia, 'Boxworks')];
  await says(page, '2 of 5');
  hosted.excepts('Acme', { forms: 8, messages: 1200 }, 400);
  await page.reload();
  await says(page, '2 of 8');
  await expect(notices(page)).toHaveText([/8 forms instead of 5[\s\S]*1,200 submissions a month instead of 1,000[\s\S]*until [A-Z][a-z]+ \d+, 20\d\d/]);
  await expect(main(page).getByText('extra', { exact: true })).toHaveCount(2);
  expect(await page.content()).not.toContain('A reason for us alone');
  await looksRight(page, 'plan.usage.exception');
  await other.reload();
  await says(other, '1 of 5');
  await expect(notices(other)).toHaveCount(0);
});

/** Sentences that no browser comes to, each with why. The Go tests of the pages ask for each. */
const unseen: Record<string, string> = Object.fromEntries(Object.entries({
  'no sentence, but a date as Go names it': ['January 2', 'January 2, 2006'],
  'said only while an email to a waitlist is going out, which is over at once': ['It goes on.'],
  'said only of an email to a waitlist that was on its way when the plan lost its emails: limits_mail_test.go': ['· stopped'],
}).flatMap(([why, all]) => all.map((words) => [words, why])));

test('GRD-R11: every sentence of the plan and its limits is come to', async ({ open, hosted, browserOf }) => {
  test.slow();
  const context = await browserOf(ada);
  const [asked, page] = [navigations(context), await context.newPage()];
  let seen = '';
  const look = async (path = '/admin/plan') => {
    await page.goto(hosted.at('Acme', path));
    seen += await wordsOn(page);
  };
  await look();
  hosted.allows({ messages: 10 });
  await come(page, hosted.url, 8);
  await look();
  hosted.allows({ messages: 8 });
  await come(page, hosted.url, 2);
  await look();
  for (const path of ['/admin', '/admin/forms', '/admin/forms/acme-1', '/admin/forms/acme-1/edit', '/admin/quarantine', '/admin/rules', '/admin/tokens', '/admin/tokens/new', '/admin/waitlists/acme-list/broadcast']) await look(path); // while some wait
  hosted.excepts('Acme', { forms: 8, users: 9, heldDays: 30, waitlistMail: true, notices: false, agents: false }, 20);
  await look();
  await look('/admin/tokens');
  await look('/admin/waitlists/acme-list/broadcast'); // with emails to waitlists, the form
  for (const invited of ['jon@example.com', 'kim@example.com']) { // one invite, and then two
    await page.goto(hosted.at('Acme', '/admin/members/invite'));
    await main(page).getByLabel('Email', { exact: true }).fill(invited);
    await main(page).getByRole('button', { name: 'Send invite', exact: true }).click();
    await expect(page).toHaveURL(/\/admin\/members$/);
    await look();
  }
  seen += await wordsOn(await open(ada, 'Boxworks')); // where she is an admin
  expect(notAsked(ofThePlan.pages, asked.filter((a) => a.method === 'GET').map((a) => a.path)), 'pages that nobody opened').toEqual([]);
  const words = [
    ...ofThePlan.templates.map((file) => [`templates/${file}`, wordsOf(file)] as const),
    ...Object.entries(ofThePlan.partsOf).map(([file, { says }]) => [`templates/${file}`, says] as const),
    ['internal/hosted/plan.go', wordsOfTheService(ofThePlan.sentences)] as const,
  ];
  for (const [file, all] of words) {
    expect.soft(all.length, `the words of ${file}`).toBeGreaterThan(0);
    expect.soft(all.filter((one) => !seen.includes(one) && !(one in unseen)), `words of ${file} that were not seen`).toEqual([]);
  }
  const known = words.flatMap(([, all]) => all);
  expect.soft(Object.keys(unseen).filter((one) => !known.includes(one)), 'on the list of what is not seen, and said nowhere').toEqual([]);
});
