// What a cold reading found wrong in the screen of the channels: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { AlertList } from '../src/lib/api/alerts.ts';
import type { MessagesOutgoing, OutgoingChannel } from '../src/lib/api/compose.ts';

// The reader of the screen runs outside the browser: its runes hand back their value, and what it calls is given here.
const stubs: Record<string, string> = {
  svelte: 'export const untrack = (f) => f();',
  '../../../lib/api': 'export const api = {}; export const composeApi = { messagesOutgoing: (...a) => globalThis.outgoing(...a) };',
  '../../../lib/poll.svelte': 'export class Poll { status = "idle"; message = ""; reset() { this.status = "idle"; } reload() {} stop() {} start(load) { globalThis.load = load; } }',
};
registerHooks({
  resolve: (specifier, context, next) => {
    if (context.parentURL?.endsWith('data.svelte.ts') && specifier in stubs) return { url: `data:text/javascript,${encodeURIComponent(stubs[specifier])}`, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
(globalThis as Record<string, unknown>).$state = (v: unknown) => v;
const { read } = await import('../src/pages/alerts/channels/read.ts');
const { capNote, figures, pill, rungSaid, todo, verdict } = await import('../src/pages/alerts/channels/top.ts');
const { setChannel } = await import('../src/pages/alerts/channels/write.ts');
const { ChannelsData } = await import('../src/pages/alerts/channels/data.svelte.ts');
const { fr } = await import('../src/lib/i18n/alertChannels.ts');
const alerts = await import('../src/lib/i18n/alerts.ts');

const catalogue: Record<string, string> = { ...alerts.fr, ...fr };
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const tn = (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n });
const FR = { t, tn, hour: (ms: number) => `${new Date(ms).getHours()}:00`, day: (ms: number) => `${new Date(ms).getDate()}/12` } as never;

const at = new Date(2026, 11, 24, 12).getTime();
const setting = (channel: string, more = {}) => ({ channel, kind: channel.endsWith('webhook') ? 'webhook' : 'mail', team: channel.startsWith('team:') ? channel.split(':')[1] : undefined, destination: 'x', min_severity: 'info' as const, reminder_ms: 0, type: 'generic' as const, max_per_hour: 0, header_names: null, ...more });
const sends = (id: string, more: Partial<OutgoingChannel> = {}): OutgoingChannel => ({ id, kind: 'mail', sent: 3, last: at, held: 0, state: 'ok', days: [], ...more });
const failing = { since: at - 3_600_000, reason: 'smtp', tries: 6, max: 30, next: at };
const screen = (channels: OutgoingChannel[], more: Partial<MessagesOutgoing> = {}, o: { list?: Partial<AlertList>; settings?: object; stale?: number } = {}) => {
  const list = { items: [], channel_settings: channels.map((c) => setting(c.id, o.settings)), public_url: '', min_duration_ms: 120_000, delay: { hold_ms: 600_000, watch_ms: 30_000, send_ms: 5_000, rule: 'disks' }, ...o.list } as unknown as AlertList;
  return read({ list, out: { channels, mails: [], reserved: false, scope: { clusters: 3, all: true }, counted_since: 0, ...more }, teams: list.teams ?? [], at, stale: o.stale });
};

test('a write changes what was clicked alone, whatever the list on screen holds', async () => {
  const saved: unknown[] = [];
  const entry = { channel: 'mail', min_severity: 'severe', reminder: '4h' };
  const api = {
    section: async () => ({ section: {} as never, text: '', base_version: 1, value: { notify: { channels: [entry] } } }),
    save: async (_: string, body: { value: unknown }) => (saved.push(body.value), {} as never),
  };
  // The list on screen still says info and no reminder.
  await setChannel(api as never, setting('mail') as never, { reminder: '1h' });
  assert.deepEqual(saved, [{ notify: { channels: [{ ...entry, reminder: '1h' }] } }]);
});

test('a red channel keeps the screen red and comes before a relay that does not explain it', () => {
  const relay = { reason: 'smtp', since: at, channels: ['mail'] };
  const f = screen([sends('webhook', { failing: { ...failing, reason: 'timeout' } }), sends('mail')], { relay });
  assert.deepEqual([verdict(f, FR).niveau, verdict(f, FR).nom], ['bad', 'Le webhook des alertes n’est pas prévenu']);
  assert.deepEqual(pill(f, FR), { level: 'bad', words: '1 canal en panne' });
  assert.match(todo(f, FR)!.text, /webhook/);
});

test('rungs not read are not zero, and nothing is elsewhere when nothing rang', () => {
  const rung = { severe: { n: 0, here: 0 }, warn: { n: 2, here: 0 }, info: { n: 3, here: 1 } };
  const none = screen([sends('mail')], { rung, scope: { clusters: 0, all: false } });
  assert.deepEqual(rungSaid(none, 'warn', FR), { count: null, label: 'pas lu', where: '' });
  const f = screen([sends('mail')], { rung });
  assert.deepEqual(['severe', 'warn', 'info'].map((g) => rungSaid(f, g as never, FR).where), ['', 'ailleurs', '1 de ce cluster']);
});

test('the alerts that wait are those the server counts, each once', () => {
  const down = (id: string) => sends(id, { failing, undelivered: { waiting: 4, given_up: 0 } });
  const f = screen([down('mail'), down('webhook')], { total: { sent: 0, waiting: 8, failed: 0, unsure: 0, alerts_waiting: 5 } });
  assert.equal(figures(f, FR)[0].valeur, '5 alertes');
});

test('the common channel named is the one that heard, and it did send', () => {
  const down = sends('team:Paiement:mail', { sent: 0, failing, alerts: { severe: 0, warn: 0, info: 1 } });
  const said = (common: OutgoingChannel[]) => todo(screen([down, ...common]), FR)!.text;
  assert.match(said([sends('webhook')]), /que sur le webhook des alertes\.$/);
  assert.match(said([sends('mail'), sends('webhook')]), /aux destinataires des alertes et au webhook des alertes\.$/);
  assert.match(said([sends('mail', { sent: 0 })]), /attend\.$|refuse\.$/);
});

test('the worst delay names the rule that makes it, and a cap is said', () => {
  const f = screen([sends('mail')], {}, { settings: { max_per_hour: 5 } });
  assert.match(capNote(f, FR), /fin de l’heure/);
  assert.match(figures(f, FR).find((i) => i.id === 'lag')!.bulle!, /disks.*fin de l’heure/);
  assert.equal(capNote(screen([sends('mail')]), FR), '');
});

test('in service is what sent or answered a trial; the rest was never tried, and a trial is advised', () => {
  const idle = (id: string) => sends(id, { sent: 0, last: undefined });
  const f = screen([sends('mail'), idle('webhook'), idle('team:A:mail')]);
  const up = figures(f, FR).find((i) => i.id === 'up')!;
  assert.deepEqual([up.valeur, up.libelle], ['1 sur 3', 'en service, 2 jamais essayés']);
  assert.match(todo(f, FR)!.text, /^Envoyer un essai/);
});

test('the last title received is the one the server gives', () => {
  assert.equal(screen([sends('mail', { last_title: 'topic_offline orders' })]).channels[0].lastReceived, 'topic_offline orders');
});

test('sends not read again keep what was read, dated, with no green', () => {
  const f = screen([sends('mail')], {}, { stale: at - 3_600_000 });
  assert.equal(f.channels[0].tone, 'mute');
  assert.deepEqual([verdict(f, FR).niveau, verdict(f, FR).nom], ['mute', 'Pas relu depuis 11:00']);
  assert.equal(todo(f, FR), null);
});

test('the reader asks for no teams, keeps its date, and drops the answer of a cluster left', async () => {
  const g = globalThis as unknown as { outgoing: (...a: unknown[]) => Promise<unknown>; load: (s: AbortSignal) => Promise<void> };
  const data = new ChannelsData();
  g.outgoing = async () => ({ channels: [] });
  data.start('a');
  const left = new AbortController();
  const late = g.load;
  left.abort();
  await late(left.signal);
  assert.equal(data.out, null);
  await late(new AbortController().signal);
  assert.ok(data.out && data.readAt > 0);
});

test('the bare teams come with the list, their counts absent while not read', () => {
  const f = screen([sends('mail')], {}, { list: { teams: [{ name: 'B' }] } as never });
  assert.deepEqual(f.bare?.map((x) => x.name), ['B']);
});
