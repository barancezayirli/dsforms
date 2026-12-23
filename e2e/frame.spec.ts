import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { newForm } from './support/made.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

test.use(inOwnApp);

test('GRD-D20, T14-6: a visitor whose form is in a frame of a website sees there what became of it', async ({ page, ownApp, allowStatus }) => {
  await signIn(page);
  const id = await newForm(page, { name: 'Contact' });
  // The website, at an address of its own, with its form in a frame.
  const website = createServer((req, res) => {
    res.setHeader('Content-Type', 'text/html; charset=utf-8');
    res.end(req.url === '/form'
      ? `<!DOCTYPE html><title>form</title><form method="post" action="${ownApp.url}/f/${id}"><label>Email <input name="email"></label><label>Message <input name="message"></label><button>Send</button></form>`
      : '<!DOCTYPE html><title>shop</title><link rel="icon" href="data:,"><h1>The shop</h1><iframe title="contact" src="/form" width="600" height="400"></iframe>');
  });
  await new Promise<void>((ready) => website.listen(0, '127.0.0.1', ready));
  try {
    allowStatus(400);
    const shop = `http://127.0.0.1:${(website.address() as AddressInfo).port}/`;
    const frame = page.frameLocator('iframe');
    const send = async (email: string) => {
      await page.goto(shop);
      await frame.getByLabel('Email').fill(email);
      await frame.getByLabel('Message').fill('Hello');
      await frame.getByRole('button', { name: 'Send' }).click();
    };

    await send('ada');
    await expect(frame.getByText('Your message was not sent.')).toBeVisible();
    await send('ada@example.org');
    await expect(frame.getByText('came through')).toBeVisible();
    await expect(page.getByRole('heading', { name: 'The shop' })).toBeVisible();
  } finally {
    website.closeAllConnections();
    website.close();
  }
});
