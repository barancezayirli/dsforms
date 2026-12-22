import { existsSync } from 'node:fs';
import { until } from '../harness.ts';
import { expect, test } from '../test.ts';
import { record } from './record.ts';

// It meets the other checkout's run, so the two really run together, and then fails once on purpose: Playwright goes
// on in a new worker, which starts the program again. By then both have built theirs, so a build they shared shows.
test.describe.configure({ retries: 1 });

test('waits for the other run, then opens the sign-in page', async ({ page, app }, info) => {
  test.setTimeout(170_000);
  await record(app);
  await until('the other run', () => existsSync(process.env.E2E_OTHER_RECORD!) || undefined, 160_000);
  expect(info.retry, 'started again after the two met').toBe(1);
  expect((await page.goto('/admin/login'))?.status()).toBe(200);
});
