// The table of the list of the connectors: its columns and the facts of a row. The server sorts and pages: a sort is one of its keys, with no
// direction to choose. Pure: no Svelte, no DOM, no clock, no sentence and no colour.
import type { ConnectorItem, ConnectSort } from '../../lib/api/ecosystem';
import type { Fold } from '../../lib/tablePick';
import { ageTone, type AgeTone } from '../../lib/connectSay.ts';

export type Col = 'name' | 'state' | 'type' | 'tasks' | 'workers' | 'topics' | 'lag' | 'failures' | 'class' | 'rejects';

export interface ColSpec { id: Col; sort?: ConnectSort; num?: boolean; fold?: Fold }

export const COLUMNS: readonly ColSpec[] = [
  { id: 'name', sort: 'name' },
  { id: 'state', sort: 'health' },
  { id: 'type', fold: true },
  { id: 'tasks', sort: 'failed_tasks', num: true, fold: true },
  // The right column says it of the chosen one: a narrow screen does without.
  { id: 'workers', fold: true },
  { id: 'topics', fold: true },
  { id: 'lag', sort: 'lag', num: true },
  { id: 'failures', sort: 'failures', num: true, fold: true },
  { id: 'class', fold: 'always' },
  { id: 'rejects', num: true, fold: 'always' },
];

export interface Facts {
  running: number;
  tasks: number;
  /** The first two workers that hold a task, without the port of Connect, and how many more. */
  workers: string[];
  moreWorkers: number;
  topic: string | null;
  moreTopics: number;
  /** null: not known, or a source: never 0. */
  lag: number | null;
  lagTone: AgeTone | null;
  rejects: number | null;
}

export function facts(c: ConnectorItem): Facts {
  const workers = [...new Set(c.tasks.flatMap((k) => (k.worker ? [k.worker.replace(/:8083$/, '')] : [])))];
  return {
    running: c.tasks.filter((k) => k.state === 'RUNNING').length,
    tasks: c.tasks.length,
    workers: workers.slice(0, 2),
    moreWorkers: Math.max(0, workers.length - 2),
    topic: c.topics[0] ?? null,
    moreTopics: Math.max(0, c.topics_total - 1),
    lag: c.lag ?? null,
    // A sink that was paused or stopped on purpose is not late.
    lagTone: c.health === 'PAUSED' || c.state === 'STOPPED' ? null : ageTone(c.behind_ms),
    // A series that does not reach now is not read: 0 is not none.
    rejects: c.dlq && !c.dlq.stale ? c.dlq.in_24h : null,
  };
}
