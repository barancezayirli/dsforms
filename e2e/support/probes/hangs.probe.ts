import { test } from '../test.ts';
import { record } from './record.ts';

test('runs until someone stops it', async ({ app }) => {
  test.setTimeout(170_000);
  await record(app);
  await new Promise(() => {});
});
