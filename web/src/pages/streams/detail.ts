// « Que faire ? » of the list: one sentence, for the application that comes first. Pure: the words are given.
import type { StreamFinding, StreamItem } from '../../lib/api/ecosystem';
import { keepsUp } from '../../lib/groupFacts.ts';
import { kilo, span } from '../../lib/groupSay.ts';
import { bare } from '../../lib/streamsDraw.ts';
import { findingsOf, type Words } from './facts.ts';

/** The name of the state a finding is about, without the application and the suffix. */
const store = (a: StreamItem, f: StreamFinding, { t }: Words) => (f.topic ? bare(f.topic, a.name, t) : '?');

/** `names` receives the application, the store and the group the sentence cites. */
export function todo(a: StreamItem | undefined, words: Words, names: string[] = []): string {
  const { t, tn } = words;
  const f = a && findingsOf(a)[0];
  if (!a || !f) return t('slist.todo.none');
  const name = a.name;
  names.push(name, ...(f.topic ? [store(a, f, words)] : []), ...(f.group ? [f.group] : []));
  switch (f.code) {
    case 'stopped':
      return a.lag_known ? tn('slist.todo.stopped', a.lag, { name, lag: kilo(a.lag) }) : t('slist.todo.stopped.noLag', { name });
    case 'one_copy': {
      const n = a.checks?.find((c) => c.check === 'one_copy' && c.topic === f.topic)?.copies;
      return n ? tn('slist.todo.oneCopy', n, { store: store(a, f, words), name }) : t('slist.todo.oneCopy.bare', { store: store(a, f, words), name });
    }
    case 'behind':
      return keepsUp(a.read, a.produced) === false ? t('slist.todo.slower', { name }) : t('slist.todo.behind', { name, d: span(f.value === undefined ? null : f.value / 1000) });
    case 'rising':
      return t('slist.todo.rising', { name, n: f.step ?? 0 });
    case 'instances_left':
      return t('slist.todo.left', { name });
    case 'foreign_reader':
      return t('slist.todo.foreign', { name, group: f.group ?? '' });
    case 'repart_stuck':
      return t('slist.todo.stuck', { name, store: store(a, f, words) });
    case 'not_compacted':
      return t('slist.todo.raw', { name, store: store(a, f, words) });
  }
}
