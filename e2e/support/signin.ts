import type { Page } from '@playwright/test';
import { button, field } from './parts.ts';

export interface SignIn {
  /** The first person of a new install by default. */
  username?: string;
  password?: string;
}

/** Types a name and a password on the sign-in page that is open, and sends them. The service asks for an email there. */
export async function signsIn(page: Page, name = 'admin', password = 'admin') {
  await field(page, 'Username').or(field(page, 'Email')).fill(name);
  await field(page, 'Password').fill(password);
  await button(page, 'Sign in').click();
}

/** Signs in through the sign-in page and resolves on the page after it. Throws when the app refuses. */
export async function signIn(page: Page, { username = 'admin', password = 'admin' }: SignIn = {}): Promise<void> {
  await page.goto('/admin/login');
  const [answer] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === '/admin/login'),
    signsIn(page, username, password),
  ]);
  const to = answer.headers()['location'];
  if (answer.status() !== 302 || !to || to.startsWith('/admin/login')) {
    throw new Error(`sign-in of ${username} was refused: status ${answer.status()}, sent to ${to ?? 'nowhere'}`);
  }
  await page.waitForURL((url) => url.pathname !== '/admin/login');
}
