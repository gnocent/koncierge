// What the fleet says of a point of attention: its pictogram, its sentence, two words for a small tile.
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

/** The kinds that `point()` has no sentence for and that still have two words of their own for a tile. */
export const SHORT_ONLY: readonly string[] = ['exposed_broker', 'exposed_rack', 'group_stuck', 'broker_fenced', 'broker_mute', 'agent_silent', 'host_agent_silent', 'brokers_versions_mixed', 'replay_paused'];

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
    return { picto: 'caution', text, short: SHORT_ONLY.includes(l.kind) ? w.t(`park.short.${l.kind}`) : text };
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

/** The kinds a small card says in a few words: by a count, around a name, or alone. */
const TIGHT: Partial<Record<IssueKind, 'n' | 'name' | ''>> = {
  rule_crossed: 'name', exposed_machine: 'n', exposed_broker: 'n', exposed_rack: 'n', growing_lag: 'n', stopped_with_lag: 'n', group_stuck: 'n', retention_risk: 'n', disk_saturation: 'n', host_disk_full: 'n',
  host_disk_saturation: 'n', network_threads_saturated: '', log_dir_offline: 'n', replay_paused: '', brokers_versions_mixed: '', agent_silent: '', host_agent_silent: '', group_coordinator_lost: '', cluster_changed: '',
};
/** Those said without their count. */
const NO_COUNT: IssueKind[] = ['host_disk_full', 'host_disk_saturation'];

/** The sentence of a small card: short, with the count where it has one; the whole sentence of `point()` for the other kinds. It holds in
 *  the narrowest card (224 px). */
export function tight(l: Issue, w: Words, now = Date.now()): string {
  const form = TIGHT[l.kind];
  const lost = l.kind === 'retention_risk' ? overrun(l) : 0;
  const cert = l.kind === 'cert_expiring' ? certWhen(l, now) : null;
  if (cert) return cert.ended ? w.t('park.tight.cert_expiring.ended') : w.tn('park.tight.cert_expiring.soon', l.total, { n: l.total, time: certSpan(cert.ms) });
  if (form === undefined) return point(l, w, now).text;
  const name = (l.subject ?? l.items?.[0]?.name ?? '').replace(/^.*\//, '');
  if (form === 'name') return w.t(`park.tight.${l.kind}`, { name });
  if (form === '') return w.t(`park.tight.${l.kind}`);
  const n = lost || l.total;
  return w.tn(`park.tight.${lost ? `${l.kind}.lost` : l.kind}`, n, NO_COUNT.includes(l.kind) ? {} : { n });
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
