// The band of the page of one connector, worked out from the sheet already read (tasks, group of the sink, dead letter queue): no other
// reading. The figures are plain values, the words are the page's. A figure the sheet does not carry is `null`, never a 0: the page draws a dash.
import type { Connector } from './api';
import type { Niveau } from './frame.svelte';

export interface ConnectorFigure {
  id: 'tasks' | 'failed' | 'rate' | 'lag' | 'dlq' | 'restart';
  /** Absent from the sheet: drawn as a dash. */
  value: number | null;
  /** The total of the tasks (the tile of the tasks only). */
  of?: number;
  /** A sink without a dead letter queue set (the tile of the queue only). */
  noQueue?: boolean;
  niveau: Niveau;
  /** The pane of the page that explains the figure. */
  pane: 'summary' | 'flow' | 'history';
}

type Source = Pick<Connector, 'type' | 'tasks' | 'task_states' | 'sink' | 'dlq'> & Partial<Pick<Connector, 'flows'>>;

export function connectorFigures(c: Source): ConnectorFigure[] {
  const total = c.tasks?.length ?? 0;
  const running = (c.tasks ?? []).filter((x) => x.state === 'RUNNING').length;
  const failed = (c.tasks ?? []).filter((x) => x.state === 'FAILED').length;
  const rated = (c.flows ?? []).filter((f) => f.read && f.rate !== undefined);
  const rate = rated.length ? rated.reduce((n, f) => n + (f.rate ?? 0), 0) : undefined;
  const out: ConnectorFigure[] = [
    { id: 'tasks', value: running, of: total, niveau: total === 0 ? 'mute' : running === total ? 'ok' : 'warn', pane: 'summary' },
    { id: 'failed', value: failed, niveau: failed > 0 ? 'bad' : 'ok', pane: 'summary' },
    // The rate: the sum of the rates of the topics the collection holds a series for (an estimate for a source), none when no topic is read.
    { id: 'rate', value: rate ?? null, niveau: rate === undefined ? 'mute' : 'ok', pane: 'flow' },
  ];
  if (c.type === 'sink') {
    // The lag: the sum over the topics whose group the collection read; else what the sheet of the sink says.
    const lagged = (c.flows ?? []).filter((f) => f.sink?.read && f.sink.lag !== undefined);
    const lag = lagged.length ? lagged.reduce((n, f) => n + (f.sink?.lag ?? 0), 0) : c.sink?.read ? c.sink.lag : undefined;
    out.push({ id: 'lag', value: lag ?? null, niveau: lag === undefined ? 'mute' : lag > 0 ? 'warn' : 'ok', pane: 'flow' });
    const q = c.dlq;
    const counted = !!q?.topic && q.read && q.exists !== false && !q.stale;
    out.push({ id: 'dlq', value: counted ? q!.in_24h : null, noQueue: !q?.topic, niveau: !counted ? 'mute' : q!.in_24h > 0 ? 'warn' : 'ok', pane: 'flow' });
  }
  out.push({ id: 'restart', value: null, niveau: 'mute', pane: 'history' });
  return out;
}
