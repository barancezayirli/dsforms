import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { parse } from 'yaml';
import { expect, root, test } from './support/harness.ts';

// GitHub can't be run here, so this reads what it would be told.

interface Step { run?: string; if?: string; 'continue-on-error'?: unknown }
interface Job { needs?: unknown; if?: string; 'continue-on-error'?: unknown; steps: Step[] }
interface Trigger { branches?: string[]; 'branches-ignore'?: string[]; paths?: string[]; 'paths-ignore'?: string[] }
const file = parse(readFileSync(join(root, '.github/workflows/test.yml'), 'utf8')) as {
  on: { push: Trigger; pull_request?: Trigger | null };
  jobs: Record<string, Job>;
};

/** GitHub's branch patterns: `**` is anything, `*` anything but a slash. */
const covers = (patterns: string[], branch: string) =>
  patterns.some((p) =>
    new RegExp(`^${p.replace(/[.+^${}()|[\]\\]/g, '\\$&').replace(/\*+/g, (s) => (s.length > 1 ? '.*' : '[^/]*'))}$`).test(branch));

const jobsThatRun = (command: RegExp) =>
  Object.keys(file.jobs).filter((name) => file.jobs[name].steps.some((s) => command.test(s.run ?? '')));

for (const branch of ['main', 'release/formward', 'feature/phase-1', 'feature/phase-12']) {
  test(`T2-AC2: a push to ${branch} runs the tests`, () => {
    expect(covers(file.on.push.branches ?? ['**'], branch)).toBe(true);
    expect(file.on.push.paths ?? file.on.push['paths-ignore']).toBeUndefined();
  });
}

test('T2-AC2: every pull request runs them, whatever branch it goes to', () => {
  expect(file.on).toHaveProperty('pull_request');
  const { branches = ['**'], ...others } = file.on.pull_request ?? {};
  for (const target of ['main', 'release/formward', 'feature/phase-1', 'fix/anything']) {
    expect(covers(branches, target), `a pull request into ${target}`).toBe(true);
  }
  for (const narrowed of ['branches-ignore', 'paths', 'paths-ignore']) expect(others).not.toHaveProperty(narrowed);
});

test('T2-AC2: the Go tests and the browser tests are two jobs that do not wait for each other', () => {
  const go = jobsThatRun(/\bgo test\b|\bmake test(-full)?\b/);
  const browser = jobsThatRun(/\bmake e2e\b(?!-)/);
  expect(go).toHaveLength(1);
  expect(browser).toHaveLength(1);
  expect(browser).not.toEqual(go);
  for (const name of [...go, ...browser]) expect(file.jobs[name].needs, `${name} waits for`).toBeUndefined();
});

test('T2-AC2: either of the two failing fails the run', () => {
  const both = [...jobsThatRun(/\bgo test\b|\bmake test(-full)?\b/), ...jobsThatRun(/\bmake e2e\b(?!-)/)];
  expect(both).toHaveLength(2);
  for (const name of both) {
    const job = file.jobs[name];
    expect(job['continue-on-error'], `${name} may fail unnoticed`).toBeUndefined();
    expect(job.if, `${name} may be left out`).toBeUndefined();
    for (const step of job.steps.filter((s) => /\bgo test\b|\bmake (test|e2e)\b/.test(s.run ?? ''))) {
      expect(step['continue-on-error']).toBeUndefined();
      expect(step.if).toBeUndefined();
      expect(step.run, 'a pipe or an "or" would hide the failure').not.toMatch(/\|/);
    }
  }
});
