import type { Locator, Page } from '@playwright/test';
import { expect } from './test.ts';

/** The places of the menu, in its order, each with its address (GRD-AC39). */
export const places: [name: string, path: string][] = [
  ['Home', '/admin'],
  ['Forms', '/admin/forms'],
  ['Waitlists', '/admin/waitlists'],
  ['Quarantine', '/admin/quarantine'],
  ['Filter rules', '/admin/rules'],
  ['Users', '/admin/users'],
  ['API tokens', '/admin/tokens'],
  ['Agent skills', '/admin/skills'],
  ['Settings', '/admin/settings/branding'],
  ['Backups', '/admin/backups'],
];

/** A place in the menu, with or without a number beside it. */
export const place = (page: Page, name: string): Locator =>
  page.getByRole('navigation').first().getByRole('link', { name: new RegExp(`^${name}\\b`) });

/** What opens the menu on a phone and makes it narrow on a wide screen: whatever is pressed, by its name. */
export const menuButton = (page: Page): Locator =>
  page
    .locator('button, summary, a, label')
    .and(page.getByLabel(/\bmenu\b/i).or(page.getByText(/\bmenu\b/i)).or(page.getByTitle(/\bmenu\b/i)))
    .filter({ visible: true })
    .first();

/** Opens the menu when it is closed, and resolves when its places can be seen. */
export async function openMenu(page: Page): Promise<void> {
  const last = place(page, 'Backups');
  if (!(await last.isVisible()) || !(await inWindow(last))) await menuButton(page).click({ timeout: 3_000 });
  await expect(last, 'the menu is open').toBeInViewport();
}

async function inWindow(what: Locator): Promise<boolean> {
  return what.evaluate((el) => {
    const { left, right } = el.getBoundingClientRect();
    return right > 0 && left < innerWidth;
  });
}
