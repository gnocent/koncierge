import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import type { ChildProcess } from 'node:child_process';
import { buildBinary, spawnServer, waitUp } from './directory-server';
import { fallbackPort } from './ports';

// A second server of the specs, local mode, that the spec stops and starts again over its own database: what the start does with a
// version of the settings that it cannot apply (the fall back to the version before, the repair mode) is seen on the real server, after
// a real save of a version whose file of a secret is gone. `admin` signs in with KONCIERGE_BOOTSTRAP_PASSWORD and is a super administrator.
export const fallbackURL = `http://127.0.0.1:${fallbackPort}`;

export interface FallbackServer {
  /** The folder of the secrets of the server. */
  secrets: string;
  /** Its database (SQLite), which a spec may write to while the server is stopped (`beforeStart`). */
  database: string;
  /** Stops it and starts it again on the same database, after the spec changed what is on disk (a file of a secret). `bootstrapOnly`: the
   * configuration file is cut down to the keys that only it holds (the sections of the database are ignored once a version is saved, but the
   * file that carries a file of a secret that is gone would not start alone). `fromYaml`: with -settings-from-yaml, the file is the whole
   * configuration and the database is not read. `keepClusters`: with one of the two, the file also keeps the section `clusters`, which the
   * database does not hold since it writes a secret inline (see below): the cluster is there while the masking, which the database owns, is not loaded. */
  restart: (options?: { bootstrapOnly?: boolean; fromYaml?: boolean; keepClusters?: boolean; beforeStart?: () => void }) => Promise<void>;
  stop: () => void;
}

export async function startFallbackServer(): Promise<FallbackServer> {
  const work = mkdtempSync(path.join(tmpdir(), 'koncierge-e2e-fb.'));
  const secrets = path.join(work, 'secrets');
  mkdirSync(secrets);
  writeFileSync(path.join(secrets, 'hash.key'), '0123456789abcdef0123456789abcdef\n', { mode: 0o600 });
  const bin = buildBinary(work);
  const config = path.join(work, 'koncierge.yaml');
  const bootstrap = `server:
  listen: 127.0.0.1:${fallbackPort}
  data_dir: ${work}/data
  secrets_dir: ${secrets}
auth:
  mode: local
  super_admins: [admin]
`;
  // The cluster writes a password inline (a value of the specs, the simulated cluster never uses it): the migration of the first start then keeps
  // the section `clusters` in the file, the masking goes to the database. So when the database is not read (-settings-from-yaml, or no version
  // that holds), the cluster is still there: what the screens of the messages say when the masking that the database owns is not loaded can be seen.
  const clusters = `clusters:
  - {id: banc, name: Banc, sim: small, actions: {enabled: true, produce: true}, sasl: {mechanism: PLAIN, username: e2e, password: e2e-inline-not-a-secret}}
`;
  writeFileSync(
    config,
    `${bootstrap}masking:
  hash_key_file: ${secrets}/hash.key
  rules:
    - {name: pii-key, topics: ['masked.*'], fields: [key], method: last-4, category: PII}
${clusters}`,
  );
  let child: ChildProcess = spawnServer(bin, config);
  const down = () =>
    new Promise<void>((resolve) => {
      if (child.exitCode !== null || child.signalCode !== null) return resolve();
      child.once('exit', () => resolve());
      child.kill('SIGTERM');
    });
  const stop = () => {
    child.kill('SIGTERM');
    rmSync(work, { recursive: true, force: true });
  };
  if (!(await waitUp(fallbackURL))) {
    stop();
    throw new Error('the server of the fall back did not start');
  }
  return {
    secrets,
    database: path.join(work, 'data', 'meta.db'),
    restart: async ({ bootstrapOnly = false, fromYaml = false, keepClusters = false, beforeStart } = {}) => {
      await down();
      beforeStart?.();
      if (bootstrapOnly || fromYaml) writeFileSync(config, keepClusters ? `${bootstrap}${clusters}` : bootstrap);
      child = spawnServer(bin, config, fromYaml ? ['-settings-from-yaml'] : []);
      if (!(await waitUp(fallbackURL))) throw new Error('the server of the fall back did not start again');
    },
    stop,
  };
}
