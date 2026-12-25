// Builds the program once for a run, what fills a folder of the hosted service, and the Stripe that all of the run ask,
// into a new folder of its own, and removes it after. The program has no switch for where Stripe is, and gets none: a file
// that is in that folder alone is laid over its source for this one build, and asks the Stripe of the tests.
import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';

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

const root = new URL('../..', import.meta.url).pathname;

/** What go build is told, so that the program asks this Stripe. The source has no such file, before and after. */
function asks(address: string, folder: string): string[] {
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
  const overlay = join(folder, 'overlay.json');
  writeFileSync(overlay, JSON.stringify({ Replace: { [there]: file } }));
  return ['-overlay', overlay];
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
  const go = (to: string, from: string, ...how: string[]) => execFileSync('go', ['build', ...how, '-o', to, from], { cwd: root, stdio: 'pipe' });
  try {
    go(hostedFolder, './e2e/support/hostedfolder');
    go(join(folder, 'stripe'), './e2e/support/stripe');
    const { address, process: started } = await starts(join(folder, 'stripe'));
    stripe = started;
    process.env.E2E_STRIPE = address;
    go(binary, '.', ...asks(address, folder));
  } catch (err) {
    remove();
    const { stderr, message } = err as Error & { stderr?: Buffer };
    throw new Error(`the program did not build:\n${stderr?.toString() || message}`);
  }
  // The workers start after this and inherit them.
  process.env.E2E_BINARY = binary;
  process.env.E2E_HOSTED_FOLDER = hostedFolder;
  return remove;
}
