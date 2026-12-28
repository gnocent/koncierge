// The three tables of a Streams application, one a tab: the facts of the drawing, a line each. Pure: the words are given, no Svelte, no DOM.
// A cell says its text and what it sorts on; null sorts last and reads as a dash.
import type { StreamApp } from '../../lib/api/ecosystem';
import { bytes } from '../../lib/format.ts';
import { count, DASH, span, when } from '../../lib/groupSay.ts';
import { bare } from '../../lib/streamsDraw.ts';
import { leftAt, viewAt, type Words } from './facts.ts';
import { presence } from './presence.ts';
import { waiting } from './topology.ts';

export type TableId = 'health' | 'steps' | 'instances';
export interface Cell { text: string; sort: number | string | null; tone?: 'bad' | 'warn' | 'ok' | 'mute' }
/** `lu`: what a click on the line chooses, as the address writes it. */
export interface Row { key: string; lu: string; cells: Cell[] }
export interface Sheet { columns: { id: string; num: boolean }[]; rows: Row[]; /** The column sorted when the table opens, and its direction. */ sort: string; down: boolean }

const cell = (text: string, sort: Cell['sort'] = text, tone?: Cell['tone']): Cell => ({ text, sort, tone });
const none = (): Cell => ({ text: DASH, sort: null, tone: 'mute' });
const num = (v: number | null | undefined, text: (v: number) => string = count, tone?: Cell['tone']): Cell => (v === null || v === undefined ? none() : cell(text(v), v, tone));
const columns = (...ids: [string, boolean?][]) => ids.map(([id, n]) => ({ id, num: !!n }));

function health(app: StreamApp, { t }: Words): Sheet {
  const now = viewAt(app);
  const rows = (app.lives ?? []).map((l): Row => {
    const store = app.stores.find((s) => s.changelog === l.topic);
    const kept = app.kept_state?.stores.find((s) => s.changelog === l.topic);
    const found = app.checks?.filter((c) => c.topic === l.topic) ?? [];
    const single = found.some((c) => c.check === 'one_copy');
    const raw = found.some((c) => c.check === 'not_compacted');
    const stuck = found.find((c) => c.check === 'repart_stuck');
    const thief = app.anomalies.find((a) => a.topic === l.topic);
    const watch = single ? t('sapp.table.watch.oneCopy') : raw ? t('sapp.table.watch.raw') : stuck ? (stuck.value ? t('sapp.table.watch.stuck', { size: bytes(stuck.value) }) : t('sapp.verdict.stuck'))
      : thief ? t('sapp.table.watch.thief', { group: thief.group }) : l.status === 'abandoned' ? t('sapp.table.watch.abandoned') : '';
    const copies = single ? 1 : (kept?.copies ?? null);
    const size = store ? (kept?.bytes ?? null) : (stuck?.value ?? null);
    const written = l.status === 'live' ? cell(t('sapp.table.yes'), 2, 'ok') : l.status === 'unknown' ? none() : cell(t('sapp.table.notAny'), 1, 'mute');
    return {
      key: l.topic,
      lu: store ? `store:${store.name}` : `rep:${l.topic}`,
      cells: [
        cell(bare(l.topic, app.name, t)),
        cell(t(l.repartition ? 'sapp.table.between' : 'sapp.table.kept')),
        written,
        l.last_write ? cell(l.status === 'live' ? t('sapp.table.now') : when(l.last_write / 1000, now), l.last_write) : none(),
        num(copies, count, copies === 1 ? 'bad' : undefined),
        num(size, bytes),
        watch ? cell(watch, single ? 3 : l.status === 'abandoned' ? 1 : 2, single ? 'bad' : 'warn') : app.checks ? cell(t('sapp.table.nothing'), 0, 'ok') : none(),
      ],
    };
  });
  return { columns: columns(['topic'], ['role'], ['written'], ['lastWrite'], ['copies', true], ['size', true], ['watch']), rows, sort: 'watch', down: true };
}

function steps(app: StreamApp, { t }: Words): Sheet {
  const rows = app.subtopologies.map((s): Row => {
    const into = app.repartitions.find((r) => r.to === s.index);
    const stores = app.stores.filter((k) => k.subtopology === s.index);
    const kept = stores.map((k) => app.kept_state?.stores.find((x) => x.changelog === k.changelog));
    const sizes = kept.map((k) => k?.bytes ?? null);
    const short = kept.some((k) => k?.copies === null || k?.copies === undefined) ? null : kept.filter((k) => k!.copies! < 3).length;
    const reads = into ? bare(into.topic, app.name, t) : `${app.sources.slice(0, 2).map((x) => x.topic).join(', ')}${app.sources.length > 2 ? ` +${app.sources.length - 2}` : ''}`;
    const { lag, behind_ms: ms } = waiting(app, s.index);
    const tone = ms !== null && ms >= 300_000 ? 'bad' : ms !== null && ms >= 60_000 ? 'warn' : undefined;
    return {
      key: String(s.index),
      lu: `step:${s.index}`,
      cells: [
        cell(t('sapp.topo.step', { n: s.index }), s.index),
        reads ? cell(reads) : none(),
        num(stores.length),
        stores.length && sizes.every((v) => v !== null) ? num(sizes.reduce((n: number, v) => n + v!, 0), bytes) : none(),
        num(short, count, short ? 'bad' : undefined),
        num(lag, count, tone),
        ms !== null && ms >= 60_000 ? cell(span(ms / 1000), ms, tone) : lag === 0 || (ms !== null && app.behind_judged !== false) ? cell(t('sapp.life.upToDate'), ms ?? 0) : none(),
        cell(t(into?.certain ? 'sapp.table.certain' : 'sapp.table.supposed')),
      ],
    };
  });
  return { columns: columns(['step'], ['reads'], ['states', true], ['keptSize', true], ['short', true], ['lag', true], ['oldest', true], ['relation']), rows, sort: 'step', down: false };
}

function instances(app: StreamApp, { t }: Words, past: boolean): Sheet {
  const now = viewAt(app);
  // The same lines as the drawing of the presence, over the 7 days the history keeps.
  const drawn = presence({ app, period: '7d', width: 1200, height: 600, past: past && now, offsetMin: 0 });
  const rows = drawn.lines.map((l): Row => {
    const got = app.instances?.items?.find((i) => i.id === l.id)?.received;
    return {
      key: l.id,
      lu: `instance:${l.id}`,
      cells: [
        cell(`…${l.id.slice(-7)}`),
        l.host ? cell(l.host) : none(),
        l.here ? cell(t('sapp.table.here'), 1, 'ok') : cell(leftAt(app, l.id) ? t('sapp.table.gone', { time: when(leftAt(app, l.id)! / 1000, now) }) : t('sapp.table.goneNoDate'), 0, app.instances?.before.state === 'dropped' && !app.instances.before.red ? undefined : 'bad'),
        num(l.threads),
        num(l.reads),
        num(l.reps),
        num(got ? got.read + got.rep : null),
        num(l.share, (v) => `${v} %`),
      ],
    };
  });
  return { columns: columns(['instance'], ['host'], ['state'], ['threads', true], ['reads', true], ['reps', true], ['got', true], ['presence', true]), rows, sort: 'state', down: false };
}

export const sheet = (app: StreamApp, id: TableId, words: Words, past = false): Sheet => (id === 'health' ? health(app, words) : id === 'steps' ? steps(app, words) : instances(app, words, past));

/** Null stays last in both directions. */
export function sortRows(rows: Row[], at: number, down: boolean): Row[] {
  return [...rows].sort((a, b) => {
    const [x, y] = [a.cells[at].sort, b.cells[at].sort];
    if (x === null || y === null) return x === y ? 0 : x === null ? 1 : -1;
    const d = typeof x === 'string' ? x.localeCompare(y as string) : x - (y as number);
    return down ? -d : d;
  });
}
