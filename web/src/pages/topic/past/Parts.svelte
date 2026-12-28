<script lang="ts">
  // What is written, one line a partition, each on its own scale, with the moments it lost its leader or a copy.
  import { fewest, reading, span, type Reading } from '../../../lib/readout';
  import { TINTS } from '../../../lib/groupDraw';
  import type { FriezeBox } from '../../../components/group/draw/frieze.types';
  import type { TopicTimeline } from '../../../lib/api/topics';
  import { count, per } from '../../../lib/groupSay';
  import { area } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import type { PartitionInfo } from '../../../lib/api/topics';
  import { lastOf, type Cells, type PastFacts } from './facts';
  import { troubles } from './frame';
  import { partLines } from './parts';
  import { rateLine } from './bytes';

  let { f, mean, box, timeline, partitions, chosen, onpick }: {
    f: PastFacts;
    /** The mean size of the messages of the topic: the bytes are said beside the rate. */
    mean?: number;
    box: FriezeBox;
    timeline: TopicTimeline | null;
    partitions: Pick<PartitionInfo, 'id' | 'leader'>[];
    chosen: number | null;
    onpick: (id: number) => void;
  } = $props();

  /** The least height of a line. */
  const LINE = 17;
  const F = $derived(box.F);
  const read = $derived(timeline ? partLines(timeline, partitions, f.changes, Math.floor(box.h / LINE)) : null);
  const h = $derived(read ? Math.min(24, box.h / (read.lines.length + (read.rest ? 1.6 : 0) || 1)) : 0);
  // The column of the timeline at the instant looked at.
  const value = (cells: Cells) => {
    if (F.at === null || !read) return lastOf(cells);
    const t = f.from * 1000 + (F.at + 0.5) * f.step * 1000;
    return cells[Math.floor(((t - read.from) / (read.end - read.from)) * cells.length)] ?? null;
  };
  // A narrow drawing has no column for the names: the partition and its rate stand inside, its broker is left to the column of the screen.
  const narrow = $derived(F.a < 100);
  const idAt = $derived(narrow ? { x: F.a + 2, 'text-anchor': 'start' as const } : { x: F.a - 8, 'text-anchor': 'end' as const });
  const rateAt = $derived(narrow ? F.b - 4 : F.b + 192);
  // With its unit beside the drawing as in the bubble: both say the same figure at the instant looked at.
  const speed = (v: number | null) => (v === null ? '–' : t('tpast.rate', { v: per(v) }));
  const shape = (cells: Cells, base: number, height: number) =>
    area(cells, { x0: F.x(read!.from), x1: F.x(read!.end), base, k: height / Math.max(1e-9, ...cells.map((v) => v ?? 0)) });
  function said(col: number, aimed?: string): Reading | null {
    if (!read) return null;
    const step = (read.end - read.from) / Math.max(1, read.lines[0]?.cells.length ?? 1);
    const line = (key: string, name: string, v: number | null) => ({ ...rateLine(key, TINTS.produced, name, v, mean), on: key === aimed });
    const all = read.lines.map((p) => line(`p${p.id}`, t('tpast.part.name', { p: p.id }), p.cells[col] ?? null));
    if (read.rest) all.push(line('rest', tn('tpast.part.rest', read.rest.n, { n: count(read.rest.n) }), read.rest.cells[col] ?? null));
    return { when: span(read.from + col * step, step), ...fewest(all) };
  }
  const spans = (id: number, base: number) =>
    troubles(f, id).map((s) => {
      const x = F.x(s.from * 1000);
      return { x, w: Math.max(5, F.x(s.to * 1000) - x), y: base - h + 3, level: s.level };
    });
</script>

<linearGradient id="tpast-part" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity="0.14" /><stop offset="1" stop-color="var(--series-1)" stop-opacity="0.46" /></linearGradient>
{#if !read}
  <text class="m" x={(F.a + F.b) / 2} y={box.y + box.h / 2} text-anchor="middle">{t('tpast.reading')}</text>
{:else}
  <!-- The rates are read up to now, the drawing ends with its last whole column: nothing goes over the names on the right. -->
  <clipPath id="tpast-parts"><rect x={F.a} y={box.y} width={Math.max(0, F.b - F.a)} height={box.h} /></clipPath>
  <g use:reading={{ n: read.lines[0]?.cells.length ?? 1, x0: F.x(read.from), x1: F.x(read.end), read: said }}>
  {#each read.lines as p, i (p.id)}
    {@const base = box.y + (i + 1) * h}
    <g class="line" role="button" tabindex="0" aria-label={t('tpast.part.name', { p: p.id })} aria-pressed={chosen === p.id} data-testid="topic-past-part" data-marked={spans(p.id, base).length ? 'true' : undefined}
      onclick={() => onpick(p.id)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onpick(p.id))}>
      <rect class="hit" class:on={chosen === p.id} x={narrow ? F.a : F.a - 40} y={base - h + 1} width={narrow ? F.b - F.a : F.b - F.a + 246} height={h} rx="6" />
      <g clip-path="url(#tpast-parts)">
        {#each shape(p.cells, base, h - 4) as s, k (k)}
          <path d={s.fill} fill="url(#tpast-part)" />
          <path class="curve" data-curve={`p${p.id}`} d={s.line} />
        {/each}
      </g>
      <line class="rail" x1={F.a} x2={F.b} y1={base} y2={base} />
      <text class={chosen === p.id ? 'b' : 'm'} {...idAt} y={base - h / 2 + 5} font-size="12">{p.id}</text>
      {#if p.leader !== null && !narrow}<text class="m" x={F.b + 16} y={base - h / 2 + 5} font-size="12">{t('tpast.around.broker', { id: p.leader })}</text>{/if}
      <text class="b" x={rateAt} y={base - h / 2 + 5} font-size="12" text-anchor="end">{speed(value(p.cells))}</text>
      <g clip-path="url(#tpast-parts)">
        {#each spans(p.id, base) as s, j (j)}<rect class={s.level} x={s.x} y={s.y} width={s.w} height={h - 3} rx="2" />{/each}
      </g>
    </g>
  {/each}
  {#if read.rest}
    {@const base = box.y + (read.lines.length + 1.6) * h}
    <g clip-path="url(#tpast-parts)">
      {#each shape(read.rest.cells, base, h * 1.5 - 4) as s, k (k)}
        <path d={s.fill} fill="url(#tpast-part)" />
        <path class="curve" data-curve="rest" d={s.line} />
      {/each}
    </g>
    <text class="b" {...idAt} y={base - 5} font-size="12">{tn('tpast.part.rest', read.rest.n, { n: count(read.rest.n) })}</text>
    {#if !narrow}<text class="m" x={F.b + 16} y={base - 5} font-size="12">{t('tpast.part.together')}</text>{/if}
    <text class="b" x={rateAt} y={base - 5} font-size="12" text-anchor="end">{speed(value(read.rest.cells))}</text>
  {/if}
  </g>
{/if}

<style>
  .line {
    cursor: pointer;
  }
  .hit {
    fill: transparent;
  }
  .hit.on,
  .line:focus-visible .hit {
    fill: var(--accent-soft);
    stroke: var(--accent);
    stroke-width: 2;
  }
  .curve {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.25;
  }
  .rail {
    stroke: var(--border);
  }
  .warn {
    fill: color-mix(in srgb, var(--warn) 22%, var(--surface));
    stroke: var(--warn);
  }
  .bad {
    fill: color-mix(in srgb, var(--bad) 22%, var(--surface));
    stroke: var(--bad);
  }
</style>
