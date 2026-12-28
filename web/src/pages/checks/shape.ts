// Exploitation › Contrôles in pure functions: the verdict, the figures, what each row says, the two lines of a cause,
// the order and the fold of what is drawn, the heights of the rows.
import type { CheckFinding, CheckId, CheckStatus, ChecksFull, PopulationBroker } from '../../lib/api/checks.ts';
import { STALE_MS } from '../../lib/checks.ts';
import type { Tr } from '../../lib/fleetSummary.ts';
import type { Picto } from '../../lib/pictos.ts';

/** The rows of the screen, in order; the first four are those of the brokers and share the columns of the racks. */
export const ROWS: CheckId[] = ['broker_config_differs', 'listeners_differ', 'auto_create', 'unclean_election', 'min_isr_one', 'family_outlier'];
export const BROKER_ROWS = ROWS.slice(0, 4);
export const PICTO: Record<CheckId, Picto> = { broker_config_differs: 'configuration', listeners_differ: 'net-in', auto_create: 'gesture', unclean_election: 'crown', min_isr_one: 'copies', family_outlier: 'folder' };
/** At most this many topics, each one is named. */
export const FEW_TOPICS = 24;

/** Times are those of the server's clock, `clock` writes them; `failed`: the last call did not answer. */
export interface Context {
  words: Tr;
  clock: (ms: number) => string;
  duration: (ms: number) => string;
  failed?: boolean;
}

export const isStale = (r: Pick<ChecksFull, 'live' | 'at' | 'answered_at'>, failed = false): boolean => failed || !r.live || r.answered_at - r.at > STALE_MS;

export const status = (r: ChecksFull, k: CheckId): CheckStatus => r.checks.find((c) => c.check === k)!;
export const findingsOf = (r: ChecksFull, k: CheckId): CheckFinding[] => r.findings.filter((f) => f.check === k);
/** Nobody is the culprit: every finding of the check is a tie between brokers. */
export const isTie = (r: ChecksFull, k: CheckId): boolean => {
  const l = findingsOf(r, k);
  return l.length > 0 && l.every((f) => f.tie);
};

/** The brokers as they are drawn: by rack, in the order of the server (an empty name: no rack). */
export function racksOf(brokers: PopulationBroker[]): { name: string; brokers: PopulationBroker[] }[] {
  const out: { name: string; brokers: PopulationBroker[] }[] = [];
  for (const b of brokers) {
    if (out.at(-1)?.name !== b.rack) out.push({ name: b.rack, brokers: [] });
    out.at(-1)!.brokers.push(b);
  }
  return out;
}

export type Mark = 'ok' | 'past' | 'bad' | 'warn' | 'info' | 'unsure' | 'none' | 'idle';
/** The sign of a row: green means read and good, nothing else. */
export function markOf(r: ChecksFull, k: CheckId, stale: boolean): Mark {
  const s = status(r, k);
  if (isTie(r, k)) return 'none';
  if (s.state === 'found') return s.level === 'severe' ? 'bad' : (s.level ?? 'info');
  if (s.state === 'nothing') return 'idle';
  if (s.state === 'unjudged') return 'unsure';
  if (s.state === 'passed') return stale ? 'past' : 'ok';
  // Partial: something unread or unsettled, else only values kept from a past reading.
  const unread = s.unread + (s.topics?.unread ?? 0) + (s.moving ?? 0);
  return unread === 0 && s.old + (s.topics?.old ?? 0) > 0 ? 'past' : 'unsure';
}

const POLICY: Record<string, string> = { delete: 'delete', compact: 'compact', 'compact,delete': 'compact + delete' };
/** A value as it is said: a duration set in ms or in hours as a duration, anything else as it is. */
export function said(key: string, v: string, x: Context): string {
  if (POLICY[v]) return POLICY[v];
  const ms = key.endsWith('.ms') ? Number(v) : key.endsWith('.hours') ? Number(v) * 36e5 : NaN;
  if (!Number.isFinite(ms) || v === '') return v;
  return ms < 0 ? x.words.t('cb.unlimited') : x.duration(ms);
}

/** What sets a broker apart, in two short lines: the setting, then its value beside the one of the others. */
export function cause(f: CheckFinding, x: Context): [string, string] {
  const { words } = x;
  const v = f.values?.[0];
  const major = f.majority_value ?? '';
  const n = f.majority_count ?? 0;
  if (!v) return [f.key ?? '', f.found];
  const list = (s: string) => s.split(',').filter(Boolean);
  const many = major.includes(',') || v.value.includes(',') || f.check === 'listeners_differ';
  const extra = many ? list(v.value).filter((l) => !list(major).includes(l)) : [];
  const lack = many && !extra.length ? list(major).filter((l) => !list(v.value).includes(l)) : [];
  if (f.check === 'listeners_differ') return extra.length ? [extra[0], words.tn('cb.cause.only', n)] : [lack[0] ?? v.value, words.tn('cb.cause.missing', n)];
  const key = f.key ?? '';
  if (extra.length) return [key, words.t('cb.cause.more', { list: extra.join(', ') })];
  if (lack.length) return [key, words.t('cb.cause.less', { list: lack.join(', ') })];
  const here = v.absent ? words.t('cb.unset') : said(key, v.value, x);
  const there = f.majority_absent ? words.t('cb.unset') : said(key, major, x);
  return [key, f.tie ? here : words.t('cb.cause.when', { here, n, of: f.of ?? 0, there })];
}

/** What a row found: two lines, the level of the first when something stands apart, and the age of values kept. */
export interface Said {
  a: string;
  b: string;
  level?: 'bad' | 'warn' | 'info';
  note?: string;
}

export function rowSaid(r: ChecksFull, k: CheckId, x: Context): Said {
  const { words } = x;
  const s = status(r, k);
  const found = findingsOf(r, k);
  const old = s.old_at ? words.t('cb.old', { time: x.clock(s.old_at) }) : s.old + (s.topics?.old ?? 0) > 0 ? words.t('cb.oldUndated') : '';
  // What the check left aside, under what it found.
  const note = [old, s.moving ? words.tn('cb.moving', s.moving) : '', s.few ? words.tn('cb.outside', s.few) : '', s.no_address ? words.tn('cb.noAddress', s.no_address) : ''].filter(Boolean).join(' · ') || undefined;
  const compared = s.judged - (s.no_address ?? 0);
  const say = (a: string, b: string, level?: Said['level']): Said => ({ a, b, level, note });
  const unread = s.unit === 'brokers' ? words.tn('cb.unreadBrokers', s.unread) : words.tn('cb.unreadTopics', s.unread);
  const noMajority = words.t('cb.noMajority');
  if (isTie(r, k)) return say(noMajority, words.tn('cb.tieSettings', found.length));
  if (s.state === 'unjudged') return say(words.t('cb.unread'), words.t('cb.readOf', { n: s.judged, of: s.of }));
  if (s.state === 'found') {
    const level = s.level === 'severe' ? 'bad' : (s.level ?? 'info');
    if (k === 'family_outlier') {
      return say(words.tn('cb.apart', apartTopics(r)), words.tn('cb.inFamilies', new Set(found.map((f) => f.family)).size), level);
    }
    if (k === 'min_isr_one') {
      const weak = r.population.copies.weak;
      return say(words.tn('cb.weak', weak), words.tn('cb.atTwo', r.population.copies.ok), level);
    }
    if (k === 'auto_create' || k === 'unclean_election') {
      if (s.allowed_by) return say(words.tn('cb.allowedOn', s.allowed_by), s.allowed_by < s.judged ? words.t('cb.elsewhere') : words.tn('cb.over', s.judged), level);
      const topics = found.reduce((n, f) => n + (f.scope === 'topic' ? f.total : 0), 0);
      return say(words.tn('cb.allowedTopics', topics), words.t('cb.brokersForbid'), level);
    }
    const odd = apartBrokers(r, [k]).length;
    return say(words.tn('cb.brokersApart', odd), k === 'listeners_differ' ? words.tn('cb.alike', Math.max(0, compared - odd)) : words.tn('cb.onSettings', found.length), level);
  }
  if (s.state === 'nothing') {
    if (k === 'family_outlier') return say(words.t('cb.nothing'), words.t('cb.tooSmall'));
    return say(words.t('cb.nothing'), s.unit === 'topics' ? words.t('cb.noTopic') : words.tn('cb.over', s.judged));
  }
  // Partial or passed.
  if (k === 'family_outlier') {
    const f = s.families!;
    if (f.no_majority) return say(words.tn('cb.torn', f.no_majority), words.tn('cb.agree', f.same));
    if (!f.same && s.unread) return say(words.t('cb.unread'), unread);
    if (f.partial || s.unread) return say(words.tn('cb.agree', f.same), s.unread ? unread : words.tn('cb.partialFamilies', f.partial));
    return say(words.tn('cb.agree', f.same), words.tn('cb.ofFamilies', f.same + f.small));
  }
  if ((k === 'auto_create' || k === 'unclean_election') && s.allowed_by) return say(noMajority, words.tn('cb.allow', s.allowed_by, { of: s.judged }));
  const missing = s.unread > 0 ? unread : s.topics?.unread ? words.tn('cb.unreadTopics', s.topics.unread) : '';
  const over = (n: number) => (missing ? words.t('cb.overUnread', { n, unread: missing }) : words.tn(s.unit === 'topics' ? 'cb.overTopics' : 'cb.over', n));
  switch (k) {
    case 'broker_config_differs':
      return missing ? say(words.tn('cb.alike', s.judged), missing) : say(words.t('cb.allAlike'), words.tn('cb.settings', s.tracked ?? 0));
    case 'listeners_differ':
      return missing ? say(words.tn('cb.alike', compared), missing) : say(words.t('cb.same'), over(compared));
    case 'auto_create':
      return say(words.t('cb.off'), over(s.judged));
    case 'unclean_election':
      // Past three figures the count does not hold in the column.
      return say(words.t('cb.forbidden'), missing ? over(s.judged) : (s.topics?.judged ?? 0) > 999 ? words.t('cb.brokersAndTopics') : words.tn('cb.andTopics', s.topics?.judged ?? 0));
    case 'min_isr_one':
      return say(s.value ? words.tn('cb.atLeast', Number(s.value)) : words.t('cb.atLeast.some'), over(s.judged));
  }
}

/** The bad news first, the heaviest first. */
export interface Verdict {
  niveau: 'ok' | 'warn' | 'bad' | 'mute' | 'note';
  nom: string;
  texte: string;
}

const unreadBrokers = (r: ChecksFull) => r.population.brokers.filter((b) => b.config === 'unread');
const WEIGHT = { severe: 2, warn: 1, info: 0 } as const;
/** The findings, and one more for a check found without any (a broker that permits against the others). */
function graves(r: ChecksFull): { severe: number; warn: number } {
  const out = { severe: 0, warn: 0, info: 0 };
  for (const f of r.findings) out[f.severity]++;
  for (const s of r.checks) if (s.state === 'found' && s.level && !findingsOf(r, s.check).length) out[s.level]++;
  return out;
}
/** The distinct topics apart from their family. */
const apartTopics = (r: ChecksFull) => status(r, 'family_outlier')?.apart ?? new Set(findingsOf(r, 'family_outlier').flatMap((f) => f.objects)).size;
/** The checks that could not look at everything. */
const incomplete = (r: ChecksFull) => r.checks.filter((s) => s.state === 'partial' || s.state === 'unjudged' || s.unread + (s.topics?.unread ?? 0) + (s.moving ?? 0) > 0).length;
/** The brokers apart on these checks: the population, which is not bounded, and what the findings name. */
const apartBrokers = (r: ChecksFull, checks: CheckId[]) => [
  ...new Set([
    ...r.findings.filter((f) => checks.includes(f.check) && f.scope === 'broker' && !f.tie).flatMap((f) => f.objects.map(Number)),
    ...r.population.brokers.filter((b) => b.apart.some((k) => checks.includes(k))).map((b) => b.id),
  ]),
];

export function verdict(r: ChecksFull, x: Context): Verdict {
  const { words } = x;
  const g = graves(r);
  if (g.severe || g.warn) {
    const nom = [g.severe ? words.t('cb.severe', { n: g.severe }) : '', g.warn ? words.t('cb.warn', { n: g.warn }) : ''].filter(Boolean).join(', ');
    // A tie names no broker.
    const named = r.findings.filter((f) => !f.tie);
    const worst = [...named].sort((a, b) => WEIGHT[b.severity] - WEIGHT[a.severity])[0];
    const ids = apartBrokers(r, ['broker_config_differs', 'listeners_differ']).sort((a, b) => a - b);
    const texte = g.severe
      ? words.t(worst?.scope === 'topic' ? 'cb.v.topicLoses' : 'cb.v.loses')
      : worst?.check === 'min_isr_one' ? words.t('cb.v.oneCopy', { topic: worst.objects[0] })
      : ids.length ? words.tn('cb.v.brokersApart', ids.length, { list: ids.join(', ') })
      : worst?.objects.length ? words.t('cb.v.apart', { name: worst.objects[0] })
      : r.findings.some((f) => f.tie) ? `${words.t('cb.noMajority')} ${words.tn('cb.tieSettings', r.findings.filter((f) => f.tie).length)}`
      : words.t('cb.v.broker');
    return { niveau: g.severe ? 'bad' : 'warn', nom, texte };
  }
  if (r.checks.every((s) => s.state === 'unjudged')) return { niveau: 'mute', nom: words.t('cb.v.none'), texte: words.t('cb.v.noneWhy') };
  const open = incomplete(r);
  const more = open ? ` · ${words.tn('cb.v.open', open)}` : '';
  const brokers = r.population.brokers;
  const blind = unreadBrokers(r);
  if (blind.length) {
    return { niveau: 'note', nom: words.tn('cb.v.judged', brokers.length - blind.length, { of: brokers.length }), texte: words.tn('cb.v.blind', blind.length, { list: blind.map((b) => b.id).join(', ') }) + more };
  }
  const old = r.checks.flatMap((s) => (s.old_at ? [s.old_at] : []));
  if (r.checks.some((s) => s.old + (s.topics?.old ?? 0) > 0)) return { niveau: 'note', nom: old.length ? words.t('cb.v.oldAt', { time: x.clock(Math.min(...old)) }) : words.t('cb.oldUndated'), texte: words.t('cb.v.oldWhy') + more };
  const passed = r.checks.filter((s) => s.state === 'passed').length;
  const idle = r.checks.filter((s) => s.state === 'nothing').length;
  const tail = words.tn('cb.v.passed', passed) + (idle ? `, ${words.tn('cb.v.idle', idle)}` : '');
  const n = apartTopics(r);
  // Found, for information only: said, and never green.
  const told = r.checks.some((s) => s.check === 'auto_create' && s.state === 'found') ? words.t('cb.v.told.auto_create') : '';
  if (n) return { niveau: 'note', nom: words.tn('cb.v.harmless', n), texte: [words.t('cb.v.harmlessWhy'), told].filter(Boolean).join(', ') + more };
  if (told) return { niveau: 'note', nom: words.t('cb.v.harmlessOnly'), texte: told + more };
  if (isStale(r, x.failed)) return { niveau: 'note', nom: words.t('cb.v.was', { time: x.clock(r.at) }), texte: tail + more };
  const torn = status(r, 'family_outlier').families?.no_majority ?? 0;
  if (torn) return { niveau: 'note', nom: words.t('cb.v.clear'), texte: words.tn('cb.torn', torn) + more };
  if (open) return { niveau: 'note', nom: words.t('cb.v.clear'), texte: words.tn('cb.v.open', open) };
  return { niveau: 'ok', nom: words.t('cb.v.clear'), texte: tail };
}

/** The pill of the header: green only with a green verdict. */
export function pill(r: ChecksFull, x: Context): { niveau: 'ok' | 'warn' | 'bad' | 'mute'; texte: string } {
  const { words } = x;
  const v = verdict(r, x);
  // A grave finding of an old reading keeps its colour.
  if (v.niveau === 'bad' || v.niveau === 'warn') return { niveau: v.niveau, texte: v.nom.split(',')[0] };
  if (isStale(r, x.failed)) return { niveau: 'mute', texte: words.t('cb.pill.old') };
  const blind = unreadBrokers(r).length;
  if (blind) return { niveau: 'mute', texte: words.tn('cb.unreadBrokers.pill', blind) };
  const open = incomplete(r);
  if (open) return { niveau: 'mute', texte: words.tn('cb.v.open', open) };
  const n = apartTopics(r);
  if (n) return { niveau: 'mute', texte: words.tn('cb.apart', n) };
  return { niveau: v.niveau === 'ok' ? 'ok' : 'mute', texte: v.nom };
}

export interface Figure {
  id: string;
  valeur: string;
  libelle: string;
  niveau?: 'warn';
}

export function figures(r: ChecksFull, x: Context): Figure[] {
  const { words } = x;
  const p = r.population;
  const out: Figure[] = [];
  const g = graves(r);
  const blind = unreadBrokers(r);
  // With every broker unread nothing is judged: the verdict says it, and no check is counted as judged without them.
  if (blind.length && blind.length < p.brokers.length) out.push({ id: 'judged', valeur: words.tn('cb.f.checks', BROKER_ROWS.length), libelle: words.tn('cb.f.without', blind.length, { list: blind.map((b) => b.id).join(', ') }) });
  else if (g.severe || g.warn || apartTopics(r)) {
    const idle = r.checks.filter((s) => s.state === 'nothing').length;
    out.push({ id: 'passed', valeur: words.t('cb.f.of', { n: r.checks.filter((s) => s.state === 'passed').length, of: r.checks.length }), libelle: words.t('cb.f.passed') + (idle ? `, ${words.tn('cb.v.idle', idle)}` : '') });
  }
  const tracked = status(r, 'broker_config_differs').tracked;
  out.push({ id: 'brokers', valeur: words.tn('cb.f.brokers', p.brokers.length), libelle: tracked === undefined ? words.t('cb.unread') : words.tn('cb.f.compared', tracked) });
  // Past the bound the list holds only the topics at risk: the internal ones are not counted from it.
  const inner = p.topics.length === p.topics_total ? p.topics.filter((t) => t.left_out === 'internal' || t.left_out === 'streams' || t.name === '_schemas').length : 0;
  const compared = p.families.filter((f) => f.state !== 'small').length;
  const families = p.families_total ?? p.families.length;
  if (families > p.families.length) out.push({ id: 'families', valeur: words.tn('cb.f.listed', p.families.length), libelle: words.tn('cb.f.listedOf', families) });
  out.push({ id: 'topics', valeur: words.tn('cb.f.topics', p.topics_total), libelle: inner ? words.tn('cb.f.inner', inner) : compared ? words.tn('cb.f.families', compared) : '' });
  const torn = status(r, 'family_outlier').families?.no_majority ?? 0;
  if (torn) out.push({ id: 'torn', valeur: words.tn('cb.f.torn', torn), libelle: words.t('cb.f.tornWhy') });
  const stale = isStale(r, x.failed);
  out.push({ id: 'read', valeur: x.clock(r.at), libelle: stale ? words.t('cb.f.readAgo', { age: x.duration(Math.max(0, r.answered_at - r.at)) }) : words.t('cb.f.read'), niveau: stale ? 'warn' : undefined });
  return out;
}

/** One fold for everything: what matters first (the highest rank), what does not fit is counted and listed on the right. */
export function fold<T>(items: T[], max: number, rank: (t: T) => number): { shown: T[]; more: T[] } {
  const sorted = [...items].sort((a, b) => rank(b) - rank(a));
  if (sorted.length <= max) return { shown: sorted, more: [] };
  const keep = Math.max(0, max - 1);
  return { shown: sorted.slice(0, keep), more: sorted.slice(keep) };
}

/** The room of one cause under its broker. */
export const CAUSE = 48;
/** The causes under each rack, in the order of the racks: one for each finding of a broker there; for the creation and the
 * election, one for the brokers there that permit (a lone one has no finding of its own). A tie has no culprit. */
export function underRacks(r: ChecksFull, k: CheckId): { brokers: number[]; finding?: CheckFinding }[][] {
  const permits = k === 'auto_create' || k === 'unclean_election';
  // A tie accuses no rack.
  const found = findingsOf(r, k).filter((f) => f.scope !== 'topic' && !f.tie);
  return racksOf(r.population.brokers).map((rack) => {
    if (isTie(r, k)) return [];
    if (permits) {
      const brokers = rack.brokers.filter((b) => b.apart.includes(k)).map((b) => b.id);
      return brokers.length ? [{ brokers }] : [];
    }
    return found.map((finding) => ({ finding, brokers: rack.brokers.filter((b) => finding.objects.includes(String(b.id))).map((b) => b.id) })).filter((c) => c.brokers.length);
  });
}

/** How many causes stand under one rack, one below the other; the banner of a topic or of a tie takes three quarters. */
export function deep(r: ChecksFull, k: CheckId): number {
  const banner = isTie(r, k) || findingsOf(r, k).some((f) => f.scope === 'topic') ? 0.75 : 0;
  return banner + Math.min(2, Math.max(0, ...underRacks(r, k).map((l) => l.length)));
}

export type Tile = 'good' | 'past' | 'bad' | 'warn' | 'info' | 'unread' | 'plain';
/** The square of one broker in one row: green means read and good; `plain` says nothing, when there is nothing to judge it by. */
export function tileOf(r: ChecksFull, k: CheckId, b: PopulationBroker, stale: boolean): Tile {
  const s = status(r, k);
  if (b.config === 'unread' || b.unjudged?.includes(k)) return 'unread';
  if (b.apart.includes(k)) return s.level === 'severe' ? 'bad' : (s.level ?? 'info');
  // As many permit as forbid: nobody is right.
  const split = !!s.allowed_by && 2 * s.allowed_by === s.judged;
  const unsettled = s.state === 'partial' && (!!s.allowed_by || (!s.unread && !s.old && !findingsOf(r, k).length));
  if (s.state === 'nothing' || s.state === 'unjudged' || isTie(r, k) || split || unsettled) return 'plain';
  return stale || b.config === 'old' ? 'past' : 'good';
}

export const TOP = 34;
/**
 * The six heights in a drawing `h` high whose population is `w` wide. `lines`: the lines that the named topics (copies) and
 * the small families take when there are few topics. The last row takes what is left; the drawing grows rather than squeeze.
 */
/** How the boxes of the brokers stand in a rack `zw` wide: on one line, on two when they would be too narrow to read, or
 *  as squares when two lines do not hold them. */
export function rackLines(zw: number, n: number, named: number): { per: number; lines: 1 | 2 } | 'squares' {
  if (n <= named && (zw - 10) / n - 6 >= 29) return { per: n, lines: 1 };
  const per = Math.max(1, Math.floor((zw - 10) / 35));
  return n <= named && n <= 2 * per ? { per, lines: 2 } : 'squares';
}

/** The least height of a row whose finding has a third line. */
const NOTED = 62;

export function heights(r: ChecksFull, h: number, w: number, lines = { copies: 1, families: 1 }, noted: CheckId[] = []): number[] {
  const p = r.population;
  const few = p.topics_total <= FEW_TOPICS;
  const apart = findingsOf(r, 'family_outlier').length;
  const busy = apart > 0 && !few;
  const dots = p.topics.length > 600 ? 12 : 3;
  const dot = Math.min(11, w / Math.ceil(Math.max(1, p.topics.length) / dots));
  const base = busy ? Math.min(62, Math.max(0, h - 576) * 0.09 + 45) : 50;
  const need = [
    ...BROKER_ROWS.map((k) => base + deep(r, k) * CAUSE),
    few ? (p.copies.weak ? 72 : 0) + lines.copies * 30 + 16 : (p.copies.weak ? 72 : 0) + Math.max(base, dots * dot + 22),
    busy ? base + 110 : few ? apart * 74 + lines.families * 30 + 16 : base + 80,
  ];
  for (const [i, k] of ROWS.entries()) if (noted.includes(k)) need[i] = Math.max(need[i], NOTED);
  const foot = h - TOP - 4;
  const rest = foot - need.reduce((a, v) => a + v, 0);
  if (rest <= 0) return need;
  if (few) return need.map((v) => v + rest / 6);
  return need.map((v, i) => (i === 5 ? v + rest : v));
}
