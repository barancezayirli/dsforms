// What an agent set up that waits for a person (T52 of phase 5). It is put into the data beside the program: no page adds
// one, and the tools of the agents have tests of their own. `file` is that of an install, or of one organization.
import { randomUUID } from 'node:crypto';
import { beside } from './happened.ts';

export const formBuilder = 'Form builder, an agent of admin';

/** Gives a form an action that an agent added and nobody turned on. The answer is its id. */
export function agentAdds(file: string, form: string, kind: 'email' | 'slack' | 'webhook' | 'twenty', target: string, { tag = '', fields = '{}' } = {}): string {
  const id = randomUUID();
  beside(file, (db) => {
    db.prepare(`INSERT INTO steps (id, form_id, place, kind, is_on, target, fields, only_tag, waits, added_by, added_at)
      VALUES (?, ?, (SELECT count(*) FROM steps WHERE form_id = ?), ?, 0, ?, ?, ?, 1, ?, '2026-12-28 09:30:00')`).run(id, form, form, kind, target, fields, tag, formBuilder);
  });
  return id;
}

/** Has an agent change where a step that waits goes, while its page is open. */
export const agentChanges = (file: string, step: string, target: string) =>
  beside(file, (db) => { db.prepare('UPDATE steps SET target = ? WHERE id = ?').run(target, step); });

/** Has an agent set a link as the freebie of a form, beside what the form gives, if it gives something. */
export const linkWaits = (file: string, form: string, link: string, name = 'The guide for this year', subject = 'Yours', text = 'Here') =>
  beside(file, (db) => {
    db.prepare(`INSERT INTO freebies (form_id, id, link, name, subject, body, since, link_waits, link_name, link_by, link_at) VALUES (?, ?, '', '', ?, ?, datetime('now'), ?, ?, ?, '2026-12-28 09:30:00')
      ON CONFLICT (form_id) DO UPDATE SET link_waits = excluded.link_waits, link_name = excluded.link_name, link_by = excluded.link_by, link_at = excluded.link_at`)
      .run(form, randomUUID(), subject, text, link, name, formBuilder);
  });
