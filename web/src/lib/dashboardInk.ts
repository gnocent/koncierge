// The colour of a dashboard drawing says what is measured, as on the other screens: written blue, read violet, not read red, copied
// grey blue, kept lilac, the rest slate. A time behind alone depends on its value: amber from a minute, red from five.
import { rackPaint, type Tint } from './groupDraw.ts';

export type Ink = 'produced' | 'read' | 'unread' | 'late' | 'copied' | 'kept' | 'plain';

/** Every measure of internal/dashboard/catalogue.go, one by one: a new one has to be given its ink here. */
export const MEASURE_INKS: Readonly<Record<string, Ink>> = {
  group_lag: 'unread',
  group_delay: 'late',
  group_read: 'read',
  topic_size: 'kept',
  topic_rate: 'produced',
  topic_bytes_in: 'produced',
  topic_growth: 'kept',
  broker_disk: 'kept',
  broker_leaders: 'plain',
  broker_out_of_isr: 'copied',
  broker_in: 'produced',
  broker_out: 'read',
  broker_replicated: 'copied',
  rack_disk: 'kept',
  rack_in: 'produced',
  rack_out: 'read',
  group_commits: 'read',
  topic_readers_lag: 'unread',
  topic_readers: 'plain',
  group_topic_delay: 'late',
  group_parts: 'plain',
  broker_messages_in: 'produced',
  broker_disk_ratio: 'kept',
  broker_replicas: 'plain',
  rack_leaders: 'plain',
  rack_out_of_isr: 'copied',
  cluster_issues: 'plain',
  cluster_partitions: 'plain',
  cluster_alerts: 'plain',
  cluster_rate: 'produced',
  cluster_size: 'kept',
  cluster_lag: 'unread',
  broker_produce_p99_ms: 'plain',
  broker_fetch_consumer_p99_ms: 'plain',
  broker_request_handler_idle: 'plain',
  broker_network_idle: 'plain',
  broker_request_queue_size: 'plain',
  broker_produce_failed: 'plain',
  broker_fetch_failed: 'plain',
  broker_process_cpu: 'plain',
  broker_heap_used_bytes: 'plain',
  broker_fd_used_ratio: 'plain',
  broker_under_replicated_partitions: 'copied',
  broker_offline_partitions: 'plain',
  broker_isr_shrinks: 'copied',
  broker_isr_expands: 'copied',
  host_cpu_busy: 'plain',
  host_memory_used_ratio: 'plain',
  host_fs_used_ratio: 'kept',
  host_disk_read_bytes: 'read',
  host_disk_written_bytes: 'produced',
  host_disk_io_seconds: 'plain',
  host_net_receive_bytes: 'produced',
  host_net_transmit_bytes: 'read',
};

export const inkOf = (measure: string): Ink => MEASURE_INKS[measure] ?? 'plain';

/** `line`: a stroke; `text`: a word readable on white; `bed` and `chip`: the gradients of `DrawDefs`, for an area and a small mark. */
export type Paint = { line: string; text: string; bed: string; chip: string };

const paint = (tint: Tint, line: string, text = `color-mix(in srgb, ${line} 70%, var(--text))`): Paint => ({ line, text, bed: `url(#gt-${tint}-bed)`, chip: `url(#gt-${tint}-chip)` });
const PAINTS: Record<Exclude<Ink, 'late'>, Paint> = {
  produced: paint('produced', 'var(--series-1)'),
  read: paint('read', 'var(--series-2)'),
  unread: paint('bad', 'var(--bad)', 'var(--bad-ink)'),
  copied: paint('plain', 'var(--disk)'),
  kept: paint('kept', 'var(--kept)'),
  plain: paint('rackn', 'var(--rack-n)'),
};

/** `seconds`: of a time behind, without which it stays slate. */
export function paintOf(ink: Ink, seconds?: number): Paint {
  if (ink !== 'late') return PAINTS[ink];
  if (seconds !== undefined && seconds >= 300) return PAINTS.unread;
  if (seconds !== undefined && seconds >= 60) return paint('warn', 'var(--warn)', 'var(--warn-ink)');
  return PAINTS.plain;
}

/** The stroke of one object: a rack has its own colour, the same as in the physical view; the rest has that of the measure. */
export function objectLine(measure: string, name: string, value: number | undefined, racks: readonly string[]): string {
  return measure.startsWith('rack_') ? rackPaint(name, racks) : paintOf(inkOf(measure), value).line;
}

/** The strokes of the curves of one measure: the first in its ink, the others in colours that say nothing else (never violet for a written
 *  rate, never red, amber or green). Racks keep their own. */
export function curveLines(measure: string, curves: readonly { name: string; value?: number }[]): string[] {
  if (measure.startsWith('rack_')) {
    const racks = curves.map((c) => c.name).sort();
    return curves.map((c) => rackPaint(c.name, racks));
  }
  const first = paintOf(inkOf(measure), curves[0]?.value).line;
  const others = ['var(--accent-2)', 'var(--rack-3)', first === 'var(--rack-n)' ? 'var(--rack-2)' : 'var(--rack-n)'];
  return curves.map((_, i) => (i === 0 ? first : others[(i - 1) % others.length]));
}
