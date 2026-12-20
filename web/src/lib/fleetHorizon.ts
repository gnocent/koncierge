// The points of attention of the fleet put in three horizons (v35, panel of the right column of Control and Topology):
// now (high, and each cluster that cannot be reached), soon (the risks to come), to watch (medium and low).
// Pure: it orders and splits what GET /api/v1/fleet gave, it words nothing.
import type { FleetAction, FleetItem } from './api/home';
import type { Picto } from './pictos';

export type Horizon = 'now' | 'soon' | 'watch';
export const HORIZONS: readonly Horizon[] = ['now', 'soon', 'watch'];

const LEVEL_RANK: Record<FleetAction['level'], number> = { severe: 0, upcoming: 1, warn: 2, info: 3 };

/** The cluster cannot be seen: its line is "now", whatever level the server gave it. */
export const isUnseenAction = (a: Pick<FleetAction, 'kind'>): boolean => a.kind === 'cluster_unreachable' || a.kind === 'cluster_failed' || a.kind === 'cluster_never';

export function horizonOf(a: Pick<FleetAction, 'kind' | 'level'>): Horizon {
  if (a.level === 'severe' || isUnseenAction(a)) return 'now';
  return a.level === 'upcoming' ? 'soon' : 'watch';
}

export interface HorizonLine {
  action: FleetAction;
  /** The short error of a cluster that cannot be reached (from its block), when there is one. */
  error?: string;
}

/** Each horizon, its lines by level then by priority of the cluster (the server's order keeps ties). */
export function groupByHorizon(actions: FleetAction[], items: FleetItem[] = []): Record<Horizon, HorizonLine[]> {
  const errors = new Map(items.filter((c) => c.error).map((c) => [c.id, c.error as string]));
  const out: Record<Horizon, HorizonLine[]> = { now: [], soon: [], watch: [] };
  for (const action of actions) out[horizonOf(action)].push({ action, error: isUnseenAction(action) ? errors.get(action.cluster) : undefined });
  const rank = (a: FleetAction) => (isUnseenAction(a) ? -1 : LEVEL_RANK[a.level]);
  for (const h of HORIZONS) out[h] = out[h].map((l, i) => ({ l, i })).sort((x, y) => rank(x.l.action) - rank(y.l.action) || x.l.action.priority - y.l.action.priority || x.i - y.i).map((e) => e.l);
  return out;
}

/** The pictogram of the cause of a line. */
export function causePicto(kind: FleetAction['kind']): Picto {
  switch (kind) {
    case 'cluster_unreachable':
    case 'cluster_failed':
    case 'cluster_never':
      return 'caution';
    case 'disk_full':
    case 'log_dir_offline':
    case 'disk_imbalance':
      return 'disk';
    case 'host_disk_full':
    case 'machine_lost':
    case 'host_agent_silent':
    case 'host_disk_saturation':
      return 'machine';
    case 'disk_saturation':
    case 'request_threads_saturated':
      return 'gauge';
    case 'retention_risk':
      return 'hourglass';
    case 'cert_expiring':
      return 'certificate';
    case 'connector_failed':
    case 'connect_unreachable':
    case 'connector_dlq':
    case 'connect_worker_unusable':
    case 'connect_tasks_unassigned':
      return 'plug';
    case 'exposed_broker':
    case 'exposed_machine':
    case 'exposed_rack':
      return 'shield';
    case 'rack_lost':
      return 'rack';
    case 'broker_lost':
    case 'broker_mute':
    case 'broker_fenced':
    case 'agent_silent':
    case 'brokers_versions_mixed':
      return 'broker';
    case 'partitions_offline':
    case 'under_min_isr':
    case 'replicas_out_of_isr':
      return 'copies';
    case 'reassignment':
    case 'move_paused':
    case 'replay_paused':
      return 'reassign';
    case 'leaders_not_preferred':
      return 'crown';
    case 'no_reader':
    case 'producer_silent':
    case 'future_timestamp':
      return 'note';
    case 'controller_lost':
    case 'controllers_active':
    case 'quorum_unreadable':
    case 'metadata_log_unreadable':
      return 'controller';
    case 'members_unbalanced':
    case 'eager_rebalances':
      return 'team';
    case 'rule_crossed':
      return 'bell';
    case 'stopped_with_lag':
    case 'growing_lag':
    case 'group_rebalancing':
    case 'group_member_lagging':
    case 'group_stuck':
    case 'group_emptied':
    case 'group_no_position':
    case 'group_coordinator_lost':
      return 'people';
    default:
      return 'caution';
  }
}

/** What the « now » horizon holds: the high points of the clusters that are seen, and the clusters that cannot be reached. */
export function nowCounts(lines: { action: Pick<FleetAction, 'kind' | 'level'> }[]): { severe: number; lost: number } {
  const lost = lines.filter((l) => isUnseenAction(l.action)).length;
  return { severe: lines.length - lost, lost };
}
