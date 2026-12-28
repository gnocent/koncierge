// The answer and the figures at the head of the page of a Streams application. Pure: the words are given, no Svelte, no DOM, no
// clock. A figure that is not known is a dash with its reason, never 0.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { StreamApp } from '../../lib/api/ecosystem';
import { backRange } from '../../lib/streamsBack.ts';
import { bytes, dateTime } from '../../lib/format.ts';
import { LATE_MS, lateLevel } from '../../lib/groupFacts.ts';
import { DASH, kilo, span, when } from '../../lib/groupSay.ts';
import { verdict, viewAt, type Words } from './facts.ts';

export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

interface Input {
  app: StreamApp;
  /** The reading or its pass is old: nothing is said green. */
  stale: boolean;
  narrow: boolean;
  words: Words;
}

export function topline({ app, stale, narrow, words }: Input): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const why = !app.live ? t('sapp.top.past') : app.computing ? t('sapp.top.computing') : t('sapp.top.unmeasured');
  const cause = (code?: string) => (code ? t(`streams.why.${code}` as never) : why);
  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}, bulle = why): TopItem =>
    valeur === null ? { id, testid: `stream-ind-${id}`, valeur: DASH, libelle, indisponible: true, bulle } : { id, testid: `stream-ind-${id}`, valeur, libelle, ...more };

  const instances = (): TopItem => {
    const i = app.instances;
    if (!i?.known || !i.items) return tile('instances', null, t('sapp.top.instancesName'), {}, cause(i?.why));
    const here = i.items.length;
    const machines = new Set(i.items.map((x) => x.host).filter(Boolean)).size;
    const left = app.findings?.find((f) => f.code === 'instances_left');
    const value = here ? tn('sapp.top.instances', here) : t('sapp.top.noInstance');
    // Between which dates they left, in the bubble of « 4 before ».
    const gone = () => ({ bulle: i.before.drop_from ? t('streams.mach.left', { a: dateTime(i.before.drop_from), b: dateTime(i.before.drop_to) }) : t('streams.mach.leftUnknown') });
    if (!here) return tile('instances', value, t('sapp.top.nothingRead'), { niveau: 'bad' });
    if (left) {
      const n = left.before ?? i.before.count;
      const label = left.since ? t('sapp.top.wereAt', { n, time: when(left.since / 1000, viewAt(app)) }) : t('sapp.top.were', { n });
      return tile('instances', value, label, { niveau: 'warn', ...gone() });
    }
    // A drop too old to be a finding is still said, in grey.
    if (i.before.state === 'dropped') return tile('instances', value, t('sapp.top.were', { n: i.before.count }), gone());
    // Why the count of before is not told, in the bubble.
    const cause_ = ['short_history', 'too_many', 'unreadable'].includes(i.before.why ?? '') ? i.before.why : 'unknown';
    const habit = i.before.state === 'unknown' && !i.past ? { bulle: t(`streams.mach.noHabit.${cause_}` as never) } : {};
    return tile('instances', value, machines ? tn('sapp.top.machines', machines) : t('sapp.top.instancesName'), habit);
  };

  const unread = (): TopItem => {
    if (!app.lag_known) return tile('lag', null, t('sapp.top.lagName'));
    const age = app.behind_ms ?? null;
    const label = age !== null && age >= LATE_MS ? t('sapp.top.oldest', { d: span(age / 1000) }) : age !== null || app.lag === 0 ? t('sapp.top.upToDate') : t('sapp.top.noAge');
    const level = lateLevel(age);
    return tile('lag', t(app.lag === 1 ? 'sapp.top.unread.one' : 'sapp.top.unread.other', { v: kilo(app.lag) }), label, {
      ...(level === 'warn' || level === 'bad' ? { niveau: level } : {}),
      ...(app.live ? {} : { bulle: t('sapp.top.pastLag') }),
    });
  };

  const stateless = !app.computing && !app.stores.length;

  const kept = (): TopItem => {
    if (stateless) return tile('kept', t('sapp.top.noState'), t('sapp.top.nothingBack'));
    const k = app.kept_state;
    if (!k || k.total === null) return tile('kept', null, t('sapp.top.keptName'), {}, cause(k?.why));
    const min = k.copies_min ?? 0, max = k.copies_max ?? 0;
    const copies = !max ? t('sapp.top.keptName') : min === max ? tn('sapp.top.copies', max) : tn('sapp.top.copiesRange', max, { min });
    return tile('kept', t('sapp.top.kept', { size: k.complete === false ? t('slist.atLeast', { n: bytes(k.total) }) : bytes(k.total) }), copies);
  };

  const restore = (): TopItem => {
    const label = t(narrow ? 'sapp.top.back.short' : 'sapp.top.back');
    const all = app.estimates;
    if (!all) return { id: 'restore', testid: 'stream-ind-restore', valeur: t('sapp.top.backUnknown'), libelle: label, bulle: why };
    const mine = all.filter((e) => e.id === '' && e.known);
    const ranges = (mine.length ? mine : all.filter((e) => e.known)).flatMap((e) => [e.min_ms, e.max_ms]).filter((v): v is number => v !== undefined);
    if (ranges.length) return tile('restore', backRange({ lo_ms: Math.min(...ranges), hi_ms: Math.max(...ranges) }, t('sapp.top.backTo')), label);
    const bulle = all.some((e) => e.reason === 'no_restore') ? t('sapp.top.noRestore') : why;
    return { id: 'restore', testid: 'stream-ind-restore', valeur: t('sapp.top.backUnknown'), libelle: label, bulle };
  };

  const steps = (): TopItem => {
    const n = app.subtopologies.length;
    // No internal topic was found: the one empty sub-topology says nothing.
    if (n <= 1 && !app.stores.length) return tile('subs', null, t('sapp.top.stepsName'), {}, t('streams.blind.structure_unknown'));
    return tile('subs', tn('sapp.top.steps', n), t('sapp.top.unseen'), { bulle: app.blind.map((b) => t(`streams.blind.${b}` as never)).join(' ') });
  };

  return {
    verdict: verdict(app, stale, words),
    // At a past date no duration of a return is told, and without a store there is none.
    items: [instances(), unread(), kept(), ...(app.live && !stateless ? [restore()] : []), steps()],
  };
}
