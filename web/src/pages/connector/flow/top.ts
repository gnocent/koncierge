// The verdict and the figures at the head of the Flow tab of one connector. The head of the connector comes first, with its guards and its
// words: this one is never greener. Pure: the words are given, no Svelte, no DOM, no clock. A figure that is not known is a dash, never 0.
import type { Verdict } from '../../../components/frame/Indicators.svelte';
import type { Connector } from '../../../lib/api/ecosystem';
import { ageTone } from '../../../lib/connectSay.ts';
import { count, DASH, kilo, per, span, when } from '../../../lib/groupSay.ts';
import { idle, nobodyReads, pace, topline, unread, type Top, type TopItem, type Words } from '../top.ts';
import { allJudged, amount, isLate, otherReaders, topicsOf, unsent } from './facts.ts';
import { atLeast, lossDate } from './say.ts';
import { rowsOf } from './table.ts';

/** "com.splunk.kafka.connect.SplunkSinkConnector" gives "Splunk". */
export const externalName = (cls: string | undefined): string => ((cls ?? '').split('.').pop() ?? '').replace(/(Sink|Source)?Connector$/, '');

export function flowTop(args: { connector: Connector; now: number; narrow?: boolean; past?: boolean; read?: number; words: Words }): Top {
  const { connector: c, now, narrow = false, past = false, read: lastRead, words } = args;
  const { t, tn } = words;
  const head = topline(args);
  // At a past date the row is that of the other tabs.
  if (past) return head;

  const sink = c.type === 'sink';
  const failed = c.state === 'FAILED' || c.tasks.some((x) => x.state === 'FAILED');
  const topics = topicsOf(c);
  const made = amount((c.flows ?? []).map((f) => (f.read ? f.rate : undefined)));
  const taken = amount((c.flows ?? []).map((f) => (f.sink?.read ? f.sink.read_rate : undefined)));
  const produced = made.v, consumed = taken.v;
  // Nothing passes: every speed is known and is 0.
  const none = consumed === 0 && !taken.partial;
  const missing = (c.flows ?? []).some((f) => f.readers_partial) || !!c.readers_cut || (c.flows ?? []).some(unsent);
  const q = c.dlq?.topic ? c.dlq : undefined;
  const rejected = q && q.read && q.exists !== false && !q.stale ? q.in_24h : undefined;
  const lag = sink ? unread(c) : null;
  const behind = c.sink?.behind_ms ?? c.behind_ms;
  const system = c.outside?.system ?? 'other';
  // A system of no known family keeps the name its class gives it.
  const named = (system === 'other' && externalName(c.class)) || t(`cflow.system.${system}`);
  const short = system === 's3' ? t('cflow.system.s3.short') : named;

  const verdict = (): Verdict => {
    if (failed) {
      const nothing = sink ? none && !!lag : produced === 0 && !made.partial;
      if (!nothing) return head.verdict;
      const since = c.failed_since === undefined ? head.verdict.texte : t(c.failed_since_at_least ? 'cflow.top.sinceAtLeast' : 'cflow.top.since', { time: when(c.failed_since / 1000, now) });
      return { niveau: 'bad', nom: sink ? t('cflow.top.receivesNothing', { system: short }) : t('cflow.top.writesNothing'), texte: since };
    }
    // Paused, waiting, without a task, or not read since: the words of the head.
    if (c.state !== 'RUNNING' || idle(c) || lastRead !== undefined) return head.verdict;
    const loss = c.first_loss;
    if (loss?.lost) return { niveau: 'bad', nom: t('cflow.top.lostMessages', { system: named }), texte: loss.topic ?? '' };
    if (sink) {
      const is = pace(c);
      if (is === 'mute') {
        return lag === null
          ? { niveau: 'note', nom: t('cflow.top.receivesUnknown', { system: named }), texte: t('csheet.top.lagUnread') }
          : { niveau: 'note', nom: tn('cflow.top.ageUnknown', lag), texte: '' };
      }
      if (is === 'ok') {
        if (rejected) return { niveau: 'warn', nom: tn('cflow.top.rejected', rejected), texte: t('csheet.top.day') };
        if (q && rejected === undefined) return { niveau: 'note', nom: t('cflow.top.rejectsUnknown'), texte: '' };
        return { niveau: 'ok', nom: t('cflow.top.receivesAll', { system: named }), texte: t('csheet.top.noFailure') };
      }
      const age = atLeast(span((behind ?? 0) / 1000), rowsOf(c).some((r) => r.own && r.oldestOpen), words);
      if (none) return { niveau: is, nom: t('cflow.top.receivesNothing', { system: named }), texte: t('cflow.top.oldestWaits', { age }) };
      // The topics its own reader is late on; without the readers, those where something waits.
      const late = topics.filter((x) => isLate(x.own)).length || (c.flows ?? []).filter((f) => f.sink?.lag).length;
      return { niveau: is, nom: t('cflow.top.behind', { system: named, age }), texte: late ? tn('cflow.top.onTopics', late) : '' };
    }
    const nobody = nobodyReads(c).length;
    if (nobody) return { niveau: 'note', nom: nobody === topics.length ? t('cflow.top.nobodyReads') : tn('cflow.top.nobodyReadsSome', nobody), texte: '' };
    const late = c.others?.late ?? otherReaders(c).filter(isLate).length;
    if (late) return { niveau: 'warn', nom: atLeast(tn('cflow.top.lateReaders', late), missing, words), texte: '' };
    const known = topics.length > 0 && topics.every((x) => x.others.length > 0) && allJudged(c);
    return known ? { niveau: 'ok', nom: t('cflow.top.isRead'), texte: '' } : { niveau: 'note', nom: t('cflow.top.notAllKnown'), texte: '' };
  };

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    ...more, id, testid: `connector-flow-top-${id}`, valeur: valeur ?? DASH, libelle, ...(valeur === null ? { indisponible: true } : {}),
  });
  /** A tile of the head, under the name of this tab. */
  const same = (id: string): TopItem => ({ ...head.items.find((i) => i.id === id)!, testid: `connector-flow-top-${id}` });

  const loss = (): TopItem => {
    const l = c.first_loss;
    if (!l) return lag === 0 ? tile('loss', t('cflow.loss.nothing'), t('cflow.loss.nothingWaits')) : tile('loss', null, t('cflow.loss.unread'));
    if (l.lost) return tile('loss', t('cflow.loss.lost'), l.topic ?? '', { niveau: 'bad' });
    const more = l.bytes_too ? ` ${t('cflow.loss.bytesToo')}` : '';
    if (l.ms !== undefined) {
      const left = span(l.ms / 1000);
      const from = l.open ? t('cflow.loss.until', { date: lossDate({ ms: l.ms }, c.at / 1000, words) }) : t('cflow.loss.from', { date: when(c.at / 1000 + l.ms / 1000, now) });
      return tile('loss', l.open ? t('cflow.loss.atMost', { age: left }) : left, t('cflow.loss.left'),
        { bulle: from + more, ...(l.ms < 86_400_000 || none ? { niveau: 'bad' as const } : {}) });
    }
    if (l.reason === 'no_retention') return l.bytes_too ? tile('loss', t('cflow.loss.noDate'), t('cflow.loss.sizeLimit')) : tile('loss', t('cflow.loss.never'), t('cflow.loss.noLimit'));
    if (l.reason === 'compacted') return tile('loss', t('cflow.loss.never'), t('cflow.loss.compacted'));
    return tile('loss', null, t(l.reason === 'age_unknown' ? 'cflow.loss.ageUnknown' : 'cflow.loss.unread'));
  };

  const others = (): TopItem => {
    const o = c.others;
    if (!o) return tile('others', null, t('cflow.fig.othersUnknown'));
    if (!o.total) return tile('others', t('cflow.fig.noOther'), t('cflow.fig.butIt'));
    const partial = (c.flows ?? []).some((f) => f.readers_partial);
    return tile('others', atLeast(tn('cflow.fig.others', o.total), partial, words, true), o.late ? t('cflow.fig.lateAmong', { n: atLeast(count(o.late), partial, words, true) }) : t(allJudged(c) ? 'cflow.fig.upToDate' : 'cflow.fig.notAllJudged'));
  };

  const producers = (): TopItem => c.producers === undefined
    ? tile('producers', null, t('cflow.fig.producersUnknown'))
    : tile('producers', tn('cflow.fig.producers', c.producers), topics.length > 1 ? tn('cflow.fig.ofTopics', topics.length) : t('cflow.fig.ofTopic'));

  let items: TopItem[];
  if (sink) {
    const rate = none && produced
      ? tile('rate', atLeast(t('csheet.top.rate', { v: per(produced) }), made.partial, words, true), t('cflow.fig.noneRead'), { niveau: 'bad' })
      : consumed === null || (consumed === 0 && taken.partial) ? tile('rate', null, t('csheet.top.readUnknown'))
      : tile('rate', atLeast(t('csheet.top.rate', { v: per(consumed) }), taken.partial, words, true), t('cflow.fig.readOf', { v: produced === null ? DASH : atLeast(per(produced), made.partial, words, true) }));
    // What was rejected takes the place of the producers.
    const queue = rejected || (q && rejected === undefined) ? same('dlq') : undefined;
    items = [same('lag'), loss(), rate, others(), ...(queue ? [queue] : narrow && !(failed && none) ? [] : [producers()])];
  } else {
    const flows = c.flows ?? [];
    const all = (values: (number | undefined)[]) => { const a = amount(values); return a.partial ? null : a.v; };
    const kept = all(flows.map((f) => f.kept));
    const partitions = all(flows.map((f) => f.partitions));
    items = [
      produced !== null && made.partial
        ? tile('rate', produced === 0 ? null : atLeast(t('csheet.top.rate', { v: per(produced) }), true, words, true), t(produced === 0 ? 'csheet.top.rateUnknown' : 'csheet.top.written'))
        : same('rate'),
      tile('kept', kept === null ? null : tn('cflow.fig.messages', kept, { v: kilo(kept) }), t(kept === null ? 'cflow.fig.keptUnknown' : flows.every((f) => f.compacted) ? 'cflow.fig.keptOnePerKey' : 'cflow.fig.kept')),
      tile('topics', flows.length ? tn('cflow.fig.topics', flows.length) : null, partitions === null ? t('cflow.fig.partitionsUnknown') : tn('cflow.fig.partitions', partitions)),
    ];
  }
  return { verdict: verdict(), items };
}
