import type { Page } from '@playwright/test';
import { hiddenIn, type Seeded } from './seed.ts';
import { expect } from './test.ts';

/** Lets the app in that asks for access, as the person who is signed in would, so that it is on the page of the tokens. */
export async function letIn(page: Page, { consent }: Seeded): Promise<void> {
  const fields = hiddenIn(await (await page.request.get(consent.path)).text());
  const said = await page.request.post('/oauth/authorize', { form: { ...fields, scopes: 'read', reach: 'all', action: 'approve' }, maxRedirects: 0 });
  const code = new URL(said.headers().location ?? 'about:blank').searchParams.get('code');
  expect(code, `the app gets a code, ${said.status()}`).toBeTruthy();
  const { client_id, redirect_uri, resource } = fields;
  const given = await page.request.post('/oauth/token', { form: { grant_type: 'authorization_code', client_id, redirect_uri, resource, code: code!, code_verifier: consent.verifier } });
  expect(given.status(), await given.text()).toBe(200);
}
