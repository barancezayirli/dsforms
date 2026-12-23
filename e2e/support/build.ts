// Builds the program once for a run, and what fills a folder of the hosted service, into a new folder of its own, and
// removes it after.
import { execFileSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

export default function build(): () => void {
  const folder = mkdtempSync(join(tmpdir(), 'formward-e2e-build-'));
  const remove = () => rmSync(folder, { recursive: true, force: true });
  const binary = join(folder, 'app');
  const hostedFolder = join(folder, 'hostedfolder');
  try {
    for (const [to, from] of [[binary, '.'], [hostedFolder, './e2e/support/hostedfolder']]) {
      execFileSync('go', ['build', '-o', to, from], { cwd: new URL('../..', import.meta.url), stdio: 'pipe' });
    }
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
