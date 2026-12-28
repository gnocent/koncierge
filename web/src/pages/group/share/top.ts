// The answer and the five figures at the head of the screen of a share group. Pure: the words are given, no Svelte, no DOM, no clock.
// The word follows the served verdict and the colour the served level, neither is worked out again. A figure not known is a dash, never 0.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { StoredEvent } from '../../../lib/api/alerts';
import type { GroupDetail } from '../../../lib/api/groups';
import { bytes } from '../../../lib/format.ts';
import { LATE_MS } from '../../../lib/groupFacts.ts';
import type { GroupModel } from '../../../lib/groupModel.ts';
import { count, DASH, part, per, span, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import { groupLevel } from '../../../lib/level.ts';
import { periodColumns } from '../../../lib/period.ts';
import { lagCause } from '../../../lib/shareGroup.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

interface Input {
  model: GroupModel;
  group: GroupDetail;
  events: StoredEvent[];
  /** The period of the foot, as in the address. */
  period: string | null;
  words: Words;
  /** The short words, when the long ones would be cut. */
  narrow?: boolean;
}

const HOUR = 3600;

/** What is produced and acknowledged (msg/s), on the columns of the last hour where both are known. */
export function pace(model: GroupModel): { read: number | null; produced: number | null } {
  const { readCells, producedCells } = model.total;
  const from = Math.max(0, producedCells.length - Math.max(1, Math.round(HOUR / model.win.step)));
  const known = producedCells.map((p, i) => [readCells[i], p]).slice(from).filter((v): v is [number, number] => v[0] !== null && v[1] !== null);
  const mean = (at: 0 | 1) => (known.length ? known.reduce((a, v) => a + v[at], 0) / known.length : null);
  return { read: mean(0), produced: mean(1) };
}

/** The last time a member left: when (s) and how many; null when the events read say none. */
export function departure(events: StoredEvent[]): { at: number; n: number } | null {
  let out: { at: number; n: number } | null = null;
  for (const e of events) {
    const left = e.type === 'group_members_changed' && !e.details.baseline ? (e.details.left as unknown[] | undefined) : undefined;
    if (left?.length && (!out || e.ts_hi / 1000 > out.at)) out = { at: e.ts_hi / 1000, n: left.length };
  }
  return out;
}

export function topline({ model, group, events, period, words, narrow = false }: Input): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const { total, now, spell } = model;
  const s = group.summary;
  const niveau = groupLevel(s);
  const alarm = niveau === 'bad' || niveau === 'warn' ? niveau : undefined;
  const members = group.group.members ?? [];
  const unread = s.lag_unreadable;
  const lag = unread ? null : (total.lag ?? s.lag ?? null);
  const dated = unread ? null : (total.behind ?? (s.behind?.age === undefined ? null : s.behind.age / 1000));
  // The worst of the ages known says nothing of a partition that waits and is not dated: never « up to date » for it.
  const behind = dated === 0 && model.rows.some((r) => r.lag && r.behind === null) ? null : dated;
  const open = total.behind === null ? !!s.behind?.open : total.open;
  const measured = pace(model);
  const { produced } = measured;
  // Without a member nothing is acknowledged now, whatever the last hour held.
  const read = !members.length && !group.coord_lost && measured.read !== null ? 0 : measured.read;
  const gone = members.length ? null : departure(events);

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}, why?: string): TopItem => ({
    id, testid: `group-share-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: why ?? t('gshare.top.unmeasured'), niveau: undefined } : {}),
  });

  const verdict = (): Verdict => {
    const name = unread ? 'unknown' : s.verdict?.name;
    const of = (nom: string, texte: string): Verdict => ({ niveau, nom, texte });
    switch (name) {
      case 'slow': {
        // A stretch with no beginning in the period has lasted for all of it.
        const since = spell && spell.until === undefined ? spell.since : undefined;
        const late = model.rows.filter((r) => r.late).length;
        const said = late ? tn('gshare.top.late', late, { total: count(total.partitions) }) : '';
        const throughout = !!spell?.open && spell.until === undefined && !!said;
        return of(since === undefined ? t('gshare.top.slow') : t('gshare.top.slowSince', { time: when(since, now) }), narrow && late ? t('gshare.top.lateShort', { n: late, total: count(total.partitions) }) : throughout ? t('gshare.top.stable', { late: said, within: within() }) : said);
      }
      case 'stopped':
        return of(gone ? t('gshare.top.stoppedSince', { time: when(gone.at, now) }) : t('gshare.top.stopped'), t('gshare.top.piling'));
      case 'healthy':
        return of(t('gshare.top.healthy'), lag === 0 ? t('gshare.top.allAcked') : behind !== null && behind < LATE_MS / 1000 ? t('gshare.top.noneWaits') : '');
      case 'idle':
        return of(t('gshare.top.idle'), t('gshare.top.idleWhy'));
      case 'retention':
        return of(t('gshare.top.retention'), t('gshare.top.retentionWhy'));
      default:
        return { niveau: 'mute', nom: t('gshare.top.unknown'), texte: unread ? lagCause(unread) : '' };
    }
  };
  function within(): string {
    const { cols, step } = periodColumns(period);
    const hours = Math.round((cols * step) / HOUR);
    return hours > 48 ? t('gshare.top.days', { n: Math.round(hours / 24) }) : t('gshare.top.hours', { n: hours });
  }

  const many = lag === 1 ? 1 : 2;
  const age = behind === null ? null : behind === 0 ? t('gshare.top.upToDate') : t(open ? 'gshare.top.over' : 'gshare.top.age', { d: span(behind) });
  const known = !unread && read !== null && !!produced;
  const rates = { read: unread ? DASH : per(read, produced), produced: unread ? DASH : per(produced) };
  const hosts = new Set(members.map((m) => m.client_host)).size;
  // Of a coordinator that is lost, Kafka tells no member: that is not "no member".
  const who = !members.length && group.coord_lost ? tile('members', null, t('gshare.top.noMember'))
    : members.length ? tile('members', tn('gshare.top.members', members.length), tn('gshare.top.machines', hosts))
    : tile('members', t('gshare.top.noMember'), gone ? t('gshare.top.until', { n: gone.n, time: when(gone.at, now) }) : t('gshare.top.connected'), { niveau: 'bad' });
  const coordinator = group.roles.coordinator?.id;

  return {
    verdict: verdict(),
    items: [
      tile('unread', lag === null ? null : count(lag), s.lag_bytes === undefined || narrow ? tn('gshare.top.unread', many) : tn('gshare.top.unreadBytes', many, { bytes: bytes(s.lag_bytes) }), { niveau: alarm }),
      tile('age', age, t(narrow ? 'gshare.top.oldestShort' : 'gshare.top.oldest'), { niveau: alarm }),
      tile('acks', known ? t('gshare.top.acks', { p: part(read, produced) }) : null, narrow ? t('gshare.top.acksShort', rates) : tn('gshare.top.acksOf', rates.produced === '1' ? 1 : 2, rates)),
      who,
      tile('type', s.protocol ? t('gshare.top.protocol', { protocol: s.protocol }) : 'share', coordinator === undefined ? t('gshare.top.type') : t(narrow ? 'gshare.top.coordinatorShort' : 'gshare.top.coordinator', { id: coordinator })),
    ],
  };
}
