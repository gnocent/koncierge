<script lang="ts">
  // A cylinder filled to its level `v` (0 to 1, null unknown), with the two thresholds marked on a big one. Its gradients are those of the plan.
  import { DISK_BAD, DISK_WARN, diskTone } from '../../../lib/limits';

  interface Props { x: number; y: number; w: number; h: number; v: number | null; mark?: boolean; /** The objective of filling of the disk (0 to 1): where the amber trait is. */ warn?: number; /** Judged elsewhere: it takes the place of the tone of the level. */ tone?: '' | 'warn' | 'bad' }
  let { x, y, w, h, v, mark = false, warn = DISK_WARN, tone: judged }: Props = $props();

  const r = $derived(Math.min(9, w / 7));
  const top = $derived(y + r), bot = $derived(y + h - r);
  const level = $derived(bot - (bot - top) * Math.min(1, v ?? 0));
  const tone = $derived(v === null ? '' : (judged ?? diskTone(v, warn)));
  const wall = (a: number, b: number) => `M${x} ${a}A${w / 2} ${r} 0 0 0 ${x + w} ${a}V${b}A${w / 2} ${r} 0 0 1 ${x} ${b}Z`;
</script>

{#if v === null}
  <rect class="edge" {x} {y} width={w} height={h} rx={r} fill="url(#gd-missing)" />
{:else}
  <path d={wall(top, bot)} fill="url(#pb-glass)" />
  {#if v > 0}
    <path d={wall(level, bot)} fill="url(#pb-tank{tone && `-${tone}`})" />
    <ellipse class="lid {tone}" cx={x + w / 2} cy={level} rx={w / 2} ry={r} />
  {/if}
  <path class="edge" d="M{x} {top}V{bot}A{w / 2} {r} 0 0 0 {x + w} {bot}V{top}" />
  <ellipse class="edge" cx={x + w / 2} cy={top} rx={w / 2} ry={r} />
  {#if mark}
    {#each [[warn, 'warn'], [DISK_BAD, 'bad']] as const as [at, t] (t)}
      <line class="mark {t}" x1={x - 3} x2={x + 7} y1={bot - (bot - top) * at} y2={bot - (bot - top) * at} />
    {/each}
  {/if}
{/if}

<style>
  .edge {
    stroke: var(--border-strong);
  }
  path.edge,
  ellipse.edge {
    fill: none;
  }
  .lid {
    fill: color-mix(in srgb, var(--kept) 30%, var(--surface));
    stroke: color-mix(in srgb, var(--kept) 78%, var(--surface));
  }
  .lid.warn {
    fill: color-mix(in srgb, var(--warn) 35%, var(--surface));
    stroke: var(--warn);
  }
  .lid.bad {
    fill: color-mix(in srgb, var(--bad) 30%, var(--surface));
    stroke: var(--bad);
  }
  .mark {
    stroke-width: 1.5;
  }
  .mark.warn {
    stroke: var(--warn);
  }
  .mark.bad {
    stroke: var(--bad);
  }
</style>
