// The ready-made form: set up as its owner does, and filled in as a visitor does, alone or in a frame.
import { DatabaseSync } from 'node:sqlite';
import { join } from 'node:path';
import type { FrameLocator, Page } from '@playwright/test';
import type { App } from './app.ts';
import { choose, newForm, type Asking, type Row } from './made.ts';
import { expect } from './test.ts';

/** Where a ready-made form stands: a page of its own, or a frame on a page. */
export type Form = Page | FrameLocator;

export interface Words {
  title?: string;
  button?: string;
  thanks?: string;
  colours?: 'light' | 'dark' | 'visitor';
}

/** Saves the words and the colours of a ready-made form. */
export async function setUp(page: Asking, id: string, { title = '', button = '', thanks = '', colours = 'light' }: Words, section = `/admin/forms/${id}/ready`): Promise<void> {
  const saved = await page.request.post(section, { form: { title, button, thanks, colours }, maxRedirects: 0 });
  if (saved.status() !== 302) throw new Error(`the ready-made form was not saved: ${saved.status()}`);
}

/** The form of the pictures. */
export const drawn: Words = { title: 'Ask for a quote', button: 'Send', thanks: 'Thanks, we answer within a day.' };
export const drawnFields: Row[] = [['name', 'text', true], ['email', 'email', true], ['how_many', 'number', false], ['message', 'long', true]];

/** Makes a form with these fields, or with any, and these words, signed in: its id. */
export async function readyForm(page: Asking, words: Words = drawn, fields: Row[] | null = drawnFields, made: Record<string, string> = {}): Promise<string> {
  const id = await newForm(page, { name: 'Quote request', ...made });
  if (fields) await choose(page, id, fields);
  await setUp(page, id, words);
  return id;
}

export const isMissing = 'This is needed.';
export const isNoAddress = 'This is not an email address.';
export const isNoNumber = 'This is not a number.';

export const press = (form: Form, name = 'Send') => form.getByRole('button', { name, exact: true });
/** A field by its label, as it is read. */
export const labelled = (form: Form, label: string) => form.getByLabel(label, { exact: true });

/** What somebody types into the form of the pictures. */
export const typed = { Name: 'Kenji Sato', Email: 'kenji@example.com', 'How many (optional)': '40', Message: 'I need boxes.\nBy Friday.' };
export const typedAs = { name: 'Kenji Sato', email: 'kenji@example.com', how_many: '40', message: 'I need boxes.\nBy Friday.' };

export async function fillIn(form: Form, values: Record<string, string> = typed): Promise<void> {
  for (const [label, value] of Object.entries(values)) await labelled(form, label).fill(value);
}

/** Fails unless all that was typed is still in the form. */
export async function stillTyped(form: Form, values: Record<string, string> = typed): Promise<void> {
  for (const [label, value] of Object.entries(values)) await expect(labelled(form, label), `what was typed as ${label}`).toHaveValue(value);
}

export const thanked = (form: Form, words = drawn.thanks!) => expect(form.getByRole('heading', { name: words, exact: true })).toBeVisible();

/** What a form was sent, as it is stored: in the inbox, or held. */
export function kept(app: App, id: string, held = false): Record<string, string>[] {
  const db = new DatabaseSync(join(app.folder, 'app.db'), { readOnly: true, timeout: 5_000 });
  try {
    return db.prepare('SELECT data FROM submissions WHERE form_id = ? AND is_held = ? ORDER BY rowid').all(id, held ? 1 : 0)
      .map((row) => {
        const { ...data } = JSON.parse(row.data as string) as Record<string, string>;
        return Object.fromEntries(Object.entries(data).map(([name, value]) => [name, value.replaceAll('\r\n', '\n')]));
      });
  } finally {
    db.close();
  }
}
