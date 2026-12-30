// Builds the program once for a run, what fills a folder of the hosted service, the Stripe that all of the run ask, and
// the Twenty of which a test starts one (support/twenty.ts), into a new folder of its own, and removes it after. The program has no switch for where Stripe is, and gets none: a file
// that is in that folder alone is laid over its source for this one build, and asks the Stripe of the tests.
// The program and what fills a folder have a clock that a test can set (support/clock.ts). Without one they have the real one.
import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import { clockIn } from './clock.ts';
import { freeBytes } from './disk.ts';

/** Starts it, and gives the address that it says first. It ends when its input does, so also with this process. */
async function starts(program: string): Promise<{ address: string; process: ChildProcess }> {
  const process = spawn(program, [], { stdio: ['pipe', 'pipe', 'inherit'] });
  const address = await new Promise<string>((said, failed) => {
    process.once('error', failed);
    process.once('exit', (code) => failed(new Error(`the Stripe of the tests ended with ${code}`)));
    createInterface({ input: process.stdout! }).once('line', said);
  });
  return { address, process };
}

const root = new URL('../..', import.meta.url).pathname.replace(/\/$/, '');

/**
 * What is laid over the source so that a test can say how many bytes are free on the disk (support/disk.ts): a file with
 * that number in the folder that is asked about. Without one the system says it, as ever.
 */
function saysTheRoom(folder: string): Record<string, string> {
  const [file, there] = [join(folder, 'sqlfile.go'), join(root, 'internal/sqlfile/sqlfile.go')];
  const [source, begins] = [readFileSync(there, 'utf8'), 'func FreeRoom(dir string) (uint64, error) {\n'];
  if (source.split(begins).length !== 2) throw new Error(`${there} has ${JSON.stringify(begins)} not once: support/build.ts has to know the new one`);
  writeFileSync(file, source.replace(begins, () => `${begins}	if said, err := os.ReadFile(filepath.Join(dir, ${JSON.stringify(freeBytes)})); err == nil {
		return freestrconv.ParseUint(string(said), 10, 64)
	}
`).replace('import (\n', () => 'import (\n\tfreestrconv "strconv"\n'));
  return { [there]: file };
}

/** What is laid over the source so that the program asks this Stripe. The source has no such file, before and after. */
function asks(address: string, folder: string): Record<string, string> {
  const [file, there] = [join(folder, 'asks.go'), join(root, 'stripe_of_the_browser_tests.go')];
  if (existsSync(there)) throw new Error(`${there} is there: it belongs to no program`);
  writeFileSync(file, `package main

import "github.com/barancezayirli/formward/internal/stripepay"

func init() {
	askStripe = func(key, secret string) (*stripepay.Client, error) {
		return stripepay.New(stripepay.Options{Key: key, Secret: secret, URL: ${JSON.stringify(address)}})
	}
}
`);
  return { [there]: file };
}

export default async function build(): Promise<() => void> {
  const folder = mkdtempSync(join(tmpdir(), 'formward-e2e-build-'));
  let stripe: ChildProcess | undefined;
  const remove = () => {
    stripe?.stdin?.end();
    rmSync(folder, { recursive: true, force: true });
  };
  const binary = join(folder, 'app');
  const hostedFolder = join(folder, 'hostedfolder');
  const go = (args: string[], { by = 'go', env = {} }: { by?: string; env?: Record<string, string> } = {}) =>
    execFileSync(by, args, { cwd: new URL('../..', import.meta.url), stdio: 'pipe', encoding: 'utf8', env: { ...process.env, ...env } });
  try {
    const goRoot = go(['env', 'GOROOT']).trim();
    const withClock = (over: Record<string, string>, ...args: string[]) => {
      const clock = clockIn(goRoot, mkdtempSync(join(folder, 'clock-')), over);
      return go(['build', ...clock.args, ...args], { by: join(goRoot, 'bin/go'), env: clock.env });
    };
    withClock({}, '-o', hostedFolder, './e2e/support/hostedfolder');
    go(['build', '-o', join(folder, 'stripe'), './e2e/support/stripe']);
    go(['build', '-o', join(folder, 'twenty'), './e2e/support/twenty']);
    const { address, process: started } = await starts(join(folder, 'stripe'));
    stripe = started;
    process.env.E2E_STRIPE = address;
    withClock({ ...asks(address, folder), ...saysTheRoom(folder) }, '-o', binary, '.');
  } catch (err) {
    remove();
    const { stderr, message } = err as Error & { stderr?: string };
    throw new Error(`the program did not build:\n${stderr || message}`);
  }
  // The workers start after this and inherit them.
  process.env.E2E_BINARY = binary;
  process.env.E2E_HOSTED_FOLDER = hostedFolder;
  process.env.E2E_TWENTY = join(folder, 'twenty');
  return remove;
}
