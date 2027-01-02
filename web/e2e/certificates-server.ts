import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { execFileSync, type ChildProcess } from 'node:child_process';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { buildBinary, spawnServer, waitUp } from './directory-server';
import { portBase } from './ports';

// A second server of the specs, local mode, with one simulated cluster of certificates (`sim: certificates`): the accounts of the parc of the
// suite keep their names. The account `admin` is a super administrator, `reader` reads only.
export const certificatesPort = portBase + 59;
export const certificatesURL = `http://127.0.0.1:${certificatesPort}`;
/** The server of the specs that try a certificate: its own port, so that it may run beside the one of the drawing. */
export const certificatesTryPort = portBase + 60;
export const certificatesTryURL = `http://127.0.0.1:${certificatesTryPort}`;

export interface CertificatesServer {
  url: string;
  stop: () => Promise<void>;
}

export async function startCertificatesServer(port = certificatesPort): Promise<CertificatesServer> {
  const url = `http://127.0.0.1:${port}`;
  const work = mkdtempSync(path.join(tmpdir(), 'koncierge-e2e-certificates.'));
  const secrets = path.join(work, 'secrets');
  mkdirSync(secrets);
  const bin = buildBinary(work);
  const config = path.join(work, 'koncierge.yaml');
  writeFileSync(
    config,
    `server:
  listen: 127.0.0.1:${port}
  data_dir: ${work}/data
  secrets_dir: ${secrets}
auth:
  mode: local
  super_admins: [admin]
clusters:
  - id: certs
    name: Certificates
    sim: certificates
    actions: {enabled: true, security: true}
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
    execFileSync(bin, ['user', 'add', 'reader', '-role', 'reader', '-config', config], { env, stdio: 'ignore' });
    child = spawnServer(bin, config);
    if (!(await waitUp(url))) throw new Error('the server of certificates did not start');
  } catch (e) {
    await stop();
    throw e;
  }
  return { url, stop };
}
