import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { buildBinary, spawnServer, waitUp } from './directory-server';
import { idpPort, oidcPort } from './ports';

// A second server of the specs, in oidc mode, in front of the fake identity provider of the recette (recette/oidc-faux), both started
// and stopped by login-oidc-real.spec.ts. The roles come from the groups of the provider: kafka-ops gives the operator role and
// kafka-readers the reader one; bob.durand has no authorized group. The cluster is simulated, never a real one.
export const oidcURL = `http://127.0.0.1:${oidcPort}`;
export const idpURL = `http://127.0.0.1:${idpPort}`;
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');

export interface OidcServers {
  stop: () => void;
}

async function idpUp(tries = 100): Promise<boolean> {
  for (let i = 0; i < tries; i++) {
    try {
      if ((await fetch(`${idpURL}/.well-known/openid-configuration`)).ok) return true;
    } catch {
      /* not listening yet */
    }
    await new Promise((r) => setTimeout(r, 200));
  }
  return false;
}

export async function startOidcServers(): Promise<OidcServers> {
  const work = mkdtempSync(path.join(tmpdir(), 'koncierge-e2e-oidc.'));
  const secrets = path.join(work, 'secrets');
  mkdirSync(secrets);
  writeFileSync(path.join(secrets, 'oidc-client.pw'), 'client-secret\n', { mode: 0o600 });
  const bin = buildBinary(work);
  const idpBin = path.join(work, 'oidc-faux');
  const env = { ...process.env, PATH: `${process.env.PATH}:/usr/local/go/bin`, GOFLAGS: '-buildvcs=false', CGO_ENABLED: '0' };
  execFileSync('go', ['build', '-trimpath', '-o', idpBin, './recette/oidc-faux'], { cwd: root, env, stdio: 'inherit' });
  writeFileSync(
    path.join(work, 'koncierge.yaml'),
    `server:
  listen: 127.0.0.1:${oidcPort}
  data_dir: ${work}/data
  secrets_dir: ${secrets}
auth:
  mode: oidc
  oidc:
    issuer: ${idpURL}
    client_id: koncierge
    client_secret_file: ${secrets}/oidc-client.pw
    redirect_url: ${oidcURL}/api/v1/login/oidc/callback
    operator_groups: [kafka-ops]
    reader_groups: [kafka-readers]
clusters:
  - {id: banc, name: Banc, sim: small}
`,
  );
  const idp: ChildProcess = spawn(idpBin, ['-listen', `127.0.0.1:${idpPort}`], { stdio: 'ignore' });
  const server = spawnServer(bin, path.join(work, 'koncierge.yaml'));
  const stop = () => {
    server.kill('SIGTERM');
    idp.kill('SIGTERM');
    rmSync(work, { recursive: true, force: true });
  };
  if ((await idpUp()) && (await waitUp(oidcURL))) return { stop };
  stop();
  throw new Error('the server in oidc mode or the fake provider did not start');
}
