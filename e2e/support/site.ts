// A website of somebody's own, at an address that is not the program's: what stands on its pages is up to the test.
import { createServer, type IncomingMessage, type ServerResponse } from 'node:http';
import { listen } from './app.ts';

/** A page as it is sent, or what answers for one. */
export type SitePage = string | ((req: IncomingMessage, res: ServerResponse) => void);

export interface Site {
  /** http://localhost:<port>, with no slash at the end: another site than the program's, which is at 127.0.0.1. */
  readonly url: string;
  /** Its pages by their path. What is not there is an empty page. */
  readonly pages: Record<string, SitePage>;
  close(): void;
}

/** Opens a website with these pages. `policy` is the Content-Security-Policy of each. */
export async function openSite(pages: Record<string, SitePage>, policy?: string): Promise<Site> {
  const server = createServer((req, res) => {
    const page = pages[req.url!.split('?')[0]!] ?? '';
    if (typeof page === 'function') return page(req, res);
    res.setHeader('Content-Type', req.url!.endsWith('.css') ? 'text/css' : 'text/html; charset=utf-8');
    if (policy) res.setHeader('Content-Security-Policy', policy);
    res.end(req.url!.endsWith('.css') ? page : `<!DOCTYPE html><html lang="en"><title>shop</title><link rel="icon" href="data:,"><body>${page}</body></html>`);
  });
  const port = await listen(server, 0, '127.0.0.1');
  return {
    url: `http://localhost:${port}`,
    pages,
    close: () => {
      server.closeAllConnections();
      server.close();
    },
  };
}
