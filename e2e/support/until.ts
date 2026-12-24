/**
 * Asks at once and then again and again until `look` gives a value. It says what it waited for when it never does: a
 * function for `what` can say what was seen last.
 */
export async function until<T>(what: string | (() => string), look: () => T | undefined | Promise<T | undefined>, deadlineMs: number): Promise<T> {
  const end = Date.now() + deadlineMs;
  for (;;) {
    const seen = await look();
    if (seen !== undefined) return seen;
    if (Date.now() > end) throw new Error(`waited ${deadlineMs} ms for ${typeof what === 'string' ? what : what()}`);
    await new Promise((next) => setTimeout(next, 25));
  }
}
