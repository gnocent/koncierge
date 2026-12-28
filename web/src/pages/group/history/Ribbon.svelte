<script lang="ts">
  // The ribbon of one member along the time: cut where it was away, its colour the worst age of its partitions, late as thick as what it reads.
  // Pale inside, its colour whole on the edge.
  import { hour, part, span } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import { pointed } from '../activity/pointed';
  import type { HistoryFrame, Lane } from './frame';

  /** `i`: its rank among the ribbons drawn, to name its clip; `rowH`: the height that takes the pointer. */
  let { frame: f, lane, i, rowH }: { frame: HistoryFrame; lane: Lane; i: number; rowH: number } = $props();

  const top = $derived(lane.y - lane.t / 2);
  const EDGE = 1.3;
  /** The inside of the ribbon: what it is less an edge, none where two of its pieces touch. */
  const inside = $derived(
    lane.clip.map((s, j, all) => {
      const from = j && all[j - 1].x + all[j - 1].w > s.x - 0.5 ? 0 : EDGE;
      const to = all[j + 1] && s.x + s.w > all[j + 1].x - 0.5 ? 0 : EDGE;
      return { x: s.x + from, w: Math.max(0, s.w - from - to), h: Math.max(0, s.h - 2 * EDGE), r: Math.max(0, s.r - 1) };
    }),
  );

  function say(j: number) {
    const { win } = f.model;
    const at = win.from + (j + 1) * win.step;
    const age = lane.member.behindCells[j];
    const got = lane.member.readCells[j], due = lane.member.producedCells[j];
    return [
      `${hour(Math.min(at, f.model.now))} · ${lane.member.client}`,
      age === null || age === undefined ? t('ghistoryTab.who.unmeasured') : age < 60 ? t('ghistoryTab.who.ontime') : t('ghistoryTab.who.behind', { d: span(age) }),
      f.shares && got !== null && got !== undefined && due ? t('ghistoryTab.who.reads', { p: part(Math.min(got, due), due) }) : '',
    ].filter(Boolean).join('\n');
  }
</script>

{#each lane.gaps as [u, v], j (j)}
  <line class="gap" class:away={lane.departures > 0} x1={u} x2={v} y1={lane.y} y2={lane.y} />
{/each}
{#if !lane.held.length}
  {#each lane.present as [u, v], j (j)}<rect class="nobody" x={u} y={top} width={Math.max(0, v - u)} height={lane.t} rx="4" />{/each}
{:else}
  {#if f.shares}<rect x={f.cols.a} y={top} width={f.cols.b - f.cols.a} height={lane.t} rx="4" fill="url(#gd-left)" />{/if}
  {#each lane.stopped as s, j (j)}<rect x={s.x} y={top} width={s.w} height={lane.t} fill="url(#gd-stuck)" />{/each}
  <clipPath id={`gh-lane-${i}`}>
    {#each lane.clip as s, j (j)}<rect x={s.x} y={lane.y - s.h / 2} width={s.w} height={s.h} rx={s.r} />{/each}
  </clipPath>
  <g clip-path={`url(#gh-lane-${i})`}>
    {#each lane.colours as p, j (j)}<rect x={p.x} y={top} width={p.w + 0.3} height={lane.t} fill={p.paint} />{/each}
  </g>
  {#each inside as s, j (j)}<rect class="pale" x={s.x} y={lane.y - s.h / 2} width={s.w} height={s.h} rx={s.r} />{/each}
{/if}
<rect class="hit" x={f.read.x0} y={lane.y - rowH / 2} width={Math.max(0, f.cols.b - f.read.x0)} height={rowH} use:pointed={{ ...f.read, say }} />

<style>
  .gap {
    stroke: var(--border-strong);
    stroke-width: 2;
  }
  .gap.away {
    stroke: var(--bad);
    stroke-width: 1.6;
  }
  .nobody {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 1.5;
    stroke-dasharray: 6 5;
  }
  .pale {
    fill: var(--surface);
    opacity: 0.54;
  }
  .hit {
    fill: transparent;
  }
</style>
