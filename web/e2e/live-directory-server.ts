import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { buildBinary, spawnServer, waitUp } from './directory-server';
import { liveDirectoryPort } from './ports';

// A second server of the specs, in directory mode, over a directory that ANSWERS: the test directory of the authentication tests
// (internal/auth/ldaptest, run as a program by e2e/ldapd). A test of a directory that succeeds, and the proof that the account tried is a
// super administrator, need one. `alice` (operator) is the super administrator named in auth.super_admins; `bob` (reader), `carol` (no
// group) and `dave` (viewer, outside the groups of the file) are not. The passwords are <name>-password.
export const liveURL = `http://127.0.0.1:${liveDirectoryPort}`;
export const PASSWORDS = { alice: 'alice-password', bob: 'bob-password', carol: 'carol-password', dave: 'dave-password' };
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');

export interface LiveDirectoryServer {
  /** The folder of the secrets of the server. */
  secrets: string;
  stop: () => void;
}

/** What a spec adds to the server: more sections of the configuration (given the folder of the secrets) and the files of the secrets they name. */
export interface LiveDirectoryExtras {
  yaml?: (secrets: string) => string;
  files?: Record<string, string>;
  /** The names in auth.super_admins (default: alice). */
  supers?: string[];
}

export async function startLiveDirectoryServer(extras: LiveDirectoryExtras = {}): Promise<LiveDirectoryServer> {
  const work = mkdtempSync(path.join(tmpdir(), 'koncierge-e2e-live.'));
  const secrets = path.join(work, 'secrets');
  mkdirSync(secrets);
  writeFileSync(path.join(secrets, 'ldap-bind.pw'), 'service-secret\n', { mode: 0o600 });
  for (const [name, content] of Object.entries(extras.files ?? {})) writeFileSync(path.join(secrets, name), content, { mode: 0o600 });
  const bin = buildBinary(work);
  const ldapd = path.join(work, 'ldapd');
  const env = { ...process.env, PATH: `${process.env.PATH}:/usr/local/go/bin`, GOFLAGS: '-buildvcs=false', CGO_ENABLED: '0' };
  execFileSync('go', ['build', '-trimpath', '-o', ldapd, './web/e2e/ldapd'], { cwd: root, env, stdio: 'inherit' });
  mkdirSync(path.join(work, 'ca'));
  const directory: ChildProcess = spawn(ldapd, [path.join(work, 'ca')], { stdio: ['ignore', 'pipe', 'inherit'] });
  const stop = () => {
    directory.kill('SIGTERM');
    server?.kill('SIGTERM');
    rmSync(work, { recursive: true, force: true });
  };
  let server: ChildProcess | undefined;
  const line = await new Promise<string>((resolve, reject) => {
    let buf = '';
    directory.stdout!.on('data', (d: Buffer) => {
      buf += d.toString();
      if (buf.includes('\n')) resolve(buf.split('\n')[0]);
    });
    directory.once('exit', () => reject(new Error('the test directory stopped')));
    setTimeout(() => reject(new Error('the test directory did not start')), 20_000);
  }).catch((e) => {
    stop();
    throw e;
  });
  const { url, ca_file: ca } = JSON.parse(line) as { url: string; ca_file: string };
  // The certificate authority is a file of a secret like the others: under the folder of the secrets.
  copyFileSync(ca, path.join(secrets, 'ca.crt'));
  const base = 'dc=example,dc=org';
  writeFileSync(
    path.join(work, 'koncierge.yaml'),
    `server:
  listen: 127.0.0.1:${liveDirectoryPort}
  data_dir: ${work}/data
  secrets_dir: ${secrets}
auth:
  mode: ldap
  super_admins: [${(extras.supers ?? ['alice']).join(', ')}]
  ldap:
    url: ${url}
    ca_file: ${secrets}/ca.crt
    bind_dn: cn=koncierge,ou=services,${base}
    bind_password_file: ${secrets}/ldap-bind.pw
    user_base_dn: ou=people,${base}
    user_filter: "(uid=%s)"
    user_attribute: uid
    group_base_dn: ou=groups,${base}
    group_member_attribute: member
    operator_groups: ["cn=kafka-operators,ou=groups,${base}"]
    reader_groups: ["cn=kafka-readers,ou=groups,${base}"]
clusters:
  - {id: banc, name: Banc, sim: small}
${extras.yaml?.(secrets) ?? ''}`,
  );
  server = spawnServer(bin, path.join(work, 'koncierge.yaml'));
  if (await waitUp(liveURL)) return { secrets, stop };
  stop();
  throw new Error('the server over the test directory did not start');
}
