// A mail server on this computer that takes the call and never says a word, so an email to it stays on its way.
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
