import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { parse } from 'yaml';
import { expect, root, test } from './support/harness.ts';

// GitHub can't be run here, so this reads what it would be told.

interface Step { run?: string; uses?: string; with?: Record<string, unknown>; shell?: string; if?: string; 'continue-on-error'?: unknown }
interface Job { defaults?: unknown; strategy?: { matrix: Record<string, string[]>; 'fail-fast'?: boolean }; needs?: unknown; if?: string; 'continue-on-error'?: unknown; steps: Step[] }
interface Trigger { branches?: string[]; 'branches-ignore'?: string[]; paths?: string[]; 'paths-ignore'?: string[] }
const file = parse(readFileSync(join(root, '.github/workflows/test.yml'), 'utf8')) as {
  defaults?: unknown;
  on: { push: Trigger; pull_request?: Trigger | null };
  jobs: Record<string, Job>;
};

/** GitHub's branch patterns: `**` is anything, `*` anything but a slash. */
const covers = (patterns: string[], branch: string) =>
  patterns.some((p) =>
    new RegExp(`^${p.replace(/[.+^${}()|[\]\\]/g, '\\$&').replace(/\*+/g, (s) => (s.length > 1 ? '.*' : '[^/]*'))}$`).test(branch));

const jobsThatRun = (command: RegExp) =>
  Object.keys(file.jobs).filter((name) => file.jobs[name].steps.some((s) => command.test(s.run ?? '')));

const linesOf = (run: string) => run.trim().split('\n').map((line) => line.trim());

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

test('T2-AC2, F5: the Go tests run in two parts beside each other, which together are all of them', () => {
  const [name] = jobsThatRun(/\bgo test\b/);
  const { strategy, steps } = file.jobs[name];
  const commands = steps.map((s) => s.run ?? '').filter((run) => /\bgo test\b/.test(run));
  expect(commands.map(linesOf)).toEqual([[
    'mkdir -p "$RUNNER_TEMP/counts"',
    'go test -race -cover -count=1 -timeout 5m "${{ matrix.tests }}" ./... -args -test.gocoverdir="$RUNNER_TEMP/counts"',
  ]]);
  const { tests, ...others } = strategy!.matrix;
  expect(others, 'nothing else makes parts').toEqual({});
  // What one part takes, the other leaves: the same pattern, so a new test is always in one of them.
  expect(tests).toHaveLength(2);
  expect(tests[0]).toMatch(/^-run=\^Test\[\S+\]$/);
  expect(tests[1]).toBe(tests[0].replace('-run=', '-skip='));
  expect(strategy!['fail-fast'], 'a part that fails does not stop the other').toBe(false);
});

test('T15-AC1: GitHub holds every package to its minimum, by what both parts ran', () => {
  const [tests] = jobsThatRun(/\bgo test\b/);
  const names = jobsThatRun(/\bcover\.sh\b|\bmake cover\b/);
  expect(names, 'one job judges').toHaveLength(1);
  const [parts, job] = [file.jobs[tests], file.jobs[names[0]]];
  const step = (of: Job, action: string) => {
    const found = of.steps.filter((s) => s.uses?.startsWith(`actions/${action}@`));
    expect(found, action).toHaveLength(1);
    return found[0];
  };

  // It waits for both parts, which are one job, and nothing leaves it out.
  expect([job.needs].flat()).toEqual([tests]);
  expect(job.strategy).toBeUndefined();

  // Each part saves its counts under a name of its own, and says when it has none.
  const saved = step(parts, 'upload-artifact');
  expect(saved.with).toMatchObject({ name: 'counts-${{ strategy.job-index }}', path: '${{ runner.temp }}/counts', 'if-no-files-found': 'error' });
  expect(parts.steps.indexOf(saved)).toBeGreaterThan(parts.steps.findIndex((s) => /\bgo test\b/.test(s.run ?? '')));

  // The job reads what every part saved. Each is in a folder of its name, so none replaces another.
  const read = step(job, 'download-artifact');
  expect(read.with).toEqual({ pattern: 'counts-*', path: '${{ runner.temp }}/counts' });
  const folders = parts.strategy!.matrix.tests.map((_, part) => `$RUNNER_TEMP/counts/counts-${part}`);
  expect(folders).toHaveLength(2);
  const judge = job.steps.filter((s) => s.run);
  expect(judge.map((s) => linesOf(s.run!))).toEqual([[
    `go tool covdata percent -i="${folders.join(',')}" > "$RUNNER_TEMP/percent.txt"`,
    'scripts/cover.sh "$RUNNER_TEMP/percent.txt"',
  ]]);
  expect(job.steps.indexOf(judge[0])).toBeGreaterThan(job.steps.indexOf(read));

  // Neither can be left out or fail unnoticed. Another shell would go on after a line that failed.
  for (const it of [job, ...job.steps, saved]) {
    expect(it).not.toHaveProperty('if');
    expect(it).not.toHaveProperty('continue-on-error');
  }
  for (const it of [file, parts, job]) expect(it).not.toHaveProperty('defaults');
  for (const s of [...parts.steps, ...job.steps]) expect(s).not.toHaveProperty('shell');
});
