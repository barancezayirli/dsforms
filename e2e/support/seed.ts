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

/** Fills the app through its own pages and addresses. Each call makes a new set, with names of its own. */
export async function seed(_app: App): Promise<Seeded> {
  throw new Error('todo: seed');
}
