// The program under test: started on a free port and a new empty folder, and stopped again.
import { spawn } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { connect, createServer, type AddressInfo } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

export interface App {
  /** Where it answers, with no slash at the end: http://127.0.0.1:<port>. */
  readonly url: string;
  readonly pid: number;
  /** Its own folder, new and empty when it started. Its data file is in here. */
  readonly folder: string;
  /** All it has written so far, stdout and stderr. */
  output(): string;
  /** Stops this program and removes its folder. Harmless when it already stopped, or was stopped before. */
  stop(): Promise<void>;
}

export interface StartOptions {
  /** The built program. */
  binary: string;
  /** How long it may take to answer /healthz. */
  deadlineMs?: number;
  /** Proposes a port, a free one by default. Asked again, a few times, when something already answers there. */
  pickPort?: () => Promise<number>;
  /** The mail server it sends to. Without one, email is not set up. */
  mail?: { host: string; port: number };
  /** Settings of its own, over those of every test. */
  env?: Record<string, string>;
}

const HOST = '127.0.0.1';
const PORT_TRIES = 5;
const STOP_MS = 5_000;

const freePort = () =>
  new Promise<number>((resolve, reject) => {
    const server = createServer();
    server.on('error', reject);
    server.listen(0, HOST, () => {
      const { port } = server.address() as AddressInfo;
      server.close(() => resolve(port));
    });
  });

/** Whether something accepts a connection there. It is sent nothing. */
const taken = (port: number) =>
  new Promise<boolean>((resolve) => {
    const socket = connect({ host: HOST, port });
    const done = (answer: boolean) => {
      socket.destroy();
      resolve(answer);
    };
    socket.setTimeout(2_000, () => done(true));
    socket.once('connect', () => done(true));
    socket.once('error', () => done(false));
  });

async function choosePort(pick: () => Promise<number>): Promise<number> {
  const tried: number[] = [];
  while (tried.length < PORT_TRIES) {
    const port = await pick();
    if (!(await taken(port))) return port;
    tried.push(port);
  }
  throw new Error(`something already answers on every port tried: ${tried.join(', ')}`);
}

/** Everything the program is told. Nothing of the person's shell is added. */
const settings = (folder: string, port: number, mail: StartOptions['mail']): Record<string, string> => ({
  DB_PATH: join(folder, 'app.db'),
  BACKUP_LOCAL_DIR: join(folder, 'backups'),
  LISTEN_ADDR: `${HOST}:${port}`,
  BASE_URL: `http://${HOST}:${port}`,
  SECRET_KEY: 'browser-tests-only-not-a-secret-0123456789',
  // The tests fill the app through its public addresses, many times from one place.
  RATE_BURST: '1000',
  RATE_PER_MINUTE: '1000',
  // So that the page that asks a person to let an app in exists.
  MCP_ENABLED: 'true',
  MCP_ALLOW_INSECURE: 'true',
  MCP_OAUTH: 'true',
  ...(mail && {
    SMTP_HOST: mail.host,
    SMTP_PORT: String(mail.port),
    SMTP_FROM: 'forms@example.com',
    // An email that gets no answer is tried again, longer than any run lasts: it is never given up while a test looks.
    BROADCAST_MAX_ATTEMPTS: '100000',
  }),
});

/**
 * Starts the program and resolves once it answers. When it can't, nothing of it is left, and the error holds the
 * program's own words. Nothing from the person's shell reaches it.
 */
export async function startApp({ binary, deadlineMs = 30_000, pickPort = freePort, mail, env }: StartOptions): Promise<App> {
  const port = await choosePort(pickPort);
  const url = `http://${HOST}:${port}`;
  const folder = mkdtempSync(join(tmpdir(), 'formward-e2e-'));
  const child = spawn(binary, [], { cwd: folder, env: { ...settings(folder, port, mail), ...env }, stdio: ['ignore', 'pipe', 'pipe'] });

  let output = '';
  child.stdout.on('data', (b) => (output += b));
  child.stderr.on('data', (b) => (output += b));
  let ended: string | undefined;
  const closed = new Promise<void>((resolve) => {
    child.on('error', (err) => {
      ended = err.message;
      resolve();
    });
    child.on('close', (code, signal) => {
      ended ??= `it ended with ${signal ?? `code ${code}`}`;
      resolve();
    });
  });

  // Should this process end without stopping it.
  const remove = () => rmSync(folder, { recursive: true, force: true });
  const lastResort = () => {
    child.kill('SIGKILL');
    remove();
  };
  process.on('exit', lastResort);

  let stopping: Promise<void> | undefined;
  const stop = () =>
    (stopping ??= (async () => {
      child.kill('SIGTERM');
      const late = setTimeout(() => child.kill('SIGKILL'), STOP_MS);
      await closed;
      clearTimeout(late);
      remove();
      process.off('exit', lastResort);
    })());

  const end = Date.now() + deadlineMs;
  let last = 'no answer';
  for (;;) {
    if (ended === undefined) {
      try {
        const res = await fetch(`${url}/healthz`, { signal: AbortSignal.timeout(Math.max(1, end - Date.now())) });
        if (res.ok && ended === undefined) return { url, pid: child.pid!, folder, output: () => output, stop };
        last = `status ${res.status}`;
      } catch (err) {
        last = String(err);
      }
    }
    if (ended !== undefined || Date.now() >= end) break;
    await new Promise((next) => setTimeout(next, 25));
  }
  const why = ended ?? `waited ${deadlineMs} ms for ${url}/healthz, the last try: ${last}`;
  await stop();
  throw new Error(`the program did not start: ${why}. It said:\n${output}`);
}
