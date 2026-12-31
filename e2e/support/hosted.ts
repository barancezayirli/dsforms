// The hosted service: the built program on a folder with people and organizations in it, each test with its own.
import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import type { BrowserContext, BrowserContextOptions } from '@playwright/test';
import { startApp, type App, type StartOptions } from './app.ts';
import { startClock } from './clock.ts';
import type { KeptMail } from './mailserver.ts';
import { startStripe, type AtStripe, type Sold } from './stripe.ts';
import { test as base } from './test.ts';
import { until } from './until.ts';

export { expect } from './test.ts';

export type Role = 'owner' | 'admin' | 'member';

/** Some that came so many days ago and found the month full. */
export interface Waits {
  daysAgo: number;
  many: number;
}

/** What is in the folder before the program starts. */
export interface Holds {
  organizations: {
    /** Its name, by which the test asks for it: no two have the same. */
    name: string;
    /** Who is in it, the first an owner. An email that is in several is one person. */
    members: { email: string; role: Role }[];
    /** Their ids are those of their public addresses, so none is there twice. */
    forms?: { id: string; name: string; /** The newest first: they get the ids `<form>-1`, `<form>-2`. */ messages?: string[]; /** In quarantine: `<form>-held-1`. */ held?: string[]; /** Emails that it writes to. */ tells?: string[]; /** Kept back, with no word of them on a page. */ waits?: Waits[]; /** How many of those there was more room for since. */ cameIn?: number }[];
    waitlists?: { id: string; name: string; /** Emails, in the order they signed up. */ people?: string[]; waits?: Waits[] }[];
  }[];
  /** People with an account who are in no organization. */
  alone?: string[];
  /** Who of them accepted the terms from before those of now, and nothing since. `areToAccept` has them asked. */
  earlier?: string[];
  /** What the plan of every organization allows, where a test wants less than plenty. */
  limits?: Partial<typeof plenty>;
}

const plenty = { forms: 100, users: 100, messages: 10_000, heldDays: 14, emails: 20_000, agents: true, twenty: true, freebie: true, ownName: true };

/** The columns of the main database that hold them. */
const columns = { forms: 'forms', users: 'users', messages: 'messages', heldDays: 'held_days', emails: 'emails', agents: 'agents', twenty: 'twenty', freebie: 'freebie', ownName: 'own_name' } satisfies Record<keyof typeof plenty, string>;

/** Everybody's. */
export const passphrase = 'a long passphrase';

export interface Hosted extends App {
  /** The id of an organization, by its name. */
  id(organization: string): string;
  /** An address of its pages: `at('Acme', '/admin/forms')`. */
  at(organization: string, path?: string): string;
  /** The session of somebody, by email, as the cookie of a browser that is signed in. */
  session(email: string): string;
  /** Gives somebody another role in an organization while the service runs, which nobody tells it. */
  becomes(email: string, organization: string, role: Role): void;
  /** Puts somebody who has an account into an organization while the service runs, as if they had just joined. */
  fills(organization: string, email: string): void;
  /** Gives the plan of every organization other limits, the same way. */
  allows(limits: Partial<typeof plenty>): void;
  /** Says whether somebody new gets the plan of every organization: without a first plan the service takes nobody new. */
  isOpen(open: boolean): void;
  /** Has an organization use so many emails of this month. */
  uses(organization: string, emails: number): void;
  /** Gives an organization an exception, until so many days from now, as the command for it does. */
  excepts(organization: string, limits: Partial<typeof plenty>, days: number): void;
  /** Suspends an organization with the command for it, beside the service that runs. */
  suspends(organization: string): void;
  /** Opens it again. */
  restores(organization: string): void;
  /**
   * From now on the file with everything of an organization is begun and never done: a small one is there before anybody
   * could look. What it reads of why a message is held has no end, and nothing else but the quarantine reads that. A
   * row in the database would not do: the service knows which files it is making.
   */
  neverEndsItsFile(organization: string): void;
  /**
   * Waits until these, who are all of `earlier`, were told of the terms of now by email and the service has kept that, and turns the clock of the service to
   * the day from which they are asked: 30 days after that, and never before the day from which the terms hold. A second call
   * changes nothing.
   */
  areToAccept(mail: KeptMail): Promise<void>;
}

/** The version of the terms that the program has, or the day from which they hold. */
function termsNow(line: 'version' | 'from'): string {
  const [, is] = new RegExp(`^${line}: (\\S+)$`, 'm').exec(readFileSync(new URL('../../internal/legal/texts/terms.txt', import.meta.url), 'utf8')) ?? [];
  if (!is) throw new Error(`internal/legal/texts/terms.txt has no ${line}`);
  return is;
}

/** Fills an empty folder, and says what is in it. */
function fill(folder: string, holds: Holds, env: Record<string, string>): { organizations: Record<string, string>; sessions: Record<string, string> } {
  const program = process.env.E2E_HOSTED_FOLDER;
  if (!program) throw new Error('nothing to fill the folder with: playwright.config.ts builds it before the run (support/build.ts)');
  mkdirSync(folder, { mode: 0o700 });
  const want = {
    passphrase, limits: { ...plenty, ...holds.limits }, alone: holds.alone ?? [], terms: termsNow('version'), earlier: holds.earlier ?? [],
    organizations: holds.organizations.map((o) => ({ ...o, forms: o.forms ?? [], waitlists: o.waitlists ?? [] })),
  };
  return JSON.parse(execFileSync(program, [folder], { input: JSON.stringify(want), encoding: 'utf8', stdio: ['pipe', 'pipe', 'pipe'], env: { ...process.env, ...env } }));
}

/** With `stripe`, what is sold is what is sold there, and every organization begins on its first plan. */
export type HostedOptions = Omit<StartOptions, 'binary' | 'prepare'> & { stripe?: AtStripe };

/** So long after they were told of new terms people are asked, and a day more. */
const asked = 31 * 86_400_000;

/** Starts the service on a new folder with this in it. */
export async function startHosted(holds: Holds, { env, stripe, ...options }: HostedOptions = {}): Promise<Hosted> {
  const binary = process.env.E2E_BINARY;
  if (!binary) throw new Error('no built program: playwright.config.ts builds it before the run (support/build.ts)');
  let made: ReturnType<typeof fill>;
  // Only where somebody is to accept new terms is there a clock without a Stripe.
  const ownClock = holds.earlier && !stripe ? startClock() : undefined;
  const itsClock = stripe?.clock ?? ownClock?.file;
  const clock: Record<string, string> = itsClock ? { E2E_CLOCK: itsClock } : {};
  const app = await startApp({
    binary, ...options,
    prepare: (folder) => (made = fill(join(folder, 'hosted'), holds, clock)),
    env: {
      HOSTED_DIR: 'hosted', // below its own folder, where it is started
      DB_PATH: undefined, BACKUP_LOCAL_DIR: undefined, MCP_OAUTH: undefined,
      // Who runs it, with names and places that are nobody's, some of them long: the legal pages have them.
      SERVICE_NAME: 'Ada Example-Musterfrauenhausen', SERVICE_KIND: 'person', SERVICE_ADDRESS: '1 Sample Street, 00000 Exampletown, Nowhereland',
      SERVICE_LAW: 'Nowhereland', SERVICE_CURRENCY: 'XTS', HELPER_SERVER: 'Sample Servers | Farland | the computer it all runs on | messages',
      HELPER_EMAIL: 'Example Mail | Otherland | sending our emails | messages', HELPER_OTHERS: 'Made-up Payments | Thirdland | taking payments | no messages',
      KEEP_BACKUPS_DAYS: '30', KEEP_LOGS_DAYS: '14', KEEP_VISITS_DAYS: '400', TERMS_URL: undefined, PRIVACY_URL: undefined, TERMS_VERSION: undefined,
      OWN_ADDRESSES: '203.0.113.7',
      CONTACT_EMAIL: 'hello@forms.example',
      // Nobody listens there: an email that is due is not sent, and holds up no page.
      ...(!options.mail && { SMTP_HOST: '127.0.0.1', SMTP_PORT: '9', SMTP_FROM: 'forms@example.com' }),
      ...(stripe && { STRIPE_KEY: stripe.key, STRIPE_WEBHOOK_SECRET: stripe.secret }),
      ...clock,
      ...env,
    },
  });
  const found = (of: Record<string, string>, name: string, what: string) => {
    if (!of[name]) throw new Error(`there is no ${what} ${name}, but ${Object.keys(of).join(', ') || 'none'}`);
    return of[name];
  };
  const id = (organization: string) => found(made.organizations, organization, 'organization');
  /** Writes to the main database beside the service, and fails where that changes nothing. */
  const writes = (what: string, query: string, ...values: (string | number | null)[]) => {
    const db = new DatabaseSync(join(app.folder, 'hosted', 'service.db'), { timeout: 5_000 });
    try {
      if (Number(db.prepare(query).run(...values).changes) < 1) throw new Error(what);
    } finally {
      db.close();
    }
  };
  if (stripe) {
    const sold = () => {
      const db = new DatabaseSync(join(app.folder, 'hosted', 'service.db'), { timeout: 5_000 });
      try {
        return db.prepare("SELECT id FROM plans WHERE first = 1 AND on_sale = 1 AND product <> ''").get()?.id as string | undefined;
      } finally {
        db.close();
      }
    };
    try {
      const first = await until(() => `the service to read what is sold in Stripe. It wrote:\n${app.output()}`, sold, 20_000);
      writes('there is no organization', 'UPDATE organizations SET plan = ?', first);
    } catch (e) {
      await app.stop();
      throw e;
    }
  }
  const stop = app.stop.bind(app);
  /** Does it with the command for it, beside the service that runs. */
  const byCommand = (...does: string[]): void => {
    execFileSync(binary, ['org', ...does], { cwd: app.folder, encoding: 'utf8', stdio: 'pipe', env: { ...process.env, ...clock, HOSTED_DIR: join(app.folder, 'hosted') } });
  };
  let day: Date | undefined;
  return Object.assign(app, {
    stop: async () => {
      await stop();
      ownClock?.removes();
    },
    areToAccept: async (mail: KeptMail) => {
      if (!ownClock) throw new Error('nobody is to accept anything: `holds` has no `earlier`, or there is a Stripe with a clock of its own');
      for (const email of holds.earlier!) await mail.letter(email);
      // An email is there a moment before the service has kept that it went, and until then nobody was told.
      await until(() => `the service to keep that ${holds.earlier!.join(', ')} were told. It wrote:\n${app.output()}`, () => {
        const db = new DatabaseSync(join(app.folder, 'hosted', 'service.db'), { timeout: 5_000 });
        try {
          const told = db.prepare('SELECT DISTINCT username FROM announced_to JOIN users ON users.id = user_id WHERE told_at IS NOT NULL').all().map((row) => row.username);
          return holds.earlier!.every((email) => told.includes(email)) || undefined;
        } finally {
          db.close();
        }
      }, 20_000);
      day ??= new Date(Math.max(ownClock.now().getTime() + asked, Date.parse(termsNow('from'))));
      if (ownClock.now() < day) ownClock.turnsTo(day);
    },
    id,
    at: (organization: string, path = '/admin') => `/o/${id(organization)}${path}`,
    session: (email: string) => found(made.sessions, email, 'person'),
    becomes: (email: string, organization: string, role: Role) =>
      writes(`${email} is not in ${organization}`, 'UPDATE members SET role = ? WHERE organization_id = ? AND user_id = (SELECT id FROM users WHERE username = ?)', role, id(organization), email),
    fills: (organization: string, email: string) =>
      writes(`there is nobody ${email}`, "INSERT INTO members (organization_id, user_id, role, since) SELECT ?, id, 'member', datetime('now') FROM users WHERE username = ?", id(organization), email),
    allows: (limits: Partial<typeof plenty>) => {
      for (const [name, value] of Object.entries(limits)) writes('there is no plan', `UPDATE plans SET ${columns[name as keyof typeof plenty]} = ?`, Number(value));
    },
    isOpen: (open: boolean) => writes('there is no plan', "UPDATE plans SET first = ? WHERE id = 'first'", Number(open)),
    uses: (organization: string, emails: number) =>
      writes(`there is no ${organization}`, 'INSERT OR REPLACE INTO emails_used (organization_id, month, emails) VALUES (?, ?, ?)', id(organization), (stripe?.now() ?? new Date()).toISOString().slice(0, 7), emails),
    excepts: (organization: string, limits: Partial<typeof plenty>, days: number) => {
      const names = Object.keys(columns) as (keyof typeof plenty)[];
      writes(`there is no ${organization}`, `INSERT OR REPLACE INTO exceptions (organization_id, ${names.map((n) => columns[n]).join(', ')}, why, last_day) VALUES (?, ${names.map(() => '?').join(', ')}, ?, ?)`,
        id(organization), ...names.map((n) => (limits[n] === undefined ? null : Number(limits[n]))), 'A reason for us alone', new Date((stripe?.now().getTime() ?? Date.now()) + days * 86_400_000).toISOString().slice(0, 10));
    },
    suspends: (organization: string) => byCommand('suspend', id(organization), 'why=A reason for its owner alone'),
    restores: (organization: string) => byCommand('open', id(organization)),
    neverEndsItsFile: (organization: string) => {
      const db = new DatabaseSync(join(app.folder, 'hosted', 'orgs', `${id(organization)}.db`), { timeout: 5_000 });
      try {
        if (!db.prepare('SELECT 1 FROM submissions WHERE is_held = 1').get()) throw new Error(`${organization} has nothing held, so its file is done at once`);
        const all = db.prepare("SELECT name FROM pragma_table_info('spam_signals')").all().map((c) => String(c.name));
        db.exec(`ALTER TABLE spam_signals RENAME TO kept_signals;
          CREATE VIEW spam_signals AS SELECT ${all.join(', ')} FROM kept_signals UNION ALL SELECT ${all.map(() => 'last').join(', ')} FROM
            (WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n) SELECT max(i) AS last FROM n)`);
      } finally {
        db.close();
      }
    },
  });
}

interface OfTheService {
  /** What is in the folder. Two organizations by default, with one person in both: see `two`. */
  holds: Holds;
  /** Settings of the service, over those of every test. */
  hostedOptions: Omit<HostedOptions, 'stripe'>;
  /** What is sold in Stripe, such as `sold` of support/stripe.ts. Without it Stripe is not set up, and the clock is the real one. */
  sells: Sold | undefined;
  /** Stripe, with an account for this test alone. Only where `sells` says what is sold there. */
  stripe: AtStripe;
  /** The service, for this test alone. `page.goto(hosted.at('Acme'))` opens a page of it. */
  hosted: Hosted;
  /** A browser of its own in which somebody is signed in. Close it, or leave it to the end of the test. */
  browserOf(email: string, options?: BrowserContextOptions): Promise<BrowserContext>;
}

/** Acme and Boxworks have the same in them, but for the words. Mia is in both. */
export const two: Holds = {
  organizations: [['Acme', 'acme', 'ada'], ['Boxworks', 'box', 'ben']].map(([name, id, owner]) => ({
    name,
    members: [{ email: `${owner}@example.com`, role: 'owner' as const }, { email: 'mia@example.com', role: 'admin' as const }],
    forms: [{ id: `${id}-form`, name: `${name} quotes`, messages: [`First of ${name}`, `Second of ${name}`], held: [`Offer to ${name}`, `Another offer to ${name}`] }],
    waitlists: [{ id: `${id}-list`, name: `${name} launch`, people: [`one@${id}.example`, `two@${id}.example`] }],
  })),
  alone: ['jon@example.com'],
};

export interface OnlyThere {
  pages: string[];
  posts: string[];
  templates: string[];
  /** What a template that both have says there alone, and which of its fields can be wrong there alone. */
  partsOf: Record<string, { says: string[]; wrong?: string[] }>;
  /** Files of internal/hosted whose sentences the spec looks for. */
  sentences: (file: string) => boolean;
}

/** Of the accounts: accounts.spec.ts comes to each of them. */
export const ofAccounts: OnlyThere = {
  pages: ['/signup', '/forgot', '/verify', '/verify/done', '/reset/done', '/address/done', '/verify/', '/verify/{secret}', '/reset/', '/reset/{secret}', '/address/', '/address/{secret}'],
  posts: ['/signup', '/forgot', '/verify/again', '/admin/account/email', '/verify/', '/verify/{secret}', '/reset/', '/reset/{secret}', '/address/', '/address/{secret}'],
  templates: ['signup.html', 'forgot.html', 'reset.html', 'account_state.html', 'icons_hosted.html'],
  partsOf: {
    'login.html': { says: ['Email', 'Forgot your password?', 'Create an account', 'Just signed up? Open the link in our email first.'] },
    'account.html': { says: ['Email', 'We send a link to the new address first.', 'Change email'], wrong: ['email', 'email_password'] },
    'oauth_consent.html': { says: ['Organization', "It can't see your other organizations.", 'Show its forms'] },
  },
  // limit_mail.go, failed_mail.go and terms_mail.go have the words of emails and no page: the tests of internal/hosted and hosted_terms_test.go ask for them.
  sentences: (file) => !ofOrganizations.sentences(file) && !ofThePlan.sentences(file) && !ofPaying.sentences(file) && !ofBilling.sentences(file) && !ofFailing.sentences(file) && !ofChanging.sentences(file) && !ofExtras.sentences(file) && !ofDeleting.sentences(file) && !ofRemoving.sentences(file) && !ofSuspending.sentences(file) && !ofNewTerms.sentences(file) && !ofTheOwner.sentences(file) && !/(limit|fail\w*|terms)_mail\.go$/.test(file),
};

/** Of the organizations and their people: organizations.spec.ts comes to each. What is built for them is added here. */
export const ofOrganizations: OnlyThere = {
  pages: ['/admin/organization', '/admin/organization/data', '/admin/organization/data/file', '/admin/organizations/new', '/admin/members', '/admin/members/invite', '/invite', '/invite/{secret}'],
  posts: [
    '/admin/organization', '/admin/organization/data', '/admin/organization/leave', '/admin/organizations/new', '/admin/members/invite', '/admin/members/{id}/role', '/admin/members/{id}/remove',
    '/admin/members/invites/{id}/again', '/admin/members/invites/{id}/back', '/invite',
  ],
  templates: ['organization.html', 'organization_new.html', 'organization_name.html', 'members.html', 'members_invite.html', 'invite.html', 'ask.html'],
  partsOf: { 'base.html': { says: ['Organization', 'Members', 'invite', 'New organization', 'Plan'] }, 'parts.html': { says: ['General', 'Data'] },
    'skills.html': { says: ['Only owners and admins can use this. Ask one of them.'] } },
  sentences: (file) => /(people|invite|organization|member)s?\.go$/.test(file),
};

/**
 * Of the plan and its limits: plan.spec.ts comes to each. What a page that both have says there alone, because it has a
 * limit or because an install names a file, a setting or a restart in its place, is added to partsOf.
 */
export const ofThePlan: OnlyThere = {
  pages: ['/admin/plan'],
  posts: [],
  templates: ['plan.html'],
  partsOf: { 'form_detail.html': { says: ['Came on', 'How many', 'Kept until'] }, 'dashboard.html': { says: ['waiting'] },
    'rules.html': { says: ['Submissions scoring at or above this are held. The default is', ', and each form can set its own in its settings.'] },
    'form_edit.html': { says: ['Email is not in your plan, so the freebie shows only on the thank-you page.'] },
    'branding.html': { says: ['Taking the name off is not in your plan'] },
    'broadcast_new.html': { says: ['It goes on after you leave this page.', '· stopped', 'The law asks for it.'] },
    'broadcast_detail.html': { says: ['It goes on.'] },
  },
  sentences: (file) => /\/plan\.go$/.test(file),
};

/** Of choosing a plan and paying: pay.spec.ts comes to each. What is built for payments is added here. */
export const ofPaying: OnlyThere = {
  pages: ['/admin/plan/choose', '/admin/plan/choose/{plan}'],
  posts: ['/admin/plan/choose/{plan}'],
  templates: ['plan_choose.html', 'plan_pay.html'],
  partsOf: { 'plan.html': { says: ['See plans', 'Change plan', 'Next payment on', 'Your payment is being confirmed. It usually takes a few seconds, and you can leave this page.', 'Your payment is still being confirmed. This goes on by itself, and you can leave this page.'] },
    // What two pages say of the card is written once.
    'parts.html': { says: ['You type your card on the page of Stripe, our payment service, which may show the sum in your own currency. The receipt comes from Link, a part of Stripe, which sells Formward for us.'] } },
  sentences: (file) => /\/pay\w*\.go$/.test(file),
};

/** Of payment and invoices: billing.spec.ts comes to each. The address of an invoice leads to its file. */
export const ofBilling: OnlyThere = {
  pages: ['/admin/plan/payment', '/admin/plan/invoices/{invoice}'],
  posts: ['/admin/plan/card', '/admin/plan/receipts', '/admin/plan/cancel', '/admin/plan/keep'],
  templates: ['plan_billing.html'],
  partsOf: { 'plan.html': { says: ['Payment and invoices'] } },
  sentences: (file) => /\/(billing\w*|features)\.go$/.test(file), // the question about cancelling names each feature that stops
};

/** Of a payment that failed: failed.spec.ts comes to each. Its notice is on every page of the organization, in the words of the code. */
export const ofFailing: OnlyThere = {
  pages: ['/admin/plan/fix'],
  posts: ['/admin/plan/fix', '/admin/plan/fix/card'],
  templates: ['plan_fix.html'],
  partsOf: {},
  sentences: (file) => /\/fail\w*(?<!_mail)\.go$/.test(file),
};

/** Of changing what is paid: change.spec.ts comes to each. */
export const ofChanging: OnlyThere = {
  pages: [],
  posts: ['/admin/plan/choose/{plan}/card'],
  templates: ['plan_change.html', 'plan_down.html'],
  partsOf: { 'plan.html': { says: ['Keep my plan'] }, 'base.html': { says: ['Your bank wants you to confirm the payment.', 'Confirm the payment'] }, 'plan_choose.html': { says: ['Go down'] },
    'parts.html': { says: ['We cannot say what it costs right now. Try again in a few minutes.'] } }, // two pages say it
  sentences: (file) => /\/(change\w*|press|keep)\.go$/.test(file),
};

/** Of an extra beside a plan, and of pages without email: extras.spec.ts comes to each. */
export const ofExtras: OnlyThere = {
  pages: ['/admin/plan/extras/{extra}'],
  posts: ['/admin/plan/extras/{extra}', '/admin/plan/extras/{extra}/card', '/admin/plan/extras/{extra}/stop', '/admin/plan/extras/{extra}/keep'],
  templates: ['plan_extra.html'],
  partsOf: { 'parts.html': { says: ['Extras', 'Added to any plan. Add or stop one at any time.', 'Emails about new messages, and emails to your waitlists.', 'a month.', 'Add', 'Stop', 'Keep it', 'until'] } },
  sentences: (file) => /\/extra\w*\.go$/.test(file),
};

/**
 * Of the yes of an address that is nobody's in the organization: the states of every-service-page.spec.ts come to each, and
 * steps.spec.ts sends the link of an action again, with a script and without one.
 */
const ofNotices = { pages: ['/notify/{secret}', '/notify/done', '/notify/end/{key}'], posts: ['/notify/{secret}', '/notify/end/{key}', '/admin/forms/{id}/send-link', '/admin/forms/{id}/after/{step}/send-link'] };

/** Of accepting new terms: terms.spec.ts goes the ways, and the states of every-service-page.spec.ts come to each. TestThePageThatAsksForTheNewTerms has its words. */
export const ofNewTerms: OnlyThere = { pages: [], posts: ['/account/terms'], templates: ['terms.html'], partsOf: {}, sentences: (file) => file.endsWith('/terms.go') };

/** Of deleting one's account: account-delete.spec.ts goes the ways, and the states of every-service-page.spec.ts come to each. */
export const ofDeleting = {
  pages: ['/admin/account/delete', '/account/deleted'], posts: ['/admin/account/delete'], templates: ['delete_fields.html'],
  partsOf: { 'account.html': { says: ['Delete your account', 'You leave every organization you are in.', 'Delete my account'] } },
  sentences: (file: string) => file.endsWith('/deleting.go'),
  /** Those of them that stand on the page after it. The others are the question's. */
  after: ['Account deleted', 'Your account is deleted', 'You are signed out everywhere.', 'Sign in'],
};

/** Of deleting an organization: organization-delete.spec.ts goes the ways, and the states of every-service-page.spec.ts come to each. */
export const ofRemoving = {
  pages: ['/admin/organization/delete', '/organization/deleted'], posts: ['/admin/organization/delete'],
  sentences: (file: string) => /\/removing\w*\.go$/.test(file),
  /** Those of them that stand on the page after it. The others are the question's. */
  after: ['Deleted', 'is deleted', 'Its forms no longer accept messages. Your own account is still here.', 'Go on', 'Go to'],
};

/** Of a suspended organization: suspended.spec.ts comes to each. */
export const ofSuspending: OnlyThere = {
  // Its button posts to an address that an install has too.
  pages: ['/admin/organization/forms'], posts: [], templates: ['suspended_forms.html'],
  // The line over a page that goes on.
  partsOf: { 'base.html': { says: ['is suspended.', 'Go back'] } },
  sentences: (file: string) => file.endsWith('/suspended.go'),
};

/**
 * The website: the states of every-service-page.spec.ts come to each, and website.spec.ts goes its ways. Its home page is at
 * "/", which an install answers too, so that address is not on the list.
 */
export const ofTheWebsite: Omit<OnlyThere, 'sentences'> = {
  pages: ['/self-hosting', '/pricing', '/terms', '/privacy', '/privacy/dont-count', '/acceptable-use', '/data', '/robots.txt', '/sitemap.xml'], posts: ['/privacy/dont-count'], templates: ['web_home.html', 'web_selfhost.html', 'web_pricing.html', 'web_legal.html', 'web_dontcount.html'],
  // The header and the footer of each of its pages.
  partsOf: { 'parts.html': { says: ['How it works', 'Prices', 'Host it yourself', 'Sign in', 'Start free', 'Put your first form to work', 'Formward is open source, AGPL-3.0.', 'Terms', 'Privacy', 'Acceptable use', 'Who is responsible', 'Source code'] } },
};

/**
 * Of an agent of whoever runs the service (T66 and T68 of phase 6): owner.spec.ts and owner-delete.spec.ts go its ways, and the states of
 * every-service-page.spec.ts come to the page. Each answers every method, as an address that isn't there does.
 */
export const ofTheOwner: OnlyThere & { forAgents: string[] } = {
  pages: ['/service/oauth/authorize', '/service/deletions/{id}'], posts: ['/service/oauth/authorize', '/service/deletions/{id}'],
  /** What an agent asks, and no person: hosted_owner_*_test.go. */
  forAgents: ['/service/mcp', '/service/oauth/register', '/service/oauth/token', '/service/apps/{id}/disconnect', '/.well-known/oauth-protected-resource/service/mcp', '/.well-known/oauth-authorization-server/service'],
  templates: ['service_approve.html', 'service_delete.html'], partsOf: { 'account.html': { says: ['Agents that run the service'] } },
  // asked*.go: the page of a deletion, and the email of one.
  sentences: (file) => /\/asked\w*\.go$/.test(file),
};

/** Each part of the service that has a list above. A new one is added here, and all that it has is then left out. */
const eachPart: Partial<Omit<OnlyThere, 'sentences'>>[] = [ofAccounts, ofOrganizations, ofThePlan, ofPaying, ofBilling, ofFailing, ofChanging, ofExtras, ofNotices, ofDeleting, ofRemoving, ofSuspending, ofTheWebsite, ofNewTerms, { ...ofTheOwner, pages: [...ofTheOwner.pages, ...ofTheOwner.forAgents], posts: [...ofTheOwner.posts, ...ofTheOwner.forAgents] }];

/** What only the hosted service has. The lists of an install leave these out (pages.spec.ts and no-script.spec.ts). */
export const onlyOnTheService: Omit<OnlyThere, 'sentences'> = {
  pages: eachPart.flatMap((part) => part.pages ?? []),
  posts: eachPart.flatMap((part) => part.posts ?? []),
  templates: eachPart.flatMap((part) => part.templates ?? []),
  partsOf: ofBoth(...eachPart.map((part) => part.partsOf ?? {})),
};

/** Lists of several parts of the service as one: a template may be on more than one of them. */
function ofBoth(...lists: OnlyThere['partsOf'][]): OnlyThere['partsOf'] {
  const all: OnlyThere['partsOf'] = {};
  for (const [file, { says, wrong }] of lists.flatMap((list) => Object.entries(list))) {
    all[file] = { says: [...(all[file]?.says ?? []), ...says], wrong: [...(all[file]?.wrong ?? []), ...(wrong ?? [])] };
  }
  return all;
}

/** Which of the addresses on a list were not among what a browser asked for: `/verify/done` is no secret. */
export function notAsked(list: string[], paths: string[]): string[] {
  const here = (route: string, path: string) => new RegExp(`^${route.replace(/\{\w+\}/g, '[^/]+')}$`).test(path.replace(/^\/o\/[^/]+/, ''));
  const is = (path: string) => list.find((route) => route === path.replace(/^\/o\/[^/]+/, '')) ?? list.find((route) => here(route, path));
  const came = new Set(paths.map(is));
  return list.filter((route) => !came.has(route));
}

/** Each address that a browser leads somebody to, and each form that it sends. */
export function navigations(context: BrowserContext): { method: string; path: string }[] {
  const asked: { method: string; path: string }[] = [];
  context.on('request', (r) => {
    if (r.isNavigationRequest()) asked.push({ method: r.method(), path: new URL(r.url()).pathname });
  });
  return asked;
}

/** Mia is a member of an organization with nothing in it, and of one with a form and a waitlist that nobody has written to. */
export const nothingYet: Holds = {
  organizations: [{ name: 'Cargo' }, { name: 'Dockside', forms: [{ id: 'dock-form', name: 'Berths' }], waitlists: [{ id: 'dock-list', name: 'Moorings' }] }].map((o) => ({
    ...o, members: [{ email: 'ada@example.com', role: 'owner' as const }, { email: 'mia@example.com', role: 'member' as const }],
  })),
};

/**
 * What a template says to a member where there is nothing yet, and where in `nothingYet`. An install has no member, so
 * pages.spec.ts leaves these words out, for that template alone, and roles.spec.ts looks for each on the service.
 */
export const emptyForAMember = [
  { template: 'home.html', in: 'Cargo', path: '/admin', says: ['No messages yet', 'When a form is set up, its messages show here.'] },
  { template: 'dashboard.html', in: 'Cargo', path: '/admin/forms', says: ['When a form is set up, its messages show here.'] },
  { template: 'waitlists.html', in: 'Cargo', path: '/admin/waitlists', says: ['When a waitlist is set up, the people on it show here.'] },
  { template: 'form_detail.html', in: 'Dockside', path: '/admin/forms/dock-form', says: ['They show here as they arrive.'] },
  { template: 'waitlist_detail.html', in: 'Dockside', path: '/admin/waitlists/dock-list', says: ['People show here from number 1 as they join.'] },
];

/** What a spec of the hosted service imports. Every page is watched, as in support/test.ts. */
export const test = base.extend<OfTheService>({
  holds: [two, { option: true }],
  hostedOptions: [{}, { option: true }],
  sells: [undefined, { option: true }],
  stripe: async ({ sells }, use) => {
    if (!sells) return use(undefined as never); // a test that asks for it says what is sold
    const stripe = await startStripe(sells);
    await use(stripe);
    await stripe.ends();
  },
  hosted: async ({ holds, hostedOptions, stripe }, use) => {
    const app = await startHosted(holds, { ...hostedOptions, stripe });
    await use(app);
    await app.stop();
  },
  baseURL: async ({ hosted }, use) => use(hosted.url),
  browserOf: async ({ browser, hosted }, use) => {
    const open: BrowserContext[] = [];
    await use(async (email, options) => {
      const context = await browser.newContext({ baseURL: hosted.url, ...options });
      open.push(context);
      await context.addCookies([{ name: 'formward_session', value: hosted.session(email), url: hosted.url, httpOnly: true, sameSite: 'Lax' }]);
      return context;
    });
    await Promise.all(open.map((context) => context.close()));
  },
});
