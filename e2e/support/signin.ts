import type { Page } from '@playwright/test';

export interface SignIn {
  /** The first person of a new install by default. */
  username?: string;
  password?: string;
}

/** Signs in through the sign-in page and resolves on the page after it. Throws when the app refuses. */
export async function signIn(page: Page, { username = 'admin', password = 'admin' }: SignIn = {}): Promise<void> {
  await page.goto('/admin/login');
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill(password);
  const [answer] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === '/admin/login'),
    page.getByRole('button', { name: 'Sign in' }).click(),
  ]);
  const to = answer.headers()['location'];
  if (answer.status() !== 302 || !to || to.startsWith('/admin/login')) {
    throw new Error(`sign-in of ${username} was refused: status ${answer.status()}, sent to ${to ?? 'nowhere'}`);
  }
  await page.waitForURL((url) => url.pathname !== '/admin/login');
}
