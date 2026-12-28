<script lang="ts" module>
  /** Where a line draws what it has over the period. */
  export interface Band { x0: number; x1: number; y: number; h: number; fine: boolean }
</script>

<script lang="ts" generics="R extends { key: string; name: string; value: string; tone: string; right: string; rightTone: string; family: boolean; tip?: string; share?: string; sub?: string }">
  // The grid of a view in time: a line for each object with its name, its figure now, what the screen draws over the period and the word
  // at the right; the hours under them all, the chosen line framed.
  import type { Snippet } from 'svelte';
  import { nextNamed, nextSaid, type Next } from '../../lib/again.svelte';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import type { TimeAxis } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import DrawPicto from '../group/draw/DrawPicto.svelte';
  import Loupe from '../group/draw/Loupe.svelte';
  import TimeMarks from '../group/draw/TimeMarks.svelte';

  let {
    rows,
    w,
    h,
    heads,
    axis,
    chosen,
    zoom,
    onpick,
    band,
  }: {
    rows: R[];
    w: number;
    h: number;
    /** `share`: the title of the part of a total that each line holds, when some does. `choice`: the head of the first column is a choice of
        what the lines are, the one on underlined. */
    heads: { name: string; value: string; band: string; share?: string; choice?: { label: string; on: boolean; testid: string; onpick: () => void }[] };
    /** Null until the period is read: the lines say their figures, without hours. */
    axis: ((x0: number, x1: number) => TimeAxis) | null;
    chosen: string | undefined;
    /** What a second click on the chosen line does. */
    zoom?: (key: string) => Next | undefined;
    onpick: (key: string) => void;
    band: Snippet<[R, Band]>;
  } = $props();

  const TOP = 34;
  const FOOT = 28;
  const brief = (wide: number, narrow: number) => (w >= 1000 ? wide : narrow);
  const name = 14;
  const value = $derived(brief(286, 246));
  const x0 = $derived(brief(400, 340));
  // A part of a total takes room at the right of the word.
  const shared = $derived(rows.some((r) => r.share));
  const x1 = $derived(w - brief(152, 144) - (shared ? brief(52, 46) : 0));
  const word = $derived(Math.max(0, ...rows.map((r) => textWidth(r.right, '13px sans-serif'))) + 12);
  const end = $derived(w - 14);
  const each = $derived(Math.min(62, (h - TOP - FOOT) / rows.length));
  const fine = $derived(each < 24);
  const time = $derived(axis?.(x0, x1));
  function key(e: KeyboardEvent, k: string, go: (k: string) => void = onpick) {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      go(k);
    }
  }
</script>

{#if heads.choice}
  {#each heads.choice as c, i (c.testid)}
    {@const at = name + heads.choice.slice(0, i).reduce((a, o) => a + o.label.length * 8 + 22, 0)}
    <text class="pick" class:on={c.on} x={at} y="21" role="button" tabindex="0" aria-pressed={c.on} data-testid={c.testid} onclick={c.onpick} onkeydown={(e) => key(e, c.testid, c.onpick)}>{c.label}</text>
  {/each}
{:else}
  <text class="m" x={name} y="21">{heads.name}</text>
{/if}
<text class="m" x={x0 - 14} y="21" text-anchor="end">{heads.value}</text>
<text class="m" x={x0} y="21">{heads.band}</text>
{#if shared && heads.share}<text class="m" x={end - word} y="21" text-anchor="end">{heads.share}</text>{/if}
{#each time?.hours ?? [] as tick (tick.t)}
  <line class="rule" x1={tick.x} x2={tick.x} y1={TOP} y2={TOP + each * rows.length} />
{/each}
{#each rows as r, i (r.key)}
  {@const y = TOP + i * each}
  {@const c = y + each / 2}
  {@const on = r.key === chosen}
  {@const opened = zoom?.(r.key)}
  {@const shown = fitMiddle(r.name, value - name - 34, `${each < 24 ? '' : '600 '}13px sans-serif`)}
  {@const subShown = r.sub ? fitMiddle(r.sub, Math.max(40, value - name - 34 - r.name.length * 8 - 6), '13px sans-serif') : ''}
  <g class="row" class:zoom={!!opened} role="button" tabindex="0" aria-pressed={on} aria-label={opened ? nextNamed(opened, r.name) : `${r.name}${r.sub ? ` ${r.sub}` : ''}, ${r.value}${r.right ? `, ${r.right}` : ''}${r.share ? `, ${heads.share ?? ''} ${r.share}` : ''}`} use:tip={opened ? nextSaid(opened) : ''} data-testid="org-time-{r.key}" onclick={() => onpick(r.key)} onkeydown={(e) => key(e, r.key)}>
    {#if r.tip && !opened}<title>{r.tip}</title>{/if}
    <rect class="back" class:on x={name - 7} y={y + 1} width={end - name + 14} height={Math.max(1, each - 2)} rx="7" />
    {#if !on && i && !fine}<line class="rule" x1={name} x2={end} y1={y} y2={y} />{/if}
    {#if each >= 15}<DrawPicto name={r.family ? 'folder' : 'messages'} size={14} x={name + 2} y={c - 7} />{/if}
    <!-- A cut name says itself whole; the empty title keeps the bubble of the line from coming with it. -->
    <text class:b={!fine} x={name + 24} y={c + 4.5} font-size={each < 14 ? 12 : 13} use:tip={shown === r.name && subShown === r.sub ? undefined : r.sub ? `${r.name} ${r.sub}` : r.name}>{#if shown !== r.name || subShown !== r.sub}<title></title>{/if}{shown}{#if r.sub}<tspan class="sub" dx="6">{subShown}</tspan>{/if}</text>
    {@render band(r, { x0, x1, y, h: each, fine })}
    <text class="b {r.tone}" x={x0 - 14} y={c + 4.5} text-anchor="end">{r.value}</text>
    <text class={r.rightTone === 'bad' ? 'b bad' : 'm'} x={end} y={c + 4.5} text-anchor="end">{r.right}</text>
    {#if r.share}<text class="b" x={end - word} y={c + 4.5} text-anchor="end">{r.share}</text>{/if}
    {#if opened}<Loupe x={x0 - 5} y={c} />{/if}
  </g>
{/each}
{#if time}<TimeMarks axis={time} y={TOP + each * rows.length + 20} />{/if}

<style>
  .rule {
    stroke: var(--border);
  }
  .row {
    cursor: pointer;
  }
  .row.zoom {
    cursor: zoom-in;
  }
  .sub {
    font-weight: 400;
    fill: var(--muted);
  }
  .pick {
    cursor: pointer;
    font-size: var(--t3);
    fill: var(--muted);
  }
  .pick.on {
    fill: var(--accent);
    font-weight: 600;
    text-decoration: underline;
    text-underline-offset: 6px;
    text-decoration-thickness: 2px;
  }
  .back {
    fill: transparent;
  }
  .back.on {
    fill: color-mix(in srgb, var(--accent) 5%, transparent);
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
