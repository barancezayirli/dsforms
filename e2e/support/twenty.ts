// A Twenty for a test, on this computer (support/twenty/main.go): it answers as the real ones were recorded to. It has no
// pages. An address of Twenty has no path, so each test has a program of its own, which ends with the worker at the latest.
import { spawn } from 'node:child_process';
import { createInterface } from 'node:readline';
import type { Page } from '@playwright/test';
import { button, field, says, steps } from './parts.ts';
import { expect } from './test.ts';

export interface AtTwenty {
  /** Where it is reached, and a key that holds. */
  readonly at: string;
  readonly key: string;
  /** Another key that holds. */
  newKey(): Promise<string>;
  /** One that says itself until when it holds, as those of Twenty do. */
  keyUntil(day: string): Promise<string>;
  /** Has the time of a key run out. */
  endsKey(key: string): Promise<void>;
  /** Somebody there adds a field to people, or removes one. */
  addsField(name: string, label: string): Promise<void>;
  removesField(name: string): Promise<void>;
  /** Everybody in it, the oldest first: "Ada Lovelace <ada@example.com>". */
  people(): Promise<string[]>;
  ends(): void;
}

export async function startTwenty(): Promise<AtTwenty> {
  const program = process.env.E2E_TWENTY;
  if (!program) throw new Error('no Twenty: playwright.config.ts builds it before the run (support/build.ts)');
  const child = spawn(program, [], { stdio: ['pipe', 'pipe', 'inherit'] });
  const lines = createInterface({ input: child.stdout })[Symbol.asyncIterator]();
  const hears = async () => {
    const { value, done } = await lines.next();
    if (done) throw new Error('the Twenty of the tests ended');
    return JSON.parse(value as string);
  };
  // One answer for each line, in their order.
  let before: Promise<unknown> = Promise.resolve();
  const asks = (what: Record<string, string>) => {
    const answer = before.then(() => {
      child.stdin.write(`${JSON.stringify(what)}\n`);
      return hears();
    });
    before = answer.catch(() => undefined);
    return answer;
  };
  const { at, key } = (await hears()) as { at: string; key: string };
  return {
    at, key,
    newKey: () => asks({ do: 'newKey' }),
    keyUntil: async (day) => {
      const part = (what: object) => Buffer.from(JSON.stringify(what)).toString('base64url');
      const made = `${part({ alg: 'none' })}.${part({ exp: Date.parse(day) / 1000 })}.zz`;
      await asks({ do: 'addsKey', key: made });
      return made;
    },
    endsKey: (of) => asks({ do: 'endsKey', key: of }),
    addsField: (name, label) => asks({ do: 'addsField', name, label }),
    removesField: (name) => asks({ do: 'removesField', name }),
    people: () => asks({ do: 'people' }),
    ends: () => child.stdin.end(),
  };
}

/** A Twenty for as long as `use` runs. */
export async function aTwenty(use: (twenty: AtTwenty) => Promise<void>): Promise<void> {
  const twenty = await startTwenty();
  try {
    await use(twenty);
  } finally {
    twenty.ends();
  }
}

/** Connects it on its page, signed in. */
export async function connects(page: Page, twenty: AtTwenty, key = twenty.key): Promise<void> {
  await page.goto('/admin/twenty');
  await field(page, 'Address of your Twenty').fill(twenty.at);
  await field(page, 'API key').fill(key);
  await button(page, 'Connect').click();
  await says(page, 'Connected to Twenty.');
}

/** Has a form save who writes in it, with what goes where as the page has filled it in. It has to be connected. */
export async function savesPeople(page: Page, form: string): Promise<void> {
  await page.goto(`/admin/forms/${form}/after/new/twenty`);
  await button(page, 'Save action').click();
  await says(page, 'Saved.');
  await expect(steps(page).filter({ hasText: 'Save the person in Twenty' })).toHaveCount(1);
}
