// The parts of the app's own pages that the tests ask for by where they stand.
import type { Locator, Page } from '@playwright/test';

/** The page without its menu. */
export const main = (page: Page) => page.getByRole('main');

/** The entries of its list. */
export const rows = (page: Page) => main(page).locator('tbody tr');

/** The menu of the organizations: what opens it, and what is in it. Only the hosted service has one. */
export const switcher = (page: Page): Locator => page.locator('details').filter({ has: page.locator('a[href$="/admin/organizations/new"]') });

/** What stands over a list: how many are picked, and what to do with them. */
export const bar = (page: Page) => main(page).locator('.bar');

/** Who wrote each message of the list, from top to bottom. */
export const senders = (page: Page) => rows(page).locator('.person-name').allInnerTexts();
