// What the right column says of the end to end axis, in the order of the chain: written by n producers, in n topics, on n brokers and
// racks, read by n consumers on n machines, then its consumer groups and their delay. Pure: the words are given. `flow` is the flow
// reduced to the choice (the whole cluster without one), read as the drawing reads it; a figure the server does not give is left out.
import type { Flow } from '../../lib/api/flow';
import { weighed } from '../../lib/volume.ts';
import type { Weight } from '../../lib/weight.ts';
import type { Lu } from './address.ts';
import { nodeOf } from './detail.ts';
import { DASH, kilo, per, span } from '../../lib/groupSay.ts';
import type { t as T, tn as TN } from '../../lib/i18n';
import type { Row } from './detail.ts';
import { floorRate } from './issues.ts';
import { pathModel, type PGroup } from './path.ts';

const GROUPS = 6;
const sum = <X>(l: X[], of: (v: X) => number) => l.reduce((a, v) => a + of(v), 0);

/** `lateOnly`: nothing is chosen, the consumer groups that keep up are not listed. */
export function pathRows(flow: Flow, mute: boolean, { t, tn }: { t: typeof T; tn: typeof TN }, lateOnly = false): Row[] {
  const rows: Row[] = [];
  const m = pathModel(flow);
  const rate = (v: number, partial: boolean, approx = false) => {
    const said = mute ? null : floorRate(v, partial, (x) => t('flowp.top.rate', { v: x >= 1e4 ? kilo(x) : per(x) }));
    return said === null ? DASH : (!partial && (approx || m.even) ? '≈ ' : '') + said;
  };
  /** The bytes of a rate, in the bubble of its line; a floor when the rate is one. */
  const sized = (value: string, w: Weight, floor: boolean): Partial<Row> => (mute || !w.sum ? {} : { title: weighed(value, w, floor) });
  const writtenFloor = m.topics.some((q) => q.partial);
  const written = rate(m.written, writtenFloor);
  rows.push({ label: t('flowp.path.written'), value: written, ...sized(written, m.writtenWeight, writtenFloor) });
  // Kafka does not name producers: they are counted, and a source connector is named.
  const producers = (flow.producers ?? []).filter((p) => !p.uncounted);
  const connectors = [...new Set((flow.producers ?? []).flatMap((p) => (p.writers?.items ?? []).map((w) => w.name)))];
  if (connectors.length === 1 && producers.every((p) => p.count <= 1)) rows.push({ label: t('flowp.path.lb.producers'), value: t('flowp.path.connector', { name: connectors[0] }) });
  else if (producers.length) rows.push({ label: t('flowp.path.lb.producers'), value: `${producers.length < flow.producers!.length ? '≥ ' : ''}${tn('flowp.path.producers', flow.producers_total)}` });
  rows.push({ label: t('flowp.path.lb.topics'), value: tn('flowp.path.topics', flow.topics_total) });
  // Those that the chain goes through; every broker of the cluster is drawn, the others stand empty.
  const seen = new Set([...m.writes.map((w) => w.p), ...m.chains.map((c) => c.p)]);
  const racks = new Set(m.atBrokers ? m.places.filter((p) => seen.has(p.id)).map((p) => p.rack) : [...seen].map((id) => id.slice(2)));
  const brokers = m.atBrokers ? m.places.filter((p) => seen.has(p.id)).length : sum((flow.brokers ?? []).filter((n) => n.kind === 'rack'), (n) => n.count);
  if (brokers) rows.push({ label: t('flowp.path.lb.brokers'), value: [tn('flowp.path.brokers', brokers), racks.size > 1 ? tn('flowp.path.racks', racks.size) : ''].filter(Boolean).join(', ') });
  // Only what is measured is counted, « ≥ » as soon as some of it is not (not measured, or estimated); all estimated (a share group alone): « ≈ » and their sum.
  const allEstimated = m.readEstimated > 0 && m.readEstimated >= m.read;
  const readFloor = !allEstimated && (m.readEstimated > 0 || m.groups.some((g) => g.partial));
  const readValue = allEstimated ? rate(m.read, false, true) : rate(m.read - m.readEstimated, readFloor, m.approx && m.readEstimated === 0);
  // Of what is in part an estimate, only the measured part is said: its bytes are not known apart.
  rows.push({ label: t('flowp.path.read'), value: m.chains.length ? readValue : t('flowp.path.byNobody'), ...(m.readEstimated === 0 || allEstimated ? sized(readValue, m.readWeight, readFloor) : {}) });
  const people = [...m.members.values()].filter((p) => p.state !== 'idle');
  const consumers = people.length || sum(m.groups, (g) => g.memberCount);
  const machines = new Set(people.flatMap((p) => (p.host ? [p.host] : []))).size;
  if (consumers) rows.push({ label: t('flowp.path.lb.consumers'), value: [tn('flowp.path.consumers', consumers), machines ? tn('flowp.path.machines', machines) : ''].filter(Boolean).join(', ') });
  // The worst first: a stopped consumer group, then the longest delay. Said as on the drawing.
  const upToDate = (g: PGroup) => !g.stopped && g.state === 'ok';
  const label = (g: PGroup) => (g.kind === 'others' ? tn('flowp.line.restGroups', g.count) : g.name);
  const groups = m.groups.filter((g) => !lateOnly || !upToDate(g)).sort((a, b) => Number(b.stopped) - Number(a.stopped) || Number(upToDate(a)) - Number(upToDate(b)) || (b.late ?? 0) - (a.late ?? 0));
  for (const g of groups.slice(0, GROUPS)) {
    const value = mute ? DASH : g.stopped ? t('flowp.path.stopped') : upToDate(g) ? t('flowp.path.upToDate') : g.state === 'unknown' || g.late === null ? t('flowp.line.unmeasured') : span(g.late);
    rows.push({ label: label(g), value, tone: g.stopped || g.state === 'bad' ? 'bad' : g.state === 'warn' ? 'warn' : undefined, whole: true });
  }
  const more = (lateOnly ? groups.length : Math.max(flow.groups_total, groups.length)) - Math.min(groups.length, GROUPS);
  if (more > 0) rows.push({ label: '…', value: tn('flowp.path.more', more) });
  return rows;
}

/**
 * Is the object chosen (a topic, a family, a consumer group or a consumer) no longer in the flow? What the drawing holds is there, whatever its
 * place (a topic put away in its family, a consumer group in its own is not drawn by itself, and that says nothing). Else the second reading, reduced
 * to the object, decides once it has come: nothing in it, nothing there; until then it is there. `second`: the choice has such a reading.
 */
export function absentOnPath(shown: Flow, fine: Flow | null, lu: Lu, second: boolean): boolean {
  const drawn = (() => {
    if (lu.kind !== 'member') return !!nodeOf(shown, lu);
    if ((shown.members ?? []).some((m) => m.id === `m:${lu.name}`)) return true;
    // Too many consumers to be named: none is, and the chain lights through the block of its consumer group.
    const named = (shown.members ?? []).some((m) => m.count > 0);
    if (named) return false;
    return [...lu.name.matchAll(/\//g)].some((m) => (shown.groups ?? []).some((g) => g.id === `g:${lu.name.slice(0, m.index)}`));
  })();
  if (drawn) return false;
  if (!second) return true;
  return !!fine && !fine.topics?.length && !fine.groups?.length;
}
