// The clock of the service in a browser test, which its Stripe goes by too (support/stripe.ts). It runs on from the moment that
// it was set to. A browser keeps the real one, so this one is never behind it: a cookie would be over before it came.
import { closeSync, mkdtempSync, openSync, readFileSync, rmSync, symlinkSync, writeFileSync, writeSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

export interface Clock {
  /** Where the program reads it: E2E_CLOCK. */
  readonly file: string;
  now(): Date;
  /** Seconds that it is ahead of the real one. */
  ahead(): number;
  /** Sets it, forward alone. */
  turnsTo(day: Date): void;
  removes(): void;
}

/** Noon on the next 12th: in every month it is far from both ends, and on none of its days a test finds another month. */
export function midMonth(today = new Date()): Date {
  const next = today.getUTCDate() < 12 ? 0 : 1;
  return new Date(Date.UTC(today.getUTCFullYear(), today.getUTCMonth() + next, 12, 12));
}

/** Without a moment it runs with the real one until it is turned. */
export function startClock(at?: Date): Clock {
  const folder = mkdtempSync(join(tmpdir(), 'formward-e2e-clock-'));
  const file = join(folder, 'ahead');
  let ahead = 0;
  const now = () => new Date(Date.now() + ahead * 1000);
  const turnsTo = (day: Date) => {
    if (day < now()) throw new Error(`it is ${now().toISOString()}, and ${day.toISOString()} is before`);
    ahead = Math.ceil((day.getTime() - Date.now()) / 1000);
    const as = Buffer.alloc(8);
    as.writeBigInt64LE(BigInt(ahead));
    // In one piece, into the same file: the program has it open.
    const open = openSync(file, 'r+');
    writeSync(open, as, 0, 8, 0);
    closeSync(open);
  };
  writeFileSync(file, Buffer.alloc(8));
  if (at) turnsTo(at);
  return { file, now, turnsTo, ahead: () => ahead, removes: () => rmSync(folder, { recursive: true, force: true }) };
}

const once = (text: string, was: string, is: string) => {
  if (text.split(was).length !== 2) throw new Error(`time.go of this Go has ${JSON.stringify(was)} not once: support/clock.ts has to know the new one`);
  return text.replace(was, () => is);
};

/** What has `go build` build a program with such a clock: its arguments, and where Go is. What it needs is put into this folder. */
export function clockIn(goRoot: string, folder: string, over: Record<string, string> = {}): { args: string[]; env: Record<string, string> } {
  // Go replaces no file of a toolchain that it has downloaded, by its path. By this one it does.
  const root = join(folder, 'go');
  symlinkSync(goRoot, root);
  const time = join(root, 'src/time');
  const [changed, overlay] = [join(folder, 'time.go'), join(folder, 'overlay.json')];
  writeFileSync(changed, once(readFileSync(join(time, 'time.go'), 'utf8'), '\tsec, nsec, mono := runtimeNow()\n', '\tsec, nsec, mono := runtimeNow()\n\tsec += ahead()\n'));
  writeFileSync(overlay, JSON.stringify({ Replace: { ...over, [join(time, 'time.go')]: changed, [join(time, 'ahead.go')]: new URL('./clock/ahead.go', import.meta.url).pathname } }));
  return { args: ['-overlay', overlay], env: { GOROOT: root, GOTOOLCHAIN: 'local' } };
}
