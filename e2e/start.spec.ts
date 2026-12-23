import { existsSync, readFileSync } from 'node:fs';
import { createServer } from 'node:net';
import { join } from 'node:path';
import { freePort, listen, startApp, type App } from './support/app.ts';
import { alive, expect, otherCopy, program, test } from './support/harness.ts';

// The start and stop of one program. These start a small one in its place, so nothing is built here.

/**
 * Answers like the app, and leaves a note of what it was given. Where `taken` holds, of its `port`, that one is really
 * taken before it can listen there.
 */
const answering = (note: string, taken = 'false') => `#!${process.execPath}
const { readdirSync, writeFileSync } = require('node:fs');
const { dirname } = require('node:path');
const folder = dirname(process.env.DB_PATH);
writeFileSync(${JSON.stringify(note)}, JSON.stringify({ env: process.env, folder, found: readdirSync(folder) }));
const at = process.env.LISTEN_ADDR.lastIndexOf(':');
const host = process.env.LISTEN_ADDR.slice(0, at) || undefined;
const port = Number(process.env.LISTEN_ADDR.slice(at + 1));
console.log('ready to serve');
const serve = () => require('node:http').createServer((req, res) => res.end('ok')).listen(port, host);
if (${taken}) require('node:net').createServer((socket) => socket.destroy()).listen(port, host, serve);
else serve();
`;

const read = (file: string) =>
  JSON.parse(readFileSync(file, 'utf8')) as { env: Record<string, string>; folder: string; found: string[] };

const started: App[] = [];
test.afterEach(async () => {
  for (const app of started.splice(0)) await app.stop();
});
async function start(options: Parameters<typeof startApp>[0]): Promise<App> {
  const app = await startApp(options);
  started.push(app);
  return app;
}

test('T2-AC1: the program starts on a new empty folder and answers on this computer alone', async ({ scratch }) => {
  const note = join(scratch, 'note.json');
  const app = await start({ binary: program(scratch, 'app', answering(note)) });
  const given = read(note);
  expect(given.found, 'what was in its folder when it started').toEqual([]);
  expect(given.folder).toBe(app.folder);
  expect(given.env.LISTEN_ADDR).toBe(new URL(app.url).host);
  expect(new URL(app.url).hostname).toBe('127.0.0.1');
  expect(given.env.BASE_URL).toBe(app.url);
  expect(await (await fetch(`${app.url}/healthz`)).text()).toBe('ok');
  expect(app.output()).toContain('ready to serve');
});

test('T2-AC1: stopping ends that program and removes its folder, and leaves another one running', async ({ scratch }) => {
  const binary = program(scratch, 'app', answering(join(scratch, 'note.json')));
  const [one, two] = await Promise.all([start({ binary }), start({ binary })]);
  expect(two.url).not.toBe(one.url);
  expect(two.folder).not.toBe(one.folder);
  await one.stop();
  expect(alive(one.pid)).toBe(false);
  expect(existsSync(one.folder)).toBe(false);
  expect(alive(two.pid)).toBe(true);
  expect(existsSync(two.folder)).toBe(true);
  expect((await fetch(`${two.url}/healthz`)).status).toBe(200);
  await one.stop(); // A second stop is harmless.
});

test('T2-AC1: a program that has already died is still cleaned up', async ({ scratch }) => {
  const app = await start({ binary: program(scratch, 'app', answering(join(scratch, 'note.json'))) });
  process.kill(app.pid, 'SIGKILL');
  await app.stop();
  expect(alive(app.pid)).toBe(false);
  expect(existsSync(app.folder)).toBe(false);
});

test("T2-AC1: nothing set in the person's shell reaches the program, not even a setting the app has yet to get", async ({ scratch }) => {
  const shell = {
    DB_PATH: join(scratch, 'real.db'),
    BACKUP_LOCAL_DIR: join(scratch, 'backups'),
    SMTP_HOST: 'mail.real.invalid',
    SMTP_FROM: 'real@real.invalid',
    DIGEST_TO: 'owner@real.invalid',
    A_SETTING_NOBODY_WROTE_YET: 'value.real.invalid',
  };
  const before = { ...process.env };
  const note = join(scratch, 'note.json');
  try {
    Object.assign(process.env, shell);
    await start({ binary: program(scratch, 'app', answering(note)) });
  } finally {
    for (const name of Object.keys(shell)) {
      if (before[name] === undefined) delete process.env[name];
      else process.env[name] = before[name];
    }
  }
  const values = Object.values(read(note).env);
  expect(values.filter((v) => v.includes('real.invalid') || v.startsWith(scratch))).toEqual([]);
});

test('T2-AC1: a port another copy of the app answers on is left alone, and another one is taken', async ({ scratch }) => {
  const other = await otherCopy();
  try {
    const free = await otherCopy();
    await free.stop();
    const ports = [other.port, free.port];
    const note = join(scratch, 'note.json');
    const app = await start({
      binary: program(scratch, 'app', answering(note)),
      pickPort: async () => {
        // On macOS a program can listen beside a copy that has all addresses, so being refused there is not enough.
        expect(existsSync(note), 'it was started on the port of the other copy').toBe(false);
        return ports.shift()!;
      },
    });
    expect(app.url).toBe(`http://127.0.0.1:${free.port}`);
    expect(other.requests, 'what the tests asked the other copy').toEqual([]);
    expect(await (await fetch(`http://127.0.0.1:${other.port}/`)).text(), 'the other copy still answers').toBe('ok');
  } finally {
    await other.stop();
  }
});

test('T2-AC1: when every port it tries is taken, it gives up and says so', async ({ scratch }) => {
  const other = await otherCopy();
  try {
    const note = join(scratch, 'note.json');
    const starting = start({
      binary: program(scratch, 'app', answering(note)),
      pickPort: async () => other.port,
    });
    await expect(starting).rejects.toThrow(new RegExp(`\\b${other.port}\\b`));
    expect(existsSync(note), 'it was started on the port of the other copy').toBe(false);
    expect(other.requests).toEqual([]);
  } finally {
    await other.stop();
  }
});

test('T2-AC1: when something took its port in between, the program is started anew on another', async ({ scratch }) => {
  const [one, two] = await Promise.all([otherCopy(), otherCopy()]);
  await Promise.all([one.stop(), two.stop()]);
  const note = join(scratch, 'note.json');
  let first: ReturnType<typeof read> | undefined;
  const app = await start({
    binary: program(scratch, 'app', answering(note, `port === ${one.port}`)),
    pickPort: async () => {
      if (!existsSync(note)) return one.port;
      first = read(note);
      return two.port;
    },
  });
  expect(first?.env.LISTEN_ADDR, 'where it was started first').toBe(`127.0.0.1:${one.port}`);
  expect(existsSync(first!.folder), 'the folder of the first start is still there').toBe(false);
  const second = read(note);
  expect(app.url).toBe(`http://127.0.0.1:${two.port}`);
  expect(second.env.LISTEN_ADDR).toBe(`127.0.0.1:${two.port}`);
  expect(second.env.BASE_URL).toBe(app.url);
  expect(second.folder).toBe(app.folder);
  expect(second.found, 'what was in its folder when it started again').toEqual([]);
  expect(await (await fetch(`${app.url}/healthz`)).text()).toBe('ok');
});

test("T2-AC1: when every port was taken in between, it gives up after five, with the program's own words", async ({ scratch }) => {
  const free = await otherCopy();
  await free.stop();
  let picked = 0;
  const starting = start({
    binary: program(scratch, 'app', answering(join(scratch, 'note.json'), 'true')),
    pickPort: async () => (picked++, free.port),
  });
  await expect(starting).rejects.toThrow(/address already in use/);
  expect(picked).toBe(5);
});

test("T2-AC1: a program that stops while starting is an error at once and is not started again, with the program's own words", async ({ scratch }) => {
  const note = join(scratch, 'folder');
  const binary = program(scratch, 'app', `#!/bin/sh\nprintf '%s\\n' "$DB_PATH" >> '${note}'\necho 'the data file is from a newer version' >&2\nexit 3\n`);
  // The test ends long before this deadline, so an error here did not wait for it.
  await expect(start({ binary, deadlineMs: 600_000 })).rejects.toThrow(/the data file is from a newer version/);
  const starts = readFileSync(note, 'utf8').trim().split('\n');
  expect(starts, 'the starts').toHaveLength(1);
  expect(existsSync(join(starts[0], '..')), 'its folder is still there').toBe(false);
});

test('T2-AC1: a program that never answers is stopped at the deadline, and the error says what was waited for', async ({ scratch }) => {
  const note = join(scratch, 'note');
  const binary = program(scratch, 'app', `#!/bin/sh\necho "$$ $DB_PATH" > '${note}'\necho 'still reading' >&2\nexec /bin/sleep 600\n`);
  const starting = start({ binary, deadlineMs: 1_500 });
  await expect(starting).rejects.toThrow(/healthz[^]*still reading|still reading[^]*healthz/);
  const [pid, dataFile] = readFileSync(note, 'utf8').trim().split(' ');
  expect(alive(Number(pid))).toBe(false);
  expect(existsSync(join(dataFile, '..'))).toBe(false);
});

test.describe('the other copy these tests start', () => {
  test('T2-AC1: nobody else can listen on its port while it runs, on this computer alone or on every address', async () => {
    const other = await otherCopy();
    const somebody = [createServer(), createServer()];
    try {
      await expect(listen(somebody[0], other.port, '127.0.0.1')).rejects.toThrow(/EADDRINUSE/);
      await expect(listen(somebody[1], other.port)).rejects.toThrow(/EADDRINUSE/);
      expect(await (await fetch(`http://127.0.0.1:${other.port}/`)).text()).toBe('ok');
      expect(other.requests).toEqual(['GET /']);
    } finally {
      for (const server of somebody) server.close();
      await other.stop();
    }
  });

  test('T2-AC1: it leaves a port somebody has on this computer alone, and takes another', async () => {
    const somebody = createServer((socket) => socket.destroy());
    const taken = await listen(somebody, 0, '127.0.0.1');
    let picked = 0;
    const other = await otherCopy(async () => (picked++ === 0 ? taken : freePort()));
    try {
      expect(picked, 'the ports it asked for').toBeGreaterThan(1);
      expect(other.port).not.toBe(taken);
      expect(await (await fetch(`http://127.0.0.1:${other.port}/`)).text()).toBe('ok');
    } finally {
      somebody.close();
      await other.stop();
    }
  });

  test('T2-AC1: when every port is taken it gives up after five, and names them', async () => {
    const somebody = createServer((socket) => socket.destroy());
    const taken = await listen(somebody, 0, '127.0.0.1');
    let picked = 0;
    try {
      await expect(otherCopy(async () => (picked++, taken))).rejects.toThrow(new RegExp(`\\b${taken}\\b`));
      expect(picked).toBe(5);
    } finally {
      somebody.close();
    }
  });
});
