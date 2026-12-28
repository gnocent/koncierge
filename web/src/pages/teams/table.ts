// The Tableau of the teams: what each cell says and the order of the rows. Pure: the words are given. A figure that is not measured is a
// dash, a floor says « au moins », a lag that is not read is never « à jour ».
import type { TeamOwnership, Teams } from '../../lib/api/flow';
import { bytes } from '../../lib/format.ts';
import { count, DASH, per, span } from '../../lib/groupSay.ts';
import { NOBODY } from './address.ts';
import type { Words } from './top';

export type TeamSort = 'name' | 'topics' | 'groups' | 'accounts' | 'size' | 'rate' | 'readBy' | 'lag' | 'told';

/** The key of a row: the name of the team, `-` for what nobody owns. */
export const keyOf = (o: TeamOwnership): string => o.name || NOBODY;

export interface Cell {
  text: string;
  tone?: 'bad' | 'ok' | 'warn' | 'muted';
  /** 0 to 1: the length of the small bar before the text; absent: no bar. */
  bar?: number;
}

export function teamCells(o: TeamOwnership, ctx: { principals: Teams['principals']; rows: TeamOwnership[]; words: Words; /** The name of a channel, never its identifier. */ channel: (id: string) => string; blind?: boolean }): Record<Exclude<TeamSort, 'name'>, Cell> {
  const { t } = ctx.words;
  // The square root keeps the small teams visible beside a big one.
  const bar = (v: number | undefined, of: 'bytes' | 'rate') => (v === undefined ? undefined : Math.sqrt(v / Math.max(1, ...ctx.rows.map((r) => r[of] ?? 0))));
  const floor = (text: string, partial: boolean | undefined) => (partial ? t('eq.table.atLeast', { v: text }) : text);
  const nobody = !o.name;
  return {
    topics: { text: count(o.topics) },
    groups: { text: count(o.groups) },
    accounts: { text: ctx.principals === 'ok' ? count(o.principals) : DASH },
    size: { text: o.bytes === undefined ? DASH : floor(bytes(o.bytes), o.bytes_partial), bar: bar(o.bytes, 'bytes') },
    rate: { text: o.rate === undefined ? DASH : floor(per(o.rate), o.rate_partial), bar: bar(o.rate, 'rate') },
    readBy: { text: ctx.blind && !o.read_by?.length ? DASH : count(o.read_by?.length ?? 0) },
    lag: o.late
      ? { text: o.age_s === undefined ? DASH : span(o.age_s), tone: 'bad' }
      : o.lag_unknown
        ? { text: t('eq.top.lagUnknown'), tone: 'muted' }
        : o.groups
          ? { text: t('eq.d.upToDate'), tone: 'ok' }
          : { text: DASH, tone: 'muted' },
    told: o.channels?.length ? { text: o.channels.map(ctx.channel).join(', ') } : nobody ? { text: DASH, tone: 'muted' } : { text: t('eq.d.noChannel'), tone: 'warn' },
  };
}

function value(o: TeamOwnership, sort: TeamSort): number | string | undefined {
  switch (sort) {
    case 'name': return o.name;
    case 'topics': return o.topics;
    case 'groups': return o.groups;
    case 'accounts': return o.principals;
    case 'size': return o.bytes;
    case 'rate': return o.rate;
    case 'readBy': return o.read_by?.length ?? 0;
    case 'lag': return o.late ? o.age_s : o.lag_unknown ? undefined : 0;
    case 'told': return o.channels?.join(', ') ?? '';
  }
}

/** `down`: the greatest first. What is not known comes last both ways; at equal values what nobody owns, then the largest. */
export function orderTeams(rows: TeamOwnership[], sort: TeamSort, down: boolean): TeamOwnership[] {
  return [...rows].sort((a, b) => {
    const x = value(a, sort), y = value(b, sort);
    if (x !== y) {
      if (x === undefined) return 1;
      if (y === undefined) return -1;
      const c = typeof x === 'string' ? x.localeCompare(y as string) : x - (y as number);
      if (c) return down ? -c : c;
    }
    return Number(!b.name) - Number(!a.name) || (b.bytes ?? 0) - (a.bytes ?? 0) || a.name.localeCompare(b.name);
  });
}
