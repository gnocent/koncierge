// The lines of the file of the rules. Pure.
import type { ClusterEventRule, ClusterRule } from '../../../lib/api/alerts.ts';
import { isEventRule } from '../../../lib/ruleReplay.ts';

export const ruleRows = (items: (ClusterRule | ClusterEventRule)[]) =>
  items.map((r) => {
    const ev = isEventRule(r);
    const off = r.active === false;
    const now = ev ? undefined : r.state_now;
    const state = off ? 'off' : ev ? undefined : (now?.state ?? 'unknown');
    return {
      name: r.name,
      kind: ev ? 'event' : 'threshold',
      metric: ev ? undefined : r.metric,
      op: ev ? undefined : r.op,
      value: ev ? undefined : r.value,
      unit: ev ? undefined : r.unit,
      types: ev ? r.types.join(' ') : undefined,
      for_ms: ev ? undefined : r.for,
      vs: ev ? undefined : r.vs,
      floor: ev ? undefined : r.floor,
      severity: r.severity,
      clusters: (r.clusters ?? []).join(' '),
      brokers: ev ? undefined : (r.brokers ?? []).join(' '),
      match: r.match,
      active: !off,
      off_in: (r.off_in ?? []).join(' '),
      except: r.except,
      and: ev ? undefined : r.and,
      state_now: state,
      // A count is written only where it was read.
      objects_now: state === 'off' || state === 'unknown' || state === 'unmeasured' ? undefined : now?.objects,
      episodes: r.replay?.state === 'ok' ? r.replay.count : undefined,
      total_ms: r.replay?.state === 'ok' ? r.replay.total_ms : undefined,
    };
  });
