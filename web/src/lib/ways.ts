// The ways out of the column on the right: what a link to another view says comes from the address it leads to, so that
// the same arrival carries the same name and the same drawing everywhere. Pure: no Svelte, no browser.
import type { DashboardBlock } from './api';
import { pictos, type Picto } from './pictos.ts';
import { redirected } from './redirects.ts';
import { match } from './routes.ts';
import { screenOf } from './tree/index.ts';

/** One way out. A screen gives `href` and, at most, what the address cannot say; `name` only for a named object or a count. */
export interface Way {
  href?: string;
  onclick?: () => void;
  name?: string;
  /** In grey after the name: what will be seen there. */
  more?: string;
  icon?: Picto;
  count?: string | number;
  /** Of the count. */
  tone?: 'bad' | 'warn';
  /** A second line under the name. */
  under?: { text: string; tone?: 'bad' | 'warn' }[];
  testid?: string;
  title?: string;
  /** A button that opens a part of this page: whether it is open. */
  pressed?: boolean;
}

/** « Épingler »: `name` says which figure when a thing has several. */
export interface Pin {
  block: DashboardBlock;
  testid: string;
  name?: string;
}

export interface Arrival {
  icon: Picto;
  name: string;
  more?: string;
}

export type WayKey =
  | 'ways.app' | 'ways.alert' | 'ways.open' | 'ways.betweenRacks' | 'ways.onTopic' | 'ways.ofAlerts' | 'ways.ofMachine' | 'ways.ofBroker' | 'ways.byHost' | 'ways.byBroker'
  | 'frame.dom.physique' | 'pb.axis.exchanges' | 'broker.title' | 'broker.replicas' | 'phys.zoom.pane.activity' | 'bdesc.detail.machine' | 'zoom.rack'
  | 'phys.broker.pane.description' | 'phys.broker.pane.health' | 'phys.broker.pane.restarts' | 'phys.broker.pane.config' | 'phys.broker.pane.activity'
  | 'compose.kind.topic' | 'topic.tab.description' | 'topic.tab.messages' | 'topic.tab.partitions' | 'topic.tab.consumers' | 'topic.tab.config' | 'topic.tab.activity' | 'topic.tab.curves' | 'topic.tab.history'
  | 'compose.kind.group' | 'group.view.flow' | 'group.view.description' | 'group.view.topics' | 'group.view.members' | 'group.view.access' | 'group.view.activity'
  | 'org.families' | 'org.topics' | 'org.groups' | 'org.teams' | 'org.notes'
  | 'tab.messages' | 'tab.schemas' | 'desc.schema.title' | 'tab.streams' | 'tab.connect' | 'csheet.title' | 'tab.flow'
  | 'alerts.title' | 'compose.kind.alert' | 'rules.title' | 'al.pane.channels' | 'gsettings.d.rule'
  | 'security.tab.acls' | 'security.tab.users' | 'security.tab.quotas';

export type Words = (key: WayKey, vars?: Record<string, string | number>) => string;

type Said = [Picto, WayKey];
const BROKER: Record<string, Said> = {
  description: ['overview', 'phys.broker.pane.description'],
  summary: ['broker', 'phys.zoom.pane.activity'],
  replicas: ['copies', 'broker.replicas'],
  health: ['gauge', 'phys.broker.pane.health'],
  restarts: ['stopwatch', 'phys.broker.pane.restarts'],
  config: ['configuration', 'phys.broker.pane.config'],
  activity: ['curve', 'phys.broker.pane.activity'],
};
const TOPIC: Record<string, Said> = {
  description: ['overview', 'topic.tab.description'],
  messages: ['messages', 'topic.tab.messages'],
  partitions: ['copies', 'topic.tab.partitions'],
  consumers: ['people', 'topic.tab.consumers'],
  config: ['configuration', 'topic.tab.config'],
  activity: ['curve', 'topic.tab.activity'],
};
const GROUP: Record<string, Said> = {
  flow: ['flow', 'group.view.flow'],
  description: ['overview', 'group.view.description'],
  topics: ['hourglass', 'group.view.topics'],
  members: ['people', 'group.view.members'],
  access: ['configuration', 'group.view.access'],
  activity: ['curve', 'group.view.activity'],
};
const ORG: Record<string, Said> = {
  topics: ['cylinder', 'org.topics'],
  groups: ['people', 'org.groups'],
  teams: ['team', 'org.teams'],
  notes: ['note', 'org.notes'],
};
const ALERTS: Record<string, WayKey> = { history: 'group.view.activity', rules: 'rules.title', channels: 'al.pane.channels' };
const SECURITY: Record<string, WayKey> = { acls: 'security.tab.acls', users: 'security.tab.users', quotas: 'security.tab.quotas' };
/** Outside the menus of a cluster, the table of the tree has no drawing of its own for these. */
const ICONS: Record<string, Picto> = {
  settings: 'configuration', konciergeHealth: 'gauge', konciergeRights: 'shield', courriers: 'mail',
  audit: 'gesture', dashboard: 'chart-bars', dashboardGlobal: 'chart-bars', newCluster: 'cluster',
};

function read(href: string, here: string) {
  const base = new URL(here || '/', 'http://here');
  const asked = new URL(href, base);
  // An old address says where it leads now, not where it led.
  const url = new URL(redirected(asked.pathname, asked.search) ?? asked, base);
  return { route: match(url.pathname), query: url.searchParams, elsewhere: url.pathname !== base.pathname };
}

/** A link that writes a rule is not a view: it keeps an eye on the thing. */
export function isKeep(href: string): boolean {
  const { route, query } = read(href, '/');
  return route.name === 'alerts' && query.get('view') === 'rules' && query.get('new') === '1';
}

/** What a link says, from the address it leads to; `here` is the path of the page in view. */
export function arrival(href: string, here: string, words: Words): Arrival {
  const { route, query, elsewhere } = read(href, here);
  const { name, params } = route;
  const tab = query.get('tab') ?? '';
  const view = query.get('view') ?? '';
  const say = (icon: Picto, key: WayKey, more?: WayKey): Arrival => ({ icon, name: words(key), more: more && words(more) });
  switch (name) {
    case 'cluster':
      return query.get('by') === 'exchanges' ? say('broker', 'pb.axis.exchanges', 'ways.betweenRacks') : say('broker', 'frame.dom.physique');
    case 'broker': {
      const sub = BROKER[tab];
      if (!sub) return { icon: 'broker', name: words('broker.title', { id: params.broker }) };
      return { ...say(...sub), more: elsewhere ? words('ways.ofBroker', { id: params.broker }) : undefined };
    }
    case 'machine': {
      const pane = query.get('pane');
      const more = elsewhere ? 'ways.ofMachine' : undefined;
      if (pane === 'health') return say('gauge', 'phys.broker.pane.health', more);
      if (pane === 'activity') return say('machine', 'phys.zoom.pane.activity', more);
      return say('machine', 'bdesc.detail.machine');
    }
    case 'rack':
      return { icon: 'rack', name: words('zoom.rack', { name: params.rack }) };
    case 'topic':
      if (view === 'curves') return say('curve', 'topic.tab.curves');
      if (view === 'history') return say('curve', 'topic.tab.history');
      return say(...(TOPIC[tab] ?? (['cylinder', 'compose.kind.topic'] as Said)));
    case 'group':
      if (params.topic) return say('hourglass', 'group.view.topics', 'ways.onTopic');
      return say(...(GROUP[view] ?? (['people', 'compose.kind.group'] as Said)));
    case 'org': {
      const by = query.get('by');
      const more = tab !== 'groups' ? undefined : by === 'host' ? 'ways.byHost' : by === 'broker' ? 'ways.byBroker' : undefined;
      const [icon, key] = ORG[tab] ?? (['folder', 'org.families'] as Said);
      return say(icon, key, more);
    }
    case 'messages':
      return say('messages', 'tab.messages');
    case 'schemas':
      return say('schema', query.has('subject') ? 'desc.schema.title' : 'tab.schemas');
    case 'streams':
      return say('streams', 'tab.streams');
    case 'stream':
      return say('streams', 'ways.app');
    case 'connect':
      return say('plug', 'tab.connect');
    case 'connector':
      return say('plug', 'csheet.title');
    case 'flow':
      return say('flow', 'tab.flow', view === 'physical' ? 'ways.byBroker' : undefined);
    case 'alerts':
      if (isKeep(href)) return say('bell', 'ways.alert');
      if (query.has('a')) return say('bell', 'compose.kind.alert');
      if (query.has('edit')) return say('bell', 'gsettings.d.rule', 'ways.ofAlerts');
      return ALERTS[view] ? say('bell', ALERTS[view], 'ways.ofAlerts') : say('bell', 'alerts.title');
    case 'security':
      if (SECURITY[tab]) return say('shield', SECURITY[tab]);
      break;
  }
  const screen = screenOf(name, query, params);
  if (!screen) return say('chain', 'ways.open');
  const icon = ICONS[name] ?? (screen.picto && screen.picto in pictos ? (screen.picto as Picto) : 'chain');
  return { icon, name: words(screen.titre as WayKey) };
}
