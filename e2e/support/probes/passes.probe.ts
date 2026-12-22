import { expect, test } from '../test.ts';
import { record } from './record.ts';

test('opens the sign-in page', async ({ page, app }) => {
  await record(app);
  const answer = await page.goto('/admin/login');
  expect(answer?.status()).toBe(200);
  expect(page.url()).toBe(`${app.url}/admin/login`);
});
