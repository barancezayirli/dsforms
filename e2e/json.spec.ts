import { newForm, newWaitlist } from './support/made.ts';
import { comes } from './support/comes.ts';
import { signIn } from './support/signin.ts';
import { openSite } from './support/site.ts';
import { expect, inOwnApp, test } from './support/test.ts';

test.use(inOwnApp);

/** What the script of a page sends, and what it can read of the answer: `unread` where its browser keeps it back. */
interface Sent { to: string; method?: string; type?: string; body?: string; fields?: Record<string, string>; takes?: string; cookies?: boolean }
type Read = { status: number; said: unknown } | 'unread';

test('TAG-AC16: a script on another site sends JSON, or a form, and reads the answer, also of one that is refused or held', async ({ page, ownApp, allowStatus, allowTrouble }) => {
  await signIn(page);
  const form = `${ownApp.url}/f/${await newForm(page, { name: 'Contact' })}`;
  const list = `${ownApp.url}/w/${await newWaitlist(page, { name: 'Launch' })}`;
  const site = await openSite({ '/': '<h1>The shop</h1>' });
  const sends = (one: Sent): Promise<Read> => page.evaluate(async ({ to, method = 'POST', type, body, fields, takes, cookies }) => {
    const typed = new FormData();
    for (const [name, value] of Object.entries(fields ?? {})) typed.set(name, value);
    try {
      const answer = await fetch(to, {
        method,
        headers: { ...(type && { 'Content-Type': type }), ...(takes && { Accept: takes }) },
        body: fields ? typed : body,
        credentials: cookies ? 'include' : 'same-origin',
      });
      return { status: answer.status, said: await answer.json() };
    } catch {
      return 'unread';
    }
  }, one);
  const json = (to: string, what: unknown, more: Partial<Sent> = {}) => sends({ to, type: 'application/json', body: JSON.stringify(what), ...more });
  const taken = { status: 200, said: { success: true } };
  try {
    await page.goto(site.url);
    expect(new URL(site.url).hostname, 'it is another site').not.toBe(new URL(ownApp.url).hostname);

    expect(await json(form, { name: 'Ada', message: 'Hello in JSON', size: 1.5, news: true }), 'JSON').toEqual(taken);
    expect(await sends({ to: form, takes: 'application/json', fields: { name: 'Sofia', message: 'Hello in a form' } }), 'a form').toEqual(taken);
    expect(await json(form, { name: 'Zed', message: '<a href="http://example.org/offer">look</a>' }), 'one that is held').toEqual(taken);
    expect(await json(list, { email: 'ada@example.org' }), 'a sign-up').toEqual({ status: 200, said: { success: true, position: 1, already_joined: false } });

    allowStatus(400);
    allowStatus(404);
    const refused = await json(form, { name: 'Eve', address: { city: 'Bonn' } });
    expect(refused, 'one that is refused').toEqual({ status: 400, said: { error: expect.any(String), fields: { address: expect.any(String) } } });
    expect(await json(`${ownApp.url}/f/never`, { name: 'Eve' }), 'a form that is not there').toEqual({ status: 404, said: { error: 'form not found' } });

    // What a browser keeps back it says in its console, and as a request without an answer.
    allowTrouble(/blocked by CORS policy|net::ERR_FAILED/);
    expect(await json(form, { name: 'Mallory', message: 'with cookies' }, { cookies: true }), 'with cookies').toBe('unread');
    expect(await json(form, { name: 'Mallory', message: 'put there' }, { method: 'PUT' }), 'in another way than a post').toBe('unread');
    expect(await json(`${ownApp.url}/admin/forms/new`, { name: 'Mallory' }), 'to another address').toBe('unread');
  } finally {
    site.close();
  }

  const inbox = `${form.replace('/f/', '/admin/forms/')}`;
  await comes(page, 'Hello in JSON', { at: inbox });
  await comes(page, 'Hello in a form');
  for (const never of ['Zed', 'Eve', 'Mallory']) await expect(page.getByRole('main').getByText(never), 'held, refused, or never sent').toHaveCount(0);
  await comes(page, 'Zed', { at: '/admin/quarantine' });
  await expect(page.getByRole('main').getByText('Mallory')).toHaveCount(0);
  await comes(page, 'ada@example.org', { at: list.replace('/w/', '/admin/waitlists/') });
});
