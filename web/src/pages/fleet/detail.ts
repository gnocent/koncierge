// What the column says of the cluster chosen: its figures and its longest catch-up. Pure: the words are given.
import { clusterLevel } from '../../lib/level.ts';
import type { ChecksMorning } from '../../lib/api/checks';
import type { FleetItem, FleetTopology, FleetLine, FleetSummary } from '../../lib/api/home';
import { ageText, configLine } from '../../lib/checks.ts';
import { bytes, duration, written } from '../../lib/format.ts';
import { count, DASH, part } from '../../lib/groupSay.ts';
import { noPoint, sayAt, type Words } from './says.ts';
import { racksOf } from './table.ts';
import { topicsOf } from '../../lib/technical.ts';

export interface Figure {
  id: string;
  label: string;
  value: string;
  tone?: 'bad';
  /** Said by a bubble. */
  title?: string;
  /** A companion with nothing wrong: the column leaves it to the cluster. */
  quiet?: boolean;
}

export interface Around {
  now: number;
  /** The cluster is open to actions. */
  writable: boolean;
  /** Its points for information. */
  info: number;
  /** The topology of the last reading, when there is one: it tells the racks. */
  topology?: FleetTopology;
}

export function figures(c: FleetItem, s: FleetSummary, { now, writable, info, topology }: Around, w: Words): Figure[] {
  const out: Figure[] = [];
  const add = (id: string, value: string, tone?: 'bad') => out.push({ id, label: w.t(`park.detail.${id}`), value, tone });
  const at = (ms: number) => sayAt(ms, now);
  const lost = c.state !== 'ok';
  // Nothing is known before the first reading: no figure, rather than zeros.
  if (c.state !== 'never' && c.state !== 'reading') {
    {
      const tp = c.logical ? topicsOf(c.logical.topics, c.logical.technical, w.tn, count) : { n: c.totals.topics, tip: undefined };
      out.push({ id: 'topics', label: w.t('park.detail.topics'), value: count(tp.n), title: tp.tip });
    }
    const partitions = count(c.logical?.partitions ?? c.totals.partitions);
    add('partitions', s.replication ? `${partitions} × ${written(s.replication, 1)}` : partitions);
    add('groups', count(c.totals.groups));
    add('brokers', count(c.totals.brokers));
    const racks = racksOf(topology);
    if (racks !== undefined) add('racks', racks ? count(racks) : w.t('park.table.norack'));
    for (const id of ['offline', 'under_replicated', 'under_min_isr'] as const) if (c.totals[id]) add(id, count(c.totals[id]), 'bad');
    if (s.leaders_off) add('leaders_off', `${s.leaders_off.toLocaleString(w.t('park.detail.locale'))} %`);
    // The share holds beside its label; the sizes go to the bubble.
    if (s.storage?.total) out.push({ id: 'disks', label: w.t('park.detail.disks'), value: part(s.storage.used, s.storage.total), title: w.t('park.detail.disks.of', { used: bytes(s.storage.used), total: bytes(s.storage.total) }) });
    // The level of the metadata, which may lag behind what the brokers run, goes to the bubble.
    out.push({ id: 'version', label: w.t('park.detail.version'), value: s.kafka?.join(', ') ?? DASH, title: s.version ? `metadata.version ${s.version}` : undefined });
  }
  if (c.id !== c.name) add('id', c.id);
  if (info) add('info', w.tn('park.detail.points', info, { n: count(info) }));
  if (!writable) add('access', w.t('park.detail.readonly'));
  if (c.found === 'lines') add('found', w.t('park.detail.foundLines'));
  const read = lost ? (c.summary_at ?? c.last_contact) : (c.last_contact ?? c.memo_at);
  if (read && c.state !== 'never') add('read_at', at(read), lost ? 'bad' : undefined);
  if (lost && c.attempt_at) add('attempt', at(c.attempt_at));
  return out;
}

/** The morning check as the fleet holds it: null before the first answer, `failed` when the call did not go through. */
export interface Morning {
  answer: ChecksMorning | null;
  failed: boolean;
}

function configSaid(id: string, { answer, failed }: Morning, w: Words): { text: string; quiet?: boolean } | null {
  if (failed) return { text: w.t('checks.home.notRead') };
  const own = answer?.clusters.find((x) => x.id === id);
  if (!answer || !own) return null;
  const line = configLine(own, answer.at);
  if (line.unread) return { text: w.t('checks.home.unread') };
  const said = line.rows.map((r) => `${count(r.count)} ${w.t(`checks.level.${r.level}`)}`);
  if (line.clear) said.push(w.t('checks.home.clear'));
  if (line.unjudged) said.push(w.tn('checks.home.unjudged', line.unjudged));
  if (line.stale) said.push(w.t('checks.home.stale', { age: ageText(line.ageMs, w) }));
  return { text: said.join(', '), quiet: line.clear && !line.unjudged && !line.stale };
}

/**
 * Kafka Connect, the schema registry and the configuration, as the last reading said them. A cluster not read says only what it
 * still holds: a companion absent from a memory is not one that is not configured.
 */
export function companions(c: FleetItem, s: FleetSummary | undefined, morning: Morning, w: Words): Figure[] {
  const out: Figure[] = [];
  const add = (id: string, value: string, tone?: 'bad', quiet?: boolean) => out.push({ id, label: w.t(`park.detail.${id}`), value, tone, quiet });
  if (s && c.state !== 'never') {
    const k = s.connect;
    if (k?.unreachable) add('connect', w.t('fleet.connect.unreachable'), 'bad');
    else if (k?.failed) add('connect', w.tn('fleet.connect.failed', k.failed), 'bad');
    else if (k) add('connect', k.unread ? w.t('fleet.connect.unread') : w.tn('fleet.connect.ok', k.connectors), undefined, !k.unread);
    else if (c.state === 'ok') add('connect', w.t('fleet.connect.none'), undefined, true);
    const r = s.registry;
    if (r) add('registry', w.t(`fleet.registry.${r.state}`), r.state === 'unreachable' || r.state === 'not_started' ? 'bad' : undefined, r.state === 'ok');
    else if (c.state === 'ok') add('registry', w.t('fleet.registry.none'), undefined, true);
  }
  const config = configSaid(c.id, morning, w);
  if (config) add('config', config.text, undefined, config.quiet);
  return out;
}

/**
 * The grey line after the points of a cluster: what is in default among its configuration (a high or medium check), Connect and
 * the registry. It never colours the cluster, and what a point already says is not said twice. Null when nothing is.
 */
export function faults(c: FleetItem, s: FleetSummary | undefined, { answer }: Morning, lines: FleetLine[], w: Words): string | null {
  const said = (kind: string) => lines.some((l) => l.kind === kind && l.severity !== 'info');
  const config = answer?.clusters.find((x) => x.id === c.id)?.config;
  const state = c.state === 'never' ? undefined : s;
  const list = [
    config && config.severe + config.warn > 0 && 'config',
    state?.connect?.unreachable && !said('connect_unreachable') && 'connect',
    (state?.registry?.state === 'unreachable' || state?.registry?.state === 'not_started') && !said('registry_unreachable') && 'registry',
  ]
    .flatMap((id) => (id ? [w.t(`park.row.fault.${id}`)] : []))
    .join(', ');
  return list ? w.t('park.row.faults', { list: list.charAt(0).toUpperCase() + list.slice(1) }) : null;
}

/** Kafka Connect and the registry that a cluster read today does not have: said, and never a fault. */
export function unconfigured(c: FleetItem, s: FleetSummary | undefined, w: Words): string | null {
  if (!s || c.state !== 'ok') return null;
  const list = [!s.connect && 'connect', !s.registry && 'registry'].flatMap((id) => (id ? [w.t(`park.detail.${id}`)] : []));
  return list.length ? w.t('park.detail.unconfigured', { list: list.join(', ') }) : null;
}

/** The state of a cluster in a cell of the table: its first point and how many others, the grey line of what is in default counted. */
export function stateCell(points: string[], fault: string | null): string | null {
  const all = fault ? [...points, fault] : points;
  return all.length ? `${all[0]}${all.length > 1 ? ` + ${all.length - 1}` : ''}` : null;
}

/** The state column: what is not read is said first, then the points and the fault; null when there is nothing to say. */
export function tableState(c: FleetItem, points: string[], fault: string | null, w: Words): string | null {
  const stale = c.failing_since ? w.t('park.table.stale', { time: sayAt(c.memo_at ?? c.failing_since) }) : null;
  const unread = c.state === 'ok' && clusterLevel(c).niveau === 'mute' ? noPoint(c, w) : null;
  return stateCell([stale, unread, ...points].filter((p): p is string => p !== null), fault);
}

/** Where the finding of the configuration leads: the checks of the cluster, when the column says one. */
export const checksPath = (c: FleetItem, morning: Morning, w: Words): string | null =>
  companions(c, undefined, morning, w).some((r) => r.id === 'config' && !r.quiet) ? `/c/${encodeURIComponent(c.id)}/checks` : null;

/** The catch-up that ends last, and how many others; null when nothing catches up. */
export function resorbing(s: FleetSummary, w: Words): { group: string; text: string; more: string } | null {
  const list = [...(s.resorbing ?? [])].sort((a, b) => b.eta_ms - a.eta_ms);
  if (!list.length) return null;
  const more = list.length - 1 + (s.resorbing_more ?? 0);
  return { group: list[0].group, text: w.t('park.detail.resorbing', { eta: duration(list[0].eta_ms) }), more: more ? `+ ${count(more)}` : '' };
}
