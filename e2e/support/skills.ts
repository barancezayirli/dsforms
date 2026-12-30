// The skills for an agent, on the page of them.
import type { Locator, Page } from '@playwright/test';
import { fileOf, main } from './parts.ts';
import { expect } from './test.ts';

/** The three, each by its title, with its file. */
export const skills = { 'Spam that learns': 'spam-that-learns.md', 'Sort by intent': 'sort-by-intent.md', 'Build a form': 'build-a-form.md' } as const;

/** The card of one. */
export const skill = (page: Page, title: keyof typeof skills): Locator => main(page).locator('.card').filter({ has: page.getByRole('heading', { name: title, exact: true }) });

/** Its whole text, which a fold in the card keeps closed until it is read. */
export const textOf = (card: Locator): Locator => card.locator('pre');

/** Downloads its file, which has this name, and gives what is in it. */
export async function downloaded(card: Locator, called: string): Promise<string> {
  const { name, content } = await fileOf(card.getByRole('link', { name: 'Download', exact: true }));
  expect(name).toBe(called);
  return content.toString('utf8');
}
