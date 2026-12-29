import { join } from 'node:path';
import { beside } from './support/happened.ts';
import { expect, test } from './support/test.ts';

// The steps after a message (T32 of phase 4), in the apps that tests share.

test('E3: nothing in an app that tests share is tried again while they run, or whichever runs then is blamed for it', async ({ app, emptyApp, full }) => {
  for (const [name, { folder }] of Object.entries({ app, emptyApp, full: full.app })) {
    beside(join(folder, 'app.db'), (db) => {
      const soon = db.prepare("SELECT kind, tries, not_before FROM runs WHERE state = 'waits' AND not_before NOT BETWEEN datetime('now', '+1 hour') AND datetime('now', '+7 hours')").all();
      expect(soon, `steps of ${name} that are tried soon`).toEqual([]);
    });
  }
});
