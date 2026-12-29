// "What happened next" on an open message (T35 of phase 4): where it stands, a message whose steps stand each in another
// way, and a webhook that answers as a test tells it.
import { createServer, type ServerResponse } from 'node:http';
import { DatabaseSync } from 'node:sqlite';
import type { Page } from '@playwright/test';
import { listen } from './app.ts';
import { comes } from './comes.ts';
import { expect } from './test.ts';
import { until } from './until.ts';

/** The part of the page, or of the panel, that says what happened next. */
export const happened = (page: Page) => page.getByRole('main').locator('section, div').filter({ has: page.getByRole('heading', { name: 'What happened next', exact: true }) }).last();

/** One line for each step, in the order of the list. */
export const steps = (page: Page) => happened(page).getByRole('listitem');

/** What "Try again" of a line is, which has the name of its step for whoever hears it: there is none where it did not fail. */
export const again = (page: Page, line: number) => steps(page).nth(line).getByRole('button', { name: /^Try again: \S/ });

/**
 * Does what presses it, and waits until the page that comes of it is there: whoever opens another before takes the press
 * back, or has two pages on their way at once, and the browser may then show neither. The page of the button is loaded
 * already, so its state says nothing of the next one: that has a load of its own.
 */
export async function answered(page: Page, press: () => Promise<void>): Promise<void> {
  const answer = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().includes('/runs/'));
  const shown = page.waitForEvent('load');
  await press();
  await answer;
  await shown;
}

/** Presses the button of a line, and waits for what comes of it. */
export async function pressesAgain(page: Page, line: number, how: 'click' | 'dblclick' = 'click'): Promise<void> {
  await expect(again(page, line), 'the step has its button').toBeVisible();
  await answered(page, () => again(page, line)[how]());
}

/** The words of a line whose step is tried at this moment, or waits for its turn. */
export const beingTried = /\btr(y|ied|ying)\b/i;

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

/** The longest address of a step there is here: no page may show any of it. */
const secret = `https://hooks.example/zz-secret-${'k'.repeat(120)}`;

/**
 * Gives a message five steps: one that was done, one that failed, one that waits for its first try, one that waits for
 * its third, and one that was left out. Neither of those that wait is tried soon, so they stay so while a page is looked at.
 * On the hosted service an email failed: what is kept of it names a server, and no page there may (ORG-AC29).
 */
export function fiveSteps(file: string, form: string, message: string, { hosted = false } = {}): void {
  beside(file, (db) => {
    db.prepare('DELETE FROM runs WHERE submission_id = ?').run(message);
    const rows: [kind: string, state: string, why: string, tries: number, said: string, notBefore: string, endedAt: string][] = [
      ['email', 'done', '', 1, 'Sent', '', '2026-12-21 04:19:07'],
      hosted ? ['email', 'failed', 'refused', 1, 'The mail server refused it', '', '2026-12-21 04:20:00'] : ['slack', 'failed', 'refused', 1, 'It was not taken', '', '2026-12-21 04:20:00'],
      ['discord', 'waits', '', 0, '', notSoon(), ''],
      ['webhook', 'waits', '', 2, 'It was not taken', notSoon(), ''],
      ['email', 'left_out', hosted ? 'used_up' : 'no_server', 0, hosted ? 'The emails of the month are used up' : 'No mail server is set up', '', '2026-12-21 04:22:00'],
    ];
    for (const [n, [kind, state, why, tries, said, notBefore, endedAt]] of rows.entries()) {
      const id = `zz-step-${n}-${message}`.slice(0, 60);
      db.prepare('INSERT INTO steps (id, form_id, place, kind, is_on, target) VALUES (?, ?, ?, ?, 1, ?)').run(id, form, 90 + n, kind, kind === 'email' ? 'zz-secret@people.example' : secret);
      db.prepare('INSERT INTO runs (id, submission_id, step_id, kind, place, state, why, tries, not_before, said, ended_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)')
        .run(`zz-run-${n}-${message}`.slice(0, 60), message, id, kind, 90 + n, state, why, tries, notBefore, said, endedAt);
    }
  });
}

/** The page has a line for each of the five, one of them with a button, and nothing of where they went. */
export async function saysAllFive(page: Page): Promise<void> {
  await expect(steps(page)).toHaveCount(5);
  await expect(happened(page).getByRole('button')).toHaveCount(1);
  await expect(again(page, 1)).toBeVisible();
  await expect(steps(page).first()).toContainText(/^\s*Email sent/);
  await expect(steps(page).first().getByLabel('Done', { exact: true })).toBeVisible();
  expect(await page.content(), 'where the steps went').not.toMatch(/zz-secret|hooks\.example/);
}

/** Waits until the program has tried each of these once, by `left`, which counts those that it has not. */
export async function triedOnce(what: string, left: () => number, deadlineMs: number): Promise<void> {
  let n = -1;
  await until(() => `the first try of each of ${what}: ${n} are left`, () => (n = left()) === 0 || undefined, deadlineMs);
}

/**
 * How the emails of a form's freebie ended, for the page of who got it: each is over, and the ones to these addresses failed.
 * Only a day of tries ends an email by itself. The first try of each is over before, so that none writes over this.
 */
export async function emailsEnded(page: Page, file: string, list: string, failed: string[], says: string | RegExp): Promise<void> {
  await triedOnce('the emails of the freebie', () => {
    let under = -1;
    beside(file, (db) => void (under = Number(db.prepare("SELECT count(*) AS n FROM runs WHERE kind = 'freebie' AND (claimed_until <> '' OR state = 'waits' AND tries = 0)").get()!.n)));
    return under;
  }, 20_000);
  beside(file, (db) => {
    db.exec("UPDATE runs SET state = 'done', why = '', tries = 1, ended_at = datetime('now') WHERE kind = 'freebie' AND submission_id IN (SELECT submission_id FROM gifts WHERE email <> '')");
    for (const email of failed) db.prepare("UPDATE runs SET state = 'failed', why = 'refused' WHERE kind = 'freebie' AND submission_id IN (SELECT submission_id FROM gifts WHERE email = ?)").run(email);
  });
  await page.goto(list);
  await expect.poll(() => page.getByRole('main').innerText(), 'the page of who got it').toMatch(says);
}

/** Presses "Send again" of the one line that has it, and waits for what comes of it: the try goes on behind the page that is shown first. */
export async function sendsAgain(page: Page, says: RegExp): Promise<void> {
  await page.getByRole('main').getByRole('button', { name: /^Send again/ }).click();
  await expect(page.getByRole('heading', { name: 'Who got it' })).toBeVisible();
  await comes(page, says, { what: 'what came of sending it again' });
}

export interface Hook {
  readonly url: string;
  /** How it answers from now on. `hold` answers nobody until `letGo`, and then takes it. */
  answers(how: number | 'hold'): void;
  letGo(): void;
  /** How many have come to it. */
  readonly times: () => number;
  stop(): Promise<void>;
}

/** Somebody's own server, which a form tells of its messages. */
export async function aHook(): Promise<Hook> {
  let [how, times]: [number | 'hold', number] = [200, 0];
  const held: ServerResponse[] = [];
  const server = createServer((req, res) => {
    times++;
    req.resume();
    if (how === 'hold') held.push(res);
    else res.writeHead(how).end();
  });
  const letGo = () => {
    for (const res of held.splice(0)) res.writeHead(200).end();
  };
  const port = await listen(server, 0, '127.0.0.1');
  return {
    url: `http://127.0.0.1:${port}/zz-secret-hook`,
    answers: (as) => void (how = as),
    letGo,
    times: () => times,
    stop: () => new Promise((done) => {
      letGo();
      server.close(() => done());
      server.closeAllConnections();
    }),
  };
}
