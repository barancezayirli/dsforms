import { newForm } from './support/made.ts';
import { signIn } from './support/signin.ts';
import { openSite } from './support/site.ts';
import { expect, inOwnApp, test } from './support/test.ts';

test.use(inOwnApp);

test('GRD-D20, T14-6: a visitor whose form is in a frame of a website sees there what became of it', async ({ page, ownApp, allowStatus }) => {
  await signIn(page);
  const id = await newForm(page, { name: 'Contact' });
  // The website, at an address of its own, with its form in a frame.
  const website = await openSite({
    '/form': `<form method="post" action="${ownApp.url}/f/${id}"><label>Email <input name="email"></label><label>Message <input name="message"></label><button>Send</button></form>`,
    '/': '<h1>The shop</h1><iframe title="contact" src="/form" width="600" height="400"></iframe>',
  });
  try {
    allowStatus(400);
    const shop = `${website.url}/`;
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
    website.close();
  }
});
