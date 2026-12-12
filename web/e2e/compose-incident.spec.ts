import { test, expect } from '@playwright/test';
import { templatePhotos, type IncidentLink, type Readers } from '../src/lib/composeIncident';
import type { Issue, StoredEvent } from '../src/lib/api';

// What a template takes at the date of the incident (figure 7), outside the browser: the readers, the words and the hour are given.
const AT = 10_000_000;
const say = (k: string, v: Record<string, string | number> = {}): string => (k === 'event.broker_restarted' ? 'Broker redémarré' : k === 'event.topic_config_changed' ? 'Configuration de topic modifiée' : k === 'compose.tpl.subject.dossier' ? `Dossier ${v.cluster} du ${v.date}` : k);
const hour = (ms: number) => `h${ms}`;
const issue = (id: string, subject: string, severity: Issue['severity'], total = 1): Issue => ({ id, kind: 'group_stuck', severity, subject, focus: {}, counts: {}, total, items: [{ name: subject, value: 5 }], since: 1 }) as unknown as Issue;
const ev = (type: string, ts_lo: number, subject: string): StoredEvent => ({ id: ts_lo, ts_lo, ts_hi: ts_lo, type, severity: 'info', subject, details: {} }) as StoredEvent;
const issues = [issue('a', 'orders-sink', 'warn'), issue('b', 'billing-sink', 'severe')];
const events = [ev('topic_config_changed', AT - 600, 'orders'), ev('broker_restarted', AT - 1200, 'b-3'), ev('broker_restarted', AT + 5, 'b-4')];
const tools = { photo: (i: Issue, cluster: string, at: number) => ({ kind: 'issue', clusters: [cluster], object: i.subject ?? '', at, title: `T ${i.subject}` }), title: (i: Issue) => `T ${i.subject}` };
const ok: Readers = { issues: async () => ({ items: issues, at: AT }), events: async () => events, ...tools };
const link = (o: Partial<IncidentLink>): IncidentLink => ({ template: 'incident', cluster: 'banc', object: '', at: AT, ...o });

test.describe('the photos of an incident template', () => {
  test('the incident takes the problem of the object and the changes of configuration, never the other events', async () => {
    const r = await templatePhotos(link({ object: 'orders-sink' }), ok, hour, 'd', say);
    expect(r.photos.map((p) => p.kind)).toEqual(['issue', 'config']);
    expect(r.photos[0].object).toBe('orders-sink');
    expect(r.photos[1].lines).toEqual([`h${AT - 600} Configuration de topic modifiée orders`]);
    expect(r.subject).not.toBe('');
    expect(r.missed).toEqual([]);
  });

  test('without an object it takes the worst problem; the dossier takes the problems, the hour of events and the changes', async () => {
    expect((await templatePhotos(link({}), ok, hour, 'd', say)).photos[0].object).toBe('billing-sink');
    const d = await templatePhotos(link({ template: 'dossier' }), ok, hour, '30/11', say);
    expect(d.photos.map((p) => p.kind)).toEqual(['issue', 'issue', 'events', 'config']);
    expect(d.photos[2].lines).toEqual([`h${AT - 1200} Broker redémarré b-3`, `h${AT - 600} Configuration de topic modifiée orders`]);
    expect(d.subject).toBe('Dossier banc du 30/11');
  });

  test('a reading that fails leaves its photos out, names itself, and the other reading still comes', async () => {
    const down = (): Promise<never> => Promise.reject(new Error('unreachable'));
    const noIssues = await templatePhotos(link({ template: 'dossier' }), { ...ok, issues: down }, hour, 'd', say);
    expect(noIssues.missed).toEqual(['issues']);
    expect(noIssues.photos.map((p) => p.kind)).toEqual(['events', 'config']);
    const none = await templatePhotos(link({}), { issues: down, events: down }, hour, 'd', say);
    expect(none.photos).toEqual([]);
    expect(none.missed).toEqual(['issues', 'events']);
  });

  test('the free mail takes nothing and reads nothing; an event type the screen does not know shows its type, not a key', async () => {
    let read = 0;
    const spy: Readers = { ...tools, issues: async () => (read++, { items: issues, at: AT }), events: async () => (read++, [ev('odd_thing', AT - 1, 'x'), ev('topic_config_changed', AT - 2, 'y')]) };
    expect(await templatePhotos(link({ template: 'free' }), spy, hour, 'd', say)).toEqual({ photos: [], subject: '', missed: [] });
    expect(read).toBe(0);
    const d = await templatePhotos(link({ template: 'dossier' }), spy, hour, 'd', say);
    expect(d.photos.find((p) => p.kind === 'events')?.lines?.[1]).toBe(`h${AT - 1} odd_thing x`);
  });

  test('the dates are those of the screen Events (ts_hi), the latest are kept and the rest said, the changes of configuration are asked by type (review 3.6)', async () => {
    const mk = (type: string, hi: number, subject: string): StoredEvent => ({ ...ev(type, 0, subject), ts_lo: 0, ts_hi: hi }) as StoredEvent;
    const many = Array.from({ length: 25 }, (_, n) => mk('broker_restarted', AT - 3000 + n, `b-${n}`));
    const asked: string[] = [];
    const rd: Readers = { ...ok, events: async () => many, configs: async () => (asked.push('configs'), [mk('topic_config_changed', AT - 50, 'old-but-asked')]) };
    const d = await templatePhotos(link({ template: 'dossier' }), rd, hour, 'd', say);
    const evs = d.photos.find((p) => p.kind === 'events')?.lines ?? [];
    expect(evs).toHaveLength(20);
    expect(evs[0]).toBe('compose.tpl.olderLeft');
    expect(evs[1]).toBe(`h${AT - 3000 + 6} Broker redémarré b-6`); // dated by ts_hi, never by ts_lo = 0
    expect(evs[19]).toBe(`h${AT - 3000 + 24} Broker redémarré b-24`);
    expect(d.photos.find((p) => p.kind === 'config')?.lines).toEqual([`h${AT - 50} Configuration de topic modifiée old-but-asked`]);
    expect(asked).toEqual(['configs']);
  });

  test('the photos are dated by the reading of the problems, not by the click (review 3.7)', async () => {
    const r = await templatePhotos(link({}), { ...ok, issues: async () => ({ items: issues, at: AT - 1_000_000 }) }, hour, 'd', say);
    expect(r.photos[0].at).toBe(AT - 1_000_000);
  });

  test('a link to an alert takes its object, its facts and its date of opening; one that cannot be read takes nothing (review 3.2)', async () => {
    const OPENED = AT - 5_000_000;
    const seen: number[] = [];
    const episode = async (_c: string, id: number) =>
      id === 7 ? { object: 'orders-sink', at: OPENED, title: 'Retard · orders-sink', photo: { kind: 'alert', clusters: ['banc'], object: '', at: OPENED, title: 'Retard · orders-sink', lines: ['5 messages'] } } : null;
    const rd: Readers = { ...ok, episode, events: async (_c, from, to) => (seen.push(from, to), events) };
    const r = await templatePhotos(link({ episode: 7, object: '' }), rd, hour, 'd', say);
    expect(r.photos[0]).toMatchObject({ kind: 'alert', at: OPENED });
    expect(r.photos.some((p) => p.kind === 'issue')).toBe(false); // not the worst problem of the cluster
    expect(r.subject).toBe('Retard · orders-sink');
    expect(seen[1]).toBe(OPENED); // the hour of events ends at the opening, not at the click
    const none = await templatePhotos(link({ episode: 9 }), rd, hour, 'd', say);
    expect(none).toEqual({ photos: [], subject: '', missed: ['episode'] });
  });
});
