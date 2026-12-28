// The addresses of the tabs of a topic: what is chosen (`lu=`), and where the older
// addresses go. Pure: no Svelte, no router.

export type TopicChoice =
  | { kind: 'partition'; key: string }
  | { kind: 'setting'; key: string }
  | { kind: 'change'; key: string }
  | { kind: 'group'; key: string }
  | { kind: 'broker'; key: string }
  | { kind: 'rack'; key: string }
  | { kind: 'kept' }
  | { kind: 'topic' }
  | { kind: 'split' }
  | { kind: 'messages' };

export const writeChoice = (c: TopicChoice): string => ('key' in c ? `${c.kind}:${c.key}` : c.kind);

/** The choice an address holds; null when it holds none or an unknown one. Whether the object exists is for the tab to say. */
export function readChoice(value: string | null | undefined): TopicChoice | null {
  if (value === 'split' || value === 'messages' || value === 'kept' || value === 'topic') return { kind: value };
  const cut = value?.indexOf(':') ?? -1;
  if (!value || cut < 0) return null;
  const kind = value.slice(0, cut);
  const key = value.slice(cut + 1);
  if (kind === 'partition' || kind === 'broker') return /^\d+$/.test(key) ? { kind, key } : null;
  return (kind === 'setting' || kind === 'change' || kind === 'group' || kind === 'rack') && key ? { kind, key } : null;
}

/** The partition an address names, by `partition=` or by the choice. */
export function topicPartition(q: URLSearchParams): string | undefined {
  const c = readChoice(q.get('lu'));
  return q.get('partition') ?? (c?.kind === 'partition' ? c.key : undefined);
}

/**
 * What to set on the address of an older screen (null removes a parameter); null when it stays.
 * `tabs` holds the tabs already redrawn: the address of the others does not move.
 */
export function topicRedirect(q: URLSearchParams, tabs: object): Record<string, string | null> | null {
  // The first tab has no `tab` in its address.
  const tab = q.get('tab') || 'summary';
  if (!Object.hasOwn(tabs, tab)) return null;
  const view = q.get('view');
  const n = q.get('partition');
  const set: Record<string, string | null> = {};
  const leave = (to: Record<string, string> = {}) => Object.assign(set, { view: null }, to);
  const choose = () => Object.assign(set, { partition: null, lu: writeChoice({ kind: 'partition', key: n! }) });
  const reader = q.get('reader');
  if (tab === 'summary') {
    if (view === 'fil') leave();
    if (reader) Object.assign(set, { reader: null, lu: writeChoice({ kind: 'group', key: reader }) });
  } else if (tab === 'partitions') {
    if (view === 'placement') leave();
    else if (view === 'balance') leave({ by: 'size' });
    else if (view === 'table') leave({ form: 'table' });
    if (n) choose();
  } else if (tab === 'consumers') {
    if (view === 'table') leave({ form: 'table' });
    else if (view === 'flow') leave();
  } else if (tab === 'config') {
    if (view === 'retention') leave();
    else if (view === 'list') leave({ form: 'table' });
  } else if (tab === 'activity' && view !== 'curves') {
    if (view === 'feed' || view === 'changes' || view === 'old') leave();
    else if (view === 'history') leave({ parts: '1' });
    if (n) {
      choose();
      set.parts = '1';
    }
  }
  return Object.keys(set).length ? set : null;
}
