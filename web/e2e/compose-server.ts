import { execFileSync, type ChildProcess } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { startMailReceiver, type MailReceiver } from './compose-smtp';
import { buildBinary, spawnServer, waitUp } from './directory-server';
import { composePort, smtpPort } from './ports';

// A second server of the specs, local mode, for the composed message: its relay of mail is the receiver of compose-smtp.ts (on 127.0.0.1, so
// that nothing leaves the machine), its two simulated clusters `banc` and `atelier` are owned in part by two teams that have a mail address,
// and it holds its own database: the drafts and the journal of the sends that a spec writes reach no other spec. The accounts are those of
// the suite: `admin` (super administrator, operator everywhere), `lecteur` (reader everywhere) and `alice` (operator of `banc` only, reader
// of `atelier`: she lacks one of two clusters). All sign in with KONCIERGE_BOOTSTRAP_PASSWORD, as on the main server.
export const composeURL = `http://127.0.0.1:${composePort}`;
/** The addresses of the teams and of the alerts (the domain `example.test` is reserved: nothing answers there). */
export const MAIL = {
  from: 'koncierge@example.test',
  alerts: ['oncall@example.test'],
  payments: ['paiement-run@example.test', 'c.durand@example.test'],
  sales: ['stock@example.test'],
};

export interface ComposeServer {
  url: string;
  /** The receiver the server sends through: the mails it took, the refusals and the cut line a spec asks for. */
  smtp: MailReceiver;
  /** Stops the server and starts it again on the same database (a `sending` is read again at the start). */
  restart: () => Promise<void>;
  stop: () => Promise<void>;
}

export async function startComposeServer(): Promise<ComposeServer> {
  const work = mkdtempSync(path.join(tmpdir(), 'koncierge-e2e-cmp.'));
  const secrets = path.join(work, 'secrets');
  mkdirSync(secrets);
  const bin = buildBinary(work);
  const config = path.join(work, 'koncierge.yaml');
  writeFileSync(
    config,
    `server:
  listen: 127.0.0.1:${composePort}
  data_dir: ${work}/data
  secrets_dir: ${secrets}
  # The links of the mails: the address of this server, nothing else.
auth:
  mode: local
  super_admins: [admin]
alerts:
  notify:
    public_url: http://127.0.0.1:${composePort}
  mail:
    addr: 127.0.0.1:${smtpPort}
    from: ${MAIL.from}
    to: [${MAIL.alerts.join(', ')}]
teams:
  - name: payments
    topics: ['^payments$', '^orders$']
    groups: ['^payments-', '^billing']
    mail: {to: [${MAIL.payments.join(', ')}]}
  - name: sales
    topics: ['^clickstream$']
    groups: ['^analytics', '^clickstream']
    mail: {to: [${MAIL.sales.join(', ')}]}
clusters:
  - {id: banc, name: Banc, sim: small}
  - {id: atelier, name: Atelier, sim: small}
`,
  );
  const smtp = await startMailReceiver();
  const env = { ...process.env, PATH: `${process.env.PATH}:/usr/local/go/bin`, KONCIERGE_PASSWORD: process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '' };
  // All accounts at once: an existing account turns the bootstrap off.
  const user = (name: string, ...args: string[]) => execFileSync(bin, ['user', 'add', name, '-role', ...args, '-config', config], { env, stdio: 'ignore' });
  let child: ChildProcess | undefined;
  const down = () =>
    new Promise<void>((resolve) => {
      if (!child || child.exitCode !== null || child.signalCode !== null) return resolve();
      child.once('exit', () => resolve());
      child.kill('SIGTERM');
    });
  const stop = async () => {
    await down();
    await smtp.stop();
    rmSync(work, { recursive: true, force: true });
  };
  try {
    user('admin', 'operator');
    user('lecteur', 'reader');
    user('alice', 'none', '-cluster', 'banc=operator,atelier=reader');
    child = spawnServer(bin, config);
    if (!(await waitUp(composeURL))) throw new Error('the server of the composed message did not start');
  } catch (e) {
    await stop();
    throw e;
  }
  return {
    url: composeURL,
    smtp,
    restart: async () => {
      await down();
      child = spawnServer(bin, config);
      if (!(await waitUp(composeURL))) throw new Error('the server of the composed message did not start again');
    },
    stop,
  };
}
