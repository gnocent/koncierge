<script lang="ts">
  // The drawing of one band of the History of a broker: what it writes and reads, what it holds and leads, what it copies, its disk.
  import type { FriezeBox } from '../../../components/group/draw/frieze.types';
  import { bytes } from '../../../lib/format';
  import { mirror, nice, niceBytes } from '../../../lib/frieze';
  import type { Cells } from '../../../lib/fil';
  import type { Series } from './lanes';
  import { wordSpots, type NearLane } from './near';

  let { id, box, s, limits, near, end }: { id: string; box: FriezeBox; s: Series; limits: { warn: number; bad: number }; near: NearLane[]; end: number } = $props();

  const F = $derived(box.F);
  const top = (l: Cells) => Math.max(1, ...l.map((v) => v ?? 0));
  const base = $derived(box.y + box.h);
</script>

{#if id === 'near'}
  <!-- Narrow, the name of the line stands over the drawing: the words that would run into it are left out. -->
  {@const free = F.a < 100 ? F.a + 100 : F.a}
  {#each near as l, i (l.id)}
    {@const at = box.lanes[i]}
    {#if at}
      {@const c = at.y + at.h / 2}
      {@const tall = Math.min(16, at.h - 3)}
      <line class="base" x1={F.a} x2={F.b} y1={c} y2={c} />
      {@const placed = l.bars.map((b) => { const x0 = Math.max(F.a, F.x(b.from)); return { x0, x1: Math.min(F.b, Math.max(x0 + 7, F.x(b.to ?? end))), wide: b.words ? b.words.length * 6.9 + 16 : 0 }; })}
      <!-- Narrow, the value of the line stands over the drawing too, at its right end. -->
      {@const spots = wordSpots(placed, free, F.a < 100 ? F.b - l.right.length * 7 - 12 : F.b)}
      {#each l.bars as b, k (k)}
        <rect class="bar {b.kind}" x={placed[k].x0} y={c - tall / 2} width={Math.max(0, placed[k].x1 - placed[k].x0)} height={tall} rx="4" />
      {/each}
      {#each l.bars as b, k (k)}
        {@const spot = spots[k]}
        {#if spot}{@render F.said(spot.x, c + 4.5, b.words, spot.muted ? { muted: true, end: spot.end } : undefined)}{/if}
      {/each}
    {/if}
  {/each}
{:else if id === 'kafka'}
  {@const m = mirror(box.y + 17, box.h - 17, s.written, s.read)}
  {@const written = s.written[F.col]}
  {@const read = s.read[F.col]}
  {@render F.level(m.up + m.way * m.step * m.k, `${bytes(m.step)}/s`)}
  {@render F.curve(s.written, m.up, m.k, 1, { paint: 'produced', key: 'written' })}
  {@render F.curve(s.read, m.low, -m.k, 1, { paint: 'read', key: 'read' })}
  {@render F.base(m.up)}
  {#if F.at === null && s.written.some((v) => (v ?? 0) > 0)}
    {@render F.peak(s.written, m.up, m.k, 1, (v: number) => `${bytes(v)}/s`, 'produced')}
  {/if}
  {#if written !== null}{@render F.dot(m.up - written * m.k, 'produced')}{/if}
  {#if read !== null}{@render F.dot(m.low + read * m.k, 'read')}{/if}
{:else if id === 'leaders'}
  {@const max = top(s.replicas)}
  {@const k = (box.h - 7) / max}
  {@const w = (F.b - F.a) / s.isr.length}
  {@const held = s.replicas[F.col]}
  {@render F.level(base - nice(max) * k, String(nice(max)))}
  {@render F.curve(s.replicas, base, box.h - 7, max, { paint: 'kept', key: 'replicas' })}
  {@render F.curve(s.leaders, base, box.h - 7, max, { paint: 'kept', key: 'leaders' })}
  {#each s.isr as q, i (i)}
    {#if q}
      {@const tall = Math.max(5, q * k)}
      <rect class="behind" x={F.mid(i) - w / 2} y={base - (s.replicas[i] ?? max) * k} width={Math.max(3, w)} height={tall} rx="1.5" />
    {/if}
  {/each}
  {@render F.base(base)}
  {#if held !== null}{@render F.dot(base - held * k, 'kept')}{/if}
{:else if id === 'copy'}
  {@const max = top(s.copy)}
  {@const k = (box.h - 16) / max}
  {@const copied = s.copy[F.col]}
  {@render F.level(base - niceBytes(max) * k, `${bytes(niceBytes(max))}/s`)}
  {@render F.curve(s.copy, base, box.h - 16, max, { paint: 'rackn', key: 'copy' })}
  {@render F.base(base)}
  {#if copied !== null}{@render F.dot(base - copied * k, 'rackn')}{/if}
{:else}
  {@const k = box.h - 5}
  {@const used = s.used[F.col]}
  {@render F.level(box.y + 5, '100 %')}
  {@render F.curve(s.used, base, k, 1, { paint: 'kept', key: 'used' })}
  <line class="warn" x1={F.a} x2={F.b} y1={base - limits.warn * k} y2={base - limits.warn * k} />
  <line class="bad" x1={F.a} x2={F.b} y1={base - limits.bad * k} y2={base - limits.bad * k} />
  {@render F.base(base)}
  {#if used !== null}{@render F.dot(base - used * k, 'kept')}{/if}
{/if}

<style>
  .base {
    stroke: var(--border);
  }
  .bar {
    fill: color-mix(in srgb, var(--disk) 18%, var(--surface));
    stroke: var(--disk);
  }
  .bar.stop {
    fill: color-mix(in srgb, var(--bad) 18%, var(--surface));
    stroke: var(--bad);
  }
  .bar.isr {
    fill: color-mix(in srgb, var(--warn) 25%, var(--surface));
    stroke: var(--warn);
  }
  .bar.group {
    fill: color-mix(in srgb, var(--series-2) 18%, var(--surface));
    stroke: var(--series-2);
  }
  .behind {
    fill: color-mix(in srgb, var(--warn) 25%, var(--surface));
    stroke: var(--warn);
  }
  .warn {
    stroke: var(--warn);
    stroke-width: 1.25;
  }
  .bad {
    stroke: var(--bad);
    stroke-width: 1.25;
  }
</style>
