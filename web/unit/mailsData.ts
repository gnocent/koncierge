// What the unit tests of the mails share: a reading made by hand, and the French words.
import { fr } from '../src/lib/i18n/mailsBoard.ts';
import type { MessagesOutgoing, OutgoingAlert, OutgoingChannel, OutgoingMail, OutgoingMessage } from '../src/lib/api/compose.ts';
import type { Words } from '../src/pages/mails/top.ts';

const cat = fr as Record<string, string>;
const fill = (s: string, v: Record<string, string | number> = {}) => s.replace(/\{(\w+)\}/g, (_, k) => String(v[k]));
export const words: Words = {
  t: (k, v) => fill(cat[k], v),
  tn: (k, n, v) => fill(cat[`${k}.${n <= 1 ? 'one' : 'other'}`], { n, ...v }),
  num: String,
  when: (ms) => `j${ms}`,
};

export const channel = (id: string, o: Partial<OutgoingChannel> = {}): OutgoingChannel => ({ id, kind: 'mail', sent: 0, waiting: 0, held: 0, state: 'ok', days: [], ...o });
export const alert = (id: number, o: Partial<OutgoingAlert> = {}): OutgoingAlert => ({ id, cluster: 'c1', title: `alert ${id}`, severity: 'severe', channel: 'mail', first: 10, last: 20, sent: 1, ...o });
export const lostMessage = (n: number, o: Partial<OutgoingMessage> = {}): OutgoingMessage => ({ cluster: 'c1', kind: 'approval', title: `request ${n}`, channel: 'mail', at: 40 + n, error: 'refused', tries: 1, ...o });
export const mail = (id: number, o: Partial<OutgoingMail> = {}): OutgoingMail => ({
  id, author: 'a', state: 'sent', at: 30, subject: `mail ${id}`, pieces: [], channels: ['mail'], recipients: [], clusters: [], about: [], audit: 0, draft: 0, ...o,
});
export const outgoing = (o: Partial<MessagesOutgoing> = {}): MessagesOutgoing => ({ channels: [], alerts: [], mails: [], reserved: false, total: { sent: 0, waiting: 0, failed: 0, unsure: 0 }, ...o });
