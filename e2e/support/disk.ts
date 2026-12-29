// How much is free on the disk of an app, as a test says it. The program that is built for a run reads it (support/build.ts).
import { rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import type { App } from './app.ts';

/** The file in a folder that says how many bytes are free there. */
export const freeBytes = 'free-bytes-of-the-tests';

/** Has the disk with the data of this app have so many bytes free. `undefined` is as many as there are. */
export function hasFree(app: App, bytes: number | undefined): void {
  const file = join(app.folder, freeBytes);
  if (bytes === undefined) rmSync(file, { force: true });
  else writeFileSync(file, String(bytes));
}
