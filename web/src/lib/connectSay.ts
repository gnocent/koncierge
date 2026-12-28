// What the screens of Connect say of a task, of the cause of its failure and of an age. Pure: the words are given, no Svelte, no DOM.
import type { ConnectOutside, ConnectorDLQ } from './api/ecosystem';
import type { t } from './i18n';

export interface SayWords { t: typeof t }
export type AgeTone = 'ok' | 'warn' | 'bad';

/** The tone of the age of the oldest message not read; null when it is not known, which is not « up to date ». */
export function ageTone(ms: number | null | undefined): AgeTone | null {
  if (ms === null || ms === undefined) return null;
  return ms >= 300_000 ? 'bad' : ms >= 60_000 ? 'warn' : 'ok';
}

/** The name of the system at the other end; null for a connector whose settings were never read. */
export function outsideOf(outside: ConnectOutside | undefined, { t }: SayWords): string | null {
  return outside ? t(`csay.system.${outside.system}`) : null;
}

const STATES = { RUNNING: 'running', FAILED: 'failed', PAUSED: 'paused', STOPPED: 'stopped', UNASSIGNED: 'unassigned', RESTARTING: 'restarting' } as const;

/** The word of the state of a task; one that is not listed is said as Connect says it. */
export function taskWord(state: string, { t }: SayWords): string {
  const word = STATES[state as keyof typeof STATES];
  return word ? t(`csay.task.${word}`) : state;
}

/** The codes whose phrase names the setting when there is one. */
const NAMING = ['unreadable_message', 'message_too_large', 'plugin_missing', 'topic_missing', 'target_auth', 'invalid_config', 'target_missing'] as const;
const PLAIN = ['schema_incompatible', 'kafka_acl', 'timeout', 'target_unreachable', 'target_rejected', 'data_conversion'] as const;

/** « Que faire ? » for a cause. `task`: its number; absent or -1: the connector itself. A code not known here sends to the trace. */
export function advice(cause: string | undefined, setting: string | undefined, outside: ConnectOutside | undefined, task: number | undefined, { t }: SayWords): string {
  const one = task !== undefined && task >= 0;
  const vars = { id: one ? task : '', redo: one ? t('csay.redo.task', { id: task }) : t('csay.redo.connector'), setting: setting ?? '' };
  const naming = NAMING.find((c) => c === cause);
  if (naming === 'target_missing') {
    const system = outside?.system ?? 'other';
    // Only the bucket of S3 is the name of what is missing: the place of another system is where it was looked for.
    const create = system === 's3' && outside?.place ? t('csay.create.bucket', { place: outside.place }) : t(`csay.create.${system}`);
    return t(setting ? 'csay.do.target_missing.set' : 'csay.do.target_missing', { ...vars, create });
  }
  if (naming) return t(setting ? `csay.do.${naming}.set` : `csay.do.${naming}`, vars);
  const plain = PLAIN.find((c) => c === cause);
  if (plain) return t(`csay.do.${plain}`, { ...vars, place: outside?.place ?? t('csay.target') });
  return t(one ? 'csay.do.unknown.task' : 'csay.do.unknown', vars);
}

/** The bubble of the count of rejects of a connector: whether it goes on, and the connectors that share its queue. Absent when the queue is not read or says nothing. */
export function rejectsTip(q: ConnectorDLQ | undefined, { t }: SayWords): string | undefined {
  if (!q || q.stale) return undefined;
  const shared = q.shared_with ?? [];
  const more = (q.shared_total ?? shared.length) - shared.length;
  return [
    q.in_24h > 0 ? (q.in_1h > 0 ? t('clist.rejects.hour', { n: q.in_1h }) : t('clist.rejects.none')) : undefined,
    shared.length ? t('clist.rejects.shared', { names: shared.join(', ') + (more > 0 ? ` +${more}` : '') }) : undefined,
  ].filter(Boolean).join(' · ') || undefined;
}
