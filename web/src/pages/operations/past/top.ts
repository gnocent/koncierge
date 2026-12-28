// The verdict, the figures and the advice at the head of History: what was not declared comes first, then what failed. Pure: the words
// are given, no Svelte, no DOM, no clock.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { OperationList } from '../../../lib/api/operations';
import { count, endedAt, when } from '../../../lib/groupSay.ts';
import type { Row, Words } from './rows.ts';

export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };
/** `name`: the object the advice is about, to be said in bold. */
export interface Top { verdict: Verdict; items: TopItem[]; todo: string; name?: string }

/** `rows`: those of the period, before any filter; `now`: the date of the view; `stale`: the time of the reading shown, the next one having failed. Null: nothing happened, the screen says so. */
export function topline(list: OperationList, rows: Row[], now: number, words: Words, stale?: number): Top | null {
  const { t, tn } = words;
  if (!rows.length) return null;
  const of = (origin: Row['origin']) => rows.filter((r) => r.origin === origin);
  const declared = of('declared'), jobs = of('job'), seen = of('seen'), outside = list.outside ?? [];
  const failed = jobs.filter((r) => r.failed);
  const tile = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `operations-figure-${id}`, valeur, libelle, ...more });

  const off = declared.filter((r) => r.cancelled).length;
  const active = declared.filter((r) => r.op?.state === 'active').length;
  const items = [
    tile('declared', tn('opb.h.fig.declared', declared.length), off ? tn('opb.h.fig.cancelled', off) : active ? t('opb.h.fig.running', { n: active }) : declared.length ? t('opb.h.fig.allEnded') : ''),
    tile('jobs', t('opb.h.fig.jobs', { n: count(jobs.length) }), t('opb.h.fig.jobs.why')),
  ];
  if (failed.length) items.push(tile('failed', t('opb.h.fig.failed', { n: count(failed.length) }), tn('opb.h.fig.failed.why', failed.reduce((s, r) => s + r.failed, 0)), { niveau: 'bad' }));
  if (list.outside_missing) items.push(tile('outside', '–', t('opb.h.fig.outside'), { indisponible: true, bulle: t('opb.h.fig.outside.missing') }));
  else if (outside.length) items.push(tile('outside', tn('opb.fig.partitions', list.outside_partitions ?? outside.reduce((s, o) => s + (o.partitions ?? o.count), 0)), t('opb.h.fig.outside')));

  const last = seen[0];
  // The restarts of each broker that nobody declared, the most restarted first.
  const times = new Map<number, number>();
  for (const r of seen.flatMap((x) => x.seen!.restarts)) times.set(r.broker, (times.get(r.broker) ?? 0) + 1);
  const most = [...times].sort((a, b) => b[1] - a[1])[0];
  // One line may hold the restarts of several brokers: the word counts restarts, those left out of the list too, and the text says the line.
  const restarts = tn('opb.h.verdict.seen', [...times.values()].reduce((s, n) => s + n, 0) + (list.seen_more ?? 0));
  const at = (ms: number) => when(ms / 1000, now / 1000);

  // An operation that ended badly, then what keeps « nothing to review » from being said.
  const review = declared.filter((r) => r.state.level === 'warn');
  const bare = declared.filter((r) => r.op && !r.cancelled && !r.state.level && r.op.state !== 'active' && !r.op.reported);
  const found: Verdict | undefined = last
    ? { niveau: 'warn', nom: restarts, texte: seen.length > 1 ? t('opb.h.verdict.seen.last', { name: last.short, time: at(last.from) }) : t('opb.h.verdict.seen.only', { name: last.short, time: at(last.from) }) }
    : failed.length
      ? { niveau: 'bad', nom: tn('opb.h.verdict.failed', failed.length), texte: t('opb.h.verdict.failed.last', { name: failed[0].what, time: at(failed[0].from) }) }
      : review.length
        ? { niveau: 'warn', nom: tn('opb.h.verdict.review', review.length), texte: t('opb.h.verdict.review.last', { name: review[0].what, time: at(review[0].from) }) }
        : undefined;
  if (stale !== undefined) {
    const time = at(stale);
    const verdict: Verdict = found
      ? { ...found, texte: `${found.texte}, ${t('opb.h.stale.short', { time })}` }
      : { niveau: 'mute', nom: t('opb.h.stale', { time }), texte: t('opb.h.stale.why') };
    return { verdict, items, todo: t('opb.h.todo.stale') };
  }
  const unread = list.seen_journal_missing ? t('opb.h.limit.journal') : list.jobs_more ? t('opb.h.limit.jobs') : undefined;
  const verdict: Verdict = found
    ?? (unread
      ? { niveau: 'mute', nom: t('opb.h.verdict.partial'), texte: unread }
      : bare.length
        ? { niveau: 'mute', nom: tn('opb.h.verdict.noReport', bare.length), texte: t('opb.h.verdict.noReport.why') }
        : { niveau: 'mute', nom: t('opb.h.verdict.none'), texte: t('opb.h.verdict.none.why', { when: endedAt(rows[0].from / 1000, now / 1000) }) });
  const todo = last
    ? most[1] > 1
      ? t('opb.h.todo.again', { name: t('opb.broker', { id: most[0] }), n: most[1] })
      : t('opb.h.todo.who', { name: t('opb.broker', { id: most[0] }) })
    : failed.length ? t('opb.h.todo.failed', { name: failed[0].what })
    : review.length ? t('opb.h.todo.review', { name: review[0].what, state: review[0].state.words })
    : unread ? t('opb.h.todo.partial')
    : bare.length ? t('opb.h.todo.noReport', { name: bare[0].what })
    : t('opb.h.todo.none');
  const name = last ? t('opb.broker', { id: most[0] }) : (failed[0] ?? review[0])?.what ?? (unread ? undefined : bare[0]?.what);
  return { verdict, items, todo, ...(name ? { name } : {}) };
}

type Level = 'ok' | 'warn' | 'bad' | 'mute';

/** The pill of History: the level of what goes on now wins over its own, but is never green over what was not read, nor at a past date. */
export function pillOf({ own, now, unread, past }: { own: Level; now: Level | undefined; unread: boolean; past: boolean }): Level {
  const level = now ?? own;
  return level === 'ok' && (unread || past) ? 'mute' : level;
}
