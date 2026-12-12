import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { directoryPort } from './ports';

// A second server of the specs, in directory mode (auth.mode: ldap), whose directory does not answer (nothing listens at its address):
// the account `admin` signs in with KONCIERGE_BOOTSTRAP_PASSWORD, which is the rescue account, and is named in auth.super_admins. It is
// what the settings of the directory and the banner of the rescue account are seen on: the answers are the ones of the real server, and
// the directory it tries is down. No directory server is available to the specs, so a test that succeeds is not made here.
export const directoryURL = `http://127.0.0.1:${directoryPort}`;
/** The address of the directory of the server: nothing listens there. */
export const DOWN = 'ldaps://127.0.0.1:1';
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');

export interface DirectoryServer {
  /** The folder of the secrets of the server. */
  secrets: string;
  stop: () => void;
}

/** Builds the binary into a folder of its own: the server of the specs builds its own, and two runs never share a file. */
export function buildBinary(work: string): string {
  const bin = path.join(work, 'koncierge');
  const env = { ...process.env, PATH: `${process.env.PATH}:/usr/local/go/bin`, GOFLAGS: '-buildvcs=false', CGO_ENABLED: '0' };
  execFileSync('go', ['build', '-trimpath', '-o', bin, './cmd/koncierge'], { cwd: root, env, stdio: 'inherit' });
  return bin;
}

/** Starts `serve` on a configuration file. The environment is the one of the run: it holds the bootstrap password. */
export function spawnServer(bin: string, configPath: string, flags: string[] = []): ChildProcess {
  const env = { ...process.env, PATH: `${process.env.PATH}:/usr/local/go/bin` };
  return spawn(bin, ['serve', '-config', configPath, ...flags], { env, stdio: 'ignore' });
}

/** Waits for /healthz of a server; false when it never answers. */
export async function waitUp(url: string, tries = 100): Promise<boolean> {
  for (let i = 0; i < tries; i++) {
    try {
      if ((await fetch(`${url}/healthz`)).ok) return true;
    } catch {
      /* not listening yet */
    }
    await new Promise((r) => setTimeout(r, 200));
  }
  return false;
}

export async function startDirectoryServer(): Promise<DirectoryServer> {
  const work = mkdtempSync(path.join(tmpdir(), 'koncierge-e2e-dir.'));
  const secrets = path.join(work, 'secrets');
  mkdirSync(secrets);
  writeFileSync(path.join(secrets, 'ldap-bind.pw'), 'service-secret\n', { mode: 0o600 });
  const bin = buildBinary(work);
  writeFileSync(
    path.join(work, 'koncierge.yaml'),
    `server:
  listen: 127.0.0.1:${directoryPort}
  data_dir: ${work}/data
  secrets_dir: ${secrets}
auth:
  mode: ldap
  super_admins: [admin]
  ldap:
    url: ${DOWN}
    bind_dn: cn=koncierge,ou=services,dc=example,dc=org
    bind_password_file: ${secrets}/ldap-bind.pw
    user_base_dn: ou=people,dc=example,dc=org
    user_filter: "(uid=%s)"
    group_base_dn: ou=groups,dc=example,dc=org
    operator_groups: ["cn=koncierge-operators,ou=groups,dc=example,dc=org"]
clusters:
  - {id: banc, name: Banc, sim: small}
`,
  );
  const child = spawnServer(bin, path.join(work, 'koncierge.yaml'));
  const stop = () => {
    child.kill('SIGTERM');
    rmSync(work, { recursive: true, force: true });
  };
  if (await waitUp(directoryURL)) return { secrets, stop };
  stop();
  throw new Error('the server in directory mode did not start');
}
