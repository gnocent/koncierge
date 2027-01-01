// What the column on the right says of the thing chosen on the frieze, or of the cause when nothing is. Pure: the words are given; the
// links are those of the component.
import type { LanesRead } from '../../lib/api/chronicle';
import { gestureWords } from '../../lib/gestureWords.ts';
import { count, hour, list, span, when } from '../../lib/groupSay.ts';
import type { Picto } from '../../lib/pictos';
import { namedOf } from '../alerts/channels/top.ts';
import { alertName, operationName, type LaneWords } from './data.ts';

/** whole: a list of names, read in full under its label. */
export interface Row { label: string; value: string; bad?: boolean; whole?: boolean }
export type Said = { icon: Picto; title: string; rows: Row[] } & (
  | { of: 'cause'; broker?: number; at: number; from: number; to: number }
  | { of: 'alert' | 'operation' }
  | { of: 'gesture'; entry: string }
  | { of: 'note'; note: NonNullable<LanesRead['notes']>[number] }
);

/** `chosen` as the address names it. Null: nothing to tell; 'gone': what is chosen is not in the period. `now`: the date of the view. */
export function detailOf(a: LanesRead, chosen: string | undefined, now: number, words: LaneWords): Said | 'gone' | null {
  const { t, tn, tk } = words;
  const at = (ms: number) => when(ms / 1000, now / 1000);
  const row = (key: Parameters<LaneWords['t']>[0], value: string | undefined, bad?: boolean): Row[] => (value ? [{ label: t(key), value, ...(bad ? { bad } : {}) }] : []);

  if (!chosen || chosen === 'cause') {
    const m = a.moment;
    if (m?.at === undefined) return null;
    const brokers = m.brokers ?? [];
    const many = brokers.length > 1;
    const followed = m.alerts + (m.episodes?.length ?? 0);
    const first = a.alerts.find((x) => x.id === m.episodes?.[0]);
    const time = m.end === undefined ? at(m.at) : `${at(m.at)}, ${span((m.end - m.at) / 1000)}`;
    const how = m.how === 'clean' || m.how === 'abrupt' || m.how === 'unknown' ? tk(`events.restarted.how.${m.how}`, {}, m.how) : undefined;
    const groups = m.groups?.slice(0, 5) ?? [];
    const others = (m.groups_total ?? m.groups?.length ?? 0) - groups.length;
    const least = (n: number | undefined) => (n === undefined ? undefined : m.at_least ? t('evb.tall.atLeast', { what: count(n) }) : count(n));
    return {
      of: 'cause',
      broker: many ? undefined : brokers[0],
      at: m.at,
      from: m.from,
      to: m.to,
      icon: many && m.machine ? 'host' : brokers.length ? 'broker' : m.kind === 'alert' ? 'bell' : 'events',
      title: many && m.machine ? m.machine : brokers.length ? `broker ${list(brokers.map(String))}` : first ? alertName(first, tk) : t('evb.cause.partitions'),
      rows: [
        ...row('evb.detail.machine', many ? undefined : m.machine),
        ...row('evb.detail.brokers', many && m.machine ? list(brokers.map(String)) : undefined),
        ...row('evb.detail.rack', m.rack),
        ...row(m.kind === 'brokers' ? 'evb.detail.stopped' : m.kind === 'disk' ? 'evb.detail.lost' : m.end === undefined ? 'evb.detail.since' : 'evb.detail.when', time, true),
        ...row('evb.detail.dir', m.dir),
        ...row('evb.detail.how', how && (m.how_by === 'fetch' ? t('evb.detail.likely', { how }) : how)),
        ...row('evb.detail.partitions', least(m.partitions)),
        ...row('evb.detail.leaders', least(m.leaders || undefined)),
        ...row('evb.detail.groups', groups.join(', ') + (others > 0 ? ` ${tn('evb.tall.others', others)}` : '')).map((r) => ({ ...r, whole: true })),
        ...row('evb.detail.notified', m.channels && [...new Set(m.channels.map((c) => namedOf(c, { t })))].join(', ')),
        ...row('evb.detail.taken', m.taken === undefined ? undefined : `${m.taken_by ? `${m.taken_by}, ` : ''}${hour(m.taken / 1000)}`),
        ...row('evb.detail.still', m.still_open ? t('evb.detail.of', { n: count(m.still_open), total: count(followed) }) : undefined, true),
      ],
    };
  }

  const id = chosen.slice(chosen.indexOf(':') + 1);
  if (chosen.startsWith('alert:')) {
    const x = a.alerts.find((y) => String(y.id) === id);
    if (!x) return 'gone';
    const objects = x.objects?.length ? x.objects : [x.object.name];
    return {
      of: 'alert',
      icon: 'bell',
      title: alertName(x, tk),
      rows: [
        ...row(objects.length > 1 ? 'evb.detail.objects' : 'evb.detail.object', objects.join(', ')),
        ...row('evb.detail.opened', at(x.from)),
        ...row('evb.detail.closed', x.to ? at(x.to) : t('evb.detail.open'), !x.to),
        ...row('evb.detail.taken', x.taken === undefined ? undefined : at(x.taken)),
      ],
    };
  }
  if (chosen.startsWith('operation:')) {
    const o = a.operations.find((y) => y.id === id);
    if (!o) return 'gone';
    const title = operationName(o, words);
    return {
      of: 'operation',
      icon: 'events',
      title,
      rows: [
        ...row('evb.detail.brokers', o.brokers.join(', ')),
        ...row('evb.detail.start', at(o.from)),
        ...row('evb.detail.end', o.to ? at(o.to) : undefined),
        ...row('evb.detail.by', o.by),
      ],
    };
  }
  if (chosen.startsWith('gesture:')) {
    const g = a.gestures?.items.find((y) => String(y.id || y.change_id) === id);
    if (!g) return 'gone';
    return {
      of: 'gesture',
      entry: g.id ? String(g.id) : `c:${g.change_id}`,
      icon: 'gesture',
      title: gestureWords(g.action, tk, g),
      rows: [...row('evb.detail.by', g.actor), ...row('evb.detail.when', at(g.ts)), ...row('evb.detail.object', g.target)],
    };
  }
  const note = a.notes?.find((y) => String(y.id) === id);
  return note ? { of: 'note', note, icon: 'annotation', title: t('evb.detail.note'), rows: [] } : 'gone';
}
