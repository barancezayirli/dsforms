// The steps after a message, in the data of an app that a test runs (T32 of phase 4).
import { DatabaseSync } from 'node:sqlite';

/** Does something with a database beside the program that runs on it. */
export function beside(file: string, act: (db: DatabaseSync) => void): void {
  const db = new DatabaseSync(file, { timeout: 5_000 });
  try {
    act(db);
  } finally {
    db.close();
  }
}

/**
 * When a step that waits is tried next, so that no test meets it: in six hours. The program takes a time that is more
 * than seven hours ahead for one of a clock that was wrong, and tries the step at once.
 */
export const notSoon = () => new Date(Date.now() + 6 * 3_600_000).toISOString().slice(0, 19).replace('T', ' ');
