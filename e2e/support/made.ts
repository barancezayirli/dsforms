import { randomBytes } from 'node:crypto';
import type { Page } from '@playwright/test';

/** A form made through its page, signed in: its id. */
export async function newForm(page: Page, fields: Record<string, string>): Promise<string> {
  const made = await page.request.post('/admin/forms/new', { form: fields, maxRedirects: 0 });
  const id = /^\/admin\/forms\/([^/]+)\/edit$/.exec(made.headers()['location'] ?? '')?.[1];
  if (!id) throw new Error(`the form was not made: ${made.status()} ${await made.text()}`);
  return id;
}

/** Sends messages to a form as its visitors do, each from an address of their own. Which is the newest is not certain. */
export async function write(page: Page, form: string, messages: Record<string, string>[]): Promise<void> {
  await Promise.all(messages.map(async (fields) => {
    const from = `2001:db8::${randomBytes(2).toString('hex')}:${randomBytes(2).toString('hex')}`;
    const sent = await page.request.post(`/f/${form}`, { form: fields, headers: { 'x-forwarded-for': from }, maxRedirects: 0 });
    if (sent.status() !== 302) throw new Error(`the message was not taken: ${sent.status()} ${await sent.text()}`);
  }));
}

/** Gives every held message back to its inbox, as "Not spam" does: what is odd enough for a test is often held. */
export async function restoreHeld(page: Page): Promise<void> {
  const list = await (await page.request.get('/admin/quarantine')).text();
  for (const id of new Set([...list.matchAll(/\/admin\/quarantine\?sel=([0-9a-f-]{36})/g)].map((m) => m[1]))) {
    const back = await page.request.post(`/admin/quarantine/${id}/restore`, { maxRedirects: 0 });
    if (back.status() !== 303) throw new Error(`${id} was not given back: ${back.status()}`);
  }
}
