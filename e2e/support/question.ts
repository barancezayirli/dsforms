// The question that an app or an agent puts to a person in their browser: may it in? Both its pages, that of a customer's
// app and that of an agent of whoever runs the service, are opened, answered and left by what is here.
import type { Page } from '@playwright/test';
import { appThatAsks, fetchesAccess, given, type Asks } from './asks.ts';
import { passphrase, type Hosted } from './hosted.ts';
import { button, fills, heading, main } from './parts.ts';
import { expect } from './test.ts';

/** Who asks whom: the browser of the person, and the service. */
interface Asked {
  page: Page;
  hosted: Pick<Hosted, 'url'>;
}

/** Opens the question of an app that has just registered. It sends the person back to a page that is there. With '' for `scope` it names no rights. */
export async function asksToBeLetIn({ page, hosted }: Asked, client = 'Assistant', scope = 'read write delete'): Promise<Asks> {
  const app = await appThatAsks(hosted.url, client, { redirect: `${hosted.url}/success`, scope });
  await page.goto(app.path);
  await heading(page, new RegExp(client));
  return app;
}

/** Opens the question of an agent that wants to run the service. */
export async function asksToRunIt({ page, hosted }: Asked, client = 'Claude'): Promise<Asks> {
  const agent = await appThatAsks(hosted.url, client, { redirect: `${hosted.url}/success`, at: '/service' });
  await page.goto(agent.path);
  await heading(page, `Let ${client} run the service?`);
  return agent;
}

/** Answers that of an agent with yes, which takes the password (decided 2026-12-30). */
export async function allows(page: Page, password = passphrase): Promise<void> {
  await fills(page, { 'Your password': password });
  await button(page, 'Allow').click();
}

/** Lets an agent run the service, which is connected once it has fetched its token, and gives that. `more` is a right that is not ticked by itself. */
export async function letsRunIt(asked: Asked, client = 'Claude', more?: string): Promise<string> {
  const { page, hosted } = asked;
  const agent = await asksToRunIt(asked, client);
  if (more) await main(page).getByRole('checkbox', { name: new RegExp(`^${more}`) }).check();
  await allows(page);
  const back = await given(page);
  expect(back.get('state'), 'what the agent sent along comes back').toBe(new URLSearchParams(agent.path.split('?')[1]).get('state'));
  return fetchesAccess(hosted.url, agent, back.get('code')!, '/service');
}
