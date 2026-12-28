// « Que faire ? » of the Flow screen: one sentence, from what the server judged. Pure: the words are given, no Svelte, no DOM.
import type { Flow } from '../../lib/api/flow';
import { written } from '../../lib/format.ts';
import { count, kilo, list, per, span } from '../../lib/groupSay.ts';
import type { Words } from './top.ts';
import type { Axis, Lu, Zoom } from './address.ts';
import { floorRate, issuesOf } from './issues.ts';

export interface Advice {
  text: string;
  /** What is worth knowing under the chosen object, when nothing is late there. */
  note?: string;
  /** The topic or family the sentence is about: the one told when nothing is chosen. */
  lu?: Lu;
}

/** Read this much faster than it is written, a topic is being caught up; under it, its reader only keeps pace. */
const CATCHING = 1.05;
/** Past this many, the names of the topics nobody reads are not all written. */
const NAMED = 3;

export function adviceOf({ flow, axis, zoom, mute, filtered, words }: { flow: Flow; axis: Axis; zoom: Zoom | null; mute: boolean; /** A search or the filter « in trouble » is on. */ filtered?: boolean; words: Words }): Advice {
  const { t, tn } = words;
  const lone = (flow.topics ?? []).filter((n) => n.kind === 'topic' && n.readers === 0 && n.no_reader).map((n) => n.name);
  const note = lone.length
    ? tn('flowp.do.noReader', lone.length, { n: count(lone.length), names: lone.length > NAMED ? `${lone.slice(0, NAMED).join(', ')} +${lone.length - NAMED}` : list(lone) })
    : undefined;
  const said = (text: string, about?: { kind: string; name: string }): Advice => ({ text, ...(note ? { note } : {}), ...(about ? { lu: { kind: about.kind as 'topic' | 'family', name: about.name } } : {}) });
  const issues = issuesOf(flow, mute);
  /** When nothing is late: what still stands in the way of « Rien ». */
  const quiet = (nothing: string) => {
    if (mute) return t('flowp.do.mute');
    if (issues.stopped) return tn('flowp.do.stopped', issues.stopped, { n: count(issues.stopped) });
    if (issues.unjudged) return tn('flowp.do.unjudged', issues.unjudged, { n: count(issues.unjudged) });
    return issues.unread === null ? t('flowp.do.unreadUnknown') : nothing;
  };
  /** The node with the most of its readings late, whatever its kind; never « Rien » when all of them are folded. */
  const worstNode = () => {
    const worst = (flow.topics ?? []).filter((n) => n.kind !== 'others' && n.trouble > 0).sort((a, b) => b.trouble / b.pairs - a.trouble / a.pairs || b.trouble - a.trouble)[0];
    if (!worst) return said(tn('flowp.do.lateOnly', issues.late, { n: count(issues.late) }));
    return said(tn(worst.kind === 'family' ? 'flowp.do.family' : 'flowp.do.topic', worst.trouble, { name: worst.name, n: count(worst.trouble), total: count(worst.pairs) }), worst);
  };

  if (axis === 'broker') {
    // Shown alone, a broker is the one spoken of, and has no other to be compared with.
    const all = (flow.broker_load ?? []).filter((b) => !zoom?.broker || zoom.broker.split(',').includes(String(b.id)));
    const down = all.find((b) => b.down);
    if (down) return said(t('flowp.do.brokerDown', { n: String(down.id) }));
    const total = (b: (typeof all)[number]) => b.rate + b.read + b.replication;
    const hot = all.filter((b) => b.uneven).sort((a, b) => total(b) - total(a))[0];
    if (hot && !zoom?.broker && flow.broker_median && !mute) return said(t('flowp.do.broker', { n: String(hot.id), times: written(total(hot) / flow.broker_median, 1) }));
    if (issues.late) return worstNode();
    // The server judges the unevenness on the whole cluster only, and where the rates are measured.
    const judged = !zoom && !filtered && flow.broker_median !== undefined && !all.some((b) => b.rate_partial);
    return said(quiet(t(judged ? 'flowp.do.brokersEven' : 'flowp.do.brokersUnjudged')));
  }
  if (!issues.late) return said(quiet(t('flowp.do.nothing')));
  if (flow.groups_by === 'family') return worstNode();
  const groups = new Map((flow.groups ?? []).filter((n) => n.kind === 'group').map((n) => [n.id, n]));
  const late = (flow.links ?? []).filter((l) => l.kind === 'read' && l.trouble > 0 && groups.has(l.target)).sort((a, b) => (b.delay ?? 0) - (a.delay ?? 0) || b.lag - a.lag);
  // One that reads faster than its topic is written is catching up: the first to open is one that does not.
  const made = (l: (typeof late)[number]) => (flow.topics ?? []).find((n) => n.id === l.source && n.kind !== 'others' && !(n as { rate_partial?: boolean }).rate_partial)?.rate;
  const catching = (l: (typeof late)[number]) => !mute && l.rate > 0 && made(l) !== undefined && l.rate > made(l)! * CATCHING;
  const first = late.find((l) => !catching(l)) ?? late[0];
  if (!first) return worstNode();
  const group = groups.get(first.target)!;
  const name = group.name;
  const source = (flow.topics ?? []).find((n) => n.id === first.source && n.kind !== 'others');
  if (zoom) {
    const n = late.filter((l) => l.target === first.target).length;
    return said(first.delay === undefined ? tn('flowp.do.groupTopicsUndated', n, { name }) : tn('flowp.do.groupTopics', n, { name, age: span(first.delay) }), source);
  }
  const rate = (v: number, partial?: boolean) => (mute ? null : floorRate(v, partial, (x) => t('flowp.top.rate', { v: x >= 1e4 ? kilo(x) : per(x) })));
  const read = rate(first.rate, (group as { rate_partial?: boolean }).rate_partial);
  // Nothing at all is not a rate: a consumer group that reads « 0 msg/s » has stopped.
  if (!mute && first.rate === 0 && !(group as { rate_partial?: boolean }).rate_partial) return said(t('flowp.do.groupNone', { name }), source);
  const produced = source ? rate(source.rate, (source as { rate_partial?: boolean }).rate_partial) : null;
  if (read && produced) return said(t(catching(first) ? 'flowp.do.groupCatching' : 'flowp.do.group', { name, read, produced }), source);
  if (read) return said(t('flowp.do.groupRead', { name, read }), source);
  return said(produced ? t('flowp.do.groupProduced', { name, produced }) : t('flowp.do.groupLate', { name }), source);
}
