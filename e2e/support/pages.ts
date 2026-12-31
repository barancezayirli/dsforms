import { randomBytes } from 'node:crypto';
import { join } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import type { Page } from '@playwright/test';
import type { App } from './app.ts';
import { comes } from './comes.ts';
import { everywhere, type Full } from './full.ts';
import { aHook, beside, emailsEnded, fiveSteps, happened, notSoon, saysAllFive, sendsAgain, steps as whatHappened } from './happened.ts';
import { addStep, choose, deletesWaitlist, type Freebie, getsOne, gives, newForm, newWaitlist, type Row, showsName, stepsOf, tag, write } from './made.ts';
import { drawn, drawnFields, fillIn, isMissing, isNoAddress, press, setUp, thanked, typed, type Words } from './ready.ts';
import { manyTags } from './many-tags.ts';
import { menuButton, openMenu, place } from './menu.ts';
import { button, field, fieldNames, fills, main, rows, says, steps } from './parts.ts';
import type { Seeded } from './seed.ts';
import { signsIn } from './signin.ts';
import { expect, type Allows } from './test.ts';
import { connects, savesPeople, startTwenty, type AtTwenty } from './twenty.ts';
import { agentAdds, agentChanges, linkWaits } from './waits.ts';

export interface PageEntry {
  /** The page and its state, as a test's title says it. */
  name: string;
  /** Its address as the program registers it. */
  route: string;
  /** What to open: from `seeded` when the page shows what `seed` made, else as it is. */
  path: string | ((d: Seeded) => string);
  /** `empty` opens it on a new install, `seeded` on one that `seed` has filled. */
  data: 'empty' | 'seeded';
  signedIn: boolean;
  status: number;
  /** Something `seed` made that only this page in this state shows. */
  shows?: (d: Seeded) => string;
}

const on = (data: PageEntry['data'], signedIn: boolean, status = 200) => ({ data, signedIn, status });
const visitor = on('empty', false);
const empty = on('empty', true);
const seeded = on('seeded', true);

/** Every page and its states. A new page goes in here, and every test that walks the pages has it. */
export const pages: PageEntry[] = [
  { name: 'sign in', route: '/admin/login', path: '/admin/login', ...visitor },
  { name: 'sign in, refused', route: '/admin/login', path: '/admin/login?error=1', ...visitor },
  { name: 'sign in, after a sign-out that did not finish', route: '/admin/login', path: '/admin/login?logout=incomplete', ...visitor },
  { name: 'sign in, after a password change', route: '/admin/login', path: '/admin/login?password=changed', ...visitor },
  { name: 'thank you', route: '/success', path: '/success', ...visitor },
  { name: 'not found', route: '404', path: '/no-such-page', ...on('empty', false, 404) },

  { name: 'home, new install', route: '/admin', path: '/admin', ...empty },
  { name: 'forms, none', route: '/admin/forms', path: '/admin/forms', ...empty },
  { name: 'waitlists, none', route: '/admin/waitlists', path: '/admin/waitlists', ...empty },
  { name: 'quarantine, nothing held', route: '/admin/quarantine', path: '/admin/quarantine', ...empty },
  { name: 'rules, none', route: '/admin/rules', path: '/admin/rules', ...empty },
  { name: 'tokens, none', route: '/admin/tokens', path: '/admin/tokens', ...empty },
  { name: 'skills', route: '/admin/skills', path: '/admin/skills', ...empty },
  { name: 'search, no words', route: '/admin/search', path: '/admin/search', ...empty },
  { name: 'new form', route: '/admin/forms/new', path: '/admin/forms/new', ...empty },
  { name: 'new waitlist', route: '/admin/waitlists/new', path: '/admin/waitlists/new', ...empty },
  { name: 'new user', route: '/admin/users/new', path: '/admin/users/new', ...empty },
  { name: 'new token', route: '/admin/tokens/new', path: '/admin/tokens/new', ...empty },
  { name: 'account', route: '/admin/account', path: '/admin/account', ...empty },
  { name: 'the name before visitors', route: '/admin/settings/branding', path: '/admin/settings/branding', ...empty },
  { name: 'the usage data', route: '/admin/settings/usage', path: '/admin/settings/usage', ...empty },
  { name: 'backups', route: '/admin/backups', path: '/admin/backups', ...empty },
  { name: 'consent, app not registered', route: '/oauth/authorize', path: '/oauth/authorize?client_id=nobody', ...on('empty', true, 400) },

  { name: 'home', route: '/admin', path: '/admin', ...seeded },
  { name: 'forms', route: '/admin/forms', path: '/admin/forms', shows: (d) => d.form.name, ...seeded },
  { name: 'form', route: '/admin/forms/{id}', path: (d) => `/admin/forms/${d.form.id}`, shows: (d) => d.message.text, ...seeded },
  { name: 'form, no messages', route: '/admin/forms/{id}', path: (d) => `/admin/forms/${d.emptyForm.id}`, shows: (d) => d.emptyForm.name, ...seeded },
  { name: 'form settings', route: '/admin/forms/{id}/edit', path: (d) => `/admin/forms/${d.form.id}/edit`, shows: (d) => d.form.name, ...seeded },
  { name: 'form connect', route: '/admin/forms/{id}/connect', path: (d) => `/admin/forms/${d.form.id}/connect`, shows: (d) => d.form.name, ...seeded },
  { name: 'form fields', route: '/admin/forms/{id}/fields', path: (d) => `/admin/forms/${d.form.id}/fields`, shows: (d) => d.form.name, ...seeded },
  { name: 'form spam', route: '/admin/forms/{id}/spam', path: (d) => `/admin/forms/${d.form.id}/spam`, shows: (d) => d.form.name, ...seeded },
  { name: 'form after a submit', route: '/admin/forms/{id}/after', path: (d) => `/admin/forms/${d.form.id}/after`, shows: (d) => d.form.name, ...seeded },
  { name: 'form freebie', route: '/admin/forms/{id}/freebie', path: (d) => `/admin/forms/${d.form.id}/freebie`, shows: (d) => d.form.name, ...seeded },
  { name: 'who got the freebie', route: '/admin/forms/{id}/freebie/recipients', path: (d) => `/admin/forms/${d.form.id}/freebie/recipients`, shows: (d) => d.form.name, ...seeded },
  { name: 'thanks of a form', route: '/f/{formID}/thanks', path: (d) => `/f/${d.form.id}/thanks`, ...on('seeded', false) },
  { name: 'thanks of a form, a key that nobody has', route: '/f/{formID}/thanks/{key}', path: (d) => `/f/${d.form.id}/thanks/nobody`, ...on('seeded', false) },
  { name: 'a new action, its kinds', route: '/admin/forms/{id}/after/new', path: (d) => `/admin/forms/${d.form.id}/after/new`, ...seeded },
  { name: 'a new action, a webhook', route: '/admin/forms/{id}/after/new/{kind}', path: (d) => `/admin/forms/${d.form.id}/after/new/webhook`, ...seeded },
  { name: 'an action', route: '/admin/forms/{id}/after/{step}', path: (d) => `/admin/forms/${d.emptyForm.id}/after/${d.step.id}`, ...seeded },
  { name: 'Twenty, not connected', route: '/admin/twenty', path: '/admin/twenty', ...seeded },
  { name: 'form ready-made', route: '/admin/forms/{id}/ready', path: (d) => `/admin/forms/${d.form.id}/ready`, shows: (d) => d.form.name, ...seeded },
  { name: 'message', route: '/admin/forms/{formID}/submissions/{subID}', path: (d) => `/admin/forms/${d.form.id}/submissions/${d.message.id}`, shows: (d) => d.message.text, ...seeded },
  { name: 'search', route: '/admin/search', path: (d) => `/admin/search?q=${encodeURIComponent(d.message.text)}`, shows: (d) => d.form.name, ...seeded },
  { name: 'search, nothing found', route: '/admin/search', path: '/admin/search?q=zzqxnothing', ...seeded },
  { name: 'quarantine', route: '/admin/quarantine', path: (d) => `/admin/quarantine?sel=${d.held.id}`, shows: (d) => d.held.from, ...seeded },
  { name: 'quarantine, the list', route: '/admin/quarantine', path: '/admin/quarantine', shows: (d) => d.held.from, ...seeded },
  { name: 'rules', route: '/admin/rules', path: '/admin/rules', shows: (d) => d.rule.value, ...seeded },
  { name: 'waitlists', route: '/admin/waitlists', path: '/admin/waitlists', shows: (d) => d.waitlist.name, ...seeded },
  { name: 'waitlist', route: '/admin/waitlists/{id}', path: (d) => `/admin/waitlists/${d.waitlist.id}`, shows: (d) => d.waitlist.email, ...seeded },
  { name: 'waitlist, no signups', route: '/admin/waitlists/{id}', path: (d) => `/admin/waitlists/${d.emptyWaitlist.id}`, shows: (d) => d.emptyWaitlist.name, ...seeded },
  { name: 'waitlist settings', route: '/admin/waitlists/{id}/edit', path: (d) => `/admin/waitlists/${d.waitlist.id}/edit`, shows: (d) => d.waitlist.name, ...seeded },
  { name: 'new email to a waitlist', route: '/admin/waitlists/{id}/broadcast', path: (d) => `/admin/waitlists/${d.waitlist.id}/broadcast`, shows: (d) => d.waitlist.name, ...seeded },
  { name: 'email to a waitlist', route: '/admin/waitlists/{id}/broadcasts/{bid}', path: (d) => `/admin/waitlists/${d.waitlist.id}/broadcasts/${d.broadcast.id}`, shows: (d) => d.broadcast.subject, ...seeded },
  { name: 'users', route: '/admin/users', path: '/admin/users', shows: (d) => d.user.username, ...seeded },
  { name: 'tokens', route: '/admin/tokens', path: '/admin/tokens', shows: (d) => d.token.name, ...seeded },
  { name: 'consent', route: '/oauth/authorize', path: (d) => d.consent.path, shows: (d) => d.consent.client, ...seeded },
];

/** One of them, by its name. */
export const pageOf = (name: string) => pages.find((p) => p.name === name)!;

/** Which template draws the page at an address. */
export const templates: Record<string, string> = {
  '/admin/login': 'login.html', '/success': 'success.html', '404': '404.html', '/oauth/authorize': 'oauth_consent.html',
  '/admin': 'home.html', '/admin/search': 'search.html', '/admin/quarantine': 'quarantine.html', '/admin/rules': 'rules.html',
  '/admin/forms': 'dashboard.html', '/admin/forms/new': 'form_new.html', '/admin/forms/{id}': 'form_detail.html', '/admin/forms/{id}/edit': 'form_edit.html',
  '/admin/forms/{id}/connect': 'form_edit.html', '/admin/forms/{id}/fields': 'form_edit.html', '/admin/forms/{id}/spam': 'form_edit.html', '/admin/forms/{id}/after': 'form_edit.html',
  '/admin/forms/{id}/freebie': 'form_edit.html', '/admin/forms/{id}/freebie/recipients': 'recipients.html', '/f/{formID}/thanks': 'thanks.html', '/f/{formID}/thanks/{key}': 'thanks.html',
  '/admin/forms/{id}/ready': 'form_edit.html',
  '/admin/forms/{id}/after/new': 'form_step_new.html', '/admin/forms/{id}/after/new/{kind}': 'form_step.html', '/admin/forms/{id}/after/{step}': 'form_step.html',
  '/admin/forms/{formID}/submissions/{subID}': 'submission_detail.html',
  '/admin/waitlists': 'waitlists.html', '/admin/waitlists/new': 'waitlist_new.html', '/admin/waitlists/{id}': 'waitlist_detail.html', '/admin/waitlists/{id}/edit': 'waitlist_edit.html',
  '/admin/waitlists/{id}/broadcast': 'broadcast_new.html', '/admin/waitlists/{id}/broadcasts/{bid}': 'broadcast_detail.html',
  '/admin/users': 'users.html', '/admin/users/new': 'users_new.html', '/admin/tokens': 'tokens.html', '/admin/tokens/new': 'token_new.html', '/admin/skills': 'skills.html',
  '/admin/account': 'account.html', '/admin/backups': 'backups.html', '/admin/settings/branding': 'branding.html', '/admin/settings/usage': 'usage_data.html', '/admin/twenty': 'twenty.html',
};

/** What a state has to work with. `d` is what `fill` made, or in an app of its own what `seed` did. */
export interface At extends Pick<Allows, 'allowStatus'> {
  page: Page;
  app: App;
  d: Full;
}

/** A page after something was done on it, or with more in it than `pages` has. */
export interface State {
  /** The page and its state, as a test's title says it. */
  name: string;
  /** The template that draws it. */
  template: string;
  path: string | ((d: Full) => string);
  /**
   * As in `pages`, or `full` opens it on an app that `fill` has filled, which a worker's tests share, so it adds nothing
   * there; `own` on one of its own, filled by `seed`; `new` on one of its own with nothing in it.
   */
  data: PageEntry['data'] | 'full' | 'own' | 'new';
  /** Settings of an app of its own. */
  env?: Record<string, string>;
  signedOut?: true;
  status?: number;
  /** As in `pages`. */
  shows?: (d: Seeded) => string;
  /** What is done there, and that it worked. */
  act?: (at: At) => Promise<unknown>;
  /** The widths that have this state, when not all do. */
  widths?: number[];
  /** The menu and the head of the page are looked at too, and not only what is inside them. */
  frame?: true;
  /** The colours of a ready-made form, which are its owner's choice and not those of the app. */
  look?: 'light' | 'dark' | 'visitor';
  /** Another width ends what `act` did, so it is done again there. */
  again?: true;
}

const row = (page: Page, n = 0) => rows(page).nth(n);
const inbox = (d: Full) => `/admin/forms/${d.busy.id}`;
const letter = (id: keyof Full['letters']) => (d: Full) => `/admin/forms/${d.busy.id}/submissions/${d.letters[id]}`;

/** Fills in fields by their label, presses a button, and waits for words that only its answer has. */
const send = (fields: Record<string, string>, button: string, words: string | RegExp) => async ({ page }: At) => {
  await fills(page, fields);
  await main(page).getByRole('button', { name: button, exact: true }).click();
  await says(page, words);
};
/** Every field of a form that can be wrong, and is. A browser would send this address, whose mailbox has a sign too many. */
const wrongAddress = `${'a'.repeat(65)}@shop.example`;
const formMistakes = { Name: '   ', 'Send an email to': wrongAddress };
/** Has a form accept only fields of its owner's choice, sets its ready-made form up, and opens that as a visitor. */
const readyMade = (words: Words, after?: (at: At) => Promise<unknown>) => async (at: At) => {
  await choose(at.page, at.d.form.id, drawnFields);
  await setUp(at.page, at.d.form.id, words);
  await at.page.context().clearCookies();
  await at.page.goto(`/f/${at.d.form.id}/form`);
  await after?.(at);
};
/** What the page shows for a moment alone from now on, "Copied" or "Sending…", stays: nothing that waits a second or more ends it. */
const stays = (page: Page) => page.evaluate(() => {
  const real = window.setTimeout.bind(window);
  window.setTimeout = ((then: () => void, ms = 0) => (ms < 1000 ? real(then, ms) : 0)) as typeof window.setTimeout;
});
/** Has a form accept only fields of its owner's choice, with names of any length, and opens where they are chosen. */
const accepts = (rows: Row[], trap = '_honeypot') => async ({ page, d }: Pick<At, 'page' | 'd'>) => {
  await choose(page, d.form.id, rows, trap);
  await page.goto(`/admin/forms/${d.form.id}/fields`);
  await expect(fieldNames(page)).toHaveCount(rows.length);
};
const someFields: Row[] = [['name', 'text', true], ['w'.repeat(60), 'email', true], ['quantity', 'number', false], ['message', 'long', false]];
/** As it is drawn, with a name that is as long as names are. */
const aFile: Freebie = { name: `Price list 2027 for ${'Donaudampfschifffahrt'.repeat(3)}.pdf`, content: Buffer.alloc(1800 * 1024, 'a line of the price list\n') };
const aLink: Freebie = { link: 'https://boxworks.example/guide', called: 'The box guide' };
/** Has a form give this, and opens where that is chosen. */
const givesOne = (what: Freebie, words: string | RegExp) => async ({ page, d }: Pick<At, 'page' | 'd'>) => {
  await gives(page, d.form.id, what);
  await page.goto(`/admin/forms/${d.form.id}/freebie`);
  await says(page, words);
};
const removes = async (page: Page, form: string) => {
  const removed = await page.request.post(`/admin/forms/${form}/freebie/remove`, { maxRedirects: 0 });
  expect(removed.status(), 'it is removed').toBe(302);
};
/** Has it give this to somebody, and opens the page of thanks that they come to, after what is done meanwhile. */
const thanks = (what: Freebie, words: string | RegExp, meanwhile?: (at: At) => Promise<unknown>) => async (at: At) => {
  await gives(at.page, at.d.form.id, what);
  const to = await getsOne(at.page, at.d.form.id);
  await meanwhile?.(at);
  await at.page.goto(to);
  await expect(at.page.getByText(words).filter({ visible: true }).first()).toBeVisible();
};
/** Has it give this to these, whose emails are over, some failed, and opens who got it. */
const gotIt = (who: Record<string, string>[], failed: string[], words: string | RegExp) => async ({ page, app, d }: Pick<At, 'page' | 'app' | 'd'>) => {
  await gives(page, d.form.id, aFile);
  for (const typed of who) await getsOne(page, d.form.id, typed);
  await emailsEnded(page, join(app.folder, 'app.db'), `/admin/forms/${d.form.id}/freebie/recipients`, failed, words);
};
/** As they are drawn, with a name and an address as long as they may be, and one who left none. */
const people: Record<string, string>[] = [
  { name: 'Jane Doe', email: 'jane@example.com' }, { name: 'Priya Nair', email: 'priya@example.com' }, { name: 'Marc' },
  { name: 'Wolfeschlegelsteinhausenbergerdorff'.repeat(2).slice(0, 60), email: `${'elif'.repeat(15)}@${'boxworks'.repeat(7)}.example.com` },
];
/** Nobody listens there: what waits to be sent goes on waiting. */
const withEmail = { SMTP_HOST: '127.0.0.1', SMTP_PORT: '9', SMTP_FROM: 'forms@example.com', BROADCAST_MAX_ATTEMPTS: '100000' };
/** Has the form lead its visitors to a page of its owner. */
const landsElsewhere = async ({ page, d }: Pick<At, 'page' | 'd'>) => {
  await addStep(page, d.form.id, 'page', 'https://boxworks.example/thanks');
};
/** A form of ten actions, whose addresses have no place to break: its id. */
const tenActions = async ({ page }: Pick<At, 'page'>) => {
  const id = await newForm(page, { name: 'Contact' });
  for (let n = 0; n < 7; n++) await addStep(page, id, 'webhook', `https://${'w'.repeat(60)}.example.com/${'x'.repeat(200)}${n}`);
  await addStep(page, id, 'email', `${'n'.repeat(60)}@example.com`);
  await addStep(page, id, 'slack', 'https://hooks.slack.example/services/T0/9f3k');
  await addStep(page, id, 'page', `https://shop.example/${'t'.repeat(200)}`);
  return id;
};
/** Has the newest runs of a step fail: only a day of tries does that by itself. */
const fails = (app: App, form: string, step: string, times: number) => {
  const db = new DatabaseSync(join(app.folder, 'app.db'), { timeout: 5_000 });
  try {
    for (let n = 0; n < times; n++) {
      db.prepare("INSERT INTO submissions (id, form_id, data) VALUES (?, ?, '{}')").run(`failed-${n}`, form);
      db.prepare("INSERT INTO runs (id, submission_id, step_id, kind, place, state, why, tries, ended_at) VALUES (?, ?, ?, 'webhook', 1, 'failed', 'tries', 5, datetime('now'))").run(`failed-run-${n}`, `failed-${n}`, step);
    }
  } finally {
    db.close();
  }
};
/** A Twenty that is connected, and a form that saves there who writes. It ends with the worker. */
const inTwenty = async ({ page, d }: Pick<At, 'page' | 'd'>, more?: (twenty: AtTwenty) => Promise<void>): Promise<AtTwenty> => {
  const twenty = await startTwenty();
  await more?.(twenty);
  await connects(page, twenty);
  await savesPeople(page, d.form.id);
  return twenty;
};
/** The same once the key has ended, which the page of a step finds out. */
const lostTwenty = async (at: Pick<At, 'page' | 'd'>): Promise<AtTwenty> => {
  const twenty = await inTwenty(at);
  await twenty.endsKey(twenty.key);
  await write(at.page, at.d.form.id, [{ name: 'Ada Lovelace', email: 'ada@example.com', message: 'A question' }]);
  await comes(at.page, button(at.page, 'Connect again'), { at: '/admin/twenty' });
  return twenty;
};
/** Opens the page of an action that an agent added and nobody turned on, and says which it is. */
const waitingAction = async (at: At, ...one: [kind: 'email' | 'slack' | 'webhook' | 'twenty', target: string, more?: { tag?: string; fields?: string }]): Promise<string> => {
  const id = agentAdds(join(at.app.folder, 'app.db'), at.d.form.id, ...one);
  await at.page.goto(`/admin/forms/${at.d.form.id}/after/${id}/turn-on`);
  await expect(button(at.page, 'Turn it on')).toBeVisible();
  return id;
};

/** As many tags as a message has, each as long as one may be and without a place to break. */
const tenTags = Array.from({ length: 10 }, (_, n) => `${'w'.repeat(39)}${n}`);
/** Has the message of `seed` have these tags, beside two others with some of them, and opens its form's list or, with a name, those with that tag. */
const hasTags = (names: string[], only?: string) => async ({ page, app, d }: At) => {
  await write(page, d.form.id, [{ name: 'Ada Lovelace', email: 'ada@example.com', message: 'A question' }, { name: 'Kenji', message: 'Another question' }]);
  await tag(page, d.message.id, ...names);
  beside(join(app.folder, 'app.db'), (db) => {
    // One by an agent, which has no page to set it on.
    db.prepare("UPDATE tags SET by_agent = 1 WHERE submission_id = ? AND name = ?").run(d.message.id, names[0]!);
    db.prepare("INSERT INTO tags (submission_id, form_id, key, name, tagged_at) SELECT id, form_id, 'urgent', 'urgent', datetime('now') FROM submissions WHERE form_id = ? AND is_held = 0 AND id <> ?").run(d.form.id, d.message.id);
  });
  await page.goto(`/admin/forms/${d.form.id}${only === undefined ? '' : `?tag=${encodeURIComponent(only)}`}`);
};
const drawnTags = ['sales lead', 'big order', 'soap & boxes'];
/** Opens the message of `seed` with these tags. */
const messageWith = (names: string[]) => async (at: At) => {
  await hasTags(names)(at);
  await at.page.goto(`/admin/forms/${at.d.form.id}/submissions/${at.d.message.id}`);
  await expect(main(at.page).getByRole('button', { name: /^Remove tag / })).toHaveCount(names.length);
  await expect(main(at.page).getByText('by agent')).toHaveCount(1);
};
/** Presses something that is asked about first, and leaves the question open. */
const asks = (button: string | RegExp) => async ({ page }: At) => {
  await main(page).getByRole('button', { name: button }).first().click();
  await expect(page.getByRole('dialog').getByRole('button', { name: 'Cancel' })).toBeVisible();
};
/** Sends a form from a page of this site, as a visitor's browser does. */
const submits = (path: string, fields: Record<string, string>, status: number) => async ({ page, allowStatus }: At) => {
  allowStatus(status);
  await page.evaluate(({ path, fields }) => {
    document.body.innerHTML = `<form method="post" action="${path}">${Object.entries(fields).map(([name, value]) => `<input name="${name}" value="${value}">`).join('')}</form>`;
    document.forms[0]!.submit();
  }, { path, fields });
  await page.waitForURL(`**${path}`);
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
};
type Leaving = Pick<At, 'page' | 'app'> & { d: Pick<Seeded, 'waitlist'> };
/** How the last reports of an install stand, as internal/store/usage_data.go keeps them: the first of December 15, and what is said below it. */
const report = '{\n  "version": "4.0.0",\n  "forms": 4,\n  "messages": 214,\n  "features": ["waitlists", "agents"]\n}'; // as drawn
const ofDecember15 = { usage_data_sent: report, usage_data_sent_at: '2026-12-15 09:30:00' };
const reports = {
  none: { stands: {}, shown: false, says: 'Nothing has been sent yet. The first one goes out within an hour.' },
  arrived: { stands: { ...ofDecember15, usage_data_arrived: 'yes', usage_data_turn: 'zz', usage_data_tried: '2026-12-15 09:30:00' }, shown: true, says: '' },
  unknown: { stands: { usage_data_going: report, usage_data_turn: 'zz', usage_data_tried: '2026-12-15 09:30:00' }, shown: true, says: 'We don’t know whether the last one arrived. It is tried again within a day.' },
  'not gone': { stands: { usage_data_turn: 'zz', usage_data_tried: '2026-12-22 10:00:00' }, shown: false, says: 'The last one couldn’t be sent. It is tried again within a day.' },
  'arrived, and the next not gone': { stands: { ...ofDecember15, usage_data_turn: 'zz', usage_data_tried: '2026-12-22 10:00:00' }, shown: true, says: 'The one after it couldn’t be sent. It is tried again within a day.' },
};
/** Turns the usage data of an install on, and has its last reports stand so. */
const reported = (how: keyof typeof reports) => async ({ page, app }: Pick<At, 'page' | 'app'>) => {
  const { stands, shown, says: sentence } = reports[how];
  await main(page).getByRole('switch', { name: 'Send usage data' }).click();
  await expect(main(page).getByRole('switch', { name: 'Send usage data' })).toHaveAttribute('aria-checked', 'true');
  const db = new DatabaseSync(join(app.folder, 'app.db'), { timeout: 5_000 });
  for (const [name, value] of Object.entries(stands)) db.prepare('INSERT OR REPLACE INTO settings (name, value) VALUES (?, ?)').run(name, value);
  db.close();
  await page.reload();
  if (sentence) await says(page, sentence);
  await expect(main(page).locator('pre')).toHaveCount(shown ? 1 : 0);
  if (!shown) return;
  await says(page, 'last sent, December 15');
  const box = main(page).locator('pre');
  expect(await box.textContent()).toBe(report);
  if (sentence) expect((await main(page).getByText(sentence).boundingBox())!.y, 'it stands below the report').toBeGreaterThan((await box.boundingBox())!.y);
};

/** Opens the link by which the one person of the waitlist leaves it, with the key that an email would have made. */
const leaves = async ({ page, app, d }: Leaving, everyone = false) => {
  const db = new DatabaseSync(join(app.folder, 'app.db'), { timeout: 5_000 });
  const { changes } = db.prepare('UPDATE waitlist_entries SET leave_key = ? WHERE waitlist_id = ? AND email = ?').run('zz-key-of-one-person-00', d.waitlist.id, d.waitlist.email);
  db.close();
  expect(changes, 'the person is on the waitlist').toBe(1);
  // Somebody else is there too, unless everyone is to leave.
  if (!everyone) await page.request.post(`/w/${d.waitlist.id}`, { form: { email: 'stays@example.com', name: 'Stays' }, headers: { 'x-forwarded-for': '2001:db8:2::1' }, maxRedirects: 0 });
  await page.goto(`/w/${d.waitlist.id}/leave/zz-key-of-one-person-00`);
  await says(page, `You get no more emails about ${d.waitlist.name}.`);
};
/** The same, and presses the button. */
export const hasLeft = async (at: Leaving, everyone = false) => {
  await leaves(at, everyone);
  await main(at.page).getByRole('button', { name: 'Leave the list' }).click();
  await says(at.page, `${at.d.waitlist.email} gets no more emails about ${at.d.waitlist.name}.`);
};
/** Takes a table away from under the app, as a data file does that is damaged. */
export const takeAway = (app: App, table: string) => {
  const db = new DatabaseSync(join(app.folder, 'app.db'), { timeout: 5_000 });
  db.exec(`PRAGMA foreign_keys = OFF; PRAGMA legacy_alter_table = ON; ALTER TABLE ${table} RENAME TO ${table}_away`);
  db.close();
};
/** The same, and what the open page answers then. */
const breaks = (table: string, status = 200) => async ({ page, app, allowStatus }: At) => {
  if (status >= 400) allowStatus(status);
  takeAway(app, table);
  expect((await page.reload())?.status()).toBe(status);
};

/**
 * The states of the pages that `pages` does not have. A new branch of a template, a new field that can be wrong and a
 * new route go in here or there, or every-page.spec.ts fails.
 */
export const states: State[] = [
  // The pages without a menu.
  { name: 'sign in, too many wrong tries', template: 'login.html', path: '/admin/login', data: 'full', signedOut: true, act: async (at) => {
    // From an address of its own, so that nobody else is locked out.
    const headers = { 'x-forwarded-for': `2001:db8::${randomBytes(2).toString('hex')}` };
    await at.page.setExtraHTTPHeaders(headers);
    for (let i = 0; i < 5; i++) {
      const wrong = await at.page.request.post('/admin/login', { headers, form: { username: 'admin', password: 'wrong' }, maxRedirects: 0 });
      expect(wrong.headers()['location'], 'a wrong try').toContain('error');
    }
    at.allowStatus(429);
    await signsIn(at.page);
    await says(at.page, 'Try again in 15 minutes.');
  } },
  { name: 'sign in, the data can not be read', template: 'login.html', path: '/admin/login', data: 'own', signedOut: true, act: async (at) => {
    await breaks('sessions')(at);
    at.allowStatus(500);
    await signsIn(at.page);
    await says(at.page, 'Something went wrong. Try again.');
  } },
  { name: 'sign in, after a restore', template: 'login.html', path: '/admin/backups', data: 'new', act: async ({ page }) => {
    const copy = await (await page.request.get('/admin/backups/export')).body();
    await main(page).locator('input[type=file]').setInputFiles({ name: 'copy.db', mimeType: 'application/octet-stream', buffer: copy });
    await main(page).getByRole('button', { name: 'Restore this copy' }).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Restore this copy' }).click();
    await says(page, 'Everything is back as it was when the copy was made.');
  } },
  { name: 'a form that is gone', template: 'form_gone.html', path: '/success', data: 'full', signedOut: true, act: submits('/f/gone', { message: 'Hello' }, 404) },
  { name: 'a message without what is needed', template: 'form_gone.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await accepts(someFields)(at);
    await at.page.context().clearCookies(); // a visitor
    await at.page.goto('/success');
    await submits(`/f/${at.d.form.id}`, { quantity: 'many' }, 422)(at);
  } },
  { name: 'a waitlist that does not take an address', template: 'form_gone.html', path: '/success', data: 'full', signedOut: true, act: async (at) => submits(`/w/${at.d.crowd.id}`, { email: 'nobody' }, 400)(at) },
  { name: 'a ready-made form, as it is made', template: 'public_form.html', path: (d) => `/f/${d.form.id}/form`, data: 'seeded', signedOut: true, look: 'light' },
  { name: 'a ready-made form, dark', template: 'public_form.html', path: '/admin/forms', data: 'own', look: 'dark', act: readyMade({ ...drawn, colours: 'dark' }) },
  { name: 'a ready-made form, with errors', template: 'public_form.html', path: '/admin/forms', data: 'own', look: 'visitor', act: readyMade({ ...drawn, colours: 'visitor' }, async ({ page, allowStatus }) => {
    allowStatus(422);
    await fillIn(page, { ...typed, Name: '', Email: 'kenji@' });
    await press(page).click();
    await expect(page.getByText(isMissing, { exact: true })).toBeVisible();
    await expect(page.getByText(isNoAddress, { exact: true })).toBeVisible();
  }) },
  { name: 'a ready-made form that was not sent', template: 'public_form.html', path: '/admin/forms', data: 'own', look: 'visitor', act: readyMade({ ...drawn, colours: 'visitor' }, async ({ page, app, allowStatus }) => {
    allowStatus(500);
    const db = new DatabaseSync(join(app.folder, 'app.db'), { timeout: 5_000 });
    db.exec("CREATE TRIGGER takes_nothing BEFORE INSERT ON submissions BEGIN SELECT RAISE(ABORT, 'full'); END");
    db.close();
    await fillIn(page);
    await press(page).click();
    await expect(page.getByText('It was not sent.')).toBeVisible();
  }) },
  { name: 'a ready-made form, on its way', template: 'public_form.html', path: '/admin/forms', data: 'own', look: 'visitor', act: readyMade({ ...drawn, colours: 'visitor' }, async ({ page, d }) => {
    await page.route(`**/f/${d.form.id}`, () => {}); // it is never answered
    await fillIn(page);
    await stays(page);
    await press(page).click();
    await expect(page.getByRole('button', { name: 'Sending…', exact: true })).toBeDisabled();
  }) },
  { name: 'a ready-made form, sent', template: 'public_form.html', path: '/admin/forms', data: 'own', look: 'visitor', act: readyMade({ ...drawn, colours: 'visitor' }, async ({ page }) => {
    await fillIn(page);
    await press(page).click();
    await thanked(page);
  }) },
  { name: 'a ready-made form that is closed', template: 'public_form.html', path: '/f/gone/form', data: 'full', signedOut: true, status: 404, look: 'visitor' },
  { name: 'a ready-made form that can not be read', template: 'public_form.html', path: (d) => `/f/${d.form.id}/form`, data: 'own', look: 'visitor', act: breaks('form_fields', 500) },
  { name: 'the address of a form, opened', template: 'form_gone.html', path: '/f/gone', data: 'full', signedOut: true, status: 405 },
  { name: 'leave a waitlist', template: 'leave.html', path: '/success', data: 'own', signedOut: true, act: (at) => leaves(at) },
  { name: 'leave a waitlist, done', template: 'leave.html', path: '/success', data: 'own', signedOut: true, act: (at) => hasLeft(at) },
  { name: 'leave a waitlist, and back on it', template: 'leave.html', path: '/success', data: 'own', signedOut: true, act: async (at) => {
    await hasLeft(at);
    await main(at.page).getByRole('button', { name: 'Join again' }).click();
    await says(at.page, 'You are back on the list');
  } },
  { name: 'leave a waitlist, by a link that is not valid', template: 'leave.html', path: '/w/gone/leave/nobody', data: 'full', signedOut: true, status: 404 },
  { name: 'something went wrong', template: '500.html', path: '/admin/rules', data: 'own', act: breaks('filter_rules', 500) },

  // What a form gives, where its visitor comes to.
  { name: 'thanks, with a file', template: 'thanks.html', path: '/admin/forms', data: 'own', act: thanks(aFile, 'Here is your freebie.') },
  { name: 'thanks, with a file that goes by email too', template: 'thanks.html', path: '/admin/forms', data: 'own', env: withEmail, act: async (at) => {
    await thanks(aFile, 'Here is your freebie.')(at);
    await expect(at.page.getByText('We also send it to elif@example.com.')).toBeVisible();
  } },
  { name: 'thanks, with a link', template: 'thanks.html', path: '/admin/forms', data: 'own', act: thanks(aLink, 'The box guide') },
  { name: 'thanks, after the 30 days', template: 'thanks.html', path: '/admin/forms', data: 'own', act: thanks(aFile, /fill in the form again/i, async ({ app, allowStatus }) => {
    [404, 410].forEach(allowStatus);
    const db = new DatabaseSync(join(app.folder, 'app.db'), { timeout: 5_000 });
    db.exec("UPDATE gifts SET until = '2020-01-01 00:00:00'");
    db.close();
  }) },
  { name: 'thanks, what was given is removed', template: 'thanks.html', path: '/admin/forms', data: 'own', act: thanks(aFile, 'This is no longer given', async ({ page, d, allowStatus }) => {
    [404, 410].forEach(allowStatus);
    await removes(page, d.form.id);
  }) },

  // The same with "Made with Formward" under it (T44), and where that is switched.
  { name: 'the name before visitors, shown', template: 'branding.html', path: '/admin/settings/branding', data: 'own', act: async ({ page }) => {
    await main(page).getByRole('switch', { name: /Made with Formward/ }).click();
    await expect(main(page).getByRole('switch', { name: /Made with Formward/ })).toHaveAttribute('aria-checked', 'true');
  } },
  // What an install sends once a week (T70 of phase 6, settings.analytics.on), before the first one, and with each end of the last one.
  { name: 'the usage data, on and nothing sent', template: 'usage_data.html', path: '/admin/settings/usage', data: 'new', act: reported('none') },
  { name: 'the usage data, on and sent', template: 'usage_data.html', path: '/admin/settings/usage', data: 'new', act: reported('arrived') },
  { name: 'the usage data, on and never left', template: 'usage_data.html', path: '/admin/settings/usage', data: 'new', act: reported('not gone') },
  { name: 'the usage data, on, sent, and the next never left', template: 'usage_data.html', path: '/admin/settings/usage', data: 'new', act: reported('arrived, and the next not gone') },
  { name: 'the usage data, on, and nobody knows whether it arrived', template: 'usage_data.html', path: '/admin/settings/usage', data: 'new', act: reported('unknown') },
  { name: 'thanks of a form, with our name', template: 'thanks.html', path: '/admin/forms', data: 'own', act: async ({ page, d }) => {
    await showsName(page, true);
    await page.goto(`/f/${d.form.id}/thanks`);
    await expect(page.getByText('Made with Formward')).toBeVisible();
  } },
  { name: 'thanks, with a file and our name', template: 'thanks.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await showsName(at.page, true);
    await thanks(aFile, 'Made with Formward')(at);
  } },
  { name: 'the ready-made form, with our name', template: 'public_form.html', path: '/admin/forms', data: 'own', look: 'light', act: async ({ page, d }) => {
    await showsName(page, true);
    await page.goto(`/f/${d.form.id}/form`);
    await expect(page.getByText('Made with Formward')).toBeVisible();
  } },
  { name: 'leave a waitlist, with our name', template: 'leave.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await showsName(at.page, true);
    await leaves(at);
    await expect(at.page).toHaveTitle('Unsubscribe — Formward');
    await expect(main(at.page).getByText('Formward', { exact: true })).toBeVisible();
  } },

  // The frame.
  { name: 'the frame', template: 'base.html', path: '/admin/users', data: 'full', frame: true },
  { name: 'the menu, open on a phone', template: 'base.html', path: '/admin/users', data: 'full', widths: [390, 320], again: true, act: async ({ page }) => {
    await openMenu(page);
    await expect(place(page, 'Home'), 'the menu has come in').toBeInViewport({ ratio: 1 });
  } },
  { name: 'the menu, narrow', template: 'base.html', path: '/admin/users', data: 'full', widths: [1280, 768], frame: true, act: async ({ page }) => {
    const menu = page.getByRole('navigation').first();
    await menuButton(page).click();
    await expect.poll(async () => (await menu.boundingBox())!.width).toBeLessThan(100);
  } },

  // Overview and the forms.
  { name: 'home, a busy app', template: 'home.html', path: '/admin?range=90', data: 'full' },
  { name: 'home, a row pointed at', template: 'home.html', path: '/admin', data: 'full', again: true, act: ({ page }) => row(page).hover() },
  { name: 'home, some of it can not be read', template: 'home.html', path: '/admin', data: 'own', act: async (at) => {
    await breaks('submissions')(at);
    await says(at.page, 'Some data could not be loaded');
  } },
  { name: 'home, a waitlist and no form', template: 'home.html', path: '/admin', data: 'new', act: async ({ page }) => {
    await page.request.post('/admin/waitlists/new', { form: { name: 'Launch' }, maxRedirects: 0 });
    await page.reload();
    await says(page, 'No forms yet.');
  } },
  { name: 'forms, a busy one', template: 'dashboard.html', path: '/admin/forms', data: 'full' },
  { name: 'new form, with mistakes', template: 'form_new.html', path: '/admin/forms/new', data: 'full', act: send(formMistakes, 'Create form', 'Type a name, so you can tell your forms apart.') },
  { name: 'new form, sent from a page of before an update', template: 'form_new.html', path: '/admin/forms/new', data: 'full', act: async (at) => {
    // That page had two fields more, and what stands in them is not dropped without a word.
    await main(at.page).locator('form').evaluate((form) => {
      for (const [name, value] of [['redirect', 'shop.example/thanks'], ['webhook_url', 'ftp://hooks.example/x']]) form.append(Object.assign(document.createElement('input'), { type: 'hidden', name, value }));
    });
    await send({ Name: 'Contact' }, 'Create form', 'Webhook URL must use http or https.')(at);
    await says(at.page, 'Redirect must be a full http(s) URL');
  } },
  { name: 'form settings, no messages', template: 'form_edit.html', path: (d) => `/admin/forms/${d.emptyForm.id}/edit`, data: 'seeded' },
  { name: 'form connect, with a landing page', template: 'form_edit.html', path: (d) => `${inbox(d)}/connect`, data: 'full' },
  { name: 'form settings, one message', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async ({ page, d }) => {
    await write(page, d.emptyForm.id, [{ name: 'Ada', message: 'A question' }]);
    await page.goto(`/admin/forms/${d.emptyForm.id}/edit`);
    await says(page, 'Its 1 message goes with it, and the address stops working.');
  } },
  { name: 'form ready-made, with mistakes', template: 'form_edit.html', path: (d) => `${inbox(d)}/ready`, data: 'full', act: send({ Title: 'x'.repeat(201), Button: 'y'.repeat(201), 'Thank-you text': 'z'.repeat(201) }, 'Save changes', 'At most 200 characters.') },
  { name: 'form ready-made, in dark', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async ({ page, d }) => {
    await choose(page, d.form.id, drawnFields);
    await setUp(page, d.form.id, { ...drawn, colours: 'dark' });
    await page.goto(`/admin/forms/${d.form.id}/ready`);
    await expect(main(page).getByRole('radio', { name: 'Dark', exact: true })).toBeChecked();
    await expect(page.frameLocator('iframe[title=Preview]').locator('body'), 'the preview').toHaveCSS('background-color', 'rgb(18, 35, 46)');
  } },
  { name: 'form ready-made, with our name', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async ({ page, d }) => {
    await showsName(page, true);
    await choose(page, d.form.id, drawnFields);
    await setUp(page, d.form.id, drawn);
    await page.goto(`/admin/forms/${d.form.id}/ready`);
    await expect(page.frameLocator('iframe[title=Preview]').getByText('Made with Formward')).toBeVisible();
  } },
  { name: 'form ready-made, its code copied', template: 'form_edit.html', path: (d) => `${inbox(d)}/ready`, data: 'full', act: async ({ page, app }) => {
    await page.context().grantPermissions(['clipboard-read', 'clipboard-write'], { origin: app.url });
    await stays(page);
    await button(page, 'Copy the code').click();
    await expect(button(page, 'Copied')).toBeVisible();
  } },
  { name: 'form settings, with mistakes', template: 'form_edit.html', path: (d) => `${inbox(d)}/edit`, data: 'full', act: send({ Name: '   ', 'Send an email to': wrongAddress }, 'Save changes', 'Type a name, so you can tell your forms apart.') },
  { name: 'form after a submit, several', template: 'form_edit.html', path: (d) => `${inbox(d)}/after`, data: 'full', act: ({ page }) => expect(steps(page), 'an email, a chat and a page').toHaveCount(3) },
  { name: 'form after a submit, ten with one off and one failing', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    const id = await tenActions(at);
    const [first, , third] = await stepsOf(at.page, id);
    await at.page.request.post(`/admin/forms/${id}/after/${first}/on`, { form: { on: 'false' }, maxRedirects: 0 });
    fails(at.app, id, third!, 3);
    await at.page.goto(`/admin/forms/${id}/after`);
    await says(at.page, 'failing');
    await says(at.page, 'off');
  } },
  { name: 'form after a submit, an action that is gone', template: 'form_edit.html', path: (d) => `/admin/forms/${d.form.id}/after`, data: 'own', act: async ({ page, d }) => {
    const id = await addStep(page, d.form.id, 'webhook', `https://crm.example/${'w'.repeat(200)}`);
    await page.goto(`/admin/forms/${d.form.id}/after`);
    await page.request.post(`/admin/forms/${d.form.id}/after/${id}/remove`, { maxRedirects: 0 });
    await main(page).getByRole('button', { name: /^Move up/ }).first().click();
    await says(page, 'This action is no longer there');
  } },
  { name: 'form after a submit, the list can\'t be read', template: 'form_edit.html', path: (d) => `/admin/forms/${d.form.id}/after`, data: 'own', act: async (at) => {
    await addStep(at.page, at.d.form.id, 'webhook', 'https://crm.example/hook');
    const db = new DatabaseSync(join(at.app.folder, 'app.db'), { timeout: 5_000 });
    db.exec("UPDATE steps SET place = 'zz'"); // without the table the form itself can't be read
    db.close();
    await at.page.reload();
    await says(at.page, "The actions can't be read right now. Try again.");
  } },
  { name: 'a new action, with a page in the list', template: 'form_step_new.html', path: (d) => `${inbox(d)}/after/new`, data: 'full', act: ({ page }) => says(page, 'Already in the list') },
  { name: 'a new action, ten in the list', template: 'form_step_new.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await at.page.goto(`/admin/forms/${await tenActions(at)}/after/new`);
    await expect(main(at.page).getByRole('link', { name: 'Send an email' })).toHaveCount(0);
  } },
  ...(['email', 'slack', 'discord', 'waitlist', 'page'] as const).map((kind): State => ({ name: `a new action, ${kind}`, template: 'form_step.html', path: (d) => `/admin/forms/${d.form.id}/after/new/${kind}`, data: 'seeded' })),
  { name: 'a new action, waitlist, with none yet', template: 'form_step.html', path: '/admin/forms', data: 'new', act: async ({ page }) => {
    await page.goto(`/admin/forms/${await newForm(page, { name: 'Contact' })}/after/new/waitlist`);
    await expect(main(page).locator('a[href="/admin/waitlists/new"]')).toBeVisible();
    await expect(main(page).getByRole('button', { name: 'Save action' })).toHaveCount(0);
  } },
  { name: 'an action, waitlist, with a long name', template: 'form_step.html', path: '/admin/forms', data: 'own', act: async ({ page, d }) => {
    const id = await addStep(page, d.form.id, 'waitlist', await newWaitlist(page, { name: 'w'.repeat(200) }));
    await page.goto(`/admin/forms/${d.form.id}/after/${id}`);
    await expect(field(page, 'Waitlist').locator('option:checked')).toHaveText('w'.repeat(200));
  } },
  { name: 'an action, its waitlist is gone', template: 'form_step.html', path: '/admin/forms', data: 'own', act: async ({ page, d }) => {
    const id = await addStep(page, d.form.id, 'waitlist', d.emptyWaitlist.id);
    await deletesWaitlist(page, d.emptyWaitlist.id);
    await page.goto(`/admin/forms/${d.form.id}/after/${id}`);
    await says(page, 'This waitlist is gone. Choose another');
  } },
  { name: 'an action, waitlist, one that went meanwhile', template: 'form_step.html', path: (d) => `/admin/forms/${d.form.id}/after/new/waitlist`, data: 'own', act: async ({ page, d }) => {
    await field(page, 'Waitlist').selectOption(d.emptyWaitlist.id);
    await deletesWaitlist(page, d.emptyWaitlist.id);
    await main(page).getByRole('button', { name: 'Save action' }).click();
    await expect(field(page, 'Waitlist')).toHaveAttribute('aria-invalid', 'true');
  } },
  { name: 'form after a submit, with waitlists', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async ({ page, d }) => {
    await addStep(page, d.form.id, 'waitlist', await newWaitlist(page, { name: 'w'.repeat(200) }));
    await addStep(page, d.form.id, 'waitlist', d.emptyWaitlist.id);
    await deletesWaitlist(page, d.emptyWaitlist.id);
    await page.goto(`/admin/forms/${d.form.id}/after`);
    await expect(main(page).locator('li.step').filter({ hasText: 'Add to a waitlist' })).toHaveCount(2);
    await says(page, 'waitlist is gone');
    await expect(steps(page).filter({ hasText: 'waitlist is gone' }), 'S9 of the QA round: it looks like one that fails').toContainText('failing');
  } },
  { name: 'an action, with a mistake', template: 'form_step.html', path: (d) => `/admin/forms/${d.form.id}/after/new/slack`, data: 'seeded', act: send({ 'Webhook address': `hooks.example.com/${'w'.repeat(200)}` }, 'Save action', /Start the address with https:\/\//) },
  { name: 'an action, tested and not saved', template: 'form_step.html', path: (d) => `/admin/forms/${d.form.id}/after/new/webhook`, data: 'seeded', act: send({ Address: `http://127.0.0.1:9/${'w'.repeat(200)}` }, 'Send a test', /The test did not arrive\./) },
  { name: 'an action, tested, and it arrived', template: 'form_step.html', path: (d) => `/admin/forms/${d.form.id}/after/new/webhook`, data: 'seeded', act: async (at) => {
    const hook = await aHook();
    try {
      await send({ Address: `${hook.url}/${'w'.repeat(200)}` }, 'Send a test', /The test arrived\. The address answered in \d+\.\d seconds?\./)(at);
    } finally {
      await hook.stop();
    }
  } },
  { name: 'Twenty, with an address that is none', template: 'twenty.html', path: '/admin/twenty', data: 'seeded', act: send({ 'Address of your Twenty': `crm.example.com/${'w'.repeat(200)}`, 'API key': 'zz' }, 'Connect', /Start the address with https:\/\//) },
  { name: 'Twenty, with a key that it does not take', template: 'twenty.html', path: '/admin/twenty', data: 'own', act: async (at) => send({ 'Address of your Twenty': (await startTwenty()).at, 'API key': 'zz-other.key.typed' }, 'Connect', 'Connect Twenty')(at) },
  { name: 'Twenty, connected', template: 'twenty.html', path: '/admin/twenty', data: 'own', act: async (at) => {
    const twenty = await startTwenty();
    await connects(at.page, twenty, await twenty.keyUntil('2099-01-02T00:00:00Z'));
    await savesPeople(at.page, at.d.form.id);
    await at.page.goto('/admin/twenty');
    await says(at.page, /January 2/);
  } },
  { name: 'Twenty, a question before it is disconnected', template: 'twenty.html', path: '/admin/twenty', data: 'own', act: async (at) => {
    await inTwenty(at);
    await at.page.goto('/admin/twenty');
    await asks('Disconnect')(at);
  } },
  { name: 'Twenty, the key does not hold any more', template: 'twenty.html', path: '/admin/twenty', data: 'own', act: async (at) => { await lostTwenty(at); } },
  { name: 'Twenty, connected again with one that was missed', template: 'twenty.html', path: '/admin/twenty', data: 'own', act: async (at) => {
    const twenty = await lostTwenty(at);
    await field(at.page, 'API key').fill(await twenty.newKey());
    await button(at.page, 'Connect again').click();
    await says(at.page, 'Connected to Twenty.');
    await comes(at.page, button(at.page, /^Try .*1.* again$/), { at: '/admin/twenty' });
  } },
  { name: 'form after a submit, Twenty lost', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await lostTwenty(at);
    await at.page.goto(`/admin/forms/${at.d.form.id}/after`);
    await says(at.page, /Twenty no longer accepts the API key/);
  } },
  { name: 'a new action, what goes where in Twenty', template: 'form_step_twenty.html', path: '/admin/twenty', data: 'own', act: async (at) => {
    const twenty = await startTwenty();
    await twenty.addsField('budget', 'Budget'.repeat(20));
    await choose(at.page, at.d.form.id, someFields);
    await at.page.goto(`/admin/forms/${at.d.form.id}/after/new/twenty`);
    await field(at.page, 'Address of your Twenty').fill(twenty.at);
    await field(at.page, 'API key').fill(twenty.key);
    await button(at.page, 'Connect').click();
    await says(at.page, 'What goes where');
  } },
  { name: 'an action, a field that is gone from Twenty', template: 'form_step_twenty.html', path: '/admin/twenty', data: 'own', act: async (at) => {
    const twenty = await inTwenty(at, (one) => one.addsField('budget', 'Budget'));
    const [step] = (await stepsOf(at.page, at.d.form.id)).slice(-1);
    await at.page.goto(`/admin/forms/${at.d.form.id}/after/${step}`);
    await main(at.page).getByRole('combobox').nth(5).selectOption({ label: 'Budget' });
    await button(at.page, 'Save action').click();
    await says(at.page, 'Saved.');
    await twenty.removesField('budget');
    await at.page.goto(`/admin/forms/${at.d.form.id}/after/${step}`);
    await says(at.page, /Budget/);
  } },
  { name: 'an action, one place in Twenty chosen twice', template: 'form_step_twenty.html', path: '/admin/twenty', data: 'own', act: async (at) => {
    await inTwenty(at);
    const [step] = (await stepsOf(at.page, at.d.form.id)).slice(-1);
    await at.page.goto(`/admin/forms/${at.d.form.id}/after/${step}`);
    await main(at.page).getByRole('combobox').nth(1).selectOption({ label: 'Email' });
    await button(at.page, 'Save action').click();
    await expect(main(at.page).locator('select[aria-invalid="true"]').first()).toBeVisible();
  } },
  { name: 'an action, a question before it is removed', template: 'form_step.html', path: '/admin/forms', data: 'own', act: async (at) => {
    const id = await addStep(at.page, at.d.form.id, 'webhook', 'https://crm.example/hook');
    await at.page.goto(`/admin/forms/${at.d.form.id}/after/${id}`);
    await asks('Remove')(at);
  } },
  { name: 'an action, for a tag', template: 'form_step.html', path: '/admin/forms', data: 'own', act: async (at) => {
    const id = await addStep(at.page, at.d.form.id, 'slack', 'https://hooks.example.com/services/zz9f3k');
    beside(join(at.app.folder, 'app.db'), (db) => {
      const tags = db.prepare('INSERT INTO tags (submission_id, form_id, key, name) VALUES (?, ?, ?, ?)');
      for (const one of ['sales lead', 'support', 'w'.repeat(40)]) tags.run(at.d.message.id, at.d.form.id, one, one);
    });
    await at.page.goto(`/admin/forms/${at.d.form.id}/after/${id}`);
    await main(at.page).getByText('Only messages with a tag').click();
    await field(at.page, 'Tag').fill('sales lead');
    await button(at.page, 'Save action').click();
    await says(at.page, 'Saved.');
    await at.page.goto(`/admin/forms/${at.d.form.id}/after/${id}`);
    await expect(field(at.page, 'Tag')).toHaveValue('sales lead');
    await says(at.page, /Used on this form: .*sales lead/);
  } },
  { name: 'an action, a tag that is none', template: 'form_step.html', path: (d) => `/admin/forms/${d.form.id}/after/new/email`, data: 'seeded', act: async ({ page }) => {
    await field(page, 'To').fill('sales@example.com');
    await main(page).getByText('Only messages with a tag').click();
    await button(page, 'Save action').click();
    await says(page, 'Type a tag, or choose "Every message".');
    await expect(field(page, 'Tag')).toHaveAttribute('aria-invalid', 'true');
  } },
  { name: 'an action, for a tag that is none, in Twenty', template: 'form_step_twenty.html', path: '/admin/twenty', data: 'own', act: async (at) => {
    await inTwenty(at);
    const [step] = (await stepsOf(at.page, at.d.form.id)).slice(-1);
    await at.page.goto(`/admin/forms/${at.d.form.id}/after/${step}`);
    await main(at.page).getByText('Only messages with a tag').click();
    await field(at.page, 'Tag').fill('<b>');
    await button(at.page, 'Save action').click();
    await expect(field(at.page, 'Tag')).toHaveAttribute('aria-invalid', 'true');
    await expect(field(at.page, 'Tag')).toHaveValue('<b>');
  } },
  { name: 'form after a submit, one that waits for a person', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await addStep(at.page, at.d.form.id, 'email', 'sales@example.com');
    agentAdds(join(at.app.folder, 'app.db'), at.d.form.id, 'webhook', `https://hooks.example.net/${'w'.repeat(200)}`);
    agentAdds(join(at.app.folder, 'app.db'), at.d.form.id, 'slack', 'https://hooks.example.com/services/T0', { tag: 'sales lead' });
    await at.page.goto(`/admin/forms/${at.d.form.id}/after`);
    await expect(main(at.page).getByRole('link', { name: /^Look at it/ })).toHaveCount(2);
    await says(at.page, 'Nothing goes there until you turn it on.');
  } },
  { name: 'form after a submit, one is turned on', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await waitingAction(at, 'webhook', 'https://hooks.example.net/orders');
    await button(at.page, 'Turn it on').click();
    await says(at.page, 'It is on. New messages go to hooks.example.net from now on.');
  } },
  { name: 'an action that waits for a person', template: 'form_step_waits.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await waitingAction(at, 'webhook', 'https://hooks.example.net/orders');
    await says(at.page, 'Do you know this address?');
  } },
  { name: 'an action that waits, with a long address and a tag', template: 'form_step_waits.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await waitingAction(at, 'slack', `https://hooks.example.com/services/${'w'.repeat(900)}`, { tag: 'w'.repeat(40) });
    await says(at.page, 'w'.repeat(900));
  } },
  { name: 'an action that waits, for Twenty', template: 'form_step_waits.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await waitingAction(at, 'twenty', '', { fields: '{"rows":[{"from":"email","to":"email"},{"from":"message","to":"note"}]}' });
    await says(at.page, /note/i);
  } },
  { name: 'an action that waits, changed since it was opened', template: 'form_step_waits.html', path: '/admin/forms', data: 'own', act: async (at) => {
    const id = await waitingAction(at, 'webhook', 'https://hooks.example.net/orders');
    agentChanges(join(at.app.folder, 'app.db'), id, 'https://other.example/zz-new');
    await button(at.page, 'Turn it on').click();
    await says(at.page, 'https://other.example/zz-new');
    await expect(button(at.page, 'Turn it on')).toBeVisible();
  } },
  { name: 'form freebie, a link that waits for a person', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    linkWaits(join(at.app.folder, 'app.db'), at.d.form.id, `https://files.example.net/${'w'.repeat(200)}`, 'N'.repeat(200), 'S'.repeat(200), `Hi {{name}},\n\n${'T'.repeat(300)}\n\n${'here is what you asked for. '.repeat(60)}`);
    await at.page.goto(`/admin/forms/${at.d.form.id}/freebie`);
    await expect(button(at.page, 'Turn it on')).toBeVisible();
  } },
  { name: 'form freebie, a link that waits beside the one that is given', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await gives(at.page, at.d.form.id, { link: 'https://boxworks.example/guide', called: 'The box guide' });
    linkWaits(join(at.app.folder, 'app.db'), at.d.form.id, 'https://files.example.net/new-guide');
    await at.page.goto(`/admin/forms/${at.d.form.id}/freebie`);
    await expect(field(at.page, 'Link')).toHaveValue('https://boxworks.example/guide');
    await expect(button(at.page, 'Remove this link')).toBeVisible();
  } },
  { name: 'form fields, chosen', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: accepts(someFields) },
  { name: 'form fields, an address that is not theirs', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await accepts([['name', 'text', true], ['work_email', 'email', true], ['home_email', 'email', false], ['message', 'long', false]])(at);
    await says(at.page, 'Name it "email" if it is the address to reply to. Otherwise that is the first field of the kind Email.');
  } },
  { name: 'form fields, with mistakes', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await accepts(someFields)(at);
    await fieldNames(at.page).nth(2).fill('name');
    await send({ 'Name of the trap field': 'message' }, 'Save changes', 'There is already a field with this name.')(at);
    await says(at.page, 'This is the name of the trap field.');
  } },
  { name: 'form fields, none of them named', template: 'form_edit.html', path: (d) => `/admin/forms/${d.form.id}/fields`, data: 'own', act: async (at) => {
    await main(at.page).getByText('Only the fields I choose', { exact: true }).click();
    await send({}, 'Save changes', 'Choose at least one field.')(at);
  } },
  { name: 'form fields, a trap that messages have filled in', template: 'form_edit.html', path: (d) => `/admin/forms/${d.form.id}/fields`, data: 'own', act: send({ 'Name of the trap field': 'message' }, 'Save changes', 'Real messages have a field with this name.') },
  { name: 'form fields, one that the last message did not have', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await accepts([['w'.repeat(60), 'text', true]])(at);
    await says(at.page, /last message/i);
  } },
  { name: 'form fields, the list can\'t be read', template: 'form_edit.html', path: (d) => `/admin/forms/${d.form.id}/fields`, data: 'own', act: async (at) => {
    await breaks('form_fields')(at);
    await says(at.page, "The fields can't be read right now.");
  } },
  { name: 'form freebie, one to add', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async ({ page, d }) => {
    await page.goto(`/admin/forms/${d.form.id}/freebie`);
    await main(page).getByRole('link', { name: 'Add a freebie' }).click();
    await says(page, 'Drop a file here, or choose one');
  } },
  { name: 'form freebie, a file', template: 'form_edit.html', path: '/admin/forms', data: 'own', env: withEmail, act: givesOne(aFile, 'The visitor gets it on the thank-you page and by email.') },
  { name: 'form freebie, a link', template: 'form_edit.html', path: '/admin/forms', data: 'own', env: withEmail, act: givesOne(aLink, 'The visitor gets it on the thank-you page and by email.') },
  { name: 'form freebie, a file that is too big', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await givesOne(aFile, 'The freebie')(at);
    await main(at.page).locator('input[type=file]').setInputFiles({ name: 'Catalogue.pdf', mimeType: 'application/pdf', buffer: Buffer.alloc(10 * 1024 * 1024 + 1) });
    await main(at.page).getByRole('button', { name: 'Save changes' }).click();
    await says(at.page, 'Catalogue.pdf is 10.1 MB. Choose a file up to 10 MB, or give a link.');
  } },
  { name: 'form freebie, a link that is none', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await givesOne(aLink, 'The freebie')(at);
    await field(at.page, 'Link').fill('boxworks.example/guide');
    await main(at.page).getByRole('button', { name: 'Save changes' }).click();
    await expect(field(at.page, 'Link')).toHaveAttribute('aria-invalid', 'true');
  } },
  { name: 'form freebie, a program, and words that are too long', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await givesOne(aFile, 'The freebie')(at);
    await main(at.page).locator('input[type=file]').setInputFiles({ name: 'Setup.exe', mimeType: 'application/pdf', buffer: Buffer.from('x') });
    await field(at.page, 'Subject').fill('w'.repeat(201));
    await field(at.page, 'Text').fill('w'.repeat(10_001));
    await main(at.page).getByRole('button', { name: 'Save changes' }).click();
    await says(at.page, 'Setup.exe is a program or a script');
  } },
  { name: 'form freebie, a name of a link that is too long', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await givesOne(aLink, 'The freebie')(at);
    await main(at.page).locator('input[name=link_name]').fill('w'.repeat(201));
    await main(at.page).getByRole('button', { name: 'Save changes' }).click();
    await says(at.page, 'That name is too long.');
  } },
  { name: 'form freebie, no subject and no text', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await givesOne(aFile, 'The freebie')(at);
    for (const name of ['Subject', 'Text']) await field(at.page, name).fill(' ');
    await button(at.page, 'Save changes').click();
    await expect(main(at.page).locator('.field-error')).toHaveCount(2);
  } },
  { name: 'form freebie, without email', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: givesOne(aFile, 'Email is not set up on this server') },
  { name: 'form freebie, by email alone', template: 'form_edit.html', path: '/admin/forms', data: 'own', env: withEmail, act: async (at) => {
    await landsElsewhere(at);
    await givesOne(aFile, /only by email|by email (only|alone)/i)(at);
  } },
  { name: 'form freebie, that nobody gets', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await landsElsewhere(at);
    await givesOne(aFile, /nobody gets/i)(at);
  } },
  // Who got it, and how (T42).
  { name: 'who got the freebie, on the page and by email', template: 'recipients.html', path: '/admin/forms', data: 'own', env: withEmail, act: gotIt(people, [], /page\s+email[^]*Priya/) },
  { name: 'who got the freebie, an email that failed', template: 'recipients.html', path: '/admin/forms', data: 'own', env: withEmail, act: async (at) => {
    await gotIt([...people, { name: 'Hannah Lee', email: 'hannah@example.cmo' }], ['hannah@example.cmo', people[3]!.email!], /email failed/)(at);
    await expect(button(at.page, /^Send again/)).toHaveCount(2);
  } },
  { name: 'who got the freebie, an email that waits for its turn', template: 'recipients.html', path: '/admin/forms', data: 'own', env: withEmail, act: async ({ page, d }) => {
    await gives(page, d.form.id, aFile);
    await getsOne(page, d.form.id);
    await page.goto(`/admin/forms/${d.form.id}/freebie/recipients`);
    await says(page, 'Elif Demir');
    await expect(button(page, /^Send again/)).toHaveCount(0);
  } },
  { name: 'who got the freebie, sent again without a mail server', template: 'recipients.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await gotIt(people, ['priya@example.com'], /email failed/)(at);
    await sendsAgain(at.page, /no mail server|email is not set up/i);
  } },
  { name: 'who got the freebie, the second page', template: 'recipients.html', path: '/admin/forms', data: 'own', act: async ({ page, d }) => {
    await gives(page, d.form.id, aFile);
    for (let n = 0; n <= 100; n++) await getsOne(page, d.form.id, { name: `Visitor ${n}`, email: `visitor-${n}@example.com`, message: `Question ${n} about boxes` });
    await page.goto(`/admin/forms/${d.form.id}/freebie/recipients?page=2`);
    await says(page, /^Visitor \d+$/);
  } },
  { name: 'form freebie, removed, and somebody got it', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async ({ page, d }) => {
    await gives(page, d.form.id, aFile);
    await getsOne(page, d.form.id);
    await removes(page, d.form.id);
    await page.goto(`/admin/forms/${d.form.id}/freebie`);
    await expect(main(page).getByRole('link', { name: 'Add a freebie' })).toBeVisible();
    await expect(main(page).getByRole('link', { name: 'Who got it' })).toBeVisible();
  } },
  { name: 'form freebie, the question before it is removed', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await givesOne(aFile, 'The freebie')(at);
    await asks('Remove')(at);
  } },
  { name: 'form connect, with chosen fields', template: 'form_edit.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await accepts(someFields)(at);
    await at.page.goto(`/admin/forms/${at.d.form.id}/connect`);
    await says(at.page, 'Only the fields you chose are kept.');
  } },
  { name: 'form connect, nothing came yet', template: 'form_edit.html', path: (d) => `/admin/forms/${d.emptyForm.id}/connect`, data: 'seeded' },
  { name: 'form settings, a question with a title', template: 'form_edit.html', path: (d) => `${inbox(d)}/edit`, data: 'full', act: asks('Delete form') },

  // Messages.
  { name: 'form, the first page of many', template: 'form_detail.html', path: inbox, data: 'full' },
  { name: 'form, a page in the middle', template: 'form_detail.html', path: (d) => `${inbox(d)}?page=2`, data: 'full' },
  { name: 'form, two rows picked', template: 'form_detail.html', path: inbox, data: 'full', act: async ({ page }) => {
    for (const n of [0, 1]) await row(page, n).locator('label').click();
    await says(page, '2 selected');
  } },
  { name: 'form, a row pointed at', template: 'form_detail.html', path: inbox, data: 'full', again: true, act: ({ page }) => row(page).hover() },
  { name: 'form, the focus in a row', template: 'form_detail.html', path: inbox, data: 'full', act: async ({ page }) => {
    await row(page).locator('.person-name').focus();
    await page.keyboard.press('Tab');
    await page.keyboard.press('Shift+Tab'); // so that the ring is shown, as for who uses the keyboard
    await expect(row(page).locator('.person-name')).toBeFocused();
  } },
  { name: 'form, a question without a title', template: 'form_detail.html', path: inbox, data: 'full', act: async (at) => {
    await row(at.page).locator('label').click();
    await asks('Delete')(at);
  } },
  { name: 'form, with tags', template: 'form_detail.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await hasTags(drawnTags)(at);
    await expect(main(at.page).getByRole('link', { name: /^urgent 2$/ })).toBeVisible();
  } },
  { name: 'form, with ten long tags on a message', template: 'form_detail.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await hasTags(tenTags)(at);
    await expect(rows(at.page).filter({ hasText: tenTags[9]! })).toBeVisible();
  } },
  { name: 'form, filtered by a tag', template: 'form_detail.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await hasTags(drawnTags, 'big order')(at);
    await expect(rows(at.page)).toHaveCount(1);
    await expect(button(at.page, 'Mark all with this tag read')).toBeVisible();
  } },
  { name: 'form, a tag that nothing has', template: 'form_detail.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await hasTags(drawnTags, 'w'.repeat(40))(at);
    await says(at.page, /Nothing has the tag/);
  } },
  { name: 'form, more tags than it shows', template: 'form_detail.html', path: '/admin/forms', data: 'own', act: async (at) => {
    manyTags(join(at.app.folder, 'app.db'), at.d.form.id);
    await at.page.goto(`/admin/forms/${at.d.form.id}`);
    await says(at.page, /200 most used/);
  } },
  { name: 'message, with tags', template: 'submission_detail.html', path: '/admin/forms', data: 'own', act: messageWith(drawnTags) },
  { name: 'message, with ten long tags', template: 'submission_detail.html', path: '/admin/forms', data: 'own', act: messageWith(tenTags) },
  { name: 'message, with tags, over its list', template: 'submission_detail.html', path: '/admin/forms', data: 'own', act: async (at) => {
    await hasTags(drawnTags)(at);
    await main(at.page).getByRole('link', { name: 'A visitor' }).click();
    await expect(at.page.getByRole('dialog', { name: 'Submission' }).getByRole('button', { name: /^Remove tag / })).toHaveCount(3);
  } },
  { name: 'message, a tag that is refused', template: 'submission_detail.html', path: (d) => `/admin/forms/${d.form.id}/submissions/${d.message.id}`, data: 'own', act: async ({ page }) => {
    await field(page, 'New tag').fill('<b>');
    await button(page, 'Add').click();
    await says(page, "A tag has only letters, digits, blanks and - _ / & . ' in it.");
  } },
  { name: 'message, its tags can not be read', template: 'submission_detail.html', path: (d) => `/admin/forms/${d.form.id}/submissions/${d.message.id}`, data: 'own', act: async (at) => {
    await breaks('tags')(at);
    await expect(main(at.page)).toContainText(/tags can(not|'t|’t) be read/i);
  } },
  { name: 'message, over its list', template: 'submission_detail.html', path: inbox, data: 'full', act: async ({ page }) => {
    await row(page, 1).locator('.person-name').click();
    await expect(page.getByRole('dialog', { name: 'Submission' })).toBeVisible();
  } },
  { name: 'message, everything in it long', template: 'submission_detail.html', path: letter('long'), data: 'full' },
  { name: 'message, hidden instructions', template: 'submission_detail.html', path: letter('hidden'), data: 'full' },
  { name: 'message, given back', template: 'submission_detail.html', path: letter('restored'), data: 'full' },
  { name: 'message, scored too little', template: 'submission_detail.html', path: letter('scored'), data: 'full' },
  { name: 'message, from before scores were kept', template: 'submission_detail.html', path: letter('old'), data: 'full' },
  { name: 'message, why it was held can not be read', template: 'submission_detail.html', path: (d) => `/admin/forms/${d.form.id}/submissions/${d.message.id}`, data: 'own', act: async (at) => {
    await breaks('spam_signals')(at);
    await says(at.page, 'The reason this was held could not be read.');
  } },
  { name: 'message, what each of its steps did', template: 'submission_detail.html', path: (d) => `/admin/forms/${d.form.id}/submissions/${d.message.id}`, data: 'own', act: async ({ page, app, d }) => {
    fiveSteps(join(app.folder, 'app.db'), d.form.id, d.message.id);
    await page.reload();
    await saysAllFive(page);
  } },
  { name: 'message, on its way to Twenty, which asked for a pause', template: 'submission_detail.html', path: (d) => `/admin/forms/${d.form.id}/submissions/${d.message.id}`, data: 'own', act: async ({ page, app, d }) => {
    // As the program notes a pause (RunFailed), and one of six hours.
    beside(join(app.folder, 'app.db'), (db) => {
      db.prepare('DELETE FROM runs WHERE submission_id = ?').run(d.message.id);
      db.prepare("INSERT INTO steps (id, form_id, place, kind, is_on, target) VALUES ('zz-twenty', ?, 9, 'twenty', 1, '')").run(d.form.id);
      db.prepare("INSERT INTO runs (id, submission_id, step_id, kind, place, state, why, not_before, ended_at) VALUES ('zz-put-off', ?, 'zz-twenty', 'twenty', 9, 'waits', 'put_off', ?, datetime('now'))").run(d.message.id, notSoon());
    });
    await page.reload();
    await expect(whatHappened(page)).toContainText(/On its way to Twenty/);
    await expect(whatHappened(page)).toContainText('Twenty asked us to wait. We go on by ourselves.');
  } },
  { name: 'message, what its steps did can not be read', template: 'submission_detail.html', path: (d) => `/admin/forms/${d.form.id}/submissions/${d.message.id}`, data: 'own', act: async (at) => {
    await breaks('runs')(at);
    await expect(happened(at.page)).toContainText(/(could not|can't|can’t) be read/i);
  } },
  { name: 'message, from nobody', template: 'submission_detail.html', path: letter('nobody'), data: 'full' },
  { name: 'search, more than it shows', template: 'search.html', path: `/admin/search?q=${everywhere}`, data: 'full' },
  { name: 'search, 200 letters', template: 'search.html', path: `/admin/search?q=${'m'.repeat(200)}`, data: 'full' },

  // The quarantine and the rules.
  { name: 'quarantine, the first page of many', template: 'quarantine.html', path: '/admin/quarantine', data: 'full' },
  { name: 'quarantine, two rows picked', template: 'quarantine.html', path: '/admin/quarantine', data: 'full', act: async ({ page }) => {
    for (const n of [1, 2]) await row(page, n).locator('label').click();
    await says(page, '2 selected');
  } },
  { name: 'quarantine, a row pointed at', template: 'quarantine.html', path: '/admin/quarantine', data: 'full', again: true, act: ({ page }) => row(page, 2).hover() },
  { name: 'quarantine, the worst one', template: 'quarantine.html', path: (d) => `/admin/quarantine?sel=${d.worst}`, data: 'full' },
  { name: 'quarantine, one that is no longer held', template: 'quarantine.html', path: (d) => `/admin/quarantine?sel=${d.letters.restored}`, data: 'full' },
  { name: 'quarantine, why it was held can not be read', template: 'quarantine.html', path: '/admin/quarantine', data: 'own', act: async (at) => {
    await breaks('spam_signals')(at);
    await says(at.page, 'reason unavailable');
  } },
  { name: 'rules, of every kind', template: 'rules.html', path: '/admin/rules', data: 'full' },
  { name: 'rules, a wrong address to block', template: 'rules.html', path: '/admin/rules', data: 'full', act: send({ 'Rule to block': 'nobody' }, 'Block', /not an? |valid/i) },
  { name: 'rules, a keyword that is too short', template: 'rules.html', path: '/admin/rules', data: 'full', act: send({ 'Keyword to add': 'a' }, 'Add', /at least|short/i) },
  { name: 'rules, a wrong address to allow', template: 'rules.html', path: '/admin/rules', data: 'full', act: send({ 'Address to allow': 'nobody' }, 'Allow', /not an? |valid/i) },
  { name: 'rules, one was added', template: 'rules.html', path: '/admin/rules', data: 'own', act: send({ 'Keyword to add': 'crypto pump' }, 'Add', 'Rule added.') },

  // The waitlists.
  { name: 'waitlists, a busy one', template: 'waitlists.html', path: '/admin/waitlists', data: 'full' },
  { name: 'waitlist, a page in the middle', template: 'waitlist_detail.html', path: (d) => `/admin/waitlists/${d.crowd.id}?page=2`, data: 'full' },
  { name: 'waitlist, somebody left', template: 'waitlist_detail.html', path: '/admin/waitlists', data: 'own', act: async (at) => {
    await hasLeft(at);
    await at.page.goto(`/admin/waitlists/${at.d.waitlist.id}`);
    await expect(rows(at.page).getByText('unsubscribed', { exact: true })).toHaveCount(1);
  } },
  { name: 'new email, somebody left', template: 'broadcast_new.html', path: '/admin/waitlists', data: 'own', act: async (at) => {
    await hasLeft(at);
    await at.page.goto(`/admin/waitlists/${at.d.waitlist.id}/broadcast`);
    await says(at.page, '1 person unsubscribed and gets nothing.');
  } },
  { name: 'new email, everyone left', template: 'broadcast_new.html', path: '/admin/waitlists', data: 'own', act: async (at) => {
    await hasLeft(at, true);
    await at.page.goto(`/admin/waitlists/${at.d.waitlist.id}/broadcast`);
    await says(at.page, 'Everyone on this list has unsubscribed.');
  } },
  { name: 'new waitlist, with mistakes', template: 'waitlist_new.html', path: '/admin/waitlists/new', data: 'full', act: send({ Name: '   ', 'Page after joining': 'shop.example/joined' }, 'Create waitlist', 'Type a name.') },
  { name: 'waitlist settings, with mistakes', template: 'waitlist_edit.html', path: (d) => `/admin/waitlists/${d.crowd.id}/edit`, data: 'full', act: send({ Name: '   ', 'Page after joining': 'shop.example/joined' }, 'Save changes', 'Type a name.') },
  { name: 'waitlist settings, a question before it is deleted, forms use it', template: 'waitlist_edit.html', path: '/admin/waitlists', data: 'own', act: async (at) => {
    await addStep(at.page, at.d.form.id, 'waitlist', at.d.waitlist.id);
    await at.page.goto(`/admin/waitlists/${at.d.waitlist.id}/edit`);
    await asks('Delete waitlist')(at);
    await expect(at.page.getByRole('dialog')).toContainText(at.d.form.name);
  } },
  { name: 'new email, with mistakes, after others', template: 'broadcast_new.html', path: (d) => `/admin/waitlists/${d.crowd.id}/broadcast`, data: 'full', act: send({ Subject: '   ', Text: '   ' }, 'Send to 54 people', 'Type a text.') },
  { name: 'new email, an address that is refused', template: 'broadcast_new.html', path: (d) => `/admin/waitlists/${d.waitlist.id}/broadcast`, data: 'own', act: async ({ page }) => {
    await fills(page, { Subject: 'We open', Text: 'Today.', 'Postal address': '1 Sample Street\nboxworks.example' });
    await button(page, 'Send to 1 person').click();
    await page.getByRole('dialog').getByRole('button', { name: /^Send/ }).click();
    await says(page, 'Leave out links and email addresses. If there is none, put a space after each dot or colon.');
  } },
  { name: 'new email, an address is kept', template: 'broadcast_new.html', path: (d) => `/admin/waitlists/${d.waitlist.id}/broadcast`, data: 'own', act: async (at) => {
    await fills(at.page, { Subject: 'We open', Text: 'Today.', 'Postal address': '1 Sample Street\n00000 Exampletown' });
    await button(at.page, 'Send to 1 person').click();
    await at.page.getByRole('dialog').getByRole('button', { name: /^Send/ }).click();
    await at.page.waitForURL(/\/broadcasts\/[^/]+$/);
    await at.page.goto(`/admin/waitlists/${at.d.waitlist.id}/broadcast`);
    await expect(field(at.page, 'Postal address')).toHaveValue('1 Sample Street\n00000 Exampletown');
  } },
  { name: 'new email, nobody to get it', template: 'broadcast_new.html', path: (d) => `/admin/waitlists/${d.emptyWaitlist.id}/broadcast`, data: 'full' },
  { name: 'new email, the people can not be counted', template: 'broadcast_new.html', path: (d) => `/admin/waitlists/${d.waitlist.id}/broadcast`, data: 'own', act: async (at) => {
    await breaks('waitlist_entries')(at);
    await says(at.page, 'The number of people is unknown.');
  } },
  { name: 'new email, what was sent before can not be read', template: 'broadcast_new.html', path: (d) => `/admin/waitlists/${d.waitlist.id}/broadcast`, data: 'own', act: async (at) => {
    await breaks('broadcasts')(at);
    await says(at.page, "What was sent before can't be read right now.");
  } },
  { name: 'new email, the postal address can not be read', template: 'broadcast_new.html', path: (d) => `/admin/waitlists/${d.waitlist.id}/broadcast`, data: 'own', act: async (at) => {
    await breaks('settings')(at);
    await says(at.page, "The postal address can't be read right now. The one that is kept stays. Emails wait until it can be read.");
  } },
  { name: 'email to a waitlist, not to everyone', template: 'broadcast_detail.html', path: (d) => `/admin/waitlists/${d.crowd.id}/broadcasts/${d.sent.failed}`, data: 'full' },
  { name: 'email to a waitlist, some not taken yet', template: 'broadcast_detail.html', path: '/admin/waitlists', data: 'own', act: async (at) => {
    // What only a mail server makes: two who were told to try later, and wait for an hour.
    const db = new DatabaseSync(join(at.app.folder, 'app.db'), { timeout: 5_000 });
    try {
      db.prepare("INSERT INTO broadcasts (id, waitlist_id, subject, body, status) VALUES ('waiting', ?, 'We open', 'Today.', 'sending')").run(at.d.waitlist.id);
      const delivery = db.prepare("INSERT INTO deliveries (id, broadcast_id, email, status, attempts, error, waits_until) VALUES (?, 'waiting', ?, 'pending', 1, 'send mail: RCPT: 451 4.7.1 try again later', datetime('now', '+1 hour'))");
      for (const n of [1, 2]) delivery.run(`waiting-${n}`, `later${n}@example.com`);
    } finally { db.close(); }
    await at.page.goto(`/admin/waitlists/${at.d.waitlist.id}/broadcasts/waiting`);
    await says(at.page, '2 were not taken yet: their mail server said to try later. The next try is at ');
  } },
  { name: 'email to a waitlist, everyone removed', template: 'broadcast_detail.html', path: (d) => `/admin/waitlists/${d.crowd.id}/broadcasts/${d.sent.nobody}`, data: 'full' },

  // Users, tokens, the account and backups.
  { name: 'new user, with mistakes', template: 'users_new.html', path: '/admin/users/new', data: 'full', act: send({ 'User name': 'admin', Password: 'short', 'The same password again': 'other' }, 'Add user', 'Too short.') },
  { name: 'new user, a strong password', template: 'users_new.html', path: '/admin/users/new', data: 'full', act: ({ page }) => field(page, 'Password').fill('A long Password, 16+') },
  { name: 'account, with mistakes', template: 'account.html', path: '/admin/account', data: 'full', act: send({ 'Current password': 'wrong', 'New password': 'short', 'The same password again': 'other' }, 'Save password', 'The two passwords are not the same.') },
  { name: 'tokens, an ended one and an app', template: 'tokens.html', path: '/admin/tokens', data: 'full' },
  { name: 'tokens, none of it can be read', template: 'tokens.html', path: '/admin/tokens', data: 'own', act: async (at) => {
    await breaks('api_tokens')(at);
    await breaks('oauth_grants')(at);
    await says(at.page, "The connected apps can't be read right now.");
  } },
  { name: 'tokens, one was made', template: 'tokens.html', path: '/admin/tokens/new', data: 'own', act: send({ Name: 'Script' }, 'Make the token', 'Token made. Copy it now, it is shown only once.') },
  { name: 'tokens, one was made and is not shown any more', template: 'tokens.html', path: '/admin/tokens/new', data: 'own', act: async (at) => {
    await send({ Name: 'Script' }, 'Make the token', 'Token made. Copy it now, it is shown only once.')(at);
    await at.page.reload();
    await says(at.page, "The new token can't be shown any more.");
  } },
  { name: 'tokens, agents switched off', template: 'tokens.html', path: '/admin/tokens', data: 'new', env: { MCP_ENABLED: 'false', MCP_OAUTH: 'false' } },
  { name: 'new token, agents switched off', template: 'token_new.html', path: '/admin/tokens/new', data: 'new', env: { MCP_ENABLED: 'false', MCP_OAUTH: 'false', MCP_TOKEN_TTL_DAYS: '30' } },
  { name: 'new token, the forms can not be read', template: 'token_new.html', path: '/admin/tokens/new', data: 'own', act: async (at) => {
    await breaks('forms')(at);
    await says(at.page, 'The list of forms could not be loaded');
  } },
  { name: 'new token, over the list', template: 'token_new.html', path: '/admin/tokens', data: 'full', act: async ({ page }) => {
    await page.getByRole('link', { name: 'New token' }).first().click();
    const panel = page.getByRole('dialog', { name: 'New token' });
    await panel.getByText('Only the ones I choose').click();
    await panel.getByText('Quiet').first().click();
  } },
  { name: 'new token, with mistakes', template: 'token_new.html', path: '/admin/tokens/new', data: 'full', act: async (at) => {
    await main(at.page).getByRole('checkbox', { name: /^Read / }).uncheck();
    await main(at.page).getByText('Only the ones I choose').click();
    await send({ Name: '   ' }, 'Make the token', /Type a name|name/i)(at);
  } },
  { name: 'skills, agents switched off', template: 'skills.html', path: '/admin/skills', data: 'new', env: { MCP_ENABLED: 'false', MCP_OAUTH: 'false' } },
  { name: 'skills, where no app can ask to be let in', template: 'skills.html', path: '/admin/skills', data: 'new', env: { MCP_OAUTH: 'false' } },
  { name: 'consent, an app that asks for all of it', template: 'oauth_consent.html', path: (d) => `${d.consent.path}&scope=read+write+delete+tag+setup`, data: 'full' },
  { name: 'consent, with mistakes', template: 'oauth_consent.html', path: (d) => d.consent.path, data: 'full', act: async ({ page }) => {
    await page.getByRole('checkbox', { name: /^Read / }).uncheck();
    await page.getByText('Only the ones I choose').click();
    await page.getByRole('button', { name: 'Allow', exact: true }).click();
    await expect(page.locator('.field-error').first()).toBeVisible();
  } },
  { name: 'backups, a file chosen', template: 'backups.html', path: '/admin/backups', data: 'full', act: async ({ page }) => {
    await main(page).locator('input[type=file]').setInputFiles({ name: `${'copy'.repeat(50)}.db`, mimeType: 'application/octet-stream', buffer: Buffer.from('x') });
    await expect(main(page).getByRole('button', { name: 'Restore this copy' })).toBeEnabled();
  } },
];

/** Everything the app can show: the pages, then their other states. */
export const everything: State[] = [
  ...pages.map(({ route, signedIn, shows, path, ...p }): State => ({ ...p, path, template: templates[route]!, ...(!signedIn && { signedOut: true as const }), ...(shows && { shows }) })),
  ...states,
];
