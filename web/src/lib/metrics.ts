// The curves of the internal metrics of a broker and of the metrics of a host: which
// series each one draws, how its figure is written, how it is named. A rate is named
// by its gesture (produced on the left, read on the right) where it is one.
import type { CurveKind } from './api';
import type { Gesture } from './flow';
import { bytes, duration, num, pct, rate } from './format';
import { tk, type Key } from './i18n';
import { hostDisk, threadsIdle, type Thresholds } from './limits';
import type { Picto } from './pictos';

/** A ratio from 0 to 1, written in percent. */
export const ratio = (v: number): string => (v > 0 && v < 0.01 ? '< 1 %' : pct(v * 100));
export const bytesPerSecond = (v: number): string => `${bytes(v)}/s`;
export const milliseconds = (v: number): string => (v >= 1000 ? duration(v) : `${num(Math.round(v))} ms`);

export interface CurveDef {
  kind: CurveKind;
  /** The key of the series, apart from the object it is about. */
  metric: string;
  /** The item of a metric of a host: a mount point, a disk, an interface. */
  item?: string;
  /** The key of its title; {item} is the item of a host. */
  title: Key;
  format: (v: number) => string;
  gesture?: Gesture;
  /** The least height of the scale. */
  ceil?: number;
  /** What it measures, drawn before its title. */
  icon: Picto;
  /** Where the server calls the measure a problem; only for the measures it judges. */
  thresholds?: Thresholds;
}

/** The curves of a broker, two by row: what is produced and read, the latencies, the threads, the process. */
export const brokerCurves: CurveDef[] = [
  { kind: 'broker_metric', metric: 'bytes_in', title: 'metric.bytes_in', format: bytesPerSecond, gesture: 'produced', icon: 'flow' },
  { kind: 'broker_metric', metric: 'bytes_out', title: 'metric.bytes_out', format: bytesPerSecond, gesture: 'read', icon: 'flow' },
  { kind: 'broker_metric', metric: 'produce_p99_ms', title: 'metric.produce_p99_ms', format: milliseconds, icon: 'stopwatch' },
  { kind: 'broker_metric', metric: 'fetch_consumer_p99_ms', title: 'metric.fetch_consumer_p99_ms', format: milliseconds, icon: 'stopwatch' },
  { kind: 'broker_metric', metric: 'request_handler_idle', title: 'metric.request_handler_idle', format: ratio, ceil: 1, icon: 'gauge', thresholds: threadsIdle },
  { kind: 'broker_metric', metric: 'request_queue_size', title: 'metric.request_queue_size', format: num, icon: 'queue' },
  { kind: 'broker_metric', metric: 'process_cpu', title: 'metric.process_cpu', format: ratio, ceil: 1, icon: 'cpu' },
  { kind: 'broker_metric', metric: 'heap_used_bytes', title: 'metric.heap_used_bytes', format: bytes, icon: 'memory' },
];

/** A count per second that is told per minute: the events of an ISR or of an election are rare, 0,02 a second reads badly. */
export const perMinute = (v: number): string => `${rate(v * 60)}/min`;
export const perSecond = (v: number): string => `${rate(v)}/s`;

/** The health of the inside of a broker, in a fold under the curves: what the agent already gives and nothing drew. Titles are the labels of the rules. */
export const brokerHealthCurves: CurveDef[] = [
  { kind: 'broker_metric', metric: 'network_idle', title: 'rules.metric.broker.network_idle', format: ratio, ceil: 1, icon: 'gauge', thresholds: threadsIdle },
  { kind: 'broker_metric', metric: 'fetch_follower_p99_ms', title: 'rules.metric.broker.fetch_follower_p99_ms', format: milliseconds, icon: 'stopwatch' },
  { kind: 'broker_metric', metric: 'isr_shrinks', title: 'rules.metric.broker.isr_shrinks', format: perMinute, icon: 'copies' },
  { kind: 'broker_metric', metric: 'isr_expands', title: 'rules.metric.broker.isr_expands', format: perMinute, icon: 'copies' },
  { kind: 'broker_metric', metric: 'unclean_leader_elections', title: 'rules.metric.broker.unclean_leader_elections', format: perMinute, icon: 'crown' },
  { kind: 'broker_metric', metric: 'produce_failed', title: 'rules.metric.broker.produce_failed', format: perMinute, icon: 'caution' },
  { kind: 'broker_metric', metric: 'fetch_failed', title: 'rules.metric.broker.fetch_failed', format: perMinute, icon: 'caution' },
  { kind: 'broker_metric', metric: 'bytes_rejected', title: 'rules.metric.broker.bytes_rejected', format: bytesPerSecond, icon: 'caution' },
  { kind: 'broker_metric', metric: 'under_replicated_partitions', title: 'rules.metric.broker.under_replicated_partitions', format: num, icon: 'copies' },
  { kind: 'broker_metric', metric: 'offline_partitions', title: 'rules.metric.broker.offline_partitions', format: num, icon: 'caution' },
  { kind: 'broker_metric', metric: 'messages_in', title: 'rules.metric.broker.messages_in', format: perSecond, icon: 'messages' },
];

/** The key of the series of a metric of a broker. */
export const brokerKey = (id: number, metric: string): string => `${id}|${metric}`;

/** The key of the series of a metric of a host. */
export const hostKey = (host: string, metric: string, item = ''): string => `${host}|${metric}|${item}`;

/** The curves of a host from the items its agent gave: the CPU, the memory, then each mount point, disk and interface. */
export function hostCurves(items: { metric: string; item?: string }[], limit = 8): { curves: CurveDef[]; cut: number } {
  const has = (metric: string) => items.some((i) => i.metric === metric);
  const itemsOf = (metric: string) => [...new Set(items.filter((i) => i.metric === metric && i.item).map((i) => i.item as string))].sort();
  const out: CurveDef[] = [];
  if (has('cpu_busy')) out.push({ kind: 'host_metric', metric: 'cpu_busy', title: 'metric.cpu_busy', format: ratio, ceil: 1, icon: 'cpu' });
  if (has('memory_used_ratio')) out.push({ kind: 'host_metric', metric: 'memory_used_ratio', title: 'metric.memory_used_ratio', format: ratio, ceil: 1, icon: 'memory' });
  let cut = 0;
  const each = (metric: string, make: (item: string) => CurveDef) => {
    const all = itemsOf(metric);
    out.push(...all.slice(0, limit).map(make));
    cut += Math.max(all.length - limit, 0);
  };
  each('fs_used_ratio', (item) => ({ kind: 'host_metric', metric: 'fs_used_ratio', item, title: 'metric.fs_used_ratio', format: ratio, ceil: 1, icon: 'disk', thresholds: hostDisk }));
  each('disk_read_bytes', (item) => ({ kind: 'host_metric', metric: 'disk_read_bytes', item, title: 'metric.disk_read_bytes', format: bytesPerSecond, icon: 'disk-read' }));
  each('disk_written_bytes', (item) => ({ kind: 'host_metric', metric: 'disk_written_bytes', item, title: 'metric.disk_written_bytes', format: bytesPerSecond, icon: 'disk-write' }));
  each('net_receive_bytes', (item) => ({ kind: 'host_metric', metric: 'net_receive_bytes', item, title: 'metric.net_receive_bytes', format: bytesPerSecond, icon: 'net-in' }));
  each('net_transmit_bytes', (item) => ({ kind: 'host_metric', metric: 'net_transmit_bytes', item, title: 'metric.net_transmit_bytes', format: bytesPerSecond, icon: 'net-out' }));
  return { curves: out, cut };
}

/** The unit of a metric of the rules, in words of the language of the screen (`requêtes/s`, `octets`): never the English of the server. */
export const unitWords = (unit: string): string => tk(`rules.unit.${unit}`, {}, unit);

/** Writes a value of a metric in its unit, for the figures that sit beside the curves. */
export function metricValue(unit: string, v: number): string {
  switch (unit) {
    case 'ratio':
      return ratio(v);
    case 'bytes':
      return bytes(v);
    case 'bytes/s':
      return bytesPerSecond(v);
    case 'ms':
      return milliseconds(v);
    case 'seconds':
      return duration(v * 1000);
    default:
      return `${rate(v)} ${unitWords(unit)}`;
  }
}
