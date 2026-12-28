import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { parse } from 'yaml';
import { expect, root, run, test } from './support/harness.ts';

// GitHub can't be run here, so this reads what it would be told.

interface Step { env?: Record<string, string>; run?: string; uses?: string; with?: Record<string, unknown>; shell?: string; if?: string; 'continue-on-error'?: unknown }
interface Job { env?: Record<string, string>; defaults?: unknown; strategy?: { matrix: Record<string, string[]>; 'fail-fast'?: boolean }; needs?: unknown; if?: string; 'continue-on-error'?: unknown; steps: Step[] }
interface Trigger { branches?: string[]; 'branches-ignore'?: string[]; paths?: string[]; 'paths-ignore'?: string[] }
const file = parse(readFileSync(join(root, '.github/workflows/test.yml'), 'utf8')) as {
  defaults?: unknown;
  env?: Record<string, string>;
  on: { push: Trigger; pull_request?: Trigger | null };
  jobs: Record<string, Job>;
};

/** GitHub's branch patterns: `**` is anything, `*` anything but a slash. */
const covers = (patterns: string[], branch: string) =>
  patterns.some((p) =>
    new RegExp(`^${p.replace(/[.+^${}()|[\]\\]/g, '\\$&').replace(/\*+/g, (s) => (s.length > 1 ? '.*' : '[^/]*'))}$`).test(branch));

const jobsThatRun = (command: RegExp) =>
  Object.keys(file.jobs).filter((name) => file.jobs[name].steps.some((s) => command.test(s.run ?? '')));

/** The Go tests, by the script that runs a part of them or by a command of its own. */
const goTests = /\bgo-part\.sh\b|\bgo test\b|\bmake test(-full)?\b/;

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
  const go = jobsThatRun(goTests);
  const browser = jobsThatRun(/\bmake e2e\b(?!-)/);
  expect(go).toHaveLength(1);
  expect(browser).toHaveLength(1);
  expect(browser).not.toEqual(go);
  for (const name of [...go, ...browser]) expect(file.jobs[name].needs, `${name} waits for`).toBeUndefined();
});

test('T2-AC2: either of the two failing fails the run', () => {
  const both = [...jobsThatRun(goTests), ...jobsThatRun(/\bmake e2e\b(?!-)/)];
  expect(both).toHaveLength(2);
  for (const name of both) {
    const job = file.jobs[name];
    expect(job['continue-on-error'], `${name} may fail unnoticed`).toBeUndefined();
    expect(job.if, `${name} may be left out`).toBeUndefined();
    for (const step of job.steps.filter((s) => goTests.test(s.run ?? '') || /\bmake e2e\b/.test(s.run ?? ''))) {
      expect(step['continue-on-error']).toBeUndefined();
      expect(step.if).toBeUndefined();
      expect(step.run, 'a pipe or an "or" would hide the failure').not.toMatch(/\|/);
    }
  }
});

test('T13: when browser tests fail, what each page showed is kept for three days, and nothing else of the runner', () => {
  const [name] = jobsThatRun(/\bmake e2e\b(?!-)/);
  const { steps } = file.jobs[name];
  const saves = steps.filter((s) => s.uses?.startsWith('actions/upload-artifact@'));
  // Playwright writes that file for each test that failed: its error, its source and the page. The rest of the folder is not
  // kept, as watch.spec.ts leaves a report there that names whoever made the commit. A run that failed before its first
  // test has no such file, which is no second failure.
  expect(saves).toEqual([{
    if: 'failure()',
    uses: file.jobs[jobsThatRun(goTests)[0]].steps.find((s) => s.uses?.startsWith('actions/upload-artifact@'))!.uses,
    with: { name: 'failed-browser-tests', path: 'e2e/test-results/*/error-context.md', 'if-no-files-found': 'ignore', 'retention-days': 3 },
  }]);
  expect(steps.indexOf(saves[0])).toBeGreaterThan(steps.findIndex((s) => /\bmake e2e\b/.test(s.run ?? '')));
});

/** What the program's own tests are called, from every `_test.go` that git has. */
function realNames(): string[] {
  const all = execFileSync('git', ['grep', '-hoE', '^func (Test|Fuzz|Example)[A-Za-z0-9_]*\\(', '--', '*_test.go'], { cwd: root, encoding: 'utf8', maxBuffer: 1 << 26 });
  return [...new Set([...all.matchAll(/^func (\w+)/gm)].map((m) => m[1]))].filter((name) => name !== 'TestMain');
}

/** The slow tests that have visitors wait beside a round and compare how long, and the slow tests of other packages. */
function crowdsAndOthers(): [crowds: string[], others: string[]] {
  const slow = (...where: string[]) => [...execFileSync('git', ['grep', '-hE', '^func TestSlow_', '--', ...where], { cwd: root, encoding: 'utf8' }).matchAll(/^func (\w+)/gm)].map((m) => m[1]);
  return [slow('hosted_crowds_test.go'), slow('internal/*_test.go')];
}

/**
 * Names a Go test can have: "Test" and two letters in every pair, and what is no test but runs with them. Around each cut of
 * test.yml, which is where a pattern lists letters or ends, each letter that can follow.
 */
function madeUpNames(patterns: string[]): string[] {
  const letters = [...'ABCDEFGHIJKLMNOPQRSTUVWXYZ'];
  const pairs = letters.flatMap((first) => ['', ...letters, 'a', 'z', '1', '_'].map((second) => `Test${first}${second}`));
  const small = letters.map((one) => one.toLowerCase());
  const cuts = patterns.flatMap((pattern) => startsOf(pattern)).flatMap((start) => ['', '1', '_', 'É', ...letters, ...small].map((next) => start + next)).filter((name) => !/^Test[a-z]/.test(name)); // which is no test to Go
  // The slow tests have parts of their own, and names that only look like theirs have not.
  const slow = ['TestSlow', 'TestSlow_', 'TestSlow_A', 'TestSlow_AZ', 'TestSlow_An', 'TestSlow_B', 'TestSlow_Three', 'TestSlow_a', 'TestSlowly', 'TestASlow_A', 'TestTheSlow_A'];
  return [...new Set(['Test', 'Test1', 'Test_', 'TestÉ', ...pairs, ...cuts, ...slow]), 'FuzzA', 'FuzzTestAA', 'FuzzZ', 'ExampleA', 'ExampleTestAA', 'ExampleZ'];
}

/** Where a pattern lists the letters that may follow, or ends: "Test", "TestA" and "TestNo" of `^Test([B-K]|A[a-m]|No)`. */
function startsOf(pattern: string): string[] {
  const found: string[] = [];
  const read = (from: number, before: string): number => {
    let [here, at] = [before, from];
    while (at < pattern.length && pattern[at] !== ')') {
      const one = pattern[at];
      if (one === '[') {
        found.push(here);
        at = pattern.indexOf(']', at) + 1;
      } else if (one === '(') at = read(at + 1, here) + 1;
      else if (one === '|') {
        found.push(here);
        [here, at] = [before, at + 1];
      }
      else [here, at] = [one === '^' ? here : here + one, at + 1];
    }
    found.push(here);
    return at;
  };
  read(0, '');
  return [...new Set(found)];
}

/** A Go test program with these names in it. Each test has two of its own, named like tests of other parts. */
function testProgram(dir: string, names: string[]): string {
  const code = names.map((name) => {
    if (name.startsWith('Example')) return `func ${name}() {\n\t// Output:\n}`;
    if (name.startsWith('Fuzz')) return `func ${name}(f *testing.F) { f.Fuzz(func(*testing.T, int) {}) }`;
    return `func ${name}(t *testing.T) { t.Run("TestAA", none); t.Run("TestZZ", none) }`;
  });
  writeFileSync(join(dir, 'go.mod'), 'module names\n\ngo 1.25\n');
  writeFileSync(join(dir, 'names_test.go'), ['package names', 'import "testing"', 'func none(*testing.T) {}', ...code].join('\n\n'));
  execFileSync('go', ['test', '-c', '-vet=off', '-o', 'names.test', '.'], { cwd: dir, stdio: 'pipe' });
  return join(dir, 'names.test');
}

test('T2-AC2, F5: the Go tests run in fifty-three parts beside each other, and every test is in exactly one', async ({ scratch }) => {
  const [name] = jobsThatRun(goTests);
  const job = file.jobs[name];
  const steps = job.steps.filter((s) => goTests.test(s.run ?? ''));
  expect(steps.map((s) => linesOf(s.run!))).toEqual([['scripts/go-part.sh ${{ matrix.tests }}']]);
  const { tests, ...others } = job.strategy!.matrix;
  expect(others, 'nothing else makes parts').toEqual({});
  expect(tests, 'thirty-four more than run at once beside the browser job').toHaveLength(53);
  expect(job.strategy!['fail-fast'], 'a part that fails does not stop the others').toBe(false);

  // Each part's command, run by the shell as GitHub does. This `go` only writes down what it was asked for.
  mkdirSync(join(scratch, 'bin'));
  writeFileSync(join(scratch, 'bin/go'), '#!/bin/sh\nprintf \'%s\\n\' "$@" > "$RUNNER_TEMP/asked"\n', { mode: 0o755 });
  const env = { ...file.env, ...job.env, ...steps[0].env, RUNNER_TEMP: scratch, PATH: `${scratch}/bin:${process.env.PATH}` };
  const patterns = Object.values(job.env!);
  expect(startsOf('^Test([B-K]|A[a-m]|No)'), 'it finds where a pattern cuts').toEqual(['Test', 'TestA', 'TestNo']);
  expect(realNames().length, 'the search finds the tests').toBeGreaterThan(4000);
  const names = [...new Set([...madeUpNames(patterns), ...realNames()])];
  const program = testProgram(scratch, names);
  const ran: string[] = [];
  let slowParts = 0;
  const [crowds, elsewhere] = crowdsAndOthers();
  expect([crowds.length, elsewhere.length].map((n) => n > 3), 'it finds the crowds, and what they must not meet').toEqual([true, true]);
  for (const part of tests) {
    const asked = await run('bash', ['-e', '-c', steps[0].run!.replace('${{ matrix.tests }}', () => part)], { cwd: root, env }).ended;
    expect(asked.code, asked.output).toBe(0);
    const args = readFileSync(join(scratch, 'asked'), 'utf8').trim().split('\n');
    const chosen = args.splice(7, args.indexOf('./...') - 7);
    expect(args).toEqual(['test', '-race', '-cover', '-count=1', '-timeout', '15m', '-json', './...', '-args', `-test.gocoverdir=${scratch}/counts`]);
    for (const arg of chosen) expect(arg, 'a part only chooses tests').toMatch(/^-(run|skip)=./);

    // Go itself says which of the names that is.
    const result = await run(program, ['-test.v', ...chosen.map((arg) => arg.replace(/^-/, '-test.'))], { cwd: scratch }).ended;
    expect(result.code, result.output).toBe(0);
    const here = [...result.output.matchAll(/^=== RUN +(\S+)$/gm)].map((m) => m[1]);
    expect(here, `${part} runs something`).not.toEqual([]);
    // Beside a slow test, which has thousands of databases open, nothing else runs.
    const slow = here.some((n) => n.startsWith('TestSlow_'));
    if (slow) expect(here.filter((n) => !n.startsWith('TestSlow_')), `${part} runs slow tests alone`).toEqual([]);
    // The tests of one package wait for each other, and those of another run at the same time. Beside a long table of
    // internal/hosted half of the visitors of a round waited 722 ms, and in the five runs before, alone, 307 to 469.
    if (here.some((n) => crowds.includes(n))) expect(here.filter((n) => elsewhere.includes(n)), `${part} has the computer to itself`).toEqual([]);
    // What each of them took, and what it says of its files and memory, is in the log: go_part_test.go.
    if (slow) slowParts++;
    ran.push(...here);
  }
  const all = names.flatMap((n) => (n.startsWith('Test') ? [n, `${n}/TestAA`, `${n}/TestZZ`] : [n]));
  expect(slowParts, 'the slow tests are too long for one part').toBe(23);
  expect(ran.filter((n, i) => ran.indexOf(n) !== i), 'in two parts').toEqual([]);
  expect(all.filter((n) => !ran.includes(n)), 'in no part').toEqual([]);
});

test('F5: what is checked once stands in the first part alone', () => {
  const [name] = jobsThatRun(goTests);
  const { steps } = file.jobs[name];
  for (const once of [/\bgofmt\b/, /\bmake lint\b/, /\bself-test\.sh\b/]) {
    expect(jobsThatRun(once), `${once}`).toEqual([name]);
    expect(steps.filter((s) => once.test(s.run ?? '')).map((s) => s.if), `${once}`).toEqual(['strategy.job-index == 0']);
  }
  expect(steps.filter((s) => s.if), 'and nothing else is left out of a part').toHaveLength(3);
});

test('T15-AC1: GitHub holds every package to its minimum, by what all parts ran', () => {
  const [tests] = jobsThatRun(goTests);
  const names = jobsThatRun(/\bcover\.sh\b|\bmake cover\b/);
  expect(names, 'one job judges').toHaveLength(1);
  const [parts, job] = [file.jobs[tests], file.jobs[names[0]]];
  const step = (of: Job, action: string) => {
    const found = of.steps.filter((s) => s.uses?.startsWith(`actions/${action}@`));
    expect(found, action).toHaveLength(1);
    return found[0];
  };

  // It waits for every part, which are one job, and nothing leaves it out.
  expect([job.needs].flat()).toEqual([tests]);
  expect(job.strategy).toBeUndefined();

  // Each part saves its counts under a name of its own, and says when it has none.
  const saved = step(parts, 'upload-artifact');
  expect(saved.with).toMatchObject({ name: 'counts-${{ strategy.job-index }}', path: '${{ runner.temp }}/counts', 'if-no-files-found': 'error' });
  expect(parts.steps.indexOf(saved)).toBeGreaterThan(parts.steps.findIndex((s) => goTests.test(s.run ?? '')));

  // The job reads what every part saved. Each is in a folder of its name, so none replaces another.
  const read = step(job, 'download-artifact');
  expect(read.with).toEqual({ pattern: 'counts-*', path: '${{ runner.temp }}/counts' });
  const folders = parts.strategy!.matrix.tests.map((_, part) => `$RUNNER_TEMP/counts/counts-${part}`);
  expect(folders).toHaveLength(53);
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
