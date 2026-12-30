import { randomBytes } from 'node:crypto';
import type { Page } from '@playwright/test';
import { heldIn } from './seed.ts';

/** What sends requests as the person who is signed in: a page, or a set of requests without one. */
export type Asking = Pick<Page, 'request'>;

/** A form made through its page, signed in: its id. The page it leads to is asked for, which says that it was made: the one a test opens first doesn't. */
export async function newForm(page: Asking, fields: Record<string, string>): Promise<string> {
  const made = await page.request.post('/admin/forms/new', { form: fields, maxRedirects: 0 });
  const id = /^\/admin\/forms\/([^/]+)\/[a-z]+$/.exec(made.headers()['location'] ?? '')?.[1];
  if (!id) throw new Error(`the form was not made: ${made.status()} ${await made.text()}`);
  await page.request.get(made.headers()['location']!);
  return id;
}

/** A waitlist made through its page, signed in: its id. */
export async function newWaitlist(page: Asking, fields: { name: string } & Record<string, string>): Promise<string> {
  const made = await page.request.post('/admin/waitlists/new', { form: fields, maxRedirects: 0 });
  const id = /^\/admin\/waitlists\/([^/]+)\/edit$/.exec(made.headers()['location'] ?? '')?.[1];
  if (!id) throw new Error(`the waitlist was not made: ${made.status()} ${await made.text()}`);
  await page.request.get(`/admin/waitlists/${id}/edit`); // says that it was made
  return id;
}

/** Deletes a waitlist, as its settings do. */
export async function deletesWaitlist(page: Asking, id: string): Promise<void> {
  const gone = await page.request.post(`/admin/waitlists/${id}/delete`, { maxRedirects: 0 });
  if (gone.status() !== 302) throw new Error(`the waitlist was not deleted: ${gone.status()} ${await gone.text()}`);
  await page.request.get('/admin/waitlists'); // says that it is
}

/** A field that a form accepts: its name, its kind, and whether a message needs it. */
export type Row = [name: string, kind: 'text' | 'email' | 'number' | 'long', required: boolean];

/** Has a form accept only these fields, as its page sends them. */
export async function choose(page: Asking, form: string, fields: Row[], trap = '_honeypot'): Promise<void> {
  const typed = new URLSearchParams({ accept: 'list', trap });
  for (const [i, [name, kind, required]] of fields.entries()) {
    typed.append('row', `${i}`);
    typed.set(`name-${i}`, name);
    typed.set(`kind-${i}`, kind);
    if (required) typed.set(`required-${i}`, 'on');
  }
  const saved = await page.request.post(`/admin/forms/${form}/fields`, { headers: { 'content-type': 'application/x-www-form-urlencoded' }, data: typed.toString(), maxRedirects: 0 });
  if (saved.status() !== 302) throw new Error(`the fields were not saved: ${saved.status()} ${await saved.text()}`);
}

/** What a form gives: a file, or a link with its name. */
export type Freebie = { name: string; content: Buffer } | { link: string; called: string };

/** Has a form give something, as its page sends it: `section` where the form is of an organization. */
export async function gives(page: Asking, form: string, what: Freebie, letter = { subject: 'Your price list for 2027', text: 'Hi {{name}},\n\nhere is the price list you asked for.' }, section = `/admin/forms/${form}/freebie`): Promise<void> {
  const saved = await page.request.post(section, {
    multipart: 'link' in what ? { give: 'link', link: what.link, link_name: what.called, ...letter } : { give: 'file', ...letter, file: { name: what.name, mimeType: 'application/octet-stream', buffer: what.content } },
    maxRedirects: 0,
  });
  if (saved.status() !== 302) throw new Error(`the freebie was not saved: ${saved.status()} ${await saved.text()}`);
}

/** Fills in a form that gives something, from an address of its own, and says which page of thanks that leads to. */
export async function getsOne(page: Asking, form: string, typed: Record<string, string> = { name: 'Elif Demir', email: 'elif@example.com' }): Promise<string> {
  const from = `2001:db8::${randomBytes(2).toString('hex')}:${randomBytes(2).toString('hex')}`;
  const sent = await page.request.post(`/f/${form}`, { form: { message: 'A question about boxes', ...typed }, headers: { 'x-forwarded-for': from }, maxRedirects: 0 });
  const to = new URL(sent.headers()['location'] ?? '', 'http://nowhere.example').pathname;
  if (!new RegExp(`^/f/${form}/thanks/[^/]+$`).test(to)) throw new Error(`no page with the freebie: ${sent.status()} to ${to}`);
  return to;
}

/** Has visitors see "Made with Formward", or not, as its page sends it. `root` is that of an organization. */
export async function showsName(page: Asking, on: boolean, root = '/admin'): Promise<void> {
  const saved = await page.request.post(`${root}/settings/branding`, { form: { show: on ? 'on' : 'off' }, maxRedirects: 0 });
  if (![302, 303].includes(saved.status())) throw new Error(`the switch was not moved: ${saved.status()} ${(await saved.text()).slice(0, 500)}`);
}

/** Adds something that happens after a submit, as its page sends it: its id. */
export async function addStep(page: Asking, form: string, kind: 'email' | 'slack' | 'discord' | 'waitlist' | 'webhook' | 'page', target: string): Promise<string> {
  const had = await stepsOf(page, form);
  const saved = await page.request.post(`/admin/forms/${form}/after/new/${kind}`, { form: { target, show: 'own' }, maxRedirects: 0 });
  const added = (await stepsOf(page, form)).filter((id) => !had.includes(id));
  if (added.length !== 1) throw new Error(`the step ${kind} was not added: ${saved.status()} ${(await saved.text()).slice(0, 500)}`);
  return added[0]!;
}

/** The ids of the steps of a form, from top to bottom. */
export async function stepsOf(page: Asking, form: string): Promise<string[]> {
  const list = await (await page.request.get(`/admin/forms/${form}/after`)).text();
  return [...list.matchAll(/<a[^>]*href="[^"]*\/after\/([0-9a-f-]{36})"/g)].map((m) => m[1]!);
}

/** Sends messages to a form as its visitors do, each from an address of their own. Which is the newest is not certain. */
export async function write(page: Asking, form: string, messages: Record<string, string>[]): Promise<void> {
  await Promise.all(messages.map(async (fields) => {
    const from = `2001:db8::${randomBytes(2).toString('hex')}:${randomBytes(2).toString('hex')}`;
    const sent = await page.request.post(`/f/${form}`, { form: fields, headers: { 'x-forwarded-for': from }, maxRedirects: 0 });
    if (sent.status() !== 302) throw new Error(`the message was not taken: ${sent.status()} ${await sent.text()}`);
  }));
}

/** Puts these tags on a message, as its page does. */
export async function tag(page: Asking, message: string, ...names: string[]): Promise<void> {
  for (const add of names) {
    const put = await page.request.post(`/admin/submissions/${message}/tag`, { form: { add }, maxRedirects: 0 });
    if (put.status() !== 303) throw new Error(`"${add}" was not put on ${message}: ${put.status()} ${await put.text()}`);
  }
}

/** Gives every held message back to its inbox, as "Not spam" does: what is odd enough for a test is often held. */
export async function restoreHeld(page: Asking): Promise<void> {
  const list = await (await page.request.get('/admin/quarantine')).text();
  for (const id of heldIn(list)) {
    const back = await page.request.post(`/admin/quarantine/${id}/restore`, { maxRedirects: 0 });
    if (back.status() !== 303) throw new Error(`${id} was not given back: ${back.status()}`);
  }
}
