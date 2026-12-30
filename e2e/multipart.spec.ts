import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { newForm } from './support/made.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

test.use(inOwnApp);

test('GRD-R22, GRD-D26: a website that sends its form with a script, or with a file, reaches its owner', async ({ page, ownApp }) => {
  await signIn(page);
  const id = await newForm(page, { name: 'Contact' });
  // The website, at an address of its own. Its script asks for nothing of the answer, as those do that were written
  // before a page of another site could read it (json.spec.ts).
  const website = createServer((req, res) => {
    res.setHeader('Content-Type', 'text/html; charset=utf-8');
    res.end(`<!DOCTYPE html><title>shop</title><link rel="icon" href="data:,">
      <form method="post" enctype="multipart/form-data" action="${ownApp.url}/f/${id}">
        <label>Name <input name="name"></label><label>Message <textarea name="message"></textarea></label>
        <label>CV <input type="file" name="cv"></label><button>Send</button></form><p role="status"></p>
      ${req.url === '/script' ? `<script>document.querySelector('form').addEventListener('submit', async (e) => {
        e.preventDefault();
        await fetch(e.target.action, { method: 'POST', mode: 'no-cors', body: new FormData(e.target) });
        document.querySelector('[role=status]').textContent = 'Thank you';
      });</script>` : ''}`);
  });
  await new Promise<void>((ready) => website.listen(0, '127.0.0.1', ready));
  try {
    const shop = `http://127.0.0.1:${(website.address() as AddressInfo).port}`;
    const send = async (path: string, name: string, file?: string) => {
      await page.goto(shop + path);
      await page.getByLabel('Name').fill(name);
      await page.getByLabel('Message').fill(`Hello from ${name},\n"Größe" & 你好`);
      if (file) await page.getByLabel('CV').setInputFiles({ name: file, mimeType: 'application/pdf', buffer: Buffer.alloc(200_000, 'zz-content ') });
      await page.getByRole('button', { name: 'Send' }).click();
    };
    await send('/script', 'Ada', 'My "last" CV, 你好.pdf');
    await expect(page.getByRole('status')).toHaveText('Thank you');
    await send('/', 'Sofia'); // with no file chosen
    await expect(page.getByText('came through')).toBeVisible();

    const main = page.getByRole('main');
    for (const [name, file] of [['Ada', 'My "last" CV, 你好.pdf (file not kept)'], ['Sofia', undefined]] as const) {
      await page.goto(`${ownApp.url}/admin/forms/${id}`);
      await main.getByRole('link', { name }).first().click();
      const message = page.getByText(`Hello from ${name},`).first();
      await expect(message).toBeVisible();
      await expect(message).toContainText('"Größe" & 你好');
      if (file) await expect(page.getByText(file, { exact: true }).first()).toBeVisible();
      else await expect(page.getByText('not kept')).toHaveCount(0);
      await expect(page.getByText('zz-content')).toHaveCount(0);
    }
  } finally {
    website.closeAllConnections();
    website.close();
  }
});
