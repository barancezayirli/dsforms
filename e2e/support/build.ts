// Builds the program once for a run, what fills a folder of the hosted service, and the Stripe that all of the run ask,
// into a new folder of its own, and removes it after. Stripe is started first: the program is told where it is as it is built.
// The program and what fills a folder have a clock that a test can set (support/clock.ts). Without one they have the real one.
import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import { clockIn } from './clock.ts';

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
    const clock = clockIn(goRoot, folder);
    const withClock = (...args: string[]) => go(['build', ...clock.args, ...args], { by: join(goRoot, 'bin/go'), env: clock.env });
    withClock('-o', hostedFolder, './e2e/support/hostedfolder');
    go(['build', '-o', join(folder, 'stripe'), './e2e/support/stripe']);
    const { address, process: started } = await starts(join(folder, 'stripe'));
    stripe = started;
    process.env.E2E_STRIPE = address;
    withClock('-ldflags', `-X main.stripeAt=${address}`, '-o', binary, '.');
  } catch (err) {
    remove();
    const { stderr, message } = err as Error & { stderr?: string };
    throw new Error(`the program did not build:\n${stderr || message}`);
  }
  // The workers start after this and inherit them.
  process.env.E2E_BINARY = binary;
  process.env.E2E_HOSTED_FOLDER = hostedFolder;
  return remove;
}
