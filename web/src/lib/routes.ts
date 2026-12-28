// The routes of the screens, in pure TypeScript (no Svelte, no browser): the router and the table of the tree read them.

export interface Route {
  name: string;
  params: Record<string, string>;
}

export const patterns: [string, RegExp, string[]][] = [
  ['home', /^\/$/, []],
  ['login', /^\/login\/?$/, []],
  // The settings of the server: for the super administrators only (the page itself says it is not found to anyone else).
  ['settings', /^\/settings\/?$/, []],
  // The assistant "Add a cluster": a full-screen page with a rail of steps, outside any cluster.
  ['newCluster', /^\/clusters\/new\/?$/, []],
  // The audit trail outside any cluster, for the operators; ?platform= keeps the entries of one platform access.
  ['audit', /^\/audit\/?$/, []],
  // The personal dashboard outside any cluster (global), and the one of a cluster (below, with the views of a cluster).
  ['dashboardGlobal', /^\/dashboard\/?$/, []],
  // Whether Koncierge manages to watch (the pastille leads there), and what rights it has on the clusters.
  ['konciergeHealth', /^\/koncierge\/health\/?$/, []],
  ['konciergeRights', /^\/koncierge\/rights\/?$/, []],
  // The composed message: drafts, sheet, send. The mail in progress and the link that offers a template live in the query.
  // The page that shows every brick of the frame: hidden, outside the menu.
  ['bricks', /^\/_briques\/?$/, []],
  ['courriers', /^\/courriers\/?$/, []],
  ['cluster', /^\/c\/([^/]+)\/?$/, ['cluster']],
  ['rack', /^\/c\/([^/]+)\/rack\/([^/]+)\/?$/, ['cluster', 'rack']],
  ['machine', /^\/c\/([^/]+)\/m\/([^/]+)\/?$/, ['cluster', 'machine']],
  ['broker', /^\/c\/([^/]+)\/b\/(\d+)\/?$/, ['cluster', 'broker']],
  ['dashboard', /^\/c\/([^/]+)\/dashboard\/?$/, ['cluster']],
  ['flow', /^\/c\/([^/]+)\/flow\/?$/, ['cluster']],
  ['org', /^\/c\/([^/]+)\/org\/?$/, ['cluster']],
  ['topic', /^\/c\/([^/]+)\/t\/([^/]+)\/?$/, ['cluster', 'topic']],
  ['group', /^\/c\/([^/]+)\/g\/([^/]+)\/?$/, ['cluster', 'group']],
  // The reading of one topic by one group: the crossing, under the group.
  ['group', /^\/c\/([^/]+)\/g\/([^/]+)\/t\/([^/]+)\/?$/, ['cluster', 'group', 'topic']],
  ['journal', /^\/c\/([^/]+)\/journal\/?$/, ['cluster']],
  ['events', /^\/c\/([^/]+)\/events\/?$/, ['cluster']],
  ['compare', /^\/c\/([^/]+)\/compare\/?$/, ['cluster']],
  ['alerts', /^\/c\/([^/]+)\/alerts\/?$/, ['cluster']],
  ['moves', /^\/c\/([^/]+)\/moves\/?$/, ['cluster']],
  ['operations', /^\/c\/([^/]+)\/operations\/?$/, ['cluster']],
  ['versions', /^\/c\/([^/]+)\/versions\/?$/, ['cluster']],
  ['spread', /^\/c\/([^/]+)\/spread\/?$/, ['cluster']],
  ['replays', /^\/c\/([^/]+)\/replays\/?$/, ['cluster']],
  // The reading of the messages of a topic, at the level of the cluster (the page of a topic keeps its own tab).
  ['messages', /^\/c\/([^/]+)\/messages\/?$/, ['cluster']],
  ['cleanup', /^\/c\/([^/]+)\/cleanup\/?$/, ['cluster']],
  ['approvals', /^\/c\/([^/]+)\/approvals\/?$/, ['cluster']],
  ['checks', /^\/c\/([^/]+)\/checks\/?$/, ['cluster']],
  ['security', /^\/c\/([^/]+)\/security\/?$/, ['cluster']],
  ['schemas', /^\/c\/([^/]+)\/schemas\/?$/, ['cluster']],
  ['connect', /^\/c\/([^/]+)\/connect\/?$/, ['cluster']],
  // One connector of one Kafka Connect cluster, under the list.
  ['connector', /^\/c\/([^/]+)\/connect\/([^/]+)\/([^/]+)\/?$/, ['cluster', 'connect', 'connector']],
  ['streams', /^\/c\/([^/]+)\/streams\/?$/, ['cluster']],
  // One application, under the list.
  ['stream', /^\/c\/([^/]+)\/streams\/([^/]+)\/?$/, ['cluster', 'app']],
];

export function match(path: string): Route {
  for (const [name, re, keys] of patterns) {
    const m = re.exec(path);
    if (m) {
      const params: Record<string, string> = {};
      try {
        keys.forEach((k, i) => (params[k] = decodeURIComponent(m[i + 1])));
      } catch {
        return { name: 'notfound', params: {} }; // malformed percent-encoding
      }
      return { name, params };
    }
  }
  // An unknown address under a cluster keeps the cluster, for the header and its menus.
  const lost = /^\/c\/([^/%]+)\//.exec(path);
  return { name: 'notfound', params: lost ? { cluster: lost[1] } : {} };
}


// Depth of a screen in the hierarchy: home → cluster → rack → host →
// broker → topic, and group → topic.
export const depths: Record<string, number> = { home: 0, login: 0, rack: 2, machine: 3, broker: 4, topic: 5, group: 5, stream: 5 };
