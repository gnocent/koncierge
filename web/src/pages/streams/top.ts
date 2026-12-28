// The answer and the figures at the head of the list of the Streams applications. Pure: the words are given, no Svelte, no DOM, no
// clock. A figure that is not known is a dash with its reason, never 0, and « nothing to report » is said only when all of it was judged.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { StreamItem, StreamList } from '../../lib/api/ecosystem';
import { bytes } from '../../lib/format.ts';
import { LATE_MS, lateLevel } from '../../lib/groupFacts.ts';
import { DASH, kilo, span } from '../../lib/groupSay.ts';
import { departures, findingsOf, keptWhy, ordered, type Words } from './facts.ts';

export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

interface Input {
  list: StreamList;
  /** The reading or its pass is old: nothing is said green. */
  stale: boolean;
  narrow: boolean;
  words: Words;
}

const known = <T>(l: T[], of: (v: T) => number | null | undefined) => l.map(of).filter((v): v is number => v !== null && v !== undefined);
const sum = (l: number[]) => l.reduce((a, v) => a + v, 0);

export function topline({ list, stale, narrow, words }: Input): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const l = ordered(list.items);
  if (!l.length) return { verdict: { niveau: 'mute', nom: t('slist.top.none'), texte: '' }, items: [] };

  const why = !list.live ? t('slist.top.past') : list.computing ? t('slist.top.computing') : t('slist.top.unmeasured');
  const atLeast = (what: string, partial: boolean) => (partial ? t('slist.top.atLeast', { what }) : what);
  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}, bulle = why): TopItem =>
    valeur === null ? { id, testid: `streams-band-${id}`, valeur: DASH, libelle, indisponible: true, bulle } : { id, testid: `streams-band-${id}`, valeur, libelle, ...more };

  const found = (code: string) => l.filter((a) => findingsOf(a).some((f) => f.code === code));
  const stopped = found('stopped');

  const instances = (): TopItem => {
    const counts = known(l, (a) => (a.instances?.known ? a.instances.items?.length : null));
    if (!counts.length) return tile('instances', null, t('slist.top.instancesName'));
    const left = found('instances_left');
    const gone = sum(left.map((a) => findingsOf(a).find((f) => f.code === 'instances_left')!.count ?? 1));
    const label = gone ? (left.length === 1 ? tn('slist.top.goneFrom', gone, { name: left[0].name }) : tn('slist.top.gone', gone))
      : stopped.length ? tn('slist.top.without', stopped.length)
      : l.every(departures) ? t('slist.top.noneGone') : t('slist.top.goneUnknown');
    return tile('instances', tn('slist.top.instances', sum(counts)), atLeast(label, counts.length < l.length), gone ? { niveau: 'warn' } : {});
  };

  const unread = (): TopItem => {
    const lags = known(l, (a) => (a.lag_known ? a.lag : null));
    if (!lags.length) return tile('lag', null, t('slist.top.lagName'));
    const lag = sum(lags);
    const ages = known(l, (a) => a.behind_ms);
    const old = ages.length ? Math.max(...ages) : null;
    const allDated = l.every((a) => a.behind_ms != null || (a.lag_known && a.lag === 0));
    const label = old !== null && old >= LATE_MS ? t('slist.top.oldest', { d: span(old / 1000) }) : allDated ? t('slist.top.upToDate') : l.some((a) => a.behind_judged === false) ? t('slist.notJudged') : t('slist.top.noAge');
    const level = lateLevel(old);
    return tile('lag', t(lag === 1 ? 'slist.top.unread.one' : 'slist.top.unread.other', { v: kilo(lag) }), atLeast(label, lags.length < l.length), level === 'warn' || level === 'bad' ? { niveau: level } : {});
  };

  const kept = (): TopItem => {
    const sizes = known(l, (a) => a.kept_total);
    return tile('kept', sizes.length ? bytes(sum(sizes)) : null, atLeast(t('slist.top.kept'), !!sizes.length && sizes.length < l.length), {}, l.map((a) => keptWhy(a, words)).find(Boolean) ?? why);
  };

  const orphans = (): TopItem => {
    const o = list.orphans;
    const name = t('slist.top.orphansName');
    if (!o) return tile('orphans', null, name);
    if (!o.judged) {
      if (o.reason === 'short_history') return tile('orphans', t('slist.top.wait', { n: Math.max(1, 7 - o.history_days) }), t(narrow ? 'slist.top.waitWhy.short' : 'slist.top.waitWhy'));
      return tile('orphans', null, name, {}, o.reason === 'no_describe' ? t('slist.top.noDescribe') : o.reason === 'partial' ? t('slist.top.partial') : why);
    }
    if (!o.items.length) return tile('orphans', t('slist.top.noOrphan'), t('slist.top.allUsed'));
    const sizes = known(o.items, (i) => i.bytes);
    const size = sizes.length ? atLeast(bytes(sum(sizes)), sizes.length < o.items.length) : DASH;
    return tile('orphans', tn('slist.top.orphans', o.items.length), t(narrow ? 'slist.top.orphansSize.short' : 'slist.top.orphansSize', { size }), { niveau: 'warn' });
  };

  return { verdict: verdict(), items: [instances(), unread(), kept(), orphans()] };

  function verdict(): Verdict {
    const total = l.length;
    const wrong = l.filter((a) => findingsOf(a).length);
    const bad = wrong.filter((a) => findingsOf(a).some((f) => f.level === 'bad'));
    const others = (): string => (wrong.length > 1 ? tn('slist.top.and', wrong.length - 1, { name: wrong[0].name }) : wrong[0].name);
    if (stopped.length) {
      const more = wrong.length - stopped.length;
      return { niveau: 'bad', nom: tn('slist.top.stopped', stopped.length, { total }), texte: more ? tn('slist.top.also', more) : stopped[0].name };
    }
    if (bad.length) return { niveau: 'bad', nom: tn('slist.top.bad', wrong.length, { total }), texte: others() };
    if (wrong.length) return { niveau: 'warn', nom: tn('slist.top.warn', wrong.length), texte: others() };

    const blind = l.filter((a) => !a.findings).length;
    const unjudged: string[] = blind ? [tn('slist.unjudged.findings', blind)] : [];
    if (list.computing) unjudged.push(t('slist.unjudged.computing'));
    else {
      const count = (key: 'slist.unjudged.lag' | 'slist.unjudged.checks' | 'slist.unjudged.left', n: number) => n && unjudged.push(tn(key, n));
      count('slist.unjudged.lag', l.filter((a) => a.behind_ms == null && !(a.lag_known && a.lag === 0)).length);
      if (!list.live) unjudged.push(t('slist.unjudged.past'));
      else {
        count('slist.unjudged.checks', l.filter((a) => !a.checks).length);
        count('slist.unjudged.left', l.filter((a) => !departures(a)).length);
      }
    }
    return {
      // What is not judged is not said to be well: grey.
      niveau: stale || unjudged.length ? 'mute' : 'ok',
      nom: tn(list.live ? 'slist.top.run' : 'slist.top.then', total),
      texte: unjudged.length ? t('slist.top.unseen', { what: unjudged.join(', ') }) : t('slist.top.nothing'),
    };
  }
}
