// « No note speaks of it »: what is already known of the object, and the draft of the note to write. What it reads and who reads it are
// given when read: not read is not « nothing », the line is then absent. Pure: no DOM, no clock.
import type { NoteBody } from '../../lib/api/flow';
import { date, hour } from '../../lib/groupSay.ts';
import { NOTE_TITLE } from '../../lib/notes.ts';
import type { GridObject } from './grid.ts';
import type { Words } from './top.ts';

export interface Links {
  /** The topics a consumer group reads. */
  reads?: string[];
  /** How many consumer groups read a topic. */
  readers?: number;
}

/** The causes that are the lag of a consumer group: any other one is not said to be « behind ». */
const LAG = ['flow', 'group_late', 'growing_lag', 'stopped_with_lag'];

/** Since this long, the hour alone says it. */
const RECENT = 12 * 3_600_000;

export function facts(o: GridObject, links: Links, now: number, { t, tn }: Words): [string, string][] {
  const out: [string, string][] = [];
  if (o.kind === 'group' && links.reads) out.push([t('fi.missing.reads'), links.reads.length ? links.reads.join(', ') : t('fi.missing.nothing')]);
  if (o.kind === 'topic' && links.readers !== undefined) out.push([t('fi.missing.readBy'), links.readers ? tn('fi.missing.groups', links.readers, { n: links.readers }) : t('fi.missing.nobody')]);
  out.push([t('fi.missing.team'), o.team ?? t('fi.missing.noTeam')]);
  if (o.level === 'alert' && o.since !== undefined) {
    const when = now - o.since < RECENT ? hour(o.since / 1000) : t('fi.missing.onDay', { date: date(o.since / 1000) });
    const since = o.stopped ? 'stoppedSince' : o.kind === 'group' && o.cause && LAG.includes(o.cause) ? 'lateSince' : 'alertSince';
    out.push([t(`fi.missing.${since}`), when]);
  }
  return out;
}

/** The three questions a note answers. */
export function asks(kind: GridObject['kind'], { t }: Pick<Words, 't'>): string[] {
  return [t('fi.missing.what'), t('fi.missing.who'), t(kind === 'group' ? 'fi.missing.lag' : 'fi.missing.dont')];
}

/** The editor filled: the name as title, the three questions, and the team of the object, else this cluster. */
export function draft(o: GridObject, cluster: string, words: Pick<Words, 't'>): NoteBody {
  return {
    title: [...o.name].slice(0, NOTE_TITLE).join(''),
    keywords: [],
    body: asks(o.kind, words).map((a) => `## ${a}\n\n`).join(''),
    ...(o.team ? { team: o.team } : { cluster }),
  };
}
