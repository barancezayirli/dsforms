// The program under test: started on a free port and a new empty folder, and stopped again.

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
}

/**
 * Starts the program and resolves once it answers. When it can't, nothing of it is left, and the error holds the
 * program's own words. Nothing from the person's shell reaches it.
 */
export async function startApp(_options: StartOptions): Promise<App> {
  throw new Error('todo: startApp');
}
