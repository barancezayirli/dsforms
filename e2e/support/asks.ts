import { createHash, randomBytes } from 'node:crypto';
import type { Page } from '@playwright/test';

/** An app that asks for access: its name, the address of the page that asks the person, and its proof that it asked. */
export interface Asks {
  client: string;
  path: string;
  verifier: string;
}

/** Where the person is sent back to. Nobody listens there. */
export const callback = 'http://127.0.0.1:9/callback';

/** Registers an app at the program, as an agent does before it opens somebody's browser. `at` is `/service` for an agent of whoever runs the service. */
export async function appThatAsks(url: string, client: string, { redirect = callback, state = 'as it was', scope, at = '' }: { redirect?: string; state?: string; scope?: string; at?: '' | '/service' } = {}): Promise<Asks> {
  const answer = await fetch(`${url}${at}/oauth/register`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ client_name: client, redirect_uris: [redirect] }),
  });
  const said = await answer.text();
  if (answer.status !== 201) throw new Error(`an app that registers is answered ${answer.status}, not 201: ${said.slice(0, 500)}`);
  const verifier = randomBytes(32).toString('base64url');
  const query = new URLSearchParams({
    response_type: 'code',
    client_id: (JSON.parse(said) as { client_id: string }).client_id,
    redirect_uri: redirect,
    state,
    code_challenge: createHash('sha256').update(verifier).digest('base64url'),
    code_challenge_method: 'S256',
    ...(scope && { scope }),
  });
  return { client, path: `${at}/oauth/authorize?${query}`, verifier };
}

/** What whoever asked gets with the browser that is sent back to it. */
export async function given(page: Page): Promise<URLSearchParams> {
  await page.waitForURL('**/success?*');
  return new URL(page.url()).searchParams;
}

/** The access of an app that a person has just let in, for the code with which their browser was sent back to it. */
export async function fetchesAccess(url: string, { path, verifier }: Asks, code: string, at: '' | '/service' = ''): Promise<string> {
  const asked = new URLSearchParams(path.split('?')[1]);
  const answer = await fetch(`${url}${at}/oauth/token`, { method: 'POST', body: new URLSearchParams({
    grant_type: 'authorization_code', code, client_id: asked.get('client_id')!, redirect_uri: asked.get('redirect_uri')!, code_verifier: verifier }) });
  const said = await answer.text();
  if (answer.status !== 200) throw new Error(`an app that fetches its access is answered ${answer.status}, not 200: ${said.slice(0, 500)}`);
  return (JSON.parse(said) as { access_token: string }).access_token;
}

/** Sends an agent's request to the address of the agents. */
export const calls = (url: string, token: string, method: string, params?: object, at: '' | '/service' = ''): Promise<Response> =>
  fetch(`${url}${at}/mcp`, { method: 'POST',
    headers: { authorization: `Bearer ${token}`, 'content-type': 'application/json', accept: 'application/json, text/event-stream' },
    body: JSON.stringify({ jsonrpc: '2.0', id: 1, method, params }) });

/** Has an agent use a tool, and gives what it answers. */
export async function usesTool<T>(url: string, token: string, name: string, args: Record<string, unknown>, at: '' | '/service' = ''): Promise<T> {
  const answer = await calls(url, token, 'tools/call', { name, arguments: args }, at);
  const text = await answer.text();
  const { result, error } = JSON.parse(text.includes('data: ') ? text.split('data: ')[1]! : text) as { result?: { isError?: boolean; structuredContent?: T }; error?: unknown };
  if (!result || result.isError || error) throw new Error(`${name} is answered ${answer.status} ${text.slice(0, 500)}`);
  return result.structuredContent!;
}
