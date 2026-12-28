// The answer and the figures at the head of the Consumers tab of a topic. Pure: the words are given, no Svelte, no DOM.
// Nothing is green while one reader is not measured, and a sum or a worst that misses one is a least value.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import { bytes } from '../../../lib/format.ts';
import { DASH, date, fine, kilo, per, span } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import { membersOf, type Facts, type Reader } from './facts.ts';
import { keptSay } from './say.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

/** What the topic keeps, said when nobody reads it; each absent when not known. */
export interface Kept {
  messages?: number;
  /** One copy, bytes. */
  bytes?: number;
  copies?: number;
  producers?: number;
}

const sum = (values: (number | undefined)[]): { value: number | null; least: boolean } => {
  const known = values.filter((v): v is number => v !== undefined);
  return { value: known.length || !values.length ? known.reduce((a, v) => a + v, 0) : null, least: known.length < values.length };
};
const least = (on: boolean, said: string) => (on ? `≥ ${said}` : said);

export function topline({ facts, produced, kept = {}, words }: { facts: Facts; produced?: number; kept?: Kept; words: Words }): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const { readers, counts, crowd } = facts;
  const total = readers.length;
  const behind = readers.filter((g) => g.kind === 'late' || g.kind === 'stopped');
  const stopped = readers.filter((g) => g.kind === 'stopped');
  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `topic-readers-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: t('tread.notMeasured'), niveau: undefined } : {}),
  });
  const rate = produced === undefined ? null : t('tread.rate', { n: per(produced) });

  if (!total) {
    const { messages, bytes: one, copies, producers } = kept;
    const age = facts.limit ? span(facts.limit.age) : facts.endless ? t('tread.noEnd') : null;
    return {
      verdict: { niveau: 'mute', nom: t(facts.unknown ? 'tread.unknownReaders' : 'tread.nobody'), texte: t(facts.unknown ? 'tread.unknownReadersWhy' : 'tread.nobodyWhy') },
      items: [
        tile('messages', messages === undefined ? null : keptSay(messages), t('tread.kept')),
        tile('disks', one === undefined || copies === undefined ? null : bytes(one * copies), copies === undefined ? t('tread.onDisksAny') : tn('tread.onDisks', copies)),
        tile('retention', age, t(facts.limit ? 'tread.thenErased' : facts.endless ? 'tread.noEndWhy' : 'tread.retention')),
        tile('produced', rate, producers === undefined ? t('tread.produced') : tn('tread.producedBy', producers)),
      ],
    };
  }

  const lagOf = (list: Reader[]) => sum(list.map((g) => g.from.lag));
  const lag = lagOf(readers);
  // Nothing known but readers up to date: the sum of what was read says nothing of the others.
  const lagSaid = lag.value === null || (!lag.value && lag.least) ? null : least(lag.least, lag.value >= 1e5 ? kilo(lag.value) : fine(lag.value));

  if (total === 1 && stopped.length) {
    const g = stopped[0];
    const erased = g.lost;
    const left = g.from.lag;
    return {
      verdict: { niveau: 'bad', nom: t('tread.onlyStopped'), texte: g.group },
      items: [
        // Without its last advance, only the age of what waits is known: it is not said to be the time without reading.
        g.since === null
          ? tile('idle', g.age === null ? null : least(g.atLeast, span(g.age)), t('tread.oldest'), { niveau: 'bad' })
          : tile('idle', span(facts.at - g.since), t('tread.idle'), { niveau: 'bad' }),
        tile('unread', lagSaid, t('tread.unread'), { niveau: 'bad' }),
        ...(erased ? [tile('erased', fine(erased), t('tread.erased'), { niveau: 'bad' }), ...(left === undefined ? [] : [tile('readable', fine(Math.max(0, left - erased)), t('tread.readable'))])] : []),
        tile('produced', rate, t('tread.producedNoneRead')),
      ],
    };
  }

  const unmeasured = counts.unmeasured ? tn('tread.unmeasured', counts.unmeasured) : '';
  const verdict = ((): Verdict => {
    if (behind.length) {
      const first = behind[0].group;
      const who = behind.length > 1 ? t('tread.firstOf', { group: first }) : first;
      return {
        niveau: behind.some((g) => g.tone === 'bad') ? 'bad' : 'warn',
        nom: tn(crowd ? 'tread.lateOfCrowd' : 'tread.lateOf', behind.length, { total }),
        // In a crowd the pill and the grey lines count them: the figures need the room.
        texte: unmeasured && !crowd ? `${who} · ${unmeasured}` : who,
      };
    }
    if (counts.unmeasured) return { niveau: 'mute', nom: tn('tread.unmeasuredOf', counts.unmeasured, { total }), texte: counts.ok ? tn('tread.othersOk', counts.ok) : t('tread.noneOk') };
    return { niveau: 'ok', nom: tn('tread.allOk', total), texte: t('tread.allOkWhy') };
  })();

  // A stopped reader in a crowd has its own figure: the worst is then that of the others.
  const apart = crowd && stopped.length > 0;
  const rest = apart ? readers.filter((g) => g.kind !== 'stopped') : readers;
  const ages = rest.flatMap((g) => (g.age === null ? [] : [g.age]));
  const worst = ages.length ? Math.max(...ages) : null;
  // The first named is the one to act on, a stopped one may be older: its age is not lent to the first.
  const older = behind.length > 1 && worst && behind[0].age !== worst ? rest.find((g) => g.age === worst) : undefined;
  const partial = rest.some((g) => g.kind === 'unmeasured' || g.atLeast);
  const tone = (list: Reader[]) => (list.some((g) => g.tone === 'bad') ? 'bad' : list.some((g) => g.tone === 'warn') ? 'warn' : undefined);
  const oldest = worst === null || (!worst && partial) ? null : worst ? least(partial, span(worst)) : t('tread.upToDate');
  const since = stopped.flatMap((g) => (g.since === null ? [] : [g.since]));

  const never = behind.filter((g) => g.kind === 'late' && ['never', 'stopped'].includes(g.from.catchup?.state ?? '')).length;
  // « All keep up » only when each one is known to.
  const follow = !stopped.length && !counts.unmeasured && behind.every((g) => ['eta', 'keeping_pace'].includes(g.from.catchup?.state ?? ''));

  // Keeping up while late: the lag stays, or is being absorbed when one of them reads faster.
  const absorbing = behind.some((g) => g.from.catchup?.state === 'eta');
  const followKey = !behind.length ? 'allFollow' : absorbing ? 'lagDrains' : 'lagStays';

  const read = sum(readers.map((g) => (g.from.rate_unknown ? undefined : g.from.rate)));
  const members = sum(readers.filter((g) => g.from.coordination !== 'manual').map((g) => membersOf(g.from) ?? undefined));

  return {
    verdict,
    items: [
      tile('oldest', oldest, older && !apart ? t('tread.oldestIn', { group: older.group }) : t(apart ? 'tread.oldestRunning' : 'tread.oldest'), { niveau: tone(rest) }),
      apart
        ? tile('stopped', tn('tread.stoppedCount', stopped.length), since.length ? t('tread.since', { date: date(Math.min(...since)) }) : t('tread.stoppedNoSince'), { niveau: 'bad', ...(lagSaid ? { bulle: t('tread.unreadAll', { n: lagSaid }) } : {}) })
        : tile('unread', lagSaid, t('tread.unread'), { niveau: tone(behind) }),
      ...(never
        ? [tile('never', tn('tread.never', never), tn('tread.neverWhy', never), { niveau: 'bad' })]
        : follow ? [tile('never', t(`tread.${followKey}`), t(`tread.${followKey}Why`))] : []),
      tile('read', read.value === null ? null : least(read.least, t('tread.rate', { n: read.value >= 1e4 ? kilo(read.value) : per(read.value) })), rate === null ? t('tread.read') : t('tread.readOf', { rate: per(produced!) })),
      tile('members', members.value === null ? null : least(members.least, tn('tread.members', members.value)), members.value === null ? t('tread.members.unread') : tn('tread.inGroups', total)),
    ],
  };
}
