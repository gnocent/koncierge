// The verdict, the figures and the advice of the screen of the channels: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { AlertList } from '../src/lib/api/alerts.ts';
import type { MessagesOutgoing, OutgoingChannel } from '../src/lib/api/compose.ts';
import type { TeamOwnership } from '../src/lib/api/flow.ts';

registerHooks({
  resolve: (specifier, context, next) => {
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { read } = await import('../src/pages/alerts/channels/read.ts');
const { every, figures, minutes, pill, stateShort, receivedWords, stateWords, todo, verdict } = await import('../src/pages/alerts/channels/top.ts');
const { fr, en } = await import('../src/lib/i18n/alertChannels.ts');
const alerts = await import('../src/lib/i18n/alerts.ts');

const words = (catalogue: Record<string, string>) => {
  const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
  const tn = (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n });
  return { t, tn, hour: (ms: number) => `${new Date(ms).getHours()}:00`, day: (ms: number) => `${new Date(ms).getDate()}/12` } as never;
};
const FR = words({ ...alerts.fr, ...fr }), EN = words({ ...alerts.en, ...en });

const at = new Date(2026, 11, 24, 12).getTime();
const setting = (channel: string, team?: string, kind: 'mail' | 'webhook' = 'mail') => ({ channel, kind, team, destination: 'x', min_severity: 'info' as const, reminder_ms: 0, type: 'generic' as const, max_per_hour: 0, header_names: null });
const sends = (id: string, more: Partial<OutgoingChannel> = {}): OutgoingChannel => ({ id, kind: 'mail', sent: 3, last: at, held: 0, state: 'ok', days: [], ...more });
const failing = { since: at - 3_600_000, reason: 'smtp', tries: 6, max: 30, next: at };
const screen = (channels: OutgoingChannel[], more: Partial<MessagesOutgoing> = {}, o: { teams?: TeamOwnership[]; out?: null; items?: unknown[] } = {}) => {
  const list = { items: o.items ?? [], channel_settings: channels.map((c) => setting(c.id, c.id.startsWith('team:') ? c.id.split(':')[1] : undefined)), public_url: '', min_duration_ms: 120_000, delay: { hold_ms: 120_000, watch_ms: 30_000, send_ms: 5_000 } } as unknown as AlertList;
  return read({ list, out: o.out === null ? null : { channels, mails: [], reserved: false, scope: { clusters: 3, all: true }, counted_since: 0, ...more }, teams: o.teams ?? [], at });
};
const head = (f: ReturnType<typeof screen>, w = FR) => {
  const v = verdict(f, w);
  return [v.niveau, v.nom, v.texte];
};
const bad = () => sends('team:Paiement:mail', { sent: 0, failing, undelivered: { waiting: 4, given_up: 2 }, alerts: { severe: 0, warn: 0, info: 6 } });

test('one case per verdict', () => {
  assert.deepEqual(head(screen([])), ['warn', 'Personne n’est prévenu', 'aucun canal n’est déclaré']);
  assert.deepEqual(head(screen([sends('mail')], { scope: { clusters: 0, all: false } })).slice(0, 2), ['note', 'Réglages seuls']);
  assert.deepEqual(head(screen([sends('mail')], {}, { out: null })).slice(0, 2), ['mute', 'Envois non lus']);
  const relay = { reason: 'smtp', since: at - 3_600_000, channels: ['mail'] };
  assert.deepEqual(head(screen([sends('mail')], { relay })), ['warn', 'Le relais ne répond plus', 'le relais de courrier a refusé depuis 11:00']);
  assert.equal(head(screen([sends('mail', { failing })], { relay }))[0], 'bad');
  assert.deepEqual(head(screen([bad(), sends('mail')])).slice(0, 2), ['bad', 'Paiement n’est pas prévenu']);
  assert.deepEqual(head(screen([bad(), sends('mail', { failing })])).slice(0, 2), ['bad', '2 canaux en panne']);
  assert.deepEqual(head(screen([sends('mail', { refused: 1 })])), ['warn', '1 courrier refusé', 'Destinataires des alertes']);
  assert.equal(head(screen([sends('mail', { refused: 1 }), sends('webhook', { unsure: 1 })]))[1], '2 canaux à regarder');
  assert.equal(head(screen([sends('mail', { sent: 0 })]))[1], 'Rien n’est encore parti');
  assert.deepEqual(head(screen([sends('mail'), sends('webhook', { sent: 0 })])), ['ok', 'Tout part', '1 canal n’a rien eu à envoyer']);
});

test('a part of the fleet is said in the verdict, in the pill and on a common channel', () => {
  const f = screen([sends('mail'), sends('team:A:mail')], { scope: { clusters: 2, all: false } });
  assert.equal(head(f)[1], 'Tout part, sur vos 2 clusters');
  assert.deepEqual(pill(f, FR), { level: 'ok', words: 'Tout part, sur vos 2 clusters' });
  assert.deepEqual(f.channels.map((c) => stateWords(c, f, FR).more), [['sur vos 2 clusters'], []]);
});

test('a channel down: what waits and what is given up apart, the figures, the pill', () => {
  const f = screen([bad(), sends('mail')], { total: { sent: 9, waiting: 0, failed: 0, unsure: 0, alerts_waiting: 4 } }, { teams: [{ name: 'Catalogue' }] as never });
  assert.deepEqual(stateWords(f.channels[0], f, FR), { head: 'n’est pas prévenu', more: ['4 attendent', '2 abandonnées', 'essai 6 sur 30, prochain à 12:00'] });
  assert.deepEqual(pill(f, FR), { level: 'bad', words: '1 canal en panne' });
  assert.deepEqual(figures(f, FR).map((i) => [i.id, i.valeur, i.libelle]), [
    ['late', '4 alertes', 'attendent un nouvel essai, 2 abandonnées à part'],
    ['up', '1 sur 2', 'canaux en service'],
    ['sent', '9 messages', 'partis en 7 jours'],
    ['bare', '1 équipe', 'n’a aucun canal'],
    ['lag', '2 min 35', 'au pire avant d’être prévenu'],
  ]);
  assert.equal(minutes(120_000), '2 min');
});

test('sends not read: a dash, never 0', () => {
  const f = screen([sends('mail')], {}, { out: null });
  assert.deepEqual(figures(f, FR).map((i) => [i.id, i.valeur]), [['up', '–'], ['sent', '–'], ['lag', '2 min 35']]);
  assert.equal(todo(f, FR), null);
});

test('the advice', () => {
  const f = screen([bad(), sends('mail')]);
  assert.deepEqual(todo(f, FR), { text: 'Corriger l’adresse de Paiement : le relais la refuse. 4 alertes attendent. En attendant, elles n’arrivent qu’aux destinataires des alertes.', name: 'Paiement', link: { to: 'team', team: 'Paiement' } });
  // No common channel in service hears them: nothing says that they arrive somewhere.
  assert.doesNotMatch(todo(screen([bad(), sends('mail', { failing })]), FR)?.text ?? '', /destinataires des alertes n|qu’aux/);
  assert.equal(todo(screen([]), FR)?.link?.to, 'now');
  assert.equal(todo(screen([sends('mail', { refused: 1 })]), FR)?.link?.to, 'mails');
  assert.equal(todo(screen([sends('mail')], {}, { teams: [{ name: 'B' }] as never }), FR)?.text, 'Donner un canal à B.');
  assert.equal(todo(screen([sends('mail')]), FR)?.text, 'Rien. Chaque canal est en service.');
});

test('in English, and every counted name in both forms', () => {
  assert.equal(head(screen([bad(), sends('mail')]), EN)[1], 'Paiement is not told');
  for (const catalogue of [fr, en])
    for (const key of Object.keys(catalogue)) if (/\.(one|other)$/.test(key)) assert.ok(key.replace(/one$|other$/, (m) => (m === 'one' ? 'other' : 'one')) in catalogue, key);
});

test('a state is one word where all is well or down; a reminder is said short', () => {
  const [down, up] = [screen([sends('mail', { failing })]), screen([sends('mail')])];
  assert.equal(stateShort(down.channels[0], down, FR), 'en panne');
  assert.equal(stateShort(up.channels[0], up, FR), 'en service');
  assert.deepEqual([0, 900_000, 3_600_000].map((ms) => every(ms, FR)), ['aucun', '15 min', '1 h']);
});

test('a message given up is said apart: amber once the channel sent again, red otherwise, and added to the alerts given up', () => {
  const only = { since: at - 2 * 86_400_000, reason: 'refused', max: 30, message: { cluster: 'c1', kind: 'approval' as const, title: 'Delete the topic' } };
  const back = screen([sends('mail', { state: 'given_up', failing: only, lost: 1, sent: 3, last: at - 3_600_000 })]);
  assert.equal(back.channels[0].kind, 'restarted');
  assert.deepEqual(stateWords(back.channels[0], back, FR).head, '1 message abandonné');
  assert.equal(stateWords(back.channels[0], back, EN).head, '1 message given up');
  assert.ok(!stateWords(back.channels[0], back, FR).head.includes('0'));
  // Who receives says the last send, not the same words twice; a channel down says that it is.
  assert.match(receivedWords(back.channels[0], back, FR).text, /^le dernier à \d/);
  assert.equal(receivedWords(back.channels[0], back, FR).warn, false);
  const never = screen([sends('team:A:mail', { state: 'given_up', failing: only, lost: 2, sent: 0, last: undefined })]);
  assert.equal(never.channels[0].tone, 'bad');
  assert.deepEqual(stateWords(never.channels[0], never, FR).more, ['2 messages abandonnés']);
  assert.match(todo(never, FR)?.text ?? '', /2 messages sont abandonnés\./);
  assert.deepEqual(figures(never, FR).find((i) => i.id === 'late')?.valeur, '2 messages');
  const both = screen([sends('mail', { state: 'given_up', failing: only, lost: 1, undelivered: { waiting: 0, given_up: 2 }, sent: 3, last: at - 3_600_000 })]);
  assert.deepEqual(stateWords(both.channels[0], both, FR).head, '2 abandonnées');
  assert.ok(stateWords(both.channels[0], both, FR).more.includes('1 message abandonné'));
});
