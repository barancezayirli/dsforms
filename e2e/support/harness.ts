// What the tests of the harness itself use: they start programs and commands, and look at what is left afterwards.
import { execFileSync, spawn } from 'node:child_process';
import { constants, cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { createServer, type Server } from 'node:http';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { freePort, listen, onAPort, PortTaken } from './app.ts';
import { test as base } from './test.ts';

export { expect } from './test.ts';

export const root = realpathSync(new URL('../..', import.meta.url).pathname);

/** For `baseURL`, in tests that open no page of the app. Playwright asks for it in every test, and `app` with it. */
export const noApp = async ({}, use: (url: undefined) => Promise<void>) => use(undefined);

/**
 * `scratch` is a folder of this test alone, new and empty, and removed after it. The tests of one worker have it one
 * after another at the same path: Go builds a package anew for each folder it is in, and finds it again in the same one.
 */
export const test = base.extend<{ scratch: string }, { scratches: string }>({
  baseURL: noApp,
  scratches: [async ({}, use) => {
    const dir = realpathSync(mkdtempSync(join(tmpdir(), 'e2e-harness-')));
    await use(dir);
    rmSync(dir, { recursive: true, force: true });
  }, { scope: 'worker' }],
  scratch: async ({ scratches }, use) => {
    const dir = join(scratches, 'scratch');
    mkdirSync(dir); // Fails when something of the test before is left.
    await use(dir);
    rmSync(dir, { recursive: true, force: true });
  },
});

export function alive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code === 'ESRCH') return false;
    throw err;
  }
}

/** Polls until `look` gives a value, and says what it waited for when it never does. */
export async function until<T>(what: string, look: () => T | undefined, deadlineMs: number): Promise<T> {
  const end = Date.now() + deadlineMs;
  for (;;) {
    const seen = look();
    if (seen !== undefined) return seen;
    if (Date.now() > end) throw new Error(`waited ${deadlineMs} ms for ${what}`);
    await new Promise((next) => setTimeout(next, 50));
  }
}

/**
 * Where the other copy listens: on every address, as a real one does. Linux then gives nobody its port. macOS lets
 * another program have that port on 127.0.0.1, and sends it the requests, so there the copy has that one as well.
 * Linux refuses the second to the copy itself too.
 */
const OTHER_COPY_ON = process.platform === 'linux' ? [undefined] : [undefined, '127.0.0.1'];

/**
 * Another program of this computer, listening the way a real copy of the app does. It answers everything with 200, and
 * nobody else can be given its port while it runs. `pickPort` is that of `startApp`.
 */
export async function otherCopy(pickPort = freePort): Promise<{ port: number; requests: string[]; stop(): Promise<void> }> {
  const requests: string[] = [];
  const servers: Server[] = [];
  const stop = async () => {
    await Promise.all(servers.splice(0).map((server) => new Promise((done) => {
      server.close(done);
      server.closeAllConnections();
    })));
  };
  return onAPort(pickPort, async (port) => {
    try {
      for (const host of OTHER_COPY_ON) {
        const server = createServer((req, res) => {
          requests.push(`${req.method} ${req.url}`);
          res.end('ok');
        });
        servers.push(server);
        await listen(server, port, host);
      }
    } catch (err) {
      await stop();
      throw (err as NodeJS.ErrnoException).code === 'EADDRINUSE' ? new PortTaken((err as Error).message) : err;
    }
    return { port, requests, stop };
  });
}

export interface Ended {
  /** The exit code, or null when a signal ended it. */
  code: number | null;
  output: string;
}

/**
 * Runs a command in a process group of its own and resolves when it has ended. `env` is added to the person's own
 * settings, without what the test runner around it and make have set for themselves.
 */
export function run(
  command: string,
  args: string[],
  o: { cwd: string; env?: Record<string, string>; deadlineMs?: number },
): { ended: Promise<Ended>; interrupt(): void } {
  const inherited = Object.entries(process.env).filter(
    ([name]) => !/^(PW_|PLAYWRIGHT_(?!BROWSERS_PATH)|TEST_|MAKE|MFLAGS|E2E_|FORCE_COLOR|NODE_OPTIONS)/.test(name),
  );
  const child = spawn(command, args, {
    cwd: o.cwd,
    env: { ...Object.fromEntries(inherited), ...o.env },
    detached: true,
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  let output = '';
  child.stdout.on('data', (b) => (output += b));
  child.stderr.on('data', (b) => (output += b));
  const deadlineMs = o.deadlineMs ?? 180_000;
  const ended = new Promise<Ended>((resolve, reject) => {
    const late = setTimeout(() => {
      process.kill(-child.pid!, 'SIGKILL');
      reject(new Error(`${command} ${args.join(' ')} had not ended after ${deadlineMs} ms. It said:\n${output}`));
    }, deadlineMs);
    child.on('error', (err) => { clearTimeout(late); reject(err); });
    child.on('close', (code) => { clearTimeout(late); resolve({ code, output }); });
  });
  // Ctrl-C reaches the whole group.
  return { ended, interrupt: () => process.kill(-child.pid!, 'SIGINT') };
}

/** The disk is asked for a copy that shares its blocks until one side is written. One that can't copies as ever. */
const CLONE = constants.COPYFILE_FICLONE;

/** A copy of this checkout as git would give it, with today's changes: nothing installed, nothing built. */
export function checkout(dir: string): string {
  const files = execFileSync('git', ['ls-files', '-co', '--exclude-standard', '-z'], { cwd: root, encoding: 'utf8' });
  for (const f of files.split('\0')) {
    if (!f || /^(planning|reference|docs)\//.test(f) || !existsSync(join(root, f))) continue;
    mkdirSync(dirname(join(dir, f)), { recursive: true });
    cpSync(join(root, f), join(dir, f), { mode: CLONE });
  }
  return dir;
}

/**
 * `checkout` with the test tools in it as an install leaves them, for a test of something else than the install. They
 * are a copy, since `make` installs into them again when the lock file is newer.
 */
export function installed(dir: string): string {
  checkout(dir);
  cpSync(realpathSync(join(root, 'e2e/node_modules')), join(dir, 'e2e/node_modules'), { recursive: true, verbatimSymlinks: true, mode: CLONE });
  // What `make` compares with the lock file: written last, by an install too.
  const lock = join(dir, 'e2e/node_modules/.package-lock.json');
  writeFileSync(lock, readFileSync(lock));
  return dir;
}

/** `make e2e` over one of support/probes/, which writes down what it ran against. */
export function makeE2e(dir: string, probe: string, env: Record<string, string> = {}) {
  const record = join(dir, 'record.json');
  const command = run('make', ['e2e', `E2E_ARGS=--config=probes.config.ts ${probe}`], {
    cwd: dir,
    env: { ...env, E2E_RECORD: record },
  });
  return { ...command, record: () => readRecord(record) };
}

/** What a probe writes down about the app it was given. */
export interface Seen {
  url: string;
  pid: number;
  folder: string;
  output: string;
  signInPage: string;
}

export function readRecord(file: string): Seen | undefined {
  return existsSync(file) ? (JSON.parse(readFileSync(file, 'utf8')) as Seen) : undefined;
}

/** A small program to start in place of the app, from its script. */
export function program(dir: string, name: string, body: string): string {
  const file = join(dir, name);
  writeFileSync(file, body, { mode: 0o755 });
  return file;
}
