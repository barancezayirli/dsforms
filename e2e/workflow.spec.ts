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

/** The jobs that run the Go tests: the ordinary parts, and the long ones, which a push to a phase branch leaves out. */
const [ordinary, long] = [/\$P1\b/, /\$SLOW1\b/].map((first) => {
  const [name, ...more] = jobsThatRun(goTests).filter((name) => file.jobs[name].strategy?.matrix.tests.some((part) => first.test(part)));
  if (!name || more.length) throw new Error(`not one job has the parts of ${first}`);
  return name;
});

/** Whether GitHub starts a job in a run of that ref. It knows one kind of condition, so that no other gets past this. */
function startsAt({ if: when }: Job, ref: string): boolean {
  if (when === undefined) return true;
  const but = /^\$\{\{ !startsWith\(github\.ref, '(refs\/heads\/[^']+\/)'\) \}\}$/.exec(when)?.[1];
  if (!but) throw new Error(`nobody here knows when this is so: ${when}`);
  return !ref.toLowerCase().startsWith(but.toLowerCase()); // as GitHub compares
}

const linesOf = (run: string) => run.trim().split('\n').map((line) => line.trim());

for (const branch of ['main', 'release/formward', 'feature/phase-1', 'feature/phase-12', 'phase-end/3', 'phase-end/phase-4']) {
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

test('T32: the long tests run wherever a phase or a release is judged, and a push to a phase branch starts none of them', () => {
  const starts = (ref: string) => Object.keys(file.jobs).filter((name) => file.jobs[name].if === undefined || name === long).filter((name) => startsAt(file.jobs[name], ref));
  const everywhere = [ordinary, ...jobsThatRun(/\bmake e2e\b(?!-)/)];
  // A pull request is a ref of its own, whatever branch it comes from.
  for (const ref of ['refs/heads/main', 'refs/heads/release/formward', 'refs/heads/phase-end/3', 'refs/heads/phase-end/phase-4', 'refs/pull/7/merge']) {
    expect(starts(ref).sort(), ref).toEqual([...everywhere, long].sort());
  }
  for (const ref of ['refs/heads/feature/phase-4', 'refs/heads/feature/phase-12']) expect(starts(ref).sort(), ref).toEqual(everywhere.sort());
  // A branch that begins a run is one of those, so that no new one leaves them out unnoticed.
  expect(file.on.push.branches!.filter((branch) => !startsAt(file.jobs[long], `refs/heads/${branch}`))).toEqual(['feature/**']);
  expect(file.on, 'nothing but a push and a pull request begins one').toEqual({ push: { branches: expect.any(Array) }, pull_request: null });
});

test('T2-AC2: the Go tests and the browser tests are jobs that do not wait for each other', () => {
  const go = jobsThatRun(goTests);
  const browser = jobsThatRun(/\bmake e2e\b(?!-)/);
  expect(go).toEqual([ordinary, long]);
  expect(browser).toHaveLength(1);
  expect(go).not.toContain(browser[0]);
  for (const name of [...go, ...browser]) expect(file.jobs[name].needs, `${name} waits for`).toBeUndefined();
});

test('T2-AC2: any of them failing fails the run', () => {
  const all = [...jobsThatRun(goTests), ...jobsThatRun(/\bmake e2e\b(?!-)/)];
  expect(all).toHaveLength(3);
  for (const name of all) {
    const job = file.jobs[name];
    expect(job['continue-on-error'], `${name} may fail unnoticed`).toBeUndefined();
    if (name !== long) expect(job.if, `${name} may be left out`).toBeUndefined();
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
    uses: file.jobs[ordinary].steps.find((s) => s.uses?.startsWith('actions/upload-artifact@'))!.uses,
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
      else [here, at] = ['^$'.includes(one) ? here : here + one, at + 1];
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

test('T2-AC2, F5: the Go tests run in many parts beside each other, and every test is in exactly one', async ({ scratch }) => {
  test.setTimeout(150_000); // It asks a Go program of thousands of tests once for each part: 35 s on GitHub as they were sixty-eight.
  const parts = [ordinary, long].flatMap((name) => {
    const job = file.jobs[name];
    const steps = job.steps.filter((s) => goTests.test(s.run ?? ''));
    expect(steps.map((s) => linesOf(s.run!)), name).toEqual([['scripts/go-part.sh ${{ matrix.tests }}']]);
    const { tests, ...others } = job.strategy!.matrix;
    expect(others, 'nothing else makes parts').toEqual({});
    expect(tests.length, `${name}: how many there are follows what the tests take, and changes`).toBeGreaterThan(20);
    expect(job.strategy!['fail-fast'], 'a part that fails does not stop the others').toBe(false);
    return tests.map((part) => ({ part, job: name, command: steps[0].run!, env: { ...file.env, ...job.env, ...steps[0].env } }));
  });

  // Each part's command, run by the shell as GitHub does. This `go` lists the packages, and only writes down which tests it was asked for.
  mkdirSync(join(scratch, 'bin'));
  const list = (...what: string[]) => execFileSync('go', ['list', ...what], { cwd: root, encoding: 'utf8' }).trim();
  const [module, packages] = [list('-m'), list('./...')];
  writeFileSync(join(scratch, 'packages'), `${packages}\n`);
  writeFileSync(join(scratch, 'bin/go'), `#!/bin/sh
case "$*" in
'list -m') echo '${module}' ;;
'list ./...') cat "$RUNNER_TEMP/packages" ;;
*) printf '%s\\n' "$@" > "$RUNNER_TEMP/asked" ;;
esac
`, { mode: 0o755 });
  // A line counts whichever package's test runs it (T58), so each part counts in every package but what never ships.
  const tooling = new RegExp(/^tooling=(.*)$/m.exec(readFileSync(join(root, '.claude/workflow.conf'), 'utf8'))![1]);
  const judged = packages.split('\n').filter((one) => !tooling.test(`${one.slice(module.length + 1)}/`));
  expect(judged).toEqual(expect.arrayContaining([module, `${module}/internal/handler`, `${module}/internal/twenty`]));
  expect(judged.filter((one) => /\/(stripetest|twentytest|usagetest|astcheck|support\/\w+)$/.test(one))).toEqual([]);
  const patterns = [...new Set([file.env, file.jobs[ordinary].env, file.jobs[long].env].flatMap((env) => Object.entries(env ?? {}).filter(([name]) => name !== 'PART_TIMEOUT').map(([, one]) => one)))];
  expect(startsOf('^Test([B-K]|A[a-m]|No$)'), 'it finds where a pattern cuts').toEqual(['Test', 'TestA', 'TestNo']);
  expect(realNames().length, 'the search finds the tests').toBeGreaterThan(4000);
  const names = [...new Set([...madeUpNames(patterns), ...realNames()])];
  const program = testProgram(scratch, names);
  const ran: string[] = [];
  const [crowds, elsewhere] = crowdsAndOthers();
  expect([crowds.length, elsewhere.length].map((n) => n > 3), 'it finds the crowds, and what they must not meet').toEqual([true, true]);
  for (const { part, job, command, env: its } of parts) {
    // Nothing of this shell is there for it: a pattern that its job lacks is an error here, as -u makes it, and no part of all.
    const env = { ...its, HOME: process.env.HOME!, RUNNER_TEMP: scratch, PATH: `${scratch}/bin:${process.env.PATH}` };
    const asked = await run('bash', ['-e', '-u', '-c', command.replace('${{ matrix.tests }}', () => part)], { cwd: root, env }).ended;
    expect(asked.code, asked.output).toBe(0);
    const args = readFileSync(join(scratch, 'asked'), 'utf8').trim().split('\n');
    const chosen = args.splice(8, args.indexOf('./...') - 8);
    expect(args).toEqual(['test', '-race', '-cover', `-coverpkg=${judged.join(',')}`, '-count=1', '-timeout', job === long ? '30m' : '15m', '-json', './...', '-args', `-test.gocoverdir=${scratch}/counts`]);
    for (const arg of chosen) expect(arg, 'a part only chooses tests').toMatch(/^-(run|skip)=./);

    // Go itself says which of the names that is.
    const result = await run(program, ['-test.v', ...chosen.map((arg) => arg.replace(/^-/, '-test.'))], { cwd: scratch }).ended;
    expect(result.code, result.output).toBe(0);
    const here = [...result.output.matchAll(/^=== RUN +(\S+)$/gm)].map((m) => m[1]);
    expect(here, `${part} runs something`).not.toEqual([]);
    // Beside a slow test, which has thousands of databases open, nothing else runs, and the job that is left out at times
    // has no other test.
    expect(here.filter((n) => n.startsWith('TestSlow_') !== (job === long)), `${part} has ${job === long ? 'nothing but slow tests' : 'no slow test'}`).toEqual([]);
    // The tests of one package wait for each other, and those of another run at the same time. Beside a long table of
    // internal/hosted half of the visitors of a round waited 722 ms, and in the five runs before, alone, 307 to 469.
    if (here.some((n) => crowds.includes(n))) expect(here.filter((n) => elsewhere.includes(n)), `${part} has the computer to itself`).toEqual([]);
    // What each of them took, and what it says of its files and memory, is in the log: go_part_test.go.
    ran.push(...here);
  }
  const all = names.flatMap((n) => (n.startsWith('Test') ? [n, `${n}/TestAA`, `${n}/TestZZ`] : [n]));
  expect(ran.filter((n, i) => ran.indexOf(n) !== i), 'in two parts').toEqual([]);
  expect(all.filter((n) => !ran.includes(n)), 'in no part').toEqual([]);
});

test('F5: what is checked once stands in the first part alone', () => {
  const name = ordinary;
  const { steps } = file.jobs[name];
  for (const once of [/\bgofmt\b/, /\bmake lint\b/, /\bself-test\.sh\b/]) {
    expect(jobsThatRun(once), `${once}`).toEqual([name]);
    expect(steps.filter((s) => once.test(s.run ?? '')).map((s) => s.if), `${once}`).toEqual(['strategy.job-index == 0']);
  }
  expect(steps.filter((s) => s.if), 'and nothing else is left out of a part').toHaveLength(3);
  // A long part goes the same way, but for that and the name of what it counts.
  const others = steps.filter((s) => !s.if).map((s) => (s.with?.name ? { ...s, with: { ...s.with, name: 'counts-slow-${{ strategy.job-index }}' } } : s));
  expect(file.jobs[long].steps).toEqual(others);
});

test('T15-AC1, T32: GitHub holds every package to its minimum by what all parts ran, and judges none where the long ones did not run', () => {
  const names = jobsThatRun(/\bcover\.sh\b|\bmake cover\b/);
  expect(names, 'one job judges').toHaveLength(1);
  const [parts, slow, job] = [file.jobs[ordinary], file.jobs[long], file.jobs[names[0]]];
  const step = (of: Job, action: string) => {
    const found = of.steps.filter((s) => s.uses?.startsWith(`actions/${action}@`));
    expect(found, action).toHaveLength(1);
    return found[0];
  };

  // It waits for every part. GitHub leaves out a job that waits for one that was left out, unless it says when it runs.
  expect(job.needs).toEqual([ordinary, long]);
  expect(job.if).toBe('${{ !failure() && !cancelled() }}');
  expect(job.strategy).toBeUndefined();

  // Each part saves its counts under a name of its own, and says when it has none.
  const saved = [parts, slow].map((of) => {
    const save = step(of, 'upload-artifact');
    expect(save.with).toMatchObject({ path: '${{ runner.temp }}/counts', 'if-no-files-found': 'error' });
    expect(of.steps.indexOf(save)).toBeGreaterThan(of.steps.findIndex((s) => goTests.test(s.run ?? '')));
    return save;
  });
  expect(saved.map((s) => s.with!.name)).toEqual(['counts-${{ strategy.job-index }}', 'counts-slow-${{ strategy.job-index }}']);

  // The job reads what every part saved. Each is in a folder of its name, so none replaces another.
  const read = step(job, 'download-artifact');
  expect(read.with).toEqual({ pattern: 'counts-*', path: '${{ runner.temp }}/counts' });
  const folders = (of: Job, name: string) => of.strategy!.matrix.tests.map((_, part) => `$RUNNER_TEMP/counts/${name}-${part}`);
  const [here, there] = [folders(parts, 'counts'), folders(slow, 'counts-slow')];
  expect(Math.min(here.length, there.length), 'both have their parts').toBeGreaterThan(20);
  const judge = job.steps.filter((s) => s.run);
  // One of the two runs, whatever became of the long tests: a part that GitHub stops at its limit of time is cancelled, which
  // is no failure here, and with neither step this job would be green. Where they were left out, and nowhere else, the
  // numbers are only shown, with no word on whether they are enough.
  expect(judge.map((s) => ({ when: s.if, lines: linesOf(s.run!) }))).toEqual([
    {
      when: `needs.${long}.result != 'skipped'`,
      lines: [`go tool covdata percent -i="${[...here, ...there].join(',')}" > "$RUNNER_TEMP/percent.txt"`, 'scripts/cover.sh "$RUNNER_TEMP/percent.txt"'],
    },
    {
      when: `needs.${long}.result == 'skipped'`,
      lines: ['echo "The long tests did not run here, so no package is held to its minimum. Without them:"', `go tool covdata percent -i="${here.join(',')}"`],
    },
  ]);
  expect(job.steps.indexOf(judge[0])).toBeGreaterThan(job.steps.indexOf(read));

  // Nothing else can be left out, and nothing fails unnoticed. Another shell would go on after a line that failed.
  for (const it of [...job.steps.filter((s) => !judge.includes(s)), ...saved]) expect(it).not.toHaveProperty('if');
  for (const it of [job, ...job.steps, ...saved]) expect(it).not.toHaveProperty('continue-on-error');
  for (const it of [file, parts, slow, job]) expect(it).not.toHaveProperty('defaults');
  for (const s of [...parts.steps, ...slow.steps, ...job.steps]) expect(s).not.toHaveProperty('shell');
});
