import { test, expect } from '@playwright/test';
import { coinciding, coincidesLine, incidentText, type Clock } from '../src/lib/photoText';
import type { ChronicleBefore, ChronicleItem } from '../src/lib/api/chronicle';

// The text of an incident to copy (figure 8), outside the browser and outside any clock: the hour is written by the one given.
const clock: Clock = { hour: (ms) => `h${ms}`, stamp: (ms) => `d${ms}`, zone: () => 'UTC+1' };
// The words: the keys written as they are, with their figures, and the event labels of the screen for two events.
const LABELS: Record<string, string> = { 'event.broker_restarted': 'Broker redémarré', 'photoText.severity.severe': 'À TRAITER', 'photoText.severity.info': 'INFO', 'photoText.next': 'Où regarder ensuite :', 'photoText.rel.leads': 'meneur' };
const say = (key: string, v: Record<string, string | number> = {}): string => {
  if (key === 'photoText.coincides') return `Coïncide avec : ${v.what} à ${v.hour}${v.rel}.`;
  if (key === 'photoText.coincidesSince') return `Coïncide avec : ${v.what}, en cours depuis ${v.from}${v.rel}.`;
  if (key === 'photoText.coincidesBetween') return `Coïncide avec : ${v.what}, entre ${v.from} et ${v.to}${v.rel}.`;
  if (key === 'photoText.reading') return `Relevé du ${v.when} (${v.zone})`;
  return LABELS[key] ?? key;
};
const item = (o: Partial<ChronicleItem> & { ts: number }): ChronicleItem => ({ source: 'event', type: 'broker_restarted', object: { kind: 'broker', name: 'b-3' }, ...o });
const before = (o: Partial<ChronicleBefore>): ChronicleBefore => ({ at: 1000, back: 7200000, self: [], near: [], ...o });
const base = { severity: 'severe', cluster: 'kafka-prod-par1', title: 'billing-sink bloqué depuis 2 h 14', facts: ['1 partition n’avance plus.', ''], checks: ['Le croisement du consumer group et du topic.', 'Les membres.'], at: 5 };

test.describe('the text of an incident', () => {
  test('says what, what coincides, where to look next and the date of the reading, in this order', () => {
    const b = before({ near: [item({ ts: 700, relation: 'leads' })] });
    const lines = incidentText({ ...base, before: b }, clock, say).split('\n');
    expect(lines[0]).toBe('[À TRAITER] kafka-prod-par1 : billing-sink bloqué depuis 2 h 14');
    expect(lines[1]).toBe('1 partition n’avance plus.');
    expect(lines[2]).toBe('Coïncide avec : Broker redémarré b-3 à h700 (meneur).');
    expect(lines.slice(3)).toEqual(['Où regarder ensuite :', '1. Le croisement du consumer group et du topic.', '2. Les membres.', 'Relevé du d5 (UTC+1)']);
  });

  test('a reading of the chronicle that failed or found nothing leaves the line out, the rest stays', () => {
    for (const b of [undefined, null, before({}), before({ self: [item({ ts: 1, source: 'gap' }), item({ ts: 2, source: 'episode' })] })]) {
      const text = incidentText({ ...base, before: b }, clock, say);
      expect(text).not.toContain('Coïncide');
      expect(text).toContain('Où regarder ensuite');
    }
  });

  test('a reading of « Où regarder ensuite » that failed says it, as the chronicle does; read, it says what it found', () => {
    const failed = incidentText({ ...base, checks: [], checksFailed: true }, clock, say).split('\n');
    expect(failed).toContain('photoText.checksFailed');
    expect(failed).not.toContain('Où regarder ensuite :');
    expect(incidentText({ ...base, checks: [], checksFailed: false }, clock, say)).not.toContain('photoText.checksFailed');
    expect(incidentText({ ...base, checksFailed: true }, clock, say)).not.toContain('photoText.checksFailed');
  });

  test('takes the closest element on the object before any next to it, and never an ACL cover', () => {
    const b = before({
      self: [item({ ts: 100, type: 'topic_config_changed', object: { kind: 'topic', name: 'a' } }), item({ ts: 300, type: 'acl_added', covers: 'all' }), item({ ts: 200, type: 'topic_config_changed', object: { kind: 'topic', name: 'b' } })],
      near: [item({ ts: 900 })],
    });
    expect(coinciding(b)?.object.name).toBe('b');
    expect(coincidesLine(before({ near: [item({ ts: 900, type: 'nothing_known', relation: 'unknown' })] }), clock, say)).toBe('Coïncide avec : photoText.source.event b-3 à h900.');
  });

  test('tells no cause, whatever the element', () => {
    const text = incidentText({ ...base, before: before({ self: [item({ ts: 9 })] }), facts: ['x'] }, clock, say);
    expect(text).not.toMatch(/cause|à cause|because|donc/i);
  });

  test('without checks it has no « Où regarder ensuite »; an unknown severity reads as info', () => {
    const text = incidentText({ ...base, severity: 'weird', checks: [] }, clock, say);
    expect(text).not.toContain('Où regarder');
    expect(text.startsWith('[INFO]')).toBe(true);
  });

  test('an element that goes on is dated by its start, not by the end of the window, and is said as an interval (review 3.5)', () => {
    // An operation open for 3 h (`ts` is the end of the window, the incident's own hour) must not beat a restart 2 min before.
    const open = item({ source: 'operation', type: 'reassignment', ts: 5000, ts_lo: 1000, ongoing: true, object: { kind: 'topic', name: 'orders' } });
    const restart = item({ ts: 4880 });
    expect(coinciding(before({ near: [open, restart] }))?.object.name).toBe('b-3');
    expect(coincidesLine(before({ near: [open] }), clock, say)).toBe('Coïncide avec : photoText.source.operation orders, en cours depuis h1000.');
    const span = item({ ts: 900, ts_lo: 600 });
    expect(coincidesLine(before({ near: [span] }), clock, say)).toBe('Coïncide avec : Broker redémarré b-3, entre h600 et h900.');
  });
});
