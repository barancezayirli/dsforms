// Mail servers on this computer: one that takes the call and never says a word, so an email to it stays on its way, and
// one that keeps what it is sent, for a test to open.
import { createServer, type Socket } from 'node:net';
import { listen } from './app.ts';

export interface SilentMail {
  readonly host: string;
  readonly port: number;
  stop(): Promise<void>;
}

export async function silentMail(): Promise<SilentMail> {
  const host = '127.0.0.1';
  const calls = new Set<Socket>();
  const server = createServer((call) => {
    calls.add(call);
    call.on('error', () => {}); // The program hangs up when it is stopped.
    call.on('close', () => calls.delete(call));
    call.resume();
  });
  const port = await listen(server, 0, host);
  return {
    host,
    port,
    stop: () => new Promise((done) => {
      server.close(() => done());
      for (const call of calls) call.destroy();
    }),
  };
}

export interface KeptMail extends SilentMail {
  /** Waits for the nth email to somebody, counted from 1, and gives its plain text. */
  letter(to: string, n?: number): Promise<{ subject: string; text: string }>;
}

/** The plain text of an email as it was sent: its first part of that kind, decoded. */
function plainText(raw: string): string {
  const boundary = /boundary="?([^"\r\n;]+)"?/i.exec(raw)?.[1];
  const parts = boundary ? raw.split(`--${boundary}`) : [raw];
  const part = parts.find((p) => /content-type:\s*text\/plain/i.test(p));
  if (!part) throw new Error(`an email without plain text: ${raw.slice(0, 300)}`);
  const at = part.search(/\r?\n\r?\n/);
  const [head, body] = [part.slice(0, at), part.slice(at).trim()];
  if (/transfer-encoding:\s*base64/i.test(head)) return Buffer.from(body, 'base64').toString('utf8');
  if (!/transfer-encoding:\s*quoted-printable/i.test(head)) return body;
  const bytes = body.replace(/=\r?\n/g, '').replace(/=([0-9A-F]{2})/gi, (_, hex: string) => String.fromCharCode(parseInt(hex, 16)));
  return Buffer.from(bytes, 'latin1').toString('utf8');
}

/**
 * A mail server that keeps what it is given, takes nothing for anybody at refused.example, and never answers for anybody at
 * silent.example, so that an email to them stays on its way.
 */
export async function keptMail(): Promise<KeptMail> {
  const host = '127.0.0.1';
  const calls = new Set<Socket>();
  const got: { to: string; subject: string; text: string }[] = [];
  const server = createServer((call) => {
    calls.add(call);
    call.on('error', () => {}); // The program hangs up when it is stopped.
    call.on('close', () => calls.delete(call));
    call.setEncoding('latin1');
    let [rest, to, reading] = ['', '', false];
    const say = (line: string) => call.write(`${line}\r\n`);
    say('220 here');
    call.on('data', (some: string) => {
      rest += some;
      for (;;) {
        const end = rest.indexOf(reading ? '\r\n.\r\n' : '\r\n');
        if (end < 0) return;
        const said = rest.slice(0, end);
        rest = rest.slice(end + (reading ? 5 : 2));
        if (reading) {
          reading = false;
          const raw = said.replace(/^\.\./gm, '.');
          got.push({ to, subject: /^subject:\s*(.*)$/im.exec(raw)?.[1]?.trim() ?? '', text: plainText(raw) });
          say('250 taken');
        } else if (/^DATA/i.test(said)) {
          reading = true;
          say('354 go on');
        } else if (/^QUIT/i.test(said)) {
          say('221 bye');
          call.end();
        } else if (/^RCPT TO:\s*<[^>]*@refused\.example>/i.test(said)) {
          say('550 nobody here');
        } else if (/^RCPT TO:\s*<[^>]*@silent\.example>/i.test(said)) {
          return;
        } else {
          to = /^RCPT TO:\s*<([^>]*)>/i.exec(said)?.[1] ?? to;
          say('250 yes');
        }
      }
    });
  });
  const port = await listen(server, 0, host);
  return {
    host,
    port,
    letter: async (to, n = 1) => {
      const until = Date.now() + 15_000;
      for (;;) {
        const theirs = got.filter((one) => one.to === to);
        if (theirs[n - 1]) return theirs[n - 1]!;
        if (Date.now() > until) throw new Error(`waited 15 s for email ${n} to ${to}, and there are: ${got.map((one) => `"${one.subject}" to ${one.to}`).join(', ') || 'none'}`);
        await new Promise((again) => setTimeout(again, 50));
      }
    },
    stop: () => new Promise((done) => {
      server.close(() => done());
      for (const call of calls) call.destroy();
    }),
  };
}
