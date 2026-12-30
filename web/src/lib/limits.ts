// The thresholds that the server applies to the measures (internal/diag): written here once,
// with the way each one compares, so that a curve, a bar of the map and a gauge say the same
// as the problem they announce. They are not exposed by the API.

/** A disk is a problem from the objective of filling of its cluster (85 % unless it is set, alerts.disk_target), a severe one from 95 %. */
export const DISK_WARN = 0.85;
export const DISK_BAD = 0.95;
/** The request threads of a broker are a problem when idle under 20 % of the time, a severe one under 10 %. */
export const IDLE_WARN = 0.2;
export const IDLE_BAD = 0.1;

/** Where a measure turns to a warning, then to a severe state. */
export interface Thresholds {
  warn: number;
  bad: number;
  /** The measure is worse when it falls (the idle time of the threads), not when it rises. */
  below?: boolean;
  /** The server compares with >= (or <=) and not with > (or <): a value on the threshold is past it. */
  inclusive?: boolean;
}

export type Level = 'ok' | 'warn' | 'bad';

/** The log directories of a broker (problem disk_full): the fullest one, from the objective of its cluster included (0 to 1; 85 % when none). */
export const brokerDisk = (objective: number = DISK_WARN): Thresholds => ({ warn: objective, bad: DISK_BAD, inclusive: true });
/** The file systems of a machine (problem host_disk_full): over 85 %, strictly, for those that hold no log directory of a broker. */
export const hostDisk: Thresholds = { warn: DISK_WARN, bad: DISK_BAD };
/** A file system of a machine as the server judges it: one that holds a log directory of a broker takes the objective of the cluster (strictly over, as `host_disk_full` does), the others 85 %. */
export const mountDisk = (logs: boolean, objective: number = DISK_WARN): Thresholds => (logs ? { warn: objective, bad: DISK_BAD } : hostDisk);
/** The tone of a disk (0 to 1) by the rule of the server: amber from the objective of its cluster, red from 95 %; none under. */
export const diskTone = (v: number, objective: number = DISK_WARN): '' | 'warn' | 'bad' => {
  const l = level(v, brokerDisk(objective));
  return l === 'ok' ? '' : l;
};
/** The request threads of a broker (problem request_threads_saturated), as its network threads (network_threads_saturated): idle under 20 %, strictly. */
export const threadsIdle: Thresholds = { warn: IDLE_WARN, bad: IDLE_BAD, below: true };

/** The state of a value: the way the server judges it. */
export function level(v: number, t: Thresholds): Level {
  const past = (limit: number) => (t.below ? (t.inclusive ? v <= limit : v < limit) : t.inclusive ? v >= limit : v > limit);
  return past(t.bad) ? 'bad' : past(t.warn) ? 'warn' : 'ok';
}
