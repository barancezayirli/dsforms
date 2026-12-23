// The hosted service: the built program on a folder with people and organizations in it, each test with its own.
import { execFileSync } from 'node:child_process';
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import type { BrowserContext, BrowserContextOptions } from '@playwright/test';
import { startApp, type App, type StartOptions } from './app.ts';
import { test as base } from './test.ts';

export { expect } from './test.ts';

export type Role = 'owner' | 'admin' | 'member';

/** What is in the folder before the program starts. */
export interface Holds {
  organizations: {
    /** Its name, by which the test asks for it: no two have the same. */
    name: string;
    /** Who is in it, the first an owner. An email that is in several is one person. */
    members: { email: string; role: Role }[];
    /** Their ids are those of their public addresses, so none is there twice. */
    forms?: { id: string; name: string; /** The newest first: they get the ids `<form>-1`, `<form>-2`. */ messages?: string[]; /** In quarantine: `<form>-held-1`. */ held?: string[] }[];
    waitlists?: { id: string; name: string; /** Emails, in the order they signed up. */ people?: string[] }[];
  }[];
  /** People with an account who are in no organization. */
  alone?: string[];
  /** What the plan of every organization allows, where a test wants less than plenty. */
  limits?: Partial<typeof plenty>;
}

const plenty = { forms: 100, users: 100, messages: 10_000, heldDays: 14, notices: true, waitlistMail: true, agents: true };

/** Everybody's. */
export const passphrase = 'a long passphrase';

export interface Hosted extends App {
  /** The id of an organization, by its name. */
  id(organization: string): string;
  /** An address of its pages: `at('Acme', '/admin/forms')`. */
  at(organization: string, path?: string): string;
  /** The session of somebody, by email, as the cookie of a browser that is signed in. */
  session(email: string): string;
}

/** Fills an empty folder, and says what is in it. */
function fill(folder: string, holds: Holds): { organizations: Record<string, string>; sessions: Record<string, string> } {
  const program = process.env.E2E_HOSTED_FOLDER;
  if (!program) throw new Error('nothing to fill the folder with: playwright.config.ts builds it before the run (support/build.ts)');
  mkdirSync(folder, { mode: 0o700 });
  const want = {
    passphrase, limits: { ...plenty, ...holds.limits }, alone: holds.alone ?? [],
    organizations: holds.organizations.map((o) => ({ ...o, forms: o.forms ?? [], waitlists: o.waitlists ?? [] })),
  };
  return JSON.parse(execFileSync(program, [folder], { input: JSON.stringify(want), encoding: 'utf8', stdio: ['pipe', 'pipe', 'pipe'] }));
}

/** Starts the service on a new folder with this in it. */
export async function startHosted(holds: Holds, { env, ...options }: Omit<StartOptions, 'binary' | 'prepare'> = {}): Promise<Hosted> {
  const binary = process.env.E2E_BINARY;
  if (!binary) throw new Error('no built program: playwright.config.ts builds it before the run (support/build.ts)');
  let made: ReturnType<typeof fill>;
  const app = await startApp({
    binary, ...options,
    prepare: (folder) => (made = fill(join(folder, 'hosted'), holds)),
    env: {
      HOSTED_DIR: 'hosted', // below its own folder, where it is started
      DB_PATH: undefined, BACKUP_LOCAL_DIR: undefined, MCP_OAUTH: undefined,
      TERMS_URL: 'https://example.com/terms', PRIVACY_URL: 'https://example.com/privacy', TERMS_VERSION: '2027-04', OWN_ADDRESSES: '203.0.113.7',
      // Nobody listens there: an email that is due is not sent, and holds up no page.
      ...(!options.mail && { SMTP_HOST: '127.0.0.1', SMTP_PORT: '9', SMTP_FROM: 'forms@example.com' }),
      ...env,
    },
  });
  const found = (of: Record<string, string>, name: string, what: string) => {
    if (!of[name]) throw new Error(`there is no ${what} ${name}, but ${Object.keys(of).join(', ') || 'none'}`);
    return of[name];
  };
  const id = (organization: string) => found(made.organizations, organization, 'organization');
  return Object.assign(app, {
    id,
    at: (organization: string, path = '/admin') => `/o/${id(organization)}${path}`,
    session: (email: string) => found(made.sessions, email, 'person'),
  });
}

interface OfTheService {
  /** What is in the folder. Two organizations by default, with one person in both: see `two`. */
  holds: Holds;
  /** Settings of the service, over those of every test. */
  hostedOptions: Omit<StartOptions, 'binary' | 'prepare'>;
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

/**
 * What only the hosted service has. The lists of an install leave these out (pages.spec.ts and no-script.spec.ts), and
 * accounts.spec.ts comes to each of them on the service, so what is added here is looked for there.
 */
export const onlyOnTheService: {
  pages: string[];
  posts: string[];
  templates: string[];
  /** What a template that both have says there alone, and which of its fields can be wrong there alone. */
  partsOf: Record<string, { says: string[]; wrong?: string[] }>;
} = {
  pages: ['/signup', '/forgot', '/verify', '/verify/done', '/reset/done', '/address/done', '/verify/', '/verify/{secret}', '/reset/', '/reset/{secret}', '/address/', '/address/{secret}'],
  posts: ['/signup', '/forgot', '/verify/again', '/admin/account/email', '/verify/', '/verify/{secret}', '/reset/', '/reset/{secret}', '/address/', '/address/{secret}'],
  templates: ['signup.html', 'forgot.html', 'reset.html', 'account_state.html', 'icons_hosted.html'],
  partsOf: {
    'login.html': { says: ['Email', 'Forgot your password?', 'Create an account', 'Just signed up? Open the link in our email first.'] },
    'account.html': { says: ['Email', 'We send a link to the new address first.', 'Change email'], wrong: ['email', 'email_password'] },
  },
};

/** What a spec of the hosted service imports. Every page is watched, as in support/test.ts. */
export const test = base.extend<OfTheService>({
  holds: [two, { option: true }],
  hostedOptions: [{}, { option: true }],
  hosted: async ({ holds, hostedOptions }, use) => {
    const app = await startHosted(holds, hostedOptions);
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
