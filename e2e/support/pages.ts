import type { Seeded } from './seed.ts';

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
  { name: 'search, no words', route: '/admin/search', path: '/admin/search', ...empty },
  { name: 'new form', route: '/admin/forms/new', path: '/admin/forms/new', ...empty },
  { name: 'new waitlist', route: '/admin/waitlists/new', path: '/admin/waitlists/new', ...empty },
  { name: 'new user', route: '/admin/users/new', path: '/admin/users/new', ...empty },
  { name: 'new token', route: '/admin/tokens/new', path: '/admin/tokens/new', ...empty },
  { name: 'account', route: '/admin/account', path: '/admin/account', ...empty },
  { name: 'backups', route: '/admin/backups', path: '/admin/backups', ...empty },
  { name: 'consent, app not registered', route: '/oauth/authorize', path: '/oauth/authorize?client_id=nobody', ...on('empty', true, 400) },

  { name: 'home', route: '/admin', path: '/admin', ...seeded },
  { name: 'forms', route: '/admin/forms', path: '/admin/forms', shows: (d) => d.form.name, ...seeded },
  { name: 'form', route: '/admin/forms/{id}', path: (d) => `/admin/forms/${d.form.id}`, shows: (d) => d.message.text, ...seeded },
  { name: 'form, no messages', route: '/admin/forms/{id}', path: (d) => `/admin/forms/${d.emptyForm.id}`, shows: (d) => d.emptyForm.name, ...seeded },
  { name: 'form settings', route: '/admin/forms/{id}/edit', path: (d) => `/admin/forms/${d.form.id}/edit`, shows: (d) => d.form.name, ...seeded },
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
