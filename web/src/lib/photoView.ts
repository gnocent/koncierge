// « Photo de cette vue » (figure 2): the photo of the screen in view, made of its name, its object, its date and a link rebuilt from a white
// list per route. Nothing else leaves the address: no filter, no search text, never the content of a Kafka message (decision 6 of the
// plan). The screens that read messages keep the path only, with no parameter at all.
import type { MessagePhotoBody } from './api';
import { t, type Key } from './i18n';

/** What a route is, for the photo: its title, the parameters of the address it keeps, and whether it names a cluster. */
interface View {
  title: Key;
  /** The parameters of the query that the link keeps; the object of the path is always kept. */
  keep: readonly string[];
  /** The kind of the object that the path names, when it names one. */
  object?: 'topic' | 'group' | 'broker';
}

const MOMENT = ['at', 'win'] as const;

/** The routes that are photographed (the cluster screens, and the home as the fleet). */
const VIEWS: Record<string, View> = {
  home: { title: 'home.title', keep: [] },
  cluster: { title: 'tab.overview', keep: MOMENT },
  rack: { title: 'tab.overview', keep: MOMENT },
  machine: { title: 'tab.overview', keep: MOMENT },
  broker: { title: 'compose.kind.broker', keep: MOMENT, object: 'broker' },
  flow: { title: 'tab.flow', keep: [...MOMENT, 'level', 'view', 'lu'] },
  org: { title: 'org.families', keep: [...MOMENT, 'tab'] },
  topic: { title: 'compose.kind.topic', keep: [...MOMENT, 'tab'], object: 'topic' },
  group: { title: 'compose.kind.group', keep: MOMENT, object: 'group' },
  journal: { title: 'journal.title', keep: MOMENT },
  events: { title: 'tab.events', keep: MOMENT },
  compare: { title: 'compare.title', keep: [...MOMENT, 'from', 'to'] },
  alerts: { title: 'alerts.title', keep: MOMENT },
  moves: { title: 'tab.moves', keep: ['at'] },
  operations: { title: 'tab.operations', keep: ['at'] },
  // Reading messages: the path of the screen alone.
  replays: { title: 'tab.replays', keep: [] },
  messages: { title: 'tab.messages', keep: [] },
  checks: { title: 'checks.title', keep: ['control'] },
  cleanup: { title: 'tab.cleanup', keep: ['idle', 'as'] },
  approvals: { title: 'tab.approvals', keep: ['at'] },
  security: { title: 'tab.security', keep: ['at', 'tab', 'by', 'as'] },
  schemas: { title: 'tab.schemas', keep: MOMENT },
  connect: { title: 'tab.connect', keep: MOMENT },
  streams: { title: 'tab.streams', keep: MOMENT },
  stream: { title: 'tab.streams', keep: MOMENT },
  versions: { title: 'versions.title', keep: MOMENT },
  spread: { title: 'spread.title', keep: MOMENT },
  connector: { title: 'tab.connect', keep: MOMENT },
};

/** The routes that are not photographed: no cluster, or what leads to the accounts, the settings and the mail itself. */
export const NOT_PHOTOGRAPHED = ['login', 'settings', 'newCluster', 'audit', 'konciergeHealth', 'konciergeRights', 'courriers', 'notfound'] as const;
export const PHOTOGRAPHED = Object.keys(VIEWS);

const MAX_TITLE = 200;
const SAFE = /^[A-Za-z0-9_.:+-]{1,40}$/;
const cut = (s: string): string => (Array.from(s).length <= MAX_TITLE ? s : `${Array.from(s).slice(0, MAX_TITLE - 1).join('')}…`);

/** The address of the photo: the path, and of the query only what the route keeps and that is a plain word or number. */
export function viewLink(route: string, path: string, query: URLSearchParams): string {
  const view = VIEWS[route];
  if (!view) return '';
  // The messages of a topic are read in its tab: the path of the topic alone.
  const keep = route === 'topic' && query.get('tab') === 'messages' ? [] : view.keep;
  const q = new URLSearchParams();
  for (const k of keep) {
    const v = query.get(k);
    if (v && SAFE.test(v)) q.set(k, v);
  }
  const s = q.toString();
  return path + (s ? `?${s}` : '');
}

/** The query with the date of the reading shown: a link that says « at » opens the screen as it was, not as it is when it is opened. */
function dated(query: URLSearchParams, view: View, at: number): URLSearchParams {
  const q = new URLSearchParams(query);
  if (view.keep.includes('at') && !q.get('at') && at > 0) q.set('at', String(at));
  return q;
}

export interface ViewIn {
  name: string;
  params: Record<string, string>;
  path: string;
  query: URLSearchParams;
  /** The name of the cluster, when the route has one. */
  clusterName: string;
  /** The date of the reading the screen shows (Unix ms): the one of the address, else the last reading of the collector, never the moment of the click. */
  at: number;
}

/** The photo of the screen in view, or null when this screen is not photographed. */
export function viewPhoto(v: ViewIn): MessagePhotoBody | null {
  const view = VIEWS[v.name];
  if (!view) return null;
  const cluster = v.params.cluster;
  // The object is the parameter that the route names (on a group page under a cluster the topic is not the object).
  const object = view.object ? (v.params[view.object] ?? '') : (v.params.machine ?? v.params.rack ?? v.params.app ?? '');
  const screen = t(view.title);
  const title = [view.object ? `${screen} ${object}` : screen, v.clusterName].filter(Boolean).join(' · ');
  return {
    // The home is the fleet, which names no cluster; every other screen names its own.
    kind: cluster ? 'view' : 'fleet',
    clusters: cluster ? [cluster] : [],
    object: object.slice(0, 300),
    at: v.at,
    title: cut(title),
    lines: [],
    link: viewLink(v.name, v.path, dated(v.query, view, v.at)),
  };
}
