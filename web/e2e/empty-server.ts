import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { execFileSync, type ChildProcess } from 'node:child_process';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { buildBinary, spawnServer, waitUp } from './directory-server';
import { emptyPort } from './ports';

// A second server of the specs, local mode, with no cluster at all: the home shows the two doors of the assistant "Add a cluster". The
// account `admin` is a super administrator. An add writes the section `clusters` in the database of the server, which then restarts itself
// (syscall.Exec: the same process, so that `stop` still reaches it) and comes back with the cluster.
export const emptyURL = `http://127.0.0.1:${emptyPort}`;

export interface EmptyServer {
  url: string;
  stop: () => Promise<void>;
}

export async function startEmptyServer(): Promise<EmptyServer> {
  const work = mkdtempSync(path.join(tmpdir(), 'koncierge-e2e-empty.'));
  const secrets = path.join(work, 'secrets');
  mkdirSync(secrets);
  const bin = buildBinary(work);
  const config = path.join(work, 'koncierge.yaml');
  writeFileSync(
    config,
    `server:
  listen: 127.0.0.1:${emptyPort}
  data_dir: ${work}/data
  secrets_dir: ${secrets}
auth:
  mode: local
  super_admins: [admin]
`,
  );
  const env = { ...process.env, PATH: `${process.env.PATH}:/usr/local/go/bin`, KONCIERGE_PASSWORD: process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '' };
  let child: ChildProcess | undefined;
  const stop = async () => {
    if (child && child.exitCode === null && child.signalCode === null) {
      await new Promise<void>((resolve) => {
        child!.once('exit', () => resolve());
        child!.kill('SIGTERM');
      });
    }
    rmSync(work, { recursive: true, force: true });
  };
  try {
    execFileSync(bin, ['user', 'add', 'admin', '-role', 'operator', '-config', config], { env, stdio: 'ignore' });
    child = spawnServer(bin, config);
    if (!(await waitUp(emptyURL))) throw new Error('the server with no cluster did not start');
  } catch (e) {
    await stop();
    throw e;
  }
  return { url: emptyURL, stop };
}
