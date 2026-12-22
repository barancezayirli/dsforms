import type { Page } from '@playwright/test';

export interface SignIn {
  /** The first person of a new install by default. */
  username?: string;
  password?: string;
}

/** Signs in through the sign-in page and resolves on the page after it. Throws when the app refuses. */
export async function signIn(_page: Page, _who: SignIn = {}): Promise<void> {
  throw new Error('todo: signIn');
}
