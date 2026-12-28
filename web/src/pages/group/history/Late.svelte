<script lang="ts">
  // Band 5, the lag, the only one that is a consequence: what is not read, at the colour of the age of the oldest, and hatched red what the
  // retention has deleted before it was read.
  import AgedArea from '../../../components/group/draw/AgedArea.svelte';
  import { textWidth } from '../../../lib/fitText';
  import { area } from '../../../lib/groupDraw';
  import { lateLevel } from '../../../lib/groupFacts';
  import { count, hour, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { pictos } from '../../../lib/pictos';
  import Holes from '../activity/Holes.svelte';
  import { pointed } from '../activity/pointed';
  import type { HistoryFrame } from './frame';
  import { lagScale, standApart } from './marks';

  /** What the lag is compared with, on the columns of the period: a shift earlier, or the usual of the hour. */
  let { frame: f, refs = [], lostCells }: { frame: HistoryFrame; refs?: { kind: 'cmp' | 'usual'; label: string; cells: (number | null)[] }[]; lostCells?: (number | null)[] } = $props();

  const band = $derived(f.bands.lag!);
  const c = $derived(band.y + band.h / 2);
  const base = $derived(band.y + band.h);
  const total = $derived(f.model.total);
  const cells = $derived(total.lagCells);
  const k = $derived(lagScale([...cells, ...refs.flatMap((r) => r.cells)], total.lag, band.h));
  const gone = $derived(total.lost ?? 0);
  // What the retention has already deleted, column by column.
  const lost = $derived(
    lostCells ?? cells.map((_, i) => {
      const v = f.model.rows.map((r) => r.lostCells[i]).filter((x): x is number => x !== null && x !== undefined);
      return v.length ? v.reduce((a, x) => a + x, 0) : null;
    }),
  );

  const sub = $derived(f.none && !f.gone?.ribbons.length ? tn('ghistoryTab.late.unreadN', total.lag ?? 2, { count: count(total.lag) }) : t('ghistoryTab.late.sub'));

  type Tone = 'bad' | 'warn' | undefined;
  const values = $derived.by((): { y: number; v: string; sub: string[]; tone: Tone }[] => {
    const lag = total.lag;
    // Part of it is gone: each number stands beside its part.
    if (gone && lag !== null) {
      const cut = base - gone * k;
      const [up, down] = standApart((base - lag * k + cut) / 2 - 6, (cut + base) / 2 - 6, band.y + 8, base - 12);
      return [
        { y: up, v: count(Math.max(0, lag - gone)), sub: [t('ghistoryTab.late.readable')], tone: 'bad' },
        { y: down, v: count(gone), sub: [t('ghistoryTab.late.lost')], tone: 'bad' },
      ];
    }
    const age = total.behind === null ? span(null) : total.open ? t('ghistoryTab.late.atLeast', { d: span(total.behind) }) : `${f.share ? '≈ ' : ''}${span(total.behind)}`;
    const sub = f.late ? t('ghistoryTab.late.oldest', { d: age }) : lag === null ? t('ghistoryTab.late.unmeasured') : t('ghistoryTab.late.ontime');
    // Too long for its column: the age goes on a line of its own.
    const cut = textWidth(sub, '13px sans-serif') > f.cols.e - f.cols.v ? sub.indexOf(':') + 1 : 0;
    const level = lateLevel(total.behind === null ? null : total.behind * 1000);
    return [{ y: cut ? c - 8 : c, v: count(lag), sub: cut ? [sub.slice(0, cut), sub.slice(cut).trim()] : [sub], tone: !f.late ? undefined : level === 'warn' ? 'warn' : 'bad' }];
  });

  const bubble = $derived({
    x0: f.cols.a,
    x1: f.read.x1,
    n: cells.length,
    say: (j: number) => {
      const time = hour(Math.min(f.model.win.from + (j + 1) * f.model.win.step, f.model.now));
      const v = cells[j], age = total.behindCells[j];
      if (v === null || v === undefined) return `${time}\n${t('ghistoryTab.late.unmeasured')}`;
      const old = age === null || age === undefined ? '' : age < 60 ? t('ghistoryTab.late.ontime') : t('ghistoryTab.late.oldest', { d: `${f.share ? '≈ ' : ''}${span(age)}` });
      const beside = refs.flatMap((r) => (r.cells[j] === null || r.cells[j] === undefined ? [] : [`${r.label} : ${count(r.cells[j]!)}`]));
      return [time, tn('ghistoryTab.late.unreadN', Math.round(v), { count: count(v) }), old, ...beside].filter(Boolean).join('\n');
    },
  });
</script>

<svg class="picto" x={f.cols.t} y={c - 12} width="24" height="24" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.queue}</svg>
<text class="b" x={f.cols.t + 34} y={c - 2} font-size="15">{t('ghistoryTab.late.title')}</text>
<text class="m" x={f.cols.t + 34} y={c + 15}>{sub}</text>

<g use:pointed={bubble}>
  <rect class="hit" x={f.cols.a} y={band.y} width={Math.max(0, f.read.x1 - f.cols.a)} height={band.h} />
  <AgedArea {cells} ages={total.behindCells} x0={f.cols.a} x1={f.read.x1} {base} {k} />
  {#each gone ? area(lost, { x0: f.cols.a, x1: f.read.x1, base, k }) : [] as s, i (i)}
    <path d={s.fill} fill="url(#gd-stuck)" />
    <path class="crest" d={s.line} />
  {/each}
  {#each refs as r (r.kind)}
    {#each area(r.cells, { x0: f.cols.a, x1: f.read.x1, base, k }) as s, i (i)}
      <path class="ref" class:cmp={r.kind === 'cmp'} data-testid="history-{r.kind}" d={s.line} />
    {/each}
  {/each}
  <Holes {cells} x0={f.cols.a} x1={f.read.x1} y={band.y} h={band.h} />
</g>
<line class="base" x1={f.cols.a} x2={f.cols.b} y1={base} y2={base} />

{#each values as v, i (i)}
  <text class="b" class:bad={v.tone === 'bad'} class:warn={v.tone === 'warn'} x={f.cols.v} y={v.y - 1} font-size="18">{v.v}</text>
  {#each v.sub as line, i (i)}<text class="m" x={f.cols.v} y={v.y + 17 + i * 16}>{line}</text>{/each}
{/each}

<style>
  .hit {
    fill: transparent;
  }
  .base {
    stroke: var(--border-strong);
  }
  .ref {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.2;
  }
  .ref.cmp {
    stroke-dasharray: 5 3;
  }
  .crest {
    fill: none;
    stroke: var(--bad);
    stroke-width: 1.5;
  }
  .picto :global(.k) {
    stroke: var(--pic-line);
  }
  .picto :global(.w) {
    fill: var(--pic-paper);
  }
  .picto :global(.i) {
    fill: var(--pic-line);
  }
  .picto :global(.a) {
    stroke: var(--pic-paper);
    stroke-width: 1.8;
  }
</style>
