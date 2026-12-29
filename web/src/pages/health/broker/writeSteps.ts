// The detail of a place of the path of a write, in the column on the right of the Health of a broker: the lines of the step chosen. Pure: the words
// are given, no Svelte, no DOM. A figure that is not known is left out, never 0.
import type { WriteAdvice, WriteBroker, WriteStep, Writes } from '../../../lib/api/writes';
import { bytes, pct, written } from '../../../lib/format';
import { when } from '../../../lib/groupSay';
import { duration, lotsRate, type WriteWords } from '../../../lib/writes/said';
import { pathOf } from './writePath';

/** The six places of the path, in the order of the drawing. */
export const PLACES = ['producers', 'network', 'queue', 'leader', 'copies', 'response'] as const;
export type Place = (typeof PLACES)[number];

const STEPS: readonly WriteStep[] = ['queue', 'leader', 'copies', 'response'];
const known = (v: number | null | undefined): v is number => typeof v === 'number' && Number.isFinite(v) && v >= 0;

/** The place shown when none was chosen: the step in cause, else the longest one that is measured. */
export function defaultPlace(b: WriteBroker): Place {
  if (b.step) return b.step;
  const longest = STEPS.filter((s) => known(b.steps?.[s])).sort((x, y) => b.steps![y]! - b.steps![x]!)[0];
  return longest ?? 'leader';
}

export interface StepRow {
  id: string;
  label: string;
  value: string;
  tone?: 'warn';
}
export interface StepDetail {
  place: Place;
  title: string;
  rows: StepRow[];
  /** The disk is read on Resources: the leader says where. */
  resources: boolean;
}

export function stepDetail(place: Place, b: WriteBroker, w: Writes, words: WriteWords, now: number): StepDetail {
  const { t, tn } = words;
  const m = pathOf(b, w, null, now);
  const rows: StepRow[] = [];
  const row = (id: string, value: string | null, tone?: 'warn') => {
    if (value !== null) rows.push({ id, label: t(`wr.detail.${id}`), value, ...(tone ? { tone } : {}) });
  };
  const share = (v: number | null) => (v === null ? null : pct(v * 100));
  const count = (v: number | null) => (v === null ? null : written(v, 0));
  const threads = (n: number | null) => (n === null ? null : count(n));
  switch (place) {
    case 'copies': {
      const c = m.copies;
      if (c.acks !== false) {
        if (c.waited !== null) {
          row('waits', t('wr.detail.broker', { id: c.waited }), c.amber ? 'warn' : undefined);
          if (known(b.since) && b.state === 'slow') row('since', when(b.since / 1000, now / 1000));
          row('home', c.leader === null ? duration((w.brokers ?? []).find((x) => x.id === c.waited)?.steps?.leader) : duration(c.leader), c.leader === null || !c.amber ? undefined : 'warn');
          if (c.others !== null) row('others', c.others < 1 ? t('wr.path.under') : duration(c.others));
          const f = (b.followers ?? []).find((x) => x.broker === c.waited);
          if (f && known(b.led) && b.led > 0) row('partitions', t('wr.detail.ofLed', { n: f.partitions, total: b.led }));
        }
      }
      row('producers', c.acks === null ? null : t(c.acks ? 'wr.detail.acksAll' : 'wr.detail.acksOne'));
      break;
    }
    case 'queue':
      row('queued', m.queue.size === null ? null : written(m.queue.size, 0), m.queue.size !== null && m.queue.size > m.queue.max * 0.1 ? 'warn' : undefined);
      row('places', written(m.queue.max, 0));
      row('threads', threads(m.queue.threads));
      row('busy', share(m.queue.busy), m.queue.busy !== null && m.queue.busy > 0.8 ? 'warn' : undefined);
      row('cpu', share(m.cpu), m.cpu !== null && m.cpu >= 0.9 ? 'warn' : undefined);
      break;
    case 'leader':
      row('home', duration(m.steps.leader), m.fault === 'leader' ? 'warn' : undefined);
      row('cpu', share(m.cpu), m.cpu !== null && m.cpu >= 0.9 ? 'warn' : undefined);
      row('led', count(known(b.led) ? b.led : null));
      break;
    case 'response':
    case 'network':
      row('threads', threads(m.network.threads));
      row('busy', share(m.network.busy), m.network.busy !== null && m.network.busy > 0.8 ? 'warn' : undefined);
      // Where the response waits for the processor: the step shows it, not the place of the network.
      if (place === 'response') row('cpu', share(m.cpu), m.cpu !== null && m.cpu >= 0.9 ? 'warn' : undefined);
      break;
    case 'producers': {
      const p = m.producers;
      row('oneLot', p.messages === null ? null : t('wr.detail.oneLotValue', { messages: tn('wr.path.messages', p.messages, { n: written(p.messages, 1, p.messages % 1 ? 1 : 0) }), size: p.bytes === null ? '–' : bytes(p.bytes) }));
      row('lots', p.lots === null ? null : tn('wr.path.lotsPerSecond', p.lots, { n: lotsRate(p.lots) }));
      row('throttled', p.throttle === null ? null : p.throttle > 0 ? duration(p.throttle) : t('wr.detail.none'), p.quota ? 'warn' : undefined);
      break;
    }
  }
  return { place, title: t(`wr.detail.title.${place}`), rows, resources: place === 'leader' };
}

/** The advice of a broker: its own, else, when it is the cause that the others wait for, the one they carry about it. */
export function adviceOf(w: Writes, b: WriteBroker): WriteAdvice | undefined {
  if (b.advice) return b.advice;
  if (w.cause?.broker !== b.id) return undefined;
  return (w.brokers ?? []).find((x) => x.advice?.broker === b.id && (x.advice.code === 'follower' || x.advice.code === 'relieve'))?.advice;
}
