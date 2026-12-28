// What the board of the health of Koncierge computes from a reading: the order of the clusters, the verdict and the figures,
// the cause under a cell, the errors gathered, the thickness of the ribbons and the phrase of the day the volume is full.
// The words and the formats are given by the page.
import type { HealthCell, HealthCluster, HealthErrorGroup, HealthLevel, HealthResources, HealthSource, KonciergeHealth } from '../../lib/api/platform';
import type { Tr } from '../../lib/fleetSummary';

export type Say = Tr & { age: (ms: number) => string; size: (bytes: number) => string; time: (ms: number) => string; date: (ms: number) => string; num: (n: number) => string };
export type Tone = '' | 'warn' | 'bad';

export const SOURCES: HealthSource[] = ['metadata', 'offsets', 'metalog', 'agents', 'connect', 'registry'];
/** Past this many clusters only those in default and the biggest writers have a line of their own. */
export const CROWD = 16;

export const span = (ms: number): string => {
  const s = Math.round(ms / 1000);
  return s < 120 ? `${s} s` : s < 5400 ? `${Math.round(s / 60)} min` : `${Math.floor(s / 3600)} h ${String(Math.floor((s % 3600) / 60)).padStart(2, '0')}`;
};

export const outside = (c: HealthCell): boolean => c.level === 'warn' || c.level === 'bad';
/** A source without which the cluster is not watched. */
const main = (c: HealthCell): boolean => c.source === 'metadata' || c.source === 'offsets';

export interface ClusterRow {
  c: HealthCluster;
  /** The sources outside their limit, the red first. */
  off: HealthCell[];
  worst: Tone;
  /** What it writes a day; null while nothing is measured. */
  perDay: number | null;
  /** Its history or its marks are refused: it writes no more. */
  stopped: boolean;
  kept?: NonNullable<HealthResources['clusters']>[number];
}

const RANK = { bad: 0, warn: 1, '': 2 } as const;

export function rows(h: KonciergeHealth): ClusterRow[] {
  const sizes = new Map((h.resources.clusters ?? []).map((k) => [k.id, k]));
  return h.clusters
    .map((c): ClusterRow => {
      const off = c.cells.filter(outside).sort((a, b) => RANK[a.level as 'bad' | 'warn'] - RANK[b.level as 'bad' | 'warn']);
      const kept = sizes.get(c.id);
      const stopped = !!(kept?.store_error || kept?.disk_full);
      const worst: Tone = stopped || off[0]?.level === 'bad' ? 'bad' : off.length ? 'warn' : '';
      return { c, off, worst, perDay: kept?.per_day_bytes ?? null, stopped, kept };
    })
    .sort((a, b) => RANK[a.worst] - RANK[b.worst] || (b.perDay ?? 0) - (a.perDay ?? 0));
}

/** The lines of the drawing, and the clusters gathered in boxes under them. */
export function shown(all: ClusterRow[]): { named: ClusterRow[]; rest: ClusterRow[] } {
  if (all.length <= CROWD) return { named: all, rest: [] };
  const bad = all.filter((r) => r.worst);
  const well = all.filter((r) => !r.worst);
  const named = [...bad, ...well.slice(0, Math.max(3, 8 - bad.length))];
  return { named, rest: all.filter((r) => !named.includes(r)) };
}

/** The clusters whose name or identifier holds what is typed. */
export const named = (list: ClusterRow[], query: string): ClusterRow[] => {
  const q = query.trim().toLowerCase();
  return q ? list.filter((r) => `${r.c.name} ${r.c.id}`.toLowerCase().includes(q)) : list;
};

export const BOX = 30;
/** The boxes of the clusters gathered under the lines: how many a row, and the height they take with their title. */
export function boxes(n: number, large: boolean): { cols: number; height: number } {
  const cols = large ? 5 : 4;
  return { cols, height: n ? 32 + Math.ceil(n / cols) * (BOX + 6) : 0 };
}

/** Agents that refuse the password of Koncierge: a matter of credentials, no right of Kafka. */
export const agentsRefused = (c: HealthCell): boolean =>
  c.source === 'agents' && (!!c.agents?.some((a) => a.state === 'denied') && !c.muted?.length || (c.rights?.[0] ?? c.right)?.operation === 'Authenticate');

/** "Read every one on time" holds only when each cluster has its main sources read so. */
export const readInTime = (list: ClusterRow[]): boolean =>
  list.every((r) => !r.worst && r.c.cells.some(main) && r.c.cells.every((c) => !main(c) || (c.state === 'ok' && c.level === 'ok')));

/** The lines of kafka-acls of the refused rights: a right is keyed by its resource, with or without the name it is on. */
export const grantLines = (rights: readonly { operation: string; resource: string; name?: string; copy?: string[] }[], keys: readonly string[]): string[] => [
  ...new Set(rights.filter((x) => keys.includes(`${x.operation} ${x.resource}`) || keys.includes(`${x.operation} ${x.resource} ${x.name}`)).flatMap((x) => x.copy ?? [])),
];

/** Why a source is not in time, in a few words; '' for one that has nothing to explain. */
export function causeOf(c: HealthCell, say: Say): string {
  const { t, tn } = say;
  if (outside(c) && agentsRefused(c)) return t('kb.cause.agents.refused');
  switch (c.state) {
    case 'partial':
      if (c.muted?.length) return tn('kb.cause.mute', c.muted.length, { ids: c.muted.join(', ') });
      return c.silent ? tn('kb.cause.agents', c.total ?? 0, { silent: c.silent, total: c.total ?? 0 }) : t('kb.cause.partial');
    case 'denied': {
      const r = c.rights?.[0] ?? c.right;
      return r ? t('kb.cause.denied', { right: [r.operation, r.resource].filter(Boolean).join(' ') }) : t('kb.cause.denied.unknown');
    }
    case 'failing':
      return tn('kb.cause.failing', c.failures ?? 1);
    case 'never':
      return c.failures ? tn('kb.cause.never', c.failures) : t('kb.cause.pending');
    case 'late':
      return t('kb.cause.late', { every: span(c.every_ms ?? 0) });
    case 'lost':
      return t('kb.cause.lost');
    default:
      return '';
  }
}

/** What a cell shows: the age of the last reading, or the word that stands for it; `quiet` for one with nothing to read. */
export function cellText(c: HealthCell, say: Say): { text: string; quiet: boolean } {
  const of = (text: string, quiet = false) => ({ text, quiet });
  if (c.state === 'off') return of('', true);
  if (c.state === 'sim') return of(say.t('kb.cell.sim'), true);
  if (c.state === 'blocked') return of(say.t('kb.cell.waiting'), true);
  if (c.state === 'lost') return of(say.t('kb.cell.lost'));
  if (c.state === 'denied') return of(say.t('kb.cell.denied'));
  // Not tried yet is not a failure: grey, and said as awaited.
  if (c.state === 'never') return c.level === 'none' ? of(say.t('kb.cell.waiting'), true) : of(say.t('kb.cell.never'));
  return c.age_ms < 0 ? of('—', true) : of(span(c.age_ms));
}

export interface Cause {
  /** Null for what stops the writing, which is of no source. */
  source: HealthSource | null;
  level: 'warn' | 'bad';
  text: string;
}

/** The causes written under a line: two at most, the red first; one when they say the same, or of a lost cluster. */
export function rowCauses(r: ClusterRow, say: Say): Cause[] {
  const all: Cause[] = r.off.map((x) => ({ source: x.source, level: x.level as 'warn' | 'bad', text: causeOf(x, say) }));
  const late = all.filter((c, i) => all.findIndex((o) => o.text === c.text) === i).slice(0, r.c.lost ? 1 : 2);
  if (!r.stopped) return late;
  return [{ source: null, level: 'bad', text: r.kept?.disk_full ? say.t('kb.cause.disk') : say.t('kb.cause.store', { error: r.kept?.store_error ?? '' }) }, ...late];
}

export interface Columns {
  /** The names, the first source, the width of a source, the end of the figure of a day, the ribbons, Koncierge. */
  A: number;
  S0: number;
  SW: number;
  DAY: number;
  R0: number;
  K0: number;
  K1: number;
  large: boolean;
}

/** The narrowest drawing: under it, the card scrolls sideways. */
export const NARROWEST = 960;

export function columns(width: number): Columns {
  const w = Math.max(width, NARROWEST);
  const [name, SW, day, ribbons] = w > 1400 ? [210, 104, 84, 250] : w >= 1080 ? [168, 80, 72, 126] : [138, 74, 62, 70];
  const A = 14, S0 = A + name, DAY = S0 + SW * SOURCES.length + day, R0 = DAY + 10;
  return { A, S0, SW, DAY, R0, K0: R0 + ribbons, K1: w - 14, large: w > 1400 };
}

export const HEAD = 38;
const CAUSE = 25;

/** The lines in the height of the card: the top of each, the height of a line without cause and of a cell. */
export function lines(height: number, causes: readonly boolean[], large: boolean): { tops: number[]; base: number; cell: number; end: number } {
  const under = causes.filter(Boolean).length * CAUSE;
  const base = Math.max(32, Math.min(large ? 62 : 54, (height - HEAD - 8 - under) / Math.max(1, causes.length)));
  let y = HEAD;
  const tops = causes.map((c) => {
    const at = y;
    y += base + (c ? CAUSE : 0);
    return at;
  });
  return { tops, base, cell: Math.min(32, base - 9), end: y };
}

/** How far the age is on the way to the limit, and where the pace expected stands on it (0 to 1); null without both. */
export function cellGauge(c: HealthCell): { far: number; pace: number } | null {
  const every = Math.max(c.every_ms ?? 0, c.paced_ms ?? 0);
  if (!c.warn_after_ms || !every || c.age_ms < 0) return null;
  return { far: Math.min(1, c.age_ms / c.warn_after_ms), pace: Math.min(1, every / c.warn_after_ms) };
}

export interface Failure extends HealthErrorGroup {
  sources: HealthSource[];
  bad: boolean;
}

/** What failed since the start: one line for one reason on one cluster, whatever the sources it stops; the red ones first. */
export function merged(h: KonciergeHealth): Failure[] {
  const red = (e: HealthErrorGroup) => h.clusters.some((c) => c.id === e.cluster && c.cells.some((x) => x.source === e.source && x.level === 'bad'));
  const by = new Map<string, Failure>();
  for (const e of h.errors) {
    const key = `${e.cluster}|${e.sample}`;
    const o = by.get(key);
    if (!o) by.set(key, { ...e, sources: [e.source], bad: red(e) });
    else {
      o.sources.push(e.source);
      o.count += e.count;
      o.last_at = Math.max(o.last_at, e.last_at);
      o.bad ||= red(e);
    }
  }
  return [...by.values()].sort((a, b) => Number(b.bad) - Number(a.bad) || b.count - a.count);
}

/** A ribbon as thick as what is written a day, `most` px for the biggest writer; a thin line at the least. */
export const thickness = (perDay: number, top: number, most: number): number => Math.max(1.2, top > 0 ? (perDay / top) * most : 0);

export interface Full {
  value: string;
  words: string;
  sub: string;
  tip: string;
  level: Tone;
}

const toneOf = (l: HealthLevel | undefined): Tone => (l === 'warn' || l === 'bad' ? l : '');

/** The day the volume is full, or why it cannot be said. */
export function fullPhrase(res: HealthResources, say: Say): Full {
  const { t, tn } = say;
  const of = (value: string, words = '', sub = '', level: Tone = '', tip = ''): Full => ({ value, words, sub, level, tip });
  if (!res.at) return of(t('kb.full.unmeasured'));
  // No day ahead once nothing is written any more: the volume is full, or every history is refused.
  const kept = res.clusters ?? [];
  if (kept.some((c) => c.disk_full) || (kept.length && kept.every((c) => c.store_error))) return of(t('kb.full.stopped'), '', '', 'bad');
  if (!res.volume_known) return of(t('kb.full.unmeasurable'));
  const reasons = res.reasons ?? [];
  const level = toneOf(res.volume_level);
  // Filled by other programs: the day says nothing of it, the share of the volume does.
  if (reasons.some((r) => r.startsWith('volume')) && !reasons.some((r) => r.startsWith('projection')))
    return of(`${Math.round(res.used_ratio * 100)} %`, t('kb.full.used'), t('kb.full.used.sub'), level, t('kb.full.used.tip'));
  switch (res.projection) {
    case 'days': {
      if (res.projection_days < 1) return of(t('kb.full.today'), t('kb.full.days.words'), '', level);
      // An upper bound is rounded up: a figure under it would promise too little time as if it were known.
      const days = res.projection_at_most ? Math.ceil(res.projection_days) : Math.floor(res.projection_days);
      const said = `${say.num(days)} ${tn('kb.full.days', days)}`;
      const date = say.date(res.at + res.projection_days * 86_400_000);
      return of(res.projection_at_most ? t('kb.full.atmost', { days: said }) : said, t('kb.full.days.words'), t(res.projection_at_most ? 'kb.full.days.sub.atmost' : 'kb.full.days.sub', { date }), level);
    }
    case 'never':
      return of(t('kb.full.never'), '', res.settles_bytes ? t(res.scope === 'yours' ? 'kb.full.never.sub.yours' : 'kb.full.never.sub', { size: say.size(res.settles_bytes) }) : '', level);
    case 'empty':
      return of(t('kb.full.empty'), '', '', level);
    case 'early':
      return of(t('kb.full.early'), '', t('kb.full.early.sub'), level);
    default:
      return of(t('kb.full.unmeasured'));
  }
}

/** The bubble of its own share: seen in part, its base is not in the sum and is not said to weigh 0. */
export const ownTip = (res: HealthResources, say: Say): string =>
  res.meta_bytes === undefined || res.scope === 'yours' ? say.t('kb.vol.own.tip.yours', { size: say.size(res.own_bytes) }) : say.t('kb.vol.own.tip', { size: say.size(res.own_bytes), meta: say.size(res.meta_bytes) });

export interface Verdict {
  niveau: 'ok' | 'warn' | 'bad' | 'mute';
  nom: string;
  texte: string;
}

/** The verdict, as the server ranks it: a cluster not read or the writing stopped, the volume, a late source, all well. */
function verdictOf(h: KonciergeHealth, all: ClusterRow[], down: number, say: Say): Verdict {
  const { t, tn } = say;
  const of = (niveau: Verdict['niveau'], nom: string, texte: string): Verdict => ({ niveau, nom, texte });
  if (down) return of('mute', t('kb.verdict.down'), t('kb.verdict.down.text', { time: say.time(down) }));
  const res = h.resources;
  const off = all.flatMap((r) => r.off.map((x) => ({ r, x })));
  const reasons = res.reasons ?? [];
  const volume = (niveau: 'warn' | 'bad'): Verdict => {
    const pct = Math.round(res.used_ratio * 100);
    const used = () => of(niveau, t('kb.verdict.used', { pct }), t('kb.verdict.used.text'));
    const stopped = all.find((r) => r.stopped);
    const refused = () => of(niveau, t('kb.verdict.store'), t('kb.verdict.store.text', { name: stopped?.c.name ?? '' }));
    if (stopped) return refused();
    if (reasons.includes('volume_bad')) return used();
    if (reasons.some((r) => r.startsWith('projection')) && res.projection === 'days') {
      const days = res.projection_at_most ? Math.ceil(res.projection_days) : Math.floor(res.projection_days);
      return of(niveau, res.projection_days < 1 ? t('kb.verdict.full.today') : tn(res.projection_at_most ? 'kb.verdict.full.atmost' : 'kb.verdict.full', days), t('kb.verdict.full.text'));
    }
    return reasons.some((r) => r.startsWith('volume')) ? used() : refused();
  };
  if (h.verdict.level === 'bad') {
    if (h.verdict.code === 'resources') return volume('bad');
    const blind = all.filter((r) => r.off.some((x) => x.level === 'bad' && main(x)));
    const one = blind[0];
    if (one) {
      const name = blind.length > 1 ? tn('kb.verdict.blinds', blind.length) : t(one.off.some((x) => x.state === 'never') ? 'kb.verdict.blind.never' : 'kb.verdict.blind.gone', { name: one.c.name });
      const also = off.length - one.off.filter(main).length;
      return of('bad', name, blind.length === 1 && also > 0 ? tn('kb.verdict.also', also, { name: one.c.name }) : one.c.name);
    }
  }
  if (h.verdict.level === 'warn' && h.verdict.code === 'resources') return volume('warn');
  const first = off[0];
  const read = all.reduce((n, r) => n + r.c.cells.filter((x) => !['off', 'sim', 'blocked'].includes(x.state)).length, 0);
  if (first) return of(first.x.level === 'bad' ? 'bad' : 'warn', tn('kb.verdict.sources', off.length, { total: read }), `${first.r.c.name}, ${causeOf(first.x, say)}`);
  if (!all.length) return of('mute', t('kb.verdict.empty'), t('kb.verdict.empty.text'));
  const good = all.reduce((n, r) => n + r.c.cells.filter((x) => x.state === 'ok' && x.level === 'ok').length, 0);
  if (!good) return of('mute', t('kb.verdict.none'), t('kb.verdict.none.text'));
  return of('ok', t('kb.verdict.ok'), tn('kb.verdict.ok.text', good));
}

/** What the right side reads: the cluster and the source of the address, else the worst cluster, else the biggest writer. */
export function chosen(all: ClusterRow[], cluster: string | null, source: string | null): { row: ClusterRow; cell?: HealthCell } | undefined {
  const asked = all.find((r) => r.c.id === cluster);
  if (asked) return { row: asked, cell: asked.c.cells.find((c) => c.source === source) };
  const row = all.find((r) => r.worst) ?? [...all].sort((a, b) => (b.perDay ?? 0) - (a.perDay ?? 0))[0];
  return row && { row, cell: row.off[0] };
}

/** What to do, the first that holds, in the order of the verdict of the server. */
export function todoOf(h: KonciergeHealth, down: number, say: Say): string {
  const { t } = say;
  const all = rows(h);
  if (down) return t('kb.todo.down');
  if (!all.length) return t('kb.todo.add');
  const res = h.resources;
  const stopped = all.find((r) => r.kept?.disk_full) ?? all.find((r) => r.stopped);
  if (stopped) return stopped.kept?.disk_full ? t('kb.todo.store', { name: stopped.c.name }) : t('kb.todo.store.failing', { name: stopped.c.name, error: stopped.kept?.store_error ?? '' });
  const off = all.flatMap((r) => r.off.map((x) => ({ name: r.c.name, x })));
  const blind = off.find((o) => o.x.level === 'bad' && main(o.x));
  const reasons = res.reasons ?? [];
  // The order of the verdict: the volume before a cluster not read when the verdict is the volume.
  if (h.verdict.code === 'resources' || !blind) {
    if (reasons.includes('volume_bad')) return t('kb.todo.used');
    if (reasons.some((r) => r.startsWith('projection'))) {
      if (res.scope === 'yours') return t('kb.todo.full.yours');
      const top = [...all].sort((a, b) => (b.perDay ?? 0) - (a.perDay ?? 0))[0];
      return t('kb.todo.full', { name: top.c.name, pct: res.per_day_bytes > 0 ? Math.round(((top.perDay ?? 0) / res.per_day_bytes) * 100) : 0 });
    }
    if (reasons.some((r) => r.startsWith('volume'))) return t('kb.todo.used');
  }
  const first = blind ?? off[0];
  if (!first) return t(all.some((r) => r.c.cells.some((c) => c.state === 'ok')) ? 'kb.todo.none' : 'kb.todo.wait');
  const { x, name } = first;
  // An annex source is named: the cluster itself is read.
  const source = main(x) ? '' : t(`kb.todo.source.${x.source}`);
  const age = x.age_ms < 0 ? '' : span(x.age_ms);
  const unread = () => {
    if (!source) return age ? t('kb.todo.failing', { name, age }) : t('kb.todo.failing.none', { name });
    return age ? t('kb.todo.annex', { source, name, age }) : t('kb.todo.annex.none', { source, name });
  };
  if (agentsRefused(x)) return t('kb.todo.agents.refused', { name });
  switch (x.state) {
    case 'partial':
      if (x.muted?.length) return t('kb.todo.partial.mute', { ids: x.muted.join(', '), name });
      if (x.silent) return t('kb.todo.partial.agents', { name });
      return source ? t('kb.todo.partial.annex', { source, name }) : t('kb.todo.partial', { name });
    case 'never':
      return source ? unread() : t('kb.todo.never', { name });
    case 'failing':
      return unread();
    case 'denied': {
      const r = x.rights?.[0] ?? x.right;
      if (!r) return t('kb.todo.denied.unknown', { name });
      const right = [r.operation, r.resource].filter(Boolean).join(' ');
      return source ? t('kb.todo.denied.annex', { right, source, name }) : t('kb.todo.denied', { right });
    }
    case 'lost':
      return t('kb.todo.lost', { name });
    default:
      if (x.level === 'bad') return unread();
      return source ? t('kb.todo.late.annex', { source, name }) : t('kb.todo.late', { name });
  }
}

export interface Figure {
  id: string;
  valeur: string;
  libelle: string;
  niveau?: 'warn' | 'bad';
}

/** The verdict and the four figures. `down`: the date of the last state received when the server no longer answers, else 0.
 *  `narrow`: the short words, for a band that would cut the long ones. */
export function topline(h: KonciergeHealth, down: number, say: Say, narrow = false): { verdict: Verdict; items: Figure[] } {
  const { t, tn } = say;
  const all = rows(h);
  const res = h.resources;
  const blind = all.filter((r) => r.off.some((x) => x.level === 'bad' && main(x))).length;
  const read = all.filter((r) => !r.off.some((x) => x.level === 'bad' && main(x)) && r.c.cells.some((x) => main(x) && x.age_ms >= 0)).length;
  const measured = all.filter((r) => r.perDay !== null);
  const top = [...measured].sort((a, b) => (b.perDay ?? 0) - (a.perDay ?? 0))[0];
  const share = top && res.per_day_bytes > 0 ? Math.round(((top.perDay ?? 0) / res.per_day_bytes) * 100) : 0;
  const errors = h.errors.reduce((n, e) => n + e.count, 0);
  return {
    verdict: verdictOf(h, all, down, say),
    items: [
      {
        id: 'clusters',
        valeur: tn('kb.clusters', all.length),
        libelle: blind ? tn('kb.clusters.blind', blind, { read, n: blind }) : read < all.length ? t('kb.clusters.pending', { read, n: all.length - read }) : t('kb.clusters.read'),
      },
      {
        id: 'day',
        valeur: measured.length ? say.size(res.per_day_bytes) : '—',
        libelle: res.scope === 'yours' ? t('kb.day.yours') : share ? t(narrow ? 'kb.day.short' : 'kb.day.top', { pct: share, name: narrow ? top.c.name.replace(/^kafka-/, '') : top.c.name }) : t('kb.day'),
      },
      { id: 'memory', valeur: res.at ? say.size(res.heap_bytes) : '—', libelle: narrow ? t('kb.memory.short') : tn('kb.memory', res.goroutines, { n: say.num(res.goroutines) }) },
      {
        id: 'errors',
        valeur: errors ? tn('kb.errors', errors, { n: say.num(errors) }) : t('kb.errors.none'),
        libelle: t(narrow ? 'kb.errors.since.short' : 'kb.errors.since', { time: say.time(h.started_at) }),
        niveau: errors ? (blind ? 'bad' : 'warn') : undefined,
      },
    ],
  };
}

/** A phrase on as many lines as `avail` px ask, measured by `width`. */
export function wrap(text: string, avail: number, width: (s: string) => number): string[] {
  const out: string[] = [];
  for (const word of text ? text.split(' ') : []) {
    const next = out.length ? `${out[out.length - 1]} ${word}` : word;
    if (out.length && width(next) <= avail) out[out.length - 1] = next;
    else out.push(word);
  }
  return out;
}

export const FAILURE = 48;
const FAILURES_SHOWN = 4;
const TANK_MIN = 130;

/** Under the head of Koncierge: the height of its cylinder and how many failures stand under the day, out of `failures`. */
export function tankRoom(height: number, failures: number, large: boolean): { tank: number; shown: number } {
  // What is left once the head of the block, the day and its words have their room.
  const room = height - HEAD - 166;
  const shown = failures ? Math.max(1, Math.min(FAILURES_SHOWN, failures, Math.floor((room - TANK_MIN - 26) / FAILURE))) : 0;
  const tank = Math.max(TANK_MIN, Math.min(large ? 520 : 400, room - (shown ? 26 + shown * FAILURE : 0)));
  return { tank, shown };
}

/** Where each ribbon reaches the cylinder: piled in the liquid, inside its walls. `level` is the y of the liquid. */
export function arrivals(widths: readonly number[], level: number, top: number, bottom: number): number[] {
  const sum = widths.reduce((a, w) => a + w, 0);
  let y = Math.min(bottom - 14 - sum, Math.max(top + 14, level + (bottom - level - sum) / 2));
  return widths.map((w) => {
    const mid = y + w / 2;
    y += w;
    return mid;
  });
}
