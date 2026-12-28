import net from 'node:net';
import { smtpPort } from './ports';

// A real SMTP receiver for the specs of the composed message: the server of the specs (compose-server.ts) sends through it as through the
// relay of the alerts. It listens on 127.0.0.1 only and keeps every mail it takes, with its envelope, so that a spec reads what a recipient
// would have received. It can be told to refuse an address (the relay refuses a RCPT: nothing goes), or to cut the line after the end of
// the data without a word (the answer is lost: the send is then unknown). No STARTTLS, no authentication: nothing a closed network relay needs.

export interface ReceivedMail {
  /** The envelope: MAIL FROM, then each RCPT TO, bare addresses. */
  from: string;
  to: string[];
  /** What the DATA carried, dot-unstuffed, lines ending in CRLF. */
  data: string;
}

export interface MailReceiver {
  port: number;
  /** The mails a person sent, in order. */
  received: ReceivedMail[];
  /** Those of the alerts, which leave when their time comes and go through the same relay: never counted with the others. */
  alerts: ReceivedMail[];
  /** The relay answers this code to RCPT for this address (550 by default); the connection goes on, the data never starts. */
  refuse: (address: string, code?: number) => void;
  /** The line is cut after the final point, with no answer, for the next mails. */
  cutAfterData: (on: boolean) => void;
  /** Forgets the mails taken and the refusals. */
  reset: () => void;
  stop: () => Promise<void>;
}

const bare = (s: string): string => (/<([^>]*)>/.exec(s)?.[1] ?? s.split(':').slice(1).join(':').trim()).trim();

export async function startMailReceiver(port: number = smtpPort): Promise<MailReceiver> {
  const received: ReceivedMail[] = [];
  const alerts: ReceivedMail[] = [];
  // « Subject: [warn] atelier: exposed_broker (legacy-events) »: what an alert writes, and nobody.
  const ofAlert = (data: string[]) => data.some((d) => /^Subject: \[[a-z]+\] \S+: [a-z]+_[a-z_]+/.test(d));
  const refused = new Map<string, number>();
  let cut = false;
  const sockets = new Set<net.Socket>();

  const server = net.createServer((sock) => {
    sockets.add(sock);
    sock.on('close', () => sockets.delete(sock));
    sock.on('error', () => {});
    const say = (s: string) => sock.write(`${s}\r\n`);
    let buf = '';
    let from = '';
    let to: string[] = [];
    let data: string[] | null = null;
    const line = (l: string) => {
      if (data) {
        if (l === '.') {
          (ofAlert(data) ? alerts : received).push({ from, to, data: data.map((d) => `${d}\r\n`).join('') });
          data = null;
          if (cut) return sock.destroy();
          return say('250 2.0.0 ok queued');
        }
        data.push(l.startsWith('..') ? l.slice(1) : l);
        return;
      }
      const verb = l.slice(0, 4).toUpperCase();
      switch (verb) {
        case 'EHLO':
        case 'HELO':
          return say('250 compose-e2e');
        case 'MAIL':
          from = bare(l);
          to = [];
          return say('250 ok');
        case 'RCPT': {
          const a = bare(l);
          const code = refused.get(a.toLowerCase());
          if (code) return say(`${code} 5.1.1 <${a}>: recipient refused`);
          to.push(a);
          return say('250 ok');
        }
        case 'DATA':
          if (to.length === 0) return say('503 no recipient');
          data = [];
          return say('354 go ahead');
        case 'RSET':
          from = '';
          to = [];
          return say('250 ok');
        case 'NOOP':
          return say('250 ok');
        case 'QUIT':
          say('221 bye');
          return sock.end();
        default:
          return say('502 not implemented');
      }
    };
    sock.setEncoding('utf8');
    say('220 compose-e2e ESMTP');
    sock.on('data', (chunk: string) => {
      buf += chunk;
      let i: number;
      while ((i = buf.indexOf('\r\n')) >= 0) {
        const l = buf.slice(0, i);
        buf = buf.slice(i + 2);
        line(l);
      }
    });
  });
  await new Promise<void>((resolve, reject) => {
    server.once('error', reject);
    server.listen(port, '127.0.0.1', resolve);
  });

  return {
    port,
    received,
    alerts,
    refuse: (address, code = 550) => void refused.set(address.toLowerCase(), code),
    cutAfterData: (on) => void (cut = on),
    reset: () => {
      received.length = 0;
      alerts.length = 0;
      refused.clear();
      cut = false;
    },
    stop: () =>
      new Promise<void>((resolve) => {
        sockets.forEach((s) => s.destroy());
        server.close(() => resolve());
      }),
  };
}
