// The answer and the figures at the head of the Configuration tab of a topic: the first case that applies. Pure: the words are
// given, no Svelte, no DOM, no clock. A figure that is not known is a dash with its reason, never 0.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import { bytes } from '../../../lib/format.ts';
import { count, DASH, span, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import { onlyCompacts, type SettingsFacts } from './facts.ts';
import { settingSay, valueSay } from './say.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

interface Input {
  facts: SettingsFacts;
  /** When the cluster was last read (s), if it cannot be reached. */
  stale?: number;
  /** The hour it is (s), for a reading of another day. */
  now?: number;
  past?: boolean;
  words: Words;
}

export function topline({ facts, stale, now, past, words }: Input): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const { setMs, limit, early, eaten, erased, erasedInMs, reader, state, soon, compact, erase, low, high, mine, settings, refused } = facts;
  const n = facts.partitions.length;
  const lasts = (ms: number) => span(ms / 1000);
  const set = setMs === null ? null : setMs < 0 ? t('tset.top.noLimit') : lasts(setMs);
  const blocked = settings.find((s) => s.key === 'min.insync.replicas' && s.effect?.code === 'none_may_stop');
  const { refusing, unreachable } = facts;
  // A setting at fault is named before anything calm is said.
  const named = (level: 'warn' | 'bad'): Verdict | null => {
    const s = settings.find((x) => x.level === level);
    return s ? { niveau: level, nom: settingSay(s, facts, words).says, texte: `${s.key} = ${valueSay(s, s.key, words)}` } : null;
  };

  const verdict = ((): Verdict => {
    if (stale !== undefined) return { niveau: 'warn', nom: t('tset.top.unreachable'), texte: t('tset.top.lastRead', { time: when(stale, now ?? stale) }) };
    // « Erased unread » only when it is proven; before that, the time left.
    const slow = eaten ?? reader;
    const why = slow ? t('tset.top.eatenWhy', { d: lasts(slow.behind_ms) }) : t('tset.top.takenWhy');
    if (erased) return { niveau: 'bad', nom: t('tset.top.erased'), texte: why };
    if (eaten) return { niveau: 'bad', nom: erasedInMs === null ? t('tset.top.eaten') : t('tset.top.erasedIn', { d: lasts(erasedInMs) }), texte: why };
    if (refusing) return { niveau: 'bad', nom: t('tset.top.refusing'), texte: tn('tset.top.refusingWhy', facts.minIsr!, { rf: facts.replication! }) };
    if (unreachable) return { niveau: 'warn', nom: t('tset.top.minUnheld'), texte: tn('tset.top.refusingWhy', facts.minIsr!, { rf: facts.replication! }) };
    const bad = named('bad');
    if (bad) return bad;
    if (blocked) return { niveau: 'warn', nom: t('tset.top.blocked'), texte: tn('tset.top.blockedWhy', facts.minIsr ?? 0, { rf: facts.replication ?? DASH }) };
    if (early && set !== null) return { niveau: 'warn', nom: t('tset.top.early', { d: set }), texte: tn('tset.top.earlyOf', early, { total: count(n) }) };
    const warned = named('warn');
    if (warned) return warned;
    const setTo = set === null ? '' : setMs! < 0 ? t('tset.top.noTimeLimit') : t('tset.top.setTo', { d: set });
    if (state === 'unread') return { niveau: 'mute', nom: t('tset.top.unread'), texte: t('tset.top.unreadWhy') };
    if (state === 'empty') return { niveau: 'mute', nom: t('tset.top.empty'), texte: limit !== null && limit >= 0 ? t('tset.top.setBoth', { set: setTo, size: bytes(limit) }) : setTo };
    if (onlyCompacts(facts)) return { niveau: 'mute', nom: t('tset.top.compacted'), texte: t('tset.top.compactedWhy') };
    if (state === 'no_rate') return { niveau: 'mute', nom: t('tset.top.reached'), texte: t('tset.top.noRate') };
    if (soon) {
      const when = t('tset.top.soonIn', { d: lasts(soon.inMs) });
      const texte = soon.keptMs === null ? when : `${when}, ${t('tset.top.thenKeeps', { d: lasts(soon.keptMs) })}`;
      return { niveau: 'warn', nom: setMs !== null && setMs > 0 ? t('tset.top.soon', { d: set! }) : t('tset.top.soonAlone'), texte };
    }
    if (state === 'not_yet') return { niveau: 'mute', nom: t('tset.top.notYet'), texte: setTo };
    const partly = facts.unknown > 0 ? tn('tset.top.partly', n - facts.unknown, { total: count(n) }) : '';
    if (compact) {
      const timed = setMs !== null && setMs > 0;
      return { niveau: 'mute', nom: timed ? t('tset.top.compactErased', { d: set! }) : t('tset.top.compactSized'), texte: partly || t('tset.top.oldErased') };
    }
    // Green only says what was measured.
    if (!facts.measured || setMs === null) {
      const why = t(past ? 'tset.top.pastWhy' : 'tset.top.unmeasuredWhy');
      return { niveau: 'mute', nom: set === null ? t('tset.top.unmeasured') : t('tset.top.setTo', { d: set }), texte: why };
    }
    if (partly) return { niveau: 'mute', nom: set === null ? t('tset.top.unmeasured') : t('tset.top.setTo', { d: set }), texte: partly };
    if (setMs < 0 && limit !== null && limit >= 0) return { niveau: 'ok', nom: t('tset.top.bySize'), texte: tn('tset.top.over', n) };
    if (setMs < 0) return { niveau: 'ok', nom: t('tset.top.nothing'), texte: tn('tset.top.over', n) };
    return { niveau: 'ok', nom: t('tset.top.kept', { d: set! }), texte: tn('tset.top.over', n) };
  })();

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `topic-settings-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: t('tset.top.notMeasured'), niveau: undefined } : {}),
  });

  const kept = low === null || high === null ? null : lasts(low) === lasts(high) ? lasts(low) : t('tset.top.range', { from: lasts(low), to: lasts(high) });
  const { minIsr, replication } = facts;
  const unread = state === 'unread' ? t('tset.top.notRead') : null;
  const { soonAlso } = facts;
  const aside = [
    soonAlso ? tn('tset.top.soonAlso', soonAlso.n, { p: soonAlso.p, d: lasts(soonAlso.inMs) }) : '',
    facts.remote ? t('tset.top.remote') : '',
  ].filter(Boolean).join(' ');
  const room = aside ? { bulle: aside } : {};
  // What the figure of what is really kept says while there is no duration to give.
  const instead = state === 'empty' ? tile('kept', t('tset.top.none'), t('tset.top.message'))
    : state === 'not_yet' ? tile('kept', t('tset.top.nothingYet'), t('tset.top.deleted'))
    : soon && soon.keptMs !== null ? tile('kept', `≈ ${lasts(soon.keptMs)}`, t('tset.top.atTerm'), { niveau: 'warn' })
    : null;
  return {
    verdict,
    items: [
      tile('time', unread ?? (compact && !erase ? t('tset.top.noLimit') : set), t('tset.top.time')),
      limit !== null && limit >= 0
        ? tile('size', bytes(limit), t('tset.top.atMost'), room)
        : tile('size', unread ?? (limit === null ? null : t('tset.top.noLimit')), t('tset.top.space'), room),
      instead ? instead : erase && kept !== null
        ? tile('kept', kept, t('tset.top.really'), early ? { niveau: 'warn' } : {})
        : tile('kept', facts.bytes === null ? null : `${facts.bytesFloor ? '≥ ' : ''}${bytes(facts.bytes)}`, t('tset.top.onDisk')),
      tile('copies', minIsr === null || replication === null ? null : t('tset.top.of', { n: minIsr, total: replication }), t('tset.top.required'), refusing ? { niveau: 'bad' } : unreachable || blocked ? { niveau: 'warn' } : {}),
      refused
        ? tile('set', t('tset.top.unreadable'), t('tset.top.settings'), { niveau: 'warn' })
        : tile('set', !settings.length && !past ? null : mine.length ? (past ? count(mine.length) : t('tset.top.of', { n: count(mine.length), total: count(settings.length) })) : t('tset.top.none'), t(mine.length ? 'tset.top.setHere' : 'tset.top.oneSetHere')),
    ],
  };
}
