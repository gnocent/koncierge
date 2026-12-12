// The words of the health of Koncierge: what a cell says, what the pastille says. One place, so that the pastille, the
// grid and the icon "where this data comes from" tell the same thing in the same terms.
import type { HealthCell, HealthCluster, HealthRight, HealthSource, KonciergeHealth, HealthLevel } from './api';
import { bytes, duration, timeOfDay } from './format';
import { t, tk, tn } from './i18n';

export const sourceName = (s: HealthSource): string => tk(`kh.source.${s}`);

/** An age with its seconds under an hour: 14 s, 4 min 03 s; longer ones as everywhere else. */
export function ageText(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.floor(s / 60)} min ${String(s % 60).padStart(2, '0')} s`;
  return duration(ms);
}

/** The age from which a source is late: three times the wait in force, 30 s at least (as the server judges it). */
export const lateAfterMs = (c: HealthCell): number => Math.max(3 * Math.max(c.every_ms ?? 0, c.paced_ms ?? 0), 30_000);

/** A right as the ACLs name it: "Describe sur Group" (an operation, on a type of resource). */
export const rightText = (r: HealthRight): string => (r.resource ? `${r.operation} ${t('kh.right.on')} ${r.resource}` : r.operation);

/** What one cell says of itself, in one sentence; '' for a cell that has nothing to say (in time, not configured, simulated). */
export function cellLine(cluster: HealthCluster, c: HealthCell): string {
  const v = { source: sourceName(c.source), cluster: cluster.name };
  switch (c.state) {
    case 'late':
      return t('kh.line.late', { ...v, age: ageText(c.age_ms), limit: ageText(lateAfterMs(c)) });
    case 'partial':
      if (c.muted?.length) return tn('kh.line.partial.mute', c.muted.length, { ...v, brokers: c.muted.join(', ') });
      if (c.silent) return t('kh.line.partial.agents', { ...v, silent: c.silent, total: c.total ?? 0 });
      return t('kh.line.partial', v);
    case 'denied': {
      // A refusal does not hide a mute broker: the sentence says both.
      const refused = c.right ? t('kh.line.denied', { ...v, right: rightText(c.right) }) : t('kh.line.denied.unknown', v);
      return c.muted?.length ? `${refused} ${tn('kh.line.denied.mute', c.muted.length, { brokers: c.muted.join(', ') })}` : refused;
    }
    case 'failing':
      return c.failures && c.failures > 1 ? t('kh.line.failing', { ...v, failures: c.failures }) : t('kh.line.failing.once', v);
    case 'never':
      return c.level === 'none' ? '' : t('kh.line.never', v);
    case 'lost':
      return t('kh.line.lost', v);
    default:
      return '';
  }
}

/** The causes of a cell, the first first: `causes` when the server gives them, else the one `cause`. */
export const causesOf = (c: HealthCell): string[] => (c.causes?.length ? c.causes : c.cause ? [c.cause] : []);

/** The three causes, as the words of a cause: a mute broker, a refused source, a server that is down. */
export const causeText = (cause: string): string => tk(`kh.cause.${cause}`);

export interface BadgeSummary {
  level: HealthLevel | 'unknown';
  title: string;
  lines: string[];
}

const SHOWN = 4;

/** What the pastille says: first what is at stake, then (in the template) what it does not say. */
export function summarize(h: KonciergeHealth | null, downSince = 0, down = false): BadgeSummary {
  if (down || !h) {
    const line = downSince ? t('kh.line.down', { since: timeOfDay(downSince, true) }) : t('kh.line.down.never');
    return { level: 'unknown', title: t('kh.title.unknown'), lines: [line] };
  }
  const cells: { c: HealthCluster; cell: HealthCell }[] = [];
  for (const c of h.clusters) for (const cell of c.cells) if (cell.level === 'warn' || cell.level === 'bad') cells.push({ c, cell });
  const res = h.resources;
  const lines = (list: { c: HealthCluster; cell: HealthCell }[]) => {
    // A lost cluster says the same of each of its sources: once.
    const out = [...new Set(list.map((x) => cellLine(x.c, x.cell)).filter(Boolean))];
    return out.length > SHOWN ? [...out.slice(0, SHOWN), tn('kh.line.more', out.length - SHOWN)] : out;
  };
  const resourceLines = (): string[] => {
    const out: string[] = [];
    const pct = Math.round(res.used_ratio * 100);
    if (res.reasons?.some((r) => r.startsWith('volume'))) out.push(t('kh.line.disk', { pct, free: bytes(res.volume_free) }));
    if (res.reasons?.includes('projection')) out.push(t('kh.line.projection', { days: duration(res.projection_days * 86_400_000) }));
    for (const c of res.clusters ?? []) if (c.store_error) out.push(t('kh.line.store', { error: c.store_error }));
    return out;
  };
  const pct = Math.round(res.used_ratio * 100);
  if (h.verdict.level === 'bad') {
    const bad = cells.filter((x) => x.cell.level === 'bad' && (x.cell.source === 'metadata' || x.cell.source === 'offsets'));
    if (h.verdict.code === 'resources') {
      const title = res.reasons?.includes('volume_bad')
        ? t('kh.title.bad.disk', { pct })
        : res.reasons?.includes('projection')
          ? t('kh.title.bad.projection', { days: duration(res.projection_days * 86_400_000) })
          : t('kh.title.bad.store');
      return { level: 'bad', title, lines: resourceLines() };
    }
    return { level: 'bad', title: t('kh.title.bad.cluster'), lines: lines(bad) };
  }
  if (h.verdict.level === 'warn') {
    const out = lines(cells);
    if (h.verdict.code === 'resources') return { level: 'warn', title: t('kh.title.warn.disk', { pct }), lines: resourceLines() };
    return { level: 'warn', title: tn('kh.title.warn', cells.length), lines: out };
  }
  // In time: the oldest datum of the clusters that are read, for the line that proves it.
  let oldest: { c: HealthCluster; cell: HealthCell } | undefined;
  for (const c of h.clusters) for (const cell of c.cells) if (cell.age_ms >= 0 && cell.level === 'ok' && (!oldest || cell.age_ms > oldest.cell.age_ms)) oldest = { c, cell };
  if (!oldest) return { level: 'ok', title: t('kh.title.ok'), lines: [t(h.clusters.length ? 'kh.line.ok.starting' : 'kh.line.ok.nocluster')] };
  return {
    level: 'ok',
    title: t('kh.title.ok'),
    lines: [t('kh.line.ok', { clusters: tn('kh.clusters', h.clusters.length), age: ageText(oldest.cell.age_ms), source: sourceName(oldest.cell.source), cluster: oldest.c.name })],
  };
}

/** The big figure of a cell: the age of the last reading that came, or the word that replaces it. */
export function cellFigure(c: HealthCell): string {
  if (c.state === 'off') return t('kh.state.off');
  if (c.state === 'sim') return t('kh.state.sim');
  if (c.state === 'lost') return t('kh.state.lost');
  if (c.state === 'blocked') return t('kh.state.blocked');
  if (c.state === 'never') return c.level === 'none' ? (c.every_ms ? t('kh.state.pending') : t('kh.state.demand')) : t('kh.state.never');
  if (c.age_ms < 0) return '—';
  return c.every_ms ? ageText(c.age_ms) : t('kh.state.demandAge', { age: ageText(c.age_ms) });
}

/** What the cell says under its figure: its state, and the one thing that matters about it. */
export function cellSub(c: HealthCell): string {
  switch (c.state) {
    case 'ok':
      return c.paced_ms && c.every_ms && c.paced_ms > c.every_ms ? t('kh.cell.paced', { every: duration(c.paced_ms) }) : t('kh.state.ok');
    case 'late':
      return t('kh.state.late');
    case 'partial':
      if (c.muted?.length) return t(c.muted.length === 1 ? 'kh.cell.mute' : 'kh.cell.mutes', { brokers: c.muted.join(', ') });
      if (c.silent) return t('kh.cell.silent', { silent: c.silent, total: c.total ?? 0 });
      return t('kh.state.partial');
    case 'denied': {
      const missing = c.right ? t('kh.cell.missing', { right: rightText(c.right) }) : t('kh.state.denied');
      return c.muted?.length ? `${missing} · ${t(c.muted.length === 1 ? 'kh.cell.mute' : 'kh.cell.mutes', { brokers: c.muted.join(', ') })}` : missing;
    }
    case 'failing':
      return c.failures && c.failures > 1 ? t('kh.cell.failures', { n: c.failures }) : t('kh.state.failing');
    default:
      return '';
  }
}

/** The look of a cell besides its colour: nc (dashed, not configured or simulated), never (hatched), deny (dashed, a right missing). */
export const cellClass = (c: HealthCell): string =>
  c.state === 'off' || c.state === 'sim' || c.state === 'blocked' ? 'nc' : (c.state === 'never' && c.level === 'bad') || c.state === 'lost' ? 'never' : c.state === 'denied' ? 'deny' : c.level;

/** The bubble of a cell: what it says in a sentence, and the last error as the server scrubbed it. */
export const cellBubble = (cl: HealthCluster, c: HealthCell): string => [cellLine(cl, c) || `${sourceName(c.source)} : ${cellFigure(c)}`, c.err ?? ''].filter(Boolean).join('\n');

/** A cluster that deserves a look first: one of its sources is outside its limit, or it is lost. */
export const needsLook = (c: HealthCluster): boolean => c.lost || c.cells.some((x) => x.level === 'warn' || x.level === 'bad');

const agentsLine = (agents: { name: string; state: string }[]): string => {
  const silent = agents.filter((a) => a.state === 'silent' || a.state === 'denied').map((a) => a.name);
  return t('kh.origin.agents', { ok: agents.filter((a) => a.state === 'ok').length, total: agents.length, silent: silent.length ? ` (${silent.join(', ')})` : '' });
};

/** The bubble « where this data comes from »: for each cell late or partial, its source, the last reading, the rhythm, the causes, the silent brokers and agents. */
export function originBubble(found: { cl: HealthCluster; cell: HealthCell }[]): string {
  const first = found[0];
  return [
    t('kh.origin.title'),
    ...found.flatMap(({ cl, cell }) => [
      '',
      t('kh.origin.source', { source: sourceName(cell.source), cluster: cl.name }),
      cell.last_ok_at_ms ? t('kh.origin.last', { time: timeOfDay(cell.last_ok_at_ms, true), age: ageText(cell.age_ms) }) : t('kh.origin.last.never'),
      cell.every_ms ? t('kh.origin.rhythm', { every: duration(cell.every_ms), limit: ageText(lateAfterMs(cell)) }) : '',
      ...causesOf(cell).map((cause) => t('kh.origin.cause', { cause: causeText(cause) })),
      // The mute brokers are named even when the cell is refused: the refusal does not hide them.
      cell.muted?.length ? t('kh.origin.muted', { brokers: cell.muted.join(', ') }) : '',
      cell.agents?.length ? agentsLine(cell.agents) : '',
    ]),
    '',
    t('kh.origin.stale'),
    first ? t('kh.origin.more', { source: sourceName(first.cell.source) }) : '',
  ]
    .filter((l, i, a) => l !== '' || (i > 0 && a[i - 1] !== ''))
    .join('\n');
}
