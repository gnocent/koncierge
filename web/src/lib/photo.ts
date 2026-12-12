// What a screen sends to add a photo to the mail in progress (api/compose.ts, MessagePhotoBody): the title, the lines and the bars of
// what it shows, the date of the reading and a link. The server bounds, escapes and composes; it takes no HTML and no SVG. Never the
// content of a Kafka message, never `issue.detail` (decision 6 of the plan).
import type { FollowedAlert, Issue, MessagePhotoBar, MessagePhotoBody } from './api';
import { enc } from './api/http';
import { num } from './format';
import { issueFacts, issueTitle, onlyGroup } from './issues';

/** The bounds of the server (decision 14): more is cut here so that the photo is not refused for its size. */
export const PHOTO_LINES = 20;
export const PHOTO_BARS = 8;
const MAX_TITLE = 200;
const MAX_OBJECT = 300;
const MAX_LINE = 500;
const MAX_BAR_LABEL = 80;

/** A text cut to the bound of the server, with its end marked: a longer one would refuse the whole photo. */
const cut = (s: string, max: number): string => (Array.from(s).length <= max ? s : `${Array.from(s).slice(0, max - 1).join('')}…`);

/** The address of a cluster screen, without a query: the server remakes the link from a white list by route. */
const clusterPath = (cluster: string, rest = ''): string => `/c/${enc(cluster)}${rest}`;

/** The one object an issue names, when it names one: a single group, else a single topic. */
function objectOf(i: Issue): string {
  const group = onlyGroup(i);
  if (group) return group;
  return i.focus.topics?.length === 1 && i.total === 1 ? i.focus.topics[0] : '';
}

/** The bars of an issue: its worst objects with a figure, worst first, at most PHOTO_BARS. */
function barsOf(i: Issue): MessagePhotoBar[] {
  return (i.items ?? [])
    .filter((o) => typeof o.value === 'number' && o.value > 0)
    .slice(0, PHOTO_BARS)
    .map((o) => ({ label: cut(o.name, MAX_BAR_LABEL), value: o.value as number, text: num(o.value as number) }));
}

/** The photo of a problem as the screen shows it. `at` is the date of the reading it shows (Unix ms). */
export function issuePhoto(i: Issue, cluster: string, at: number): MessagePhotoBody {
  const bars = barsOf(i);
  return {
    kind: 'issue',
    clusters: [cluster],
    object: cut(objectOf(i), MAX_OBJECT),
    at,
    title: cut(issueTitle(i, at), MAX_TITLE),
    lines: issueFacts(i)
      .map((f) => f.text)
      .filter((s) => s !== '')
      .map((s) => cut(s, MAX_LINE))
      .slice(0, PHOTO_LINES),
    ...(bars.length ? { bars } : {}),
    link: clusterPath(cluster, at > 0 ? `?at=${at}` : ''),
  };
}

/** The photo of an alert; `title` is the one its card shows. `at` is the date of the reading (Unix ms). */
export function alertPhoto(a: FollowedAlert, cluster: string, title: string, at: number): MessagePhotoBody {
  // The link opens the alert at the date of the photo (`at`): the facts the photo shows are those of that reading, not those of the start of the alert.
  const stamp = at > 0 ? `at=${at}` : '';
  const link = a.episode ? clusterPath(cluster, `/alerts?a=${a.episode.id}${stamp ? `&${stamp}` : ''}`) : clusterPath(cluster, `/alerts${stamp ? `?${stamp}` : ''}`);
  return {
    kind: 'alert',
    clusters: [cluster],
    object: '',
    at,
    title: cut(title, MAX_TITLE),
    lines: (a.items ?? []).slice(0, PHOTO_LINES).map((s) => cut(s, MAX_LINE)),
    link,
  };
}
