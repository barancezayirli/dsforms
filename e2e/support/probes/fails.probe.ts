import { expect, test } from '../test.ts';
import { record } from './record.ts';

test('fails', async ({ app }) => {
  await record(app);
  expect('what the page says').toBe('what it should say');
});
