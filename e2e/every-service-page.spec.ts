import { readdirSync, readFileSync } from 'node:fs';
import type { Browser, BrowserContext, Page } from '@playwright/test';
import { emptyForAMember, navigations, notAsked, ofDeleting, ofRemoving, ofTheOwner, onlyOnTheService, startHosted } from './support/hosted.ts';
import { look } from './support/look.ts';
import { keptMail } from './support/mailserver.ts';
import { withoutMarks } from './support/naming.ts';
import { canBeWrong, ofWhoeverRunsIt, questionsOfTheService, speaksOf, titlesOfTheService, wordsOf, wordsOfTheService, wordsOn } from './support/program.ts';
import { notSeen, unseenOf } from './support/seen.ts';
import { ofTheService, people, world, type ServiceState } from './support/service-pages.ts';
import { startStripe, type AtStripe } from './support/stripe.ts';
import { expect, test } from './support/test.ts';

// Every page of the hosted service in every state, at every width, in light and dark, by axe and with the keyboard
// (ORG-AC33), each opened once. The names and emails in it are 60 letters long, without a blank. What a page says and does
// is elsewhere; that the list has every state is held here, by the words that each template has.

/** Where each address of the service leads: the templates that answer it. */
const answers: Record<string, string[]> = {
  '/signup': ['signup.html'], '/forgot': ['forgot.html'], '/reset/{secret}': ['reset.html'],
  '/verify': ['account_state.html'], '/verify/done': ['account_state.html'], '/verify/': ['account_state.html'], '/verify/{secret}': ['account_state.html'],
  '/reset/': ['account_state.html'], '/reset/done': ['account_state.html'],
  '/address/': ['account_state.html'], '/address/{secret}': ['account_state.html'], '/address/done': ['account_state.html'],
  '/admin/organization': ['organization.html'], '/admin/organization/data': ['organization.html'], '/admin/organization/data/file': ['organization.html'],
  '/admin/organizations/new': ['organization_new.html'], '/admin/organization/forms': ['suspended_forms.html'],
  '/admin/members': ['members.html'], '/admin/members/invite': ['members_invite.html'],
  '/invite': ['invite.html', 'account_state.html'], '/invite/{secret}': ['invite.html', 'account_state.html'],
  '/admin/plan': ['plan.html'], '/admin/plan/choose': ['plan_choose.html'], '/admin/plan/choose/{plan}': ['plan_pay.html', 'plan_change.html', 'plan_down.html'], '/admin/plan/extras/{extra}': ['plan_extra.html'],
  '/admin/account/delete': ['delete_fields.html'], '/account/deleted': ['account_state.html'],
  '/admin/plan/payment': ['plan_billing.html'], '/admin/plan/fix': ['plan_fix.html'], '/admin/plan/invoices/{invoice}': [], // a file: billing.spec.ts
  '/admin/organization/delete': ['organization.html'], '/organization/deleted': ['account_state.html'],
  '/self-hosting': ['web_selfhost.html'], '/pricing': ['web_pricing.html'], '/terms': ['web_legal.html'], '/privacy': ['web_legal.html'], '/privacy/dont-count': ['web_dontcount.html'], '/acceptable-use': ['web_legal.html'], '/data': ['web_legal.html'],
  '/robots.txt': [], '/sitemap.xml': [], // two files: hosted_website_test.go
  '/notify/{secret}': ['account_state.html'], '/notify/done': ['account_state.html'], '/notify/end/{key}': ['account_state.html'],
  '/service/oauth/authorize': ['service_approve.html'], '/service/deletions/{id}': ['service_delete.html'], ...Object.fromEntries(ofTheOwner.forAgents.map((route) => [route, []])),
};

/** Words that no state on the list can show, each with why. */
const unseen: Record<string, string> = {
  'No invoices yet': 'the first payment has an invoice (PAY-D16): TestThreeKindsOfNothing asks for it',
  '· stopped': 'said only of an email that was on its way when the plan lost its emails: limits_mail_test.go',
};

/** Of the page of a deletion, what internal/hosted says and no state on the list comes to, each with who asks for it. */
const unseenOfADeletion: Record<string, string> = {
  'The rest of the month they paid for is not paid back.': 'suspended and paid for: hosted_owner_delete_test.go',
  Owners: 'an organization with more than one: hosted_owner_delete_test.go',
  'This account runs the service': 'whoever it is about runs the service since: hosted_owner_delete_changed_test.go',
  'It is never deleted this way.': 'the same',
  'need an owner first': 'the only owner of several: hosted_owner_delete_several_test.go',
  'is their only owner. Somebody else has to become an owner of each, or the organizations are deleted first.': 'the same',
};

/** A template that both have is held to what it says on the service alone; pages.spec.ts holds the rest. */
const hasOf = (file: string) => {
  const alone = onlyOnTheService.templates.includes(file);
  const there = onlyOnTheService.partsOf[file];
  return { words: alone ? wordsOf(file) : [...(there?.says ?? []), ...emptyForAMember.filter((e) => e.template === file).flatMap((e) => e.says)], wrong: alone ? canBeWrong(file) : (there?.wrong ?? []) };
};

/** What each field for an email or a password is, by its label: a password manager fills them in by it. */
const asksFor: Record<string, Record<string, keyof typeof filledIn>> = {
  'signup.html': { Email: 'my email', Password: 'a new password' },
  'login.html': { Email: 'my email', Password: 'my password' },
  'forgot.html': { Email: 'my email' },
  'reset.html': { 'New password': 'a new password', 'The same password again': 'a new password' },
  'account_state.html': { Password: 'my password' },
  'service_approve.html': { 'Your password': 'my password' },
  'service_delete.html': { 'Your password': 'my password' },
  'account.html': { Email: 'my email', 'Current password': 'my password', 'New password': 'a new password', 'The same password again': 'a new password' },
  'invite.html': { Email: 'my email', Password: 'a new password' },
  'delete_fields.html': { 'Your password': 'my password', 'Current password': 'my password', 'New password': 'a new password', 'The same password again': 'a new password' },
  'members_invite.html': { Email: "somebody else's" },
  'form_new.html': { 'Send an email to': 'where messages go' },
  'form_edit.html': { 'Send an email to': 'where messages go' },
};
const filledIn = { 'my email': /^email (email|username)$/, 'my password': /^password current-password$/, 'a new password': /^password new-password$/, "somebody else's": /^email off$/, 'where messages go': /^email ?$/ };

/** The fields for an email or a password that a password manager takes for something else. */
const mistaken = async (page: Page, file: string) => {
  const there = await page.locator('input[type=email], input[type=password], input[autocomplete~=username], input[autocomplete~=email], input[autocomplete$=password]').filter({ visible: true })
    .evaluateAll((all) => all.map((i) => { const { labels, type, autocomplete, name } = i as HTMLInputElement; return { label: labels?.[0]?.textContent?.trim() ?? name, is: `${type} ${autocomplete}`, shown: (i as HTMLInputElement).readOnly && !(i as HTMLInputElement).form }; }));
  return there.filter(({ label, is, shown }) => !shown && !filledIn[asksFor[file]?.[label] ?? 'my email'].test(is)).map(({ label, is }) => `"${label}", which asks for ${asksFor[file]?.[label] ?? 'what nobody said'}, is "${is}"`);
};

/** The website speaks to whoever thinks of running a server of their own, too. */
const isOfTheWebsite = (state: ServiceState) => state.template.startsWith('web_') || (typeof state.drawn === 'string' && state.drawn.startsWith('web.'));

const templates = [...new Set(ofTheService.map((s) => s.template))];

test.describe('ORG-AC33: every page of the hosted service, with names and emails of 60 letters', () => {
  for (const file of templates) {
    const states = ofTheService.filter((s) => s.template === file);
    test(`${file}, ${states.length} states: each fits, is told, is reached and is on the list`, async ({ browser, allowStatus }) => {
      test.setTimeout(60_000 * states.length); // Each is a service of its own, looked at in full.
      let [seen, inTheApp] = ['', ''];
      const [wrong, opened]: [string[], string[]] = [[], []];
      for (const state of states) {
        const { words, paths, found } = await test.step(state.name, () => visit(browser, state, allowStatus));
        wrong.push(...found.map((one) => `${state.name}: ${one}`));
        seen += words;
        if (!isOfTheWebsite(state)) inTheApp += words;
        opened.push(...paths);
      }
      expect.soft(wrong).toEqual([]);

      const { words, wrong: fields } = hasOf(file);
      expect.soft(notSeen([{ of: `templates/${file}`, words, seen }], unseenOf(unseen, words)), 'a word that no state on the list shows: add the state to support/service-pages.ts').toEqual([]);
      expect.soft(fields.filter((name) => !seen.includes(`${name}-error`)), 'fields that can be wrong, and are in no state on the list').toEqual([]);
      expect.soft(notAsked(Object.keys(answers).filter((route) => answers[route]![0] === file), opened), 'addresses that no state on the list comes to').toEqual([]);
      if (file === 'account_state.html') seenTitles(seen, 'account_state.html');
      if (file === 'account_state.html') expect.soft(ofDeleting.after.filter((one) => !seen.includes(one)), 'words of the page after an account is deleted').toEqual([]);
      if (file === 'account_state.html') expect.soft(ofRemoving.after.filter((one) => !seen.includes(one)), 'words of the page after an organization is deleted').toEqual([]);
      if (file === 'organization.html') {
        const says = wordsOfTheService(ofRemoving.sentences);
        expect.soft(says, 'the search finds the sentences').toEqual(expect.arrayContaining(['This is not the name of the organization.', ...ofRemoving.after]));
        expect.soft(says.filter((one) => !ofRemoving.after.includes(one) && !seen.includes(one)), 'sentences of the question in internal/hosted that no state on the list has').toEqual([]);
      }
      if (file === 'delete_fields.html') {
        const says = wordsOfTheService(ofDeleting.sentences);
        expect.soft(says, 'the search finds the sentences').toEqual(expect.arrayContaining(["This can't be undone.", ...ofDeleting.after]));
        expect.soft(says.filter((one) => !ofDeleting.after.includes(one) && !seen.includes(one)), 'sentences of the question in internal/hosted that no state on the list has').toEqual([]);
      }
      if (file === 'service_delete.html') {
        const says = [...wordsOfTheService(ofTheOwner.sentences), ...titlesOfTheService(ofTheOwner.sentences)];
        expect.soft(says, 'the search finds the sentences').toEqual(expect.arrayContaining(['Nothing was deleted', 'Delete everything']));
        expect.soft(says.filter((one) => !seen.includes(one) && !unseenOfADeletion[one]), 'words of a deletion in internal/hosted that no state on the list has').toEqual([]);
        expect.soft(Object.keys(unseenOfADeletion).filter((one) => !says.includes(one)), 'on the list of what is not seen, and said nowhere').toEqual([]);
      }
      if (file === 'ask.html') {
        const says = questionsOfTheService();
        expect.soft(says, 'the search finds the questions').toEqual(expect.arrayContaining(['Remove', 'Leave']));
        expect.soft(says.filter((one) => !seen.includes(one)), 'words of a question in internal/hosted that no state of the page that asks has').toEqual([]);
      }
      expect.soft(speaksOf(ofWhoeverRunsIt, inTheApp), 'ORG-AC29: words for whoever runs the service').toEqual([]);
    });
  }

  test('every address and every template of the service has a state on the list', () => {
    expect(Object.keys(answers).sort(), 'where each leads').toEqual([...onlyOnTheService.pages].sort());
    const there = [...onlyOnTheService.templates.filter((file) => file !== 'icons_hosted.html'), ...Object.keys(onlyOnTheService.partsOf), ...emptyForAMember.map((e) => e.template)];
    expect([...new Set(there)].filter((file) => !templates.includes(file)), 'templates without a state on the list').toEqual([]);
    const said = templates.flatMap((file) => hasOf(file).words);
    expect(Object.keys(unseen).filter((one) => !said.includes(one)), 'on the list of what is not seen, and said nowhere').toEqual([]);
    const names = ofTheService.map((s) => s.name);
    expect(names, 'each state has a name of its own').toEqual([...new Set(names)]);
  });

  test('every drawing of a page of the service is a state on the list', () => {
    const [drawings, screens] = [drawn(), ofTheScreens()];
    const theirs = drawings.filter((one) => screens.some((screen) => one === screen || one.startsWith(`${screen}.`)));
    expect(theirs.length, 'the search finds the drawings').toBeGreaterThan(50);
    const listed = ofTheService.flatMap((s) => (typeof s.drawn === 'string' ? [s.drawn] : []));
    expect(listed.filter((one) => !drawings.includes(one)), 'said to be drawn, and there is no such picture').toEqual([]);
    const later = (one: string) => Object.keys(notHere).find((start) => one === start || one.startsWith(`${start}.`));
    expect(theirs.filter((one) => !listed.includes(one) && !later(one)), 'drawn, and in no state on the list').toEqual([]);
    expect(Object.keys(notHere).filter((start) => !theirs.some((one) => later(one) === start && !listed.includes(one))), 'said to be not here, and it is, or is not drawn').toEqual([]);
  });
});

const design = new URL('../planning/design/', import.meta.url).pathname;
/** The names of the pictures, each once: a phone has its own of the same name. */
const drawn = () => readdirSync(design).filter((d) => d.startsWith('batch-')).flatMap((d) => readdirSync(`${design}${d}`)).filter((f) => f.endsWith('.webp') && !f.endsWith('-phone.webp')).map((f) => f.slice(0, -'.webp'.length));
/** The screens that only the service has, as planning/design/screens.md says, and those of the website. */
const ofTheScreens = () => [...readFileSync(`${design}screens.md`, 'utf8').matchAll(/^\| `([\w.]+)` \|.*\| (?:hosted|website) \| \w+ \|/gm)].map((m) => m[1]!);
/** What is drawn of those screens and is no page of this version, each with why. */
const notHere: Record<string, string> = {
  'service.delete.org-dark': 'service.delete.org in the dark, in which every state is looked at',
  'email.service': 'emails: internal/hosted/suspended_work_test.go, and hosted_owner_deleted_test.go for the ones of a deletion',
  'plan.choose.confirm': 'drawn anew as plan.pay.change', 'plan.choose.upgrade': 'drawn anew as plan.choose.three',
  'plan.billing.paying': 'drawn anew as plan.billing.extra', 'plan.billing.none': "can't be: the first payment has an invoice (PAY-D16)", 'plan.failed.page': 'drawn anew as plan.failed.pay',
  'settings.domain': 'phase 4',
  'web.formspree': 'after launch',
  'auth.signup.used': 'nobody is told who has an account (ORG-AC34)',
  'email.account': 'emails: hosted_*_test.go and internal/hosted', 'email.new': 'emails: hosted_address_test.go, hosted_signup_test.go and hosted_notify_test.go',
};

/** The titles in the code are those of the pages that only say how something stands, and of an invite. */
function seenTitles(seen: string, file: string) {
  const ofAnInvite = ['Join', 'This invite is for someone else'];
  const ofAQuestion = ['Delete', 'Cancel the plan first']; // before an organization is deleted
  const titles = titlesOfTheService((f) => !ofTheOwner.sentences(f)); // those of a deletion are of its own page
  expect.soft(titles, 'the search finds the titles').toEqual(expect.arrayContaining(['Password saved', 'has no free place', ...ofAnInvite]));
  expect.soft(titles.filter((title) => ![...ofAnInvite, ...ofAQuestion].includes(title) && !seen.includes(title)), `titles in internal/hosted that no state of ${file} on the list has: add the state to support/service-pages.ts`).toEqual([]);
}

/**
 * How a card that says how something stands differs from its drawing (auth.verify.done and the like): the icon is 34 px
 * under the top of the card, 28 to 36 here, or as far under a notice that stands there, less what the card keeps free
 * itself; and the words have all of the card's width.
 */
async function iconOutOfPlace(page: Page) {
  const wrong: string[] = [];
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 900 });
    const is = await page.evaluate(() => {
      const [card, icon, empty] = ['.bare .card', '.bare .card .empty-icon', '.bare .card .empty'].map((s) => document.querySelector<HTMLElement>(s));
      if (!card || !icon || !empty) return null;
      const inside = (el: HTMLElement) => { const { paddingLeft, paddingRight } = getComputedStyle(el); return el.clientWidth - parseFloat(paddingLeft) - parseFloat(paddingRight); };
      const notice = card.querySelector('.notice')?.getBoundingClientRect().bottom;
      const words = empty.lastElementChild!.getBoundingClientRect();
      const below = empty.nextElementSibling?.getBoundingClientRect();
      return { below: below ? Math.round(below.top - words.bottom) : null, top: Math.round(icon.getBoundingClientRect().top - (notice ?? card.getBoundingClientRect().top)), underNotice: notice !== undefined, words: Math.round(inside(empty)), card: Math.round(inside(card)) };
    });
    if (!is) {
      wrong.push(`${width} px: no card with an icon`);
      continue;
    }
    const [from, to] = is.underNotice ? [20, 36] : [28, 36];
    if (is.top < from || is.top > to) wrong.push(`${width} px: the icon is ${is.top} px under ${is.underNotice ? 'the notice' : 'the top of its card'}, and drawn ${from} to ${to}`);
    if (is.below !== null && is.below < 16) wrong.push(`${width} px: what follows the words is ${is.below} px under them`);
    if (is.words < is.card) wrong.push(`${width} px: the words have ${is.words} px of the ${is.card} px in their card, and are drawn over all of them`);
  }
  return wrong;
}

/** The pages under Plan, by their addresses: those of the plan, and what asks before something of it ends. */
const underPlan = (page: Page) => /\/admin\/plan(\/|$)/.test(new URL(page.url()).pathname);

/**
 * How the top bar of a page under Plan differs from the drawings, which all have "System" and "Plan" there (batch-2 and
 * batch-8, `D` in planning/design/sketch/gen/b2.py): it says where one is, and the heading what the page is. The tab of
 * the browser is named by the heading. (Q5 of the QA of phase 3.)
 */
async function notWhereItIs(page: Page) {
  await page.setViewportSize({ width: 1280, height: 900 });
  const text = async (what: string) => withoutMarks((await page.locator(what).first().textContent({ timeout: 5_000 }))!).replace(/\s+/g, ' ').trim();
  const [heading, tab] = [await text('main h1'), withoutMarks(await page.title())];
  const bar = [await text('.header .crumb'), await text('.header .crumb-title')].join(' / ');
  return [
    ...(bar === 'System / Plan' ? [] : [`the top bar of "${heading}" says "${bar}", and is drawn as "System / Plan"`]),
    ...(tab === `${heading} — Formward` ? [] : [`the tab of "${heading}" is named "${tab}"`]),
  ];
}

/** Opens a state on a service of its own, looks at it, and says what it had. */
async function visit(browser: Browser, state: ServiceState, allowStatus: (status: number) => void) {
  const mail = await keptMail();
  const stripe = state.sells && (await startStripe(state.sells));
  const hosted = await startHosted(state.holds ?? world, { mail, stripe, env: { MCP_ENABLED: 'true', MCP_OAUTH: 'true', SERVICE_OWNER: people.owner, ...state.env } });
  const open: BrowserContext[] = [];
  const as = async (email?: string) => {
    const context = await browser.newContext({ baseURL: hosted.url });
    open.push(context);
    if (email) await context.addCookies([{ name: 'formward_session', value: hosted.session(email), url: hosted.url, httpOnly: true, sameSite: 'Lax' }]);
    return context.newPage();
  };
  let [words, found, unfilled]: [string, string[], string[]?] = ['', []];
  const page = await as(state.who);
  const asked = navigations(page.context());
  try {
    found = await look(page, state, async () => {
      if (state.path) await page.goto(typeof state.path === 'string' ? state.path : state.path(hosted));
      await state.act?.({ page, hosted, mail, stripe: stripe as AtStripe, as, allowStatus });
      words ||= withoutMarks(await wordsOn(page));
      unfilled ??= await mistaken(page, state.template);
    });
    found.push(...(unfilled ?? []).map((one) => `for a password manager: ${one}`));
    if (state.template === 'account_state.html' || state.template === 'invite.html') found.push(...(await iconOutOfPlace(page)));
    if (underPlan(page)) found.push(...(await notWhereItIs(page)));
  } catch (e) {
    found = [`it was not looked at to the end: ${(e as Error).message}`];
  }
  await Promise.all(open.map((context) => context.close()));
  await hosted.stop();
  await mail.stop();
  await stripe?.ends();
  return { words, found, paths: asked.map((a) => a.path) };
}
