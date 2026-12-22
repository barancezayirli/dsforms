import { renameSync, writeFileSync } from 'node:fs';
import type { App } from '../app.ts';
import type { Seen } from '../harness.ts';

/** Writes down what this run's app is, for the spec that started the run. Whole or not at all. */
export async function record(app: App): Promise<void> {
  const file = process.env.E2E_RECORD!;
  const answer = await fetch(`${app.url}/admin/login`);
  const seen: Seen = {
    url: app.url,
    pid: app.pid,
    folder: app.folder,
    output: app.output(),
    signInPage: await answer.text(),
  };
  writeFileSync(`${file}.part`, JSON.stringify(seen));
  renameSync(`${file}.part`, file);
}
