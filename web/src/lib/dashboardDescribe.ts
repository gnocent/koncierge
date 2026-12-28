// The plain-language line of a dashboard block, written from its five fields (object, selection, measure, reduce, window), and the title of a block that has none.
// Pure: the translation is injected (`Tr`), as in fleetSummary.ts; the names read are the dashboard.* keys of i18n/dashboard.ts.
import type { DashboardBlock, DashboardSelection } from './api/dashboard';

export interface Tr {
  t: (key: string, vars?: Record<string, string | number>) => string;
}

/** A key's text, or `undefined` when the catalogue has no such key (t returns the key itself). */
function maybe(tr: Tr, key: string): string | undefined {
  const s = tr.t(key);
  return s === key ? undefined : s;
}

const plural = (tr: Tr, o: string) => tr.t(`dashboard.object.${o}.plural`);

/** What a saturation block watches: its measure when it has one, else the disk (the retention for a group). */
function saturationLimit(b: DashboardBlock): 'disk' | 'retention' | 'fd' | 'memory' {
  if (b.measure === 'broker_fd_used_ratio') return 'fd';
  if (b.measure === 'host_memory_used_ratio') return 'memory';
  return b.object === 'group' ? 'retention' : 'disk';
}

/** The measure as a ranking noun (« retard »), else its label in lower case without the unit. */
function by(tr: Tr, measure: string): string {
  return maybe(tr, `dashboard.by.${measure}`) ?? tr.t(`dashboard.measure.${measure}`).replace(/\s*\(.*\)$/, '').toLowerCase();
}

/** The names or the pattern alone (what a flow or a readers selection reads from). */
function raw(sel: DashboardSelection): string {
  return sel.mode === 'pattern' ? (sel.pattern ?? '') : (sel.names ?? []).join(', ');
}

/** The selection as a phrase: « Les 3 consumer groups au plus fort retard », « topics orders.* », « consumer groups lecteurs de orders.* ». */
function selection(tr: Tr, b: DashboardBlock): string {
  const sel = b.selection;
  const objects = plural(tr, b.object);
  if (sel.mode === 'top') {
    const measure = sel.by ?? b.measure;
    if (sel.n === 1) return tr.t('dashboard.desc.top.one', { object: tr.t(`dashboard.object.${b.object}`), by: by(tr, measure) });
    const n = sel.n ?? 0;
    if (maybe(tr, `dashboard.desc.top.${measure}`)) return tr.t(`dashboard.desc.top.${measure}`, { n, objects });
    return tr.t('dashboard.desc.top', { n, objects, by: by(tr, measure) });
  }
  if (sel.mode === 'readers') {
    const topics = sel.of ? raw(sel.of) : '';
    return topics ? tr.t('dashboard.desc.readersOf', { objects, topics }) : objects;
  }
  if (sel.mode === 'all') return tr.t('dashboard.desc.all', { objects });
  const v = raw(sel);
  return v ? `${objects} ${tr.t(sel.mode === 'pattern' ? 'dashboard.desc.pattern' : 'dashboard.desc.names', sel.mode === 'pattern' ? { pattern: v } : { names: v })}` : objects;
}

function reduce(tr: Tr, b: DashboardBlock, worst: boolean): string {
  if (worst && b.reduce === 'sum') return tr.t('dashboard.reduce.worst');
  if (b.reduce !== 'each') return tr.t(`dashboard.reduce.${b.reduce}`);
  if (b.form === 'bars') return tr.t('dashboard.reduce.each.bars');
  const one = maybe(tr, `dashboard.object.${b.object}.short`) ?? tr.t(`dashboard.object.${b.object}`);
  return tr.t('dashboard.reduce.each', { object: one });
}

/** The line under a block, pieces joined by « · »; empty for an indicator (the tile says it). */
export function describe(b: DashboardBlock, tr: Tr, worst = false): string {
  if (b.form === 'indicator') return '';
  if (b.form === 'cluster_state') return tr.t(b.clusters.length === 1 ? 'dashboard.desc.clusterStateOne' : 'dashboard.desc.clusterState', { n: b.clusters.length });
  const win = tr.t(`dashboard.window.${b.window}`);
  if (b.form === 'cumulative') return win;
  if (b.form === 'candles') return [win, tr.t(`dashboard.candles.desc.${b.window}`)].join(tr.t('dashboard.desc.join'));
  if (b.form === 'ridges') return [win, tr.t('dashboard.ridges.desc')].join(tr.t('dashboard.desc.join'));
  if (b.form === 'parallel' || b.form === 'marimekko') return win;
  // The new forms have no measure: their line is the phrase of the form, the object it follows and the window.
  if (b.form === 'saturation') {
    const lim = saturationLimit(b);
    const what = raw(b.selection) || (b.selection.mode === 'all' ? plural(tr, b.object) : selection(tr, b));
    return [tr.t(lim === 'disk' ? 'dashboard.saturation.desc' : `dashboard.saturation.desc.${lim}`), what, win].filter(Boolean).join(tr.t('dashboard.desc.join'));
  }
  if (b.form === 'quadrant') {
    const d = b.measure_size ? tr.t('dashboard.quadrant.descSize', { size: tr.t(`dashboard.measure.${b.measure_size}`) }) : tr.t('dashboard.quadrant.desc');
    return [tr.t(`dashboard.measure.${b.measure}`), tr.t(`dashboard.measure.${b.measure_y}`), d, win].join(tr.t('dashboard.desc.join'));
  }
  if (b.form === 'ranking' || b.form === 'horizon' || b.form === 'beforeafter' || b.form === 'deviation' || b.form === 'peaks') {
    return [tr.t(`dashboard.measure.${b.measure}`), selection(tr, b), tr.t(`dashboard.${b.form}.desc`), win].join(tr.t('dashboard.desc.join'));
  }
  if (b.form === 'waterfall') return [tr.t(`dashboard.measure.${b.measure}`), tr.t('dashboard.waterfall.desc'), win].join(tr.t('dashboard.desc.join'));
  if (b.form === 'balance') return [tr.t('dashboard.balance.desc'), win].join(tr.t('dashboard.desc.join'));
  if (b.form === 'thread' || b.form === 'events') {
    const what = b.form === 'events' ? '' : raw(b.selection) || (b.selection.mode === 'all' ? plural(tr, b.object) : selection(tr, b));
    return [tr.t(`dashboard.${b.form}.desc`), what, win].filter(Boolean).join(tr.t('dashboard.desc.join'));
  }
  if (b.form === 'multiples' || b.form === 'treemap' || b.form === 'topology') {
    const m = tr.t(`dashboard.measure.${b.measure}`);
    return [m, selection(tr, b), tr.t(`dashboard.${b.form}.desc`), win].join(tr.t('dashboard.desc.join'));
  }
  if (b.form === 'partitions' || b.form === 'matrix' || b.form === 'calendar') {
    const what = b.form === 'matrix' ? '' : raw(b.selection);
    const m = b.form === 'calendar' ? tr.t(`dashboard.measure.${b.measure}`) : '';
    const timed = (b.form === 'partitions' && b.measure !== '' && b.window !== 'now') || (b.form === 'matrix' && b.measure === 'group_topic_delay');
    return [m, tr.t(`dashboard.${b.form}.desc${timed ? '.time' : ''}`), what, win].filter(Boolean).join(tr.t('dashboard.desc.join'));
  }
  let parts: string[];
  if (b.form === 'flow') {
    const v = raw(b.selection);
    const flow = b.object === 'group' ? tr.t('dashboard.desc.flowGroup', { group: v }) : tr.t('dashboard.desc.flow', { topics: v });
    parts = [flow, tr.t(b.measure === 'group_read' ? 'dashboard.desc.flowRead' : 'dashboard.desc.flowColor'), win];
  } else {
    parts = [tr.t(`dashboard.measure.${b.measure}`), selection(tr, b), reduce(tr, b, worst), win];
    if (b.usual) parts.push(tr.t('dashboard.menu.usual').toLowerCase());
  }
  return parts.join(tr.t('dashboard.desc.join'));
}

const upperFirst = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
/** The name of a measure inside a sentence: « débit entrant », but « CPU du broker ». */
export const lowerFirst = (s: string) => (/^\p{Lu}\p{Lu}/u.test(s) ? s : s.charAt(0).toLowerCase() + s.slice(1));

const FEMININE = /^(alerte|croissance|écriture|entrée|file|lecture|mémoire|partition|production|réduction|réplication|sortie|taille|validation)s?$/;
/** The ending of the key of an adjective said of a measure: « .f », « .p », « .fp » or nothing, from the first word of its French name. The English words of these keys are all the same. */
export function agreement(noun: string): '' | '.f' | '.p' | '.fp' {
  const first = noun.toLowerCase().split(/[\s,(]/)[0];
  const [f, p] = [FEMININE.test(first), first.endsWith('s') && first !== 'temps'];
  return f && p ? '.fp' : f ? '.f' : p ? '.p' : '';
}

/** The title of a block: the one it has, else a phrase drawn from its fields. */
export function titleOf(b: DashboardBlock, tr: Tr): string {
  if (b.title) return b.title;
  if (b.id === 'proposal-lag') return tr.t('dashboard.proposal.topGroups', { n: b.selection.n ?? 3 });
  if (b.id === 'proposal-disk') return tr.t('dashboard.proposal.brokerDisk');
  if (b.id === 'proposal-growth') return tr.t('dashboard.proposal.growingTopics');
  if (b.form === 'cluster_state') return tr.t('dashboard.title.clusterState');
  // No measure here: events comes before the cluster object (its object is the cluster).
  if (b.form === 'events') return tr.t('dashboard.events.title', { cluster: b.clusters.join(', ') });
  if (b.form === 'thread') return tr.t('dashboard.thread.title', { name: raw(b.selection) });
  if (b.form === 'partitions') {
    const name = raw(b.selection);
    return b.measure && b.window !== 'now' ? tr.t('dashboard.partitions.title.time', { name, measure: tr.t(`dashboard.measure.${b.measure}`) }) : tr.t('dashboard.partitions.title', { name });
  }
  if (b.form === 'cumulative') return tr.t('dashboard.cumulative.title', { name: raw(b.selection) });
  // The cluster object has no selection: its name is the cluster's.
  if (b.form === 'candles' || b.form === 'ridges') return tr.t(`dashboard.${b.form}.title`, { measure: tr.t(`dashboard.measure.${b.measure}`), name: raw(b.selection) || b.clusters.join(', ') });
  if (b.form === 'parallel') {
    const n = 1 + (b.measures?.length ?? 0);
    return tr.t('dashboard.parallel.title', { objects: upperFirst(plural(tr, b.object)), n: maybe(tr, `dashboard.parallel.count.${n}`) ?? n });
  }
  if (b.form === 'marimekko') return tr.t('dashboard.marimekko.title');
  if (b.form === 'matrix') return tr.t(b.measure === 'group_topic_delay' ? 'dashboard.matrix.title.time' : 'dashboard.matrix.title');
  if (b.form === 'calendar') return tr.t('dashboard.calendar.title', { measure: tr.t(`dashboard.measure.${b.measure}`), name: raw(b.selection), window: tr.t(`dashboard.window.${b.window}`) });
  if (b.form === 'saturation') {
    const lim = saturationLimit(b);
    if (lim !== 'disk') return tr.t(`dashboard.saturation.title.${lim}`, { cluster: b.clusters.join(', ') });
  }
  if (b.form === 'balance') return tr.t('dashboard.balance.title', { cluster: b.clusters.join(', ') });
  if (b.form === 'quadrant') return tr.t('dashboard.quadrant.title', { objects: upperFirst(plural(tr, b.object)), x: lowerFirst(tr.t(`dashboard.measure.${b.measure}`)), y: lowerFirst(tr.t(`dashboard.measure.${b.measure_y}`)) });
  if (b.form === 'waterfall') return tr.t('dashboard.waterfall.title', { measure: tr.t(`dashboard.measure.${b.measure}`), name: raw(b.selection) || b.clusters.join(', ') });
  if (b.form === 'ranking' || b.form === 'horizon' || b.form === 'beforeafter' || b.form === 'deviation') return tr.t(`dashboard.${b.form}.title`, { measure: tr.t(`dashboard.measure.${b.measure}`), objects: plural(tr, b.object) });
  if (b.form === 'saturation') return tr.t(b.object === 'host' ? 'dashboard.saturation.title.host' : b.object === 'rack' ? 'dashboard.saturation.title.rack' : 'dashboard.saturation.title', { cluster: b.clusters.join(', ') });
  if (b.object === 'cluster') return [tr.t(`dashboard.measure.${b.measure}`), b.clusters.join(', ')].join(tr.t('dashboard.desc.join'));
  if (b.form === 'multiples' || b.form === 'treemap' || b.form === 'topology') return tr.t(`dashboard.${b.form}.title`, { measure: tr.t(`dashboard.measure.${b.measure}`), objects: plural(tr, b.object) });
  if (b.selection.mode === 'top') {
    const measure = tr.t(`dashboard.measure.${b.measure}`);
    // Ranked by another measure than the one drawn (the heat of the write rate of the largest topics): the title says what the numbers are.
    if ((b.selection.by ?? b.measure) !== b.measure) return [measure, lowerFirst(selection(tr, b))].join(tr.t('dashboard.desc.join'));
    return [selection(tr, b), measure.match(/\([^)]*\)$/)?.[0]].filter(Boolean).join(' ');
  }
  return [tr.t(`dashboard.measure.${b.measure}`), selection(tr, b)].join(tr.t('dashboard.desc.join'));
}
