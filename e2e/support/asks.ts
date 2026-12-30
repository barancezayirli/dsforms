import { createHash, randomBytes } from 'node:crypto';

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
