// What the fleet says of a point of attention: its pictogram, its sentence, two words for a small tile, and « what to do? ».
// Pure: the words are given, with the title of the problem for the kinds that have no short sentence of their own.
import type { FleetItem, FleetLine, Issue, IssueKind } from '../../lib/api/home';
import { dateTime, duration } from '../../lib/format.ts';
import { hour } from '../../lib/groupSay.ts';
import { clusterLevel } from '../../lib/level.ts';
import type { Picto } from '../../lib/pictos';

export interface Words {
  t: (key: string, vars?: Record<string, string | number>) => string;
  tn: (key: string, n: number, vars?: Record<string, string | number>) => string;
  title: (line: Issue) => string;
}

export interface Point {
  picto: Picto;
  text: string;
  short: string;
}

/** The pictogram of each kind, and how its sentence is made: by a count, around a name, or alone. */
const KINDS: Partial<Record<IssueKind, [Picto, 'n' | 'name' | '']>> = {
  rack_lost: ['rack', 'name'],
  machine_lost: ['machine', 'name'],
  broker_lost: ['broker', 'name'],
  partitions_offline: ['copies', 'n'],
  under_min_isr: ['copies', 'n'],
  replicas_out_of_isr: ['copies', 'n'],
  disk_full: ['disk', 'n'],
  disk_saturation: ['disk', 'n'],
  host_disk_full: ['host', 'n'],
  host_disk_saturation: ['host', 'n'],
  disk_imbalance: ['disk', 'n'],
  log_dir_offline: ['disk', 'n'],
  rule_crossed: ['bell', 'name'],
  retention_risk: ['hourglass', 'n'],
  growing_lag: ['people', 'n'],
  group_late: ['people', 'n'],
  stopped_with_lag: ['people', 'n'],
  group_coordinator_lost: ['people', 'n'],
  exposed_machine: ['machine', 'n'],
  connector_failed: ['plug', 'name'],
  cert_expiring: ['certificate', 'n'],
  no_reader: ['messages', 'n'],
  leaders_not_preferred: ['crown', ''],
  members_unbalanced: ['people', 'n'],
  controller_lost: ['broker', ''],
  controllers_active: ['broker', ''],
  cluster_changed: ['cluster', ''],
  storage_failed: ['disk', ''],
  collection_failed: ['plug', ''],
  request_threads_saturated: ['broker', 'n'],
  network_threads_saturated: ['broker', 'n'],
};

/** A risk whose group is already caught by the retention is a loss under way. */
const overrun = (l: Issue): number => (l.items ?? []).filter((i) => (i.overrun ?? 0) > 0).length;

/** How far the first certificate to end is, in whole days from a day on (« 12 d »), else as a duration; its sign says if it has ended. */
function certWhen(l: Issue, now: number): { ms: number; ended: boolean } | null {
  const ends = (l.items ?? []).map((i) => i.not_after).filter((n): n is number => typeof n === 'number' && n > 0);
  if (!ends.length) return null;
  const ms = Math.min(...ends) - now;
  return { ms: Math.abs(ms), ended: ms <= 0 };
}
const certSpan = (ms: number): string => duration(ms >= 86_400_000 ? Math.floor(ms / 86_400_000) * 86_400_000 : ms);

export function point(l: Issue, w: Words, now = Date.now()): Point {
  const kind = KINDS[l.kind];
  if (!kind) {
    const text = w.title(l);
    return { picto: 'caution', text, short: text };
  }
  const [picto, form] = kind;
  const lost = l.kind === 'retention_risk' ? overrun(l) : 0;
  const key = lost ? `${l.kind}.lost` : l.kind;
  const name = (l.subject ?? l.items?.[0]?.name ?? '').replace(/^.*\//, '');
  const cert = l.kind === 'cert_expiring' ? certWhen(l, now) : null;
  const text =
    cert ? w.tn(`park.point.cert_expiring.${cert.ended ? 'ended' : 'soon'}`, l.total, { n: l.total, time: certSpan(cert.ms) })
    : l.kind === 'broker_lost' && !name ? w.tn('park.point.broker_lost.n', l.total)
    : form === 'n' ? w.tn(`park.point.${key}`, lost || l.total, { n: lost || l.total })
    : w.t(`park.point.${key}`, { name });
  return { picto, text, short: w.t(`park.short.${key}`) };
}

/** Past a day the hour alone would say today. */
export const sayAt = (ms: number, now = Date.now()): string => (ms > 0 && now - ms > 86_400_000 ? dateTime(ms) : hour(ms / 1000));

/** What a cluster without a point to show is said to be: null only when it is served in good order, else its points are not read. */
export const noPoint = (c: FleetItem, w: Words): string | null => (clusterLevel(c).niveau === 'ok' ? null : w.t('park.point.unread'));

/** What is said of a cluster that is not read, from its state; null when it is read. */
export function statePoint(c: FleetItem, w: Words): Point | null {
  if (c.state === 'ok') return null;
  const picto: Picto = c.state === 'reading' ? 'hourglass' : 'plug';
  const text =
    c.state !== 'unreachable' ? w.t(`park.point.${c.state}`)
    : c.last_contact === undefined ? w.t('park.point.unreachable.no')
    : w.t('park.point.unreachable', { time: sayAt(c.last_contact) });
  return { picto, text, short: w.t(`park.short.${c.state}`) };
}

/** The points of a cluster that colour it: those for information do not. */
export const problems = (lines: FleetLine[]): FleetLine[] => lines.filter((l) => l.severity !== 'info');

export interface Advice {
  /** The cluster to go to, and the line to link to; null for neither. */
  cluster: string | null;
  line: FleetLine | null;
  text: string;
}

/** The first point of the first cluster of the list, never of the one clicked. */
export function advice(first: FleetItem | undefined, lines: FleetLine[], w: Words): Advice {
  const nothing: Advice = { cluster: null, line: null, text: w.t('park.advice.nothing') };
  if (!first) return nothing;
  if (first.state === 'reading') return { cluster: null, line: null, text: w.t('park.advice.reading', { cluster: first.name }) };
  const to = (key: string, line: FleetLine | null, vars: Record<string, string> = {}): Advice => ({ cluster: first.id, line, text: w.t(`park.advice.${key}`, { cluster: first.name, ...vars }) });
  if (first.state === 'unreachable') return to('network', null);
  if (first.state === 'never') return to('address', null);
  if (first.state === 'failed') return to('start', null);
  const line = problems(lines)[0];
  if (!line) return noPoint(first, w) === null ? nothing : { cluster: null, line: null, text: w.t('park.advice.unread', { cluster: first.name }) };
  if (line.kind === 'broker_lost' && line.subject) return to('restart', line, { name: line.subject });
  if (line.kind === 'disk_full') return to('room', line);
  const what = point(line, w).text;
  return to('open', line, { what: what.charAt(0).toLowerCase() + what.slice(1) });
}
