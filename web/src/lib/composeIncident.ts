// The photos that a template takes by itself (figure 7 of the mock-up), at the date of the incident, from what the collection has already read:
// the problems of the cluster at that date, the events of the hour before, the changes of configuration among them. A reading that fails
// leaves its photos out and is named in `missed`: the rest comes. Pure: the readers, the words and the hour are given, so that a test runs it alone.
import type { Issue, MessagePhotoBody, StoredEvent } from './api';

export type Say = (key: string, vars?: Record<string, string | number>) => string;

/** What a link or a template says: the cluster, the object the incident is about (may be empty), the date of the reading (Unix ms). */
export interface IncidentLink {
  template: string;
  cluster: string;
  object: string;
  at: number;
  /** The alert (episode) the link is about: its object, its facts and its date of opening replace `object` and `at`. */
  episode?: number;
}

/** An episode as it was read: the object it is about, its date of opening, the title the card shows and its photo (its facts). */
export interface EpisodeRead {
  object: string;
  at: number;
  title: string;
  photo: MessagePhotoBody;
}

/** The two readings; either may reject (the cluster does not answer, the collection is late). */
export interface Readers {
  /** The problems and the date of the reading they come from (`Issues.at`: a cluster silent since 08:52 is read at 08:52, not now). */
  issues: (cluster: string, at: number) => Promise<{ items: Issue[]; at: number }>;
  /** The latest events of the hour (the server gives the 200 latest). */
  events: (cluster: string, from: number, to: number) => Promise<StoredEvent[]>;
  /** The changes of configuration of the hour, asked by type, so that 200 other events do not push them out; without it they are taken from `events`. */
  configs?: (cluster: string, from: number, to: number) => Promise<StoredEvent[]>;
  /** One episode, null when it is not one the person reads. Without it a link to an episode takes nothing. */
  episode?: (cluster: string, id: number) => Promise<EpisodeRead | null>;
  /** How a problem is photographed and titled (`issuePhoto`, `issueTitle` of the screen): given, so that this module imports nothing of it. */
  photo: (i: Issue, cluster: string, at: number) => MessagePhotoBody;
  title: (i: Issue, at: number) => string;
}

export interface Taken {
  photos: MessagePhotoBody[];
  /** The subject the draft starts with; empty for the free mail. */
  subject: string;
  /** The readings that failed: `issues`, `events`, `episode`. */
  missed: string[];
}

const HOUR = 3_600_000;
const LINES = 20;
const RANK: Record<string, number> = { severe: 0, warn: 1, info: 2 };
const isConfig = (e: StoredEvent): boolean => /config(uration)?[._]changed$/.test(e.type);

/** The problems the incident is about: those that name the object, or the worst one when it names none; the dossier takes the five worst. */
function concerned(all: Issue[], link: IncidentLink): Issue[] {
  const worst = [...all].sort((a, b) => (RANK[a.severity] ?? 3) - (RANK[b.severity] ?? 3));
  if (link.template === 'dossier') return worst.slice(0, 5);
  if (!link.object) return worst.slice(0, 1);
  return worst.filter((i) => i.subject === link.object || (i.items ?? []).some((o) => o.name === link.object)).slice(0, 1);
}

/** The words of an event type; the type itself when the screen has none (never a key). */
const label = (type: string, t: Say): string => {
  const w = t(`event.${type}`);
  return w === `event.${type}` ? type : w;
};

/** The lines of an event photo: dated as the screen Events dates them (`ts_hi`), the latest kept (the ones close to the incident), the rest said. */
function eventsPhoto(kind: 'events' | 'config', list: StoredEvent[], link: IncidentLink, hour: (ms: number) => string, t: Say): MessagePhotoBody {
  const line = (e: StoredEvent) => `${hour(e.ts_hi)} ${label(e.type, t)}${e.subject ? ` ${e.subject}` : ''}`;
  const over = list.length > LINES;
  const kept = list.slice(over ? list.length - (LINES - 1) : 0);
  return {
    kind,
    clusters: [link.cluster],
    object: '',
    at: link.at,
    title: t(`compose.kind.${kind}`),
    lines: [...(over ? [t('compose.tpl.olderLeft', { n: list.length - kept.length })] : []), ...kept.map(line)],
  };
}

/** The subject and the photos of a template at the date of the link. The free mail takes nothing and reads nothing. */
export async function templatePhotos(link: IncidentLink, read: Readers, hour: (ms: number) => string, date: string | ((at: number) => string), t: Say): Promise<Taken> {
  const out: Taken = { photos: [], subject: '', missed: [] };
  if (link.template !== 'incident' && link.template !== 'dossier') return out;
  // A link to an alert: the alert is read first and gives the object, the facts and the date. One that cannot be read takes nothing (never the worst problem of the cluster).
  let ep: EpisodeRead | null = null;
  if (link.episode) {
    ep = await Promise.resolve()
      .then(() => read.episode?.(link.cluster, link.episode as number) ?? null)
      .catch(() => null);
    if (!ep) return { ...out, missed: ['episode'] };
    link = { ...link, object: ep.object, at: ep.at };
  }
  const alone = !!ep && link.template === 'incident'; // the alert's own photo says what the problem says
  const hourBefore = link.at - HOUR;
  const [issues, events, configs] = await Promise.allSettled([
    alone ? Promise.resolve({ items: [] as Issue[], at: link.at }) : read.issues(link.cluster, link.at),
    read.events(link.cluster, hourBefore, link.at),
    read.configs ? read.configs(link.cluster, hourBefore, link.at) : Promise.resolve(null),
  ]);
  if (ep) out.photos.push(ep.photo);
  if (issues.status === 'fulfilled') {
    const at = issues.value.at > 0 ? issues.value.at : link.at;
    const all = concerned(issues.value.items, link);
    for (const i of all) out.photos.push(read.photo(i, link.cluster, at));
    if (link.template === 'incident' && all[0] && !ep) out.subject = read.title(all[0], at);
  } else out.missed.push('issues');
  if (alone && ep) out.subject = ep.title;
  const upTo = (l: StoredEvent[]) => l.filter((e) => e.ts_hi <= link.at).sort((a, b) => a.ts_hi - b.ts_hi);
  if (events.status === 'fulfilled') {
    const all = upTo(events.value);
    if (link.template === 'dossier' && all.length) out.photos.push(eventsPhoto('events', all, link, hour, t));
    const changed = configs.status === 'fulfilled' && configs.value ? upTo(configs.value).filter(isConfig) : all.filter(isConfig);
    if (changed.length) out.photos.push(eventsPhoto('config', changed, link, hour, t));
  } else out.missed.push('events');
  if (link.template === 'dossier') out.subject = t('compose.tpl.subject.dossier', { cluster: link.cluster, date: typeof date === 'function' ? date(link.at) : date });
  return out;
}
