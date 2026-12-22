import { createHash, randomBytes } from 'node:crypto';
import type { App } from './app.ts';

export interface Seeded {
  /** A form that holds `message` and `held`. */
  form: { id: string; name: string };
  /** A form nobody has written to. */
  emptyForm: { id: string; name: string };
  /** A message in the inbox of `form`; `text` is what its visitor wrote. */
  message: { id: string; text: string };
  /** A message to `form` that waits in quarantine, and the address it says it is from. */
  held: { id: string; from: string };
  /** A waitlist with one signup, and an email sent to it. */
  waitlist: { id: string; name: string; email: string };
  emptyWaitlist: { id: string; name: string };
  broadcast: { id: string; subject: string };
  /** A blocked address on the rules page. */
  rule: { value: string };
  token: { name: string };
  user: { username: string; password: string };
  /** An app that asks for access: its name, and the address of the page that asks the person. */
  consent: { client: string; path: string };
}

/** The held messages that a page of the quarantine links to, whatever else its addresses say. */
export const heldIn = (html: string) => new Set([...html.matchAll(/"\/admin\/quarantine\?[^"]*?\bsel=([0-9a-f-]{36})/g)].map((m) => m[1]));

/** Fills the app through its own pages and addresses. Each call makes a new set, with names of its own. */
export async function seed(app: App): Promise<Seeded> {
  const tag = randomBytes(4).toString('hex');
  let cookie = '';

  /** One request, which must answer with `status`; its body and where it sends the browser. */
  async function call(path: string, status: number, init: RequestInit = {}) {
    const headers = { cookie, ...(init.headers as Record<string, string> | undefined) };
    const res = await fetch(`${app.url}${path}`, { ...init, redirect: 'manual', headers });
    const body = await res.text();
    if (res.status !== status) {
      throw new Error(`seed: ${init.method ?? 'GET'} ${path} answered ${res.status}, not ${status}: ${body.slice(0, 500)}`);
    }
    return { body, to: res.headers.get('location') ?? '', cookies: res.headers.getSetCookie() };
  }
  const post = (path: string, fields: Record<string, string>, status = 302, headers: Record<string, string> = {}) =>
    call(path, status, { method: 'POST', body: new URLSearchParams(fields), headers });
  /** The first group of `pattern` in `text`, which must be there. */
  const found = (text: string, pattern: RegExp, what: string) => {
    const match = pattern.exec(text);
    if (!match) throw new Error(`seed: ${what} is not in: ${text.slice(0, 500)}`);
    return match[1];
  };

  const signedIn = await post('/admin/login', { username: 'admin', password: 'admin' });
  if (signedIn.to.startsWith('/admin/login')) throw new Error('seed: the sign-in was refused');
  cookie = signedIn.cookies.map((c) => c.split(';')[0]).join('; ');

  async function newForm(name: string) {
    const { to } = await post('/admin/forms/new', { name });
    return { id: found(to, /^\/admin\/forms\/([^/]+)\/edit$/, 'the new form'), name };
  }
  const form = await newForm(`Contact ${tag}`);
  const emptyForm = await newForm(`Quiet ${tag}`);

  // Each visitor writes from an address of their own, so none counts as the same one writing again.
  const submit = (fields: Record<string, string>) =>
    post(`/f/${form.id}`, fields, 302, { 'x-forwarded-for': `2001:db8::${randomBytes(2).toString('hex')}` });

  const text = `Please call me about order n${tag}`;
  await submit({ name: 'A visitor', email: `visitor-${tag}@example.com`, message: text });
  const inbox = await call(`/admin/forms/${form.id}`, 200);
  const message = { id: found(inbox.body, /\/submissions\/([0-9a-f-]{36})/, 'the message'), text };

  // A link written as markup is enough to be held.
  const from = `held-${tag}@example.com`;
  const heldIds = async () => {
    const { body } = await call('/admin/quarantine', 200);
    return heldIn(body);
  };
  const before = await heldIds();
  await submit({ name: 'A seller', email: from, message: '<a href="http://example.com/offer">look</a>' });
  const added = [...(await heldIds())].filter((id) => !before.has(id));
  if (added.length !== 1) throw new Error(`seed: ${added.length} new messages wait in quarantine, not 1`);
  const held = { id: added[0], from };

  async function newWaitlist(name: string) {
    const { to } = await post('/admin/waitlists/new', { name });
    return { id: found(to, /^\/admin\/waitlists\/([^/]+)\/edit$/, 'the new waitlist'), name };
  }
  const list = await newWaitlist(`Launch ${tag}`);
  const emptyWaitlist = await newWaitlist(`Later ${tag}`);
  const email = `signup-${tag}@example.com`;
  await post(`/w/${list.id}`, { email });
  const subject = `News ${tag}`;
  const sent = await post(`/admin/waitlists/${list.id}/broadcast`, { subject, body: 'We open soon.' });
  const broadcast = { id: found(sent.to, /\/broadcasts\/([^/?]+)$/, 'the new email'), subject };

  const rule = { value: `blocked-${tag}@example.com` };
  await post('/admin/rules', { kind: 'block', type: 'email', value: rule.value }, 303);

  const token = { name: `Script ${tag}` };
  await post('/admin/tokens', { name: token.name, scopes: 'read', reach: 'all' }, 200);

  const user = { username: `person-${tag}`, password: `password-${tag}` };
  await post('/admin/users/new', { ...user, confirm_password: user.password });

  const client = `Assistant ${tag}`;
  const redirect = 'http://127.0.0.1:9/callback'; // Never visited: nobody answers the question.
  const registered = await call('/oauth/register', 201, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ client_name: client, redirect_uris: [redirect] }),
  });
  const query = new URLSearchParams({
    response_type: 'code',
    client_id: (JSON.parse(registered.body) as { client_id: string }).client_id,
    redirect_uri: redirect,
    state: tag,
    code_challenge: createHash('sha256').update(randomBytes(32)).digest('base64url'),
    code_challenge_method: 'S256',
  });

  return {
    form,
    emptyForm,
    message,
    held,
    waitlist: { ...list, email },
    emptyWaitlist,
    broadcast,
    rule,
    token,
    user,
    consent: { client, path: `/oauth/authorize?${query}` },
  };
}
