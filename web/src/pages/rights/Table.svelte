<script lang="ts">
  // The rights as a table: a function is compared from one cluster to the next. Functions in rows, in two halves so that all of it is seen,
  // clusters in columns, those that lack a right first; the others are counted in one column.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { ClusterRights, FunctionRights, FunctionState } from '../../lib/api';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { t, tk } from '../../lib/i18n';
  import { needLabel } from '../../lib/rights';
  import { columns, halves, lacks, stateIn } from './shape';

  let {
    c,
    clusters,
    selected,
    query,
    onpick,
  }: {
    c: ClusterRights;
    clusters: ClusterRights[];
    /** The id of the function that the right side shows, if it shows one. */
    selected: string;
    query: string;
    onpick: (cluster: string, fn?: string) => void;
  } = $props();

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const font = `13px ${family}`;
  const bold = `600 13px ${family}`;
  const cols = $derived(columns(clusters, c));
  const parts = $derived(halves(c));
  const needle = $derived(query.trim().toLowerCase());
  const matches = (f: FunctionRights) => !needle || [tk(`kr.fn.${f.id}`), ...f.needs.map(needLabel)].some((w) => w.toLowerCase().includes(needle));
  const lines = $derived(Math.max(...parts.map((half) => half.reduce((n, p) => n + p.functions.length, 0) + (half.length - 1) * 1.3)));
  const has = (s: FunctionState) => clusters.some((x) => x.functions.some((f) => f.state === s));

  const Y0 = 62;
  const PITCH = 21;
  const tall = $derived(Y0 + lines * PITCH + 34);
  // A cluster is headed by two words: its name without the usual prefix, cut at its last dash.
  function head(name: string): [string, string] {
    const short = name.replace(/^kafka-/, '');
    const k = short.lastIndexOf('-');
    return k > 0 ? [short.slice(0, k), short.slice(k + 1)] : ['', short];
  }
  function others(id: string): string {
    const states = cols.rest.map((x) => stateIn(x, id));
    if (states.every((s) => s === 'off')) return '–';
    const open = states.filter((s) => s === 'complete').length;
    return open === states.length ? `${open} ✓` : `${open}/${states.length} ✓`;
  }
  const keys = $derived(
    (
      [
        ['complete', t('krb.tkey.complete'), true],
        ['degraded', t('krb.key.partial'), has('degraded')],
        ['closed', t('krb.tkey.closed'), has('closed')],
        ['shut', t('krb.tkey.shut'), has('shut')],
        ['unknown', t('krb.key.unknown'), has('unknown')],
      ] as const
    ).filter((k) => k[2]),
  );
  // The legend stays whole in a drawing that scrolls.
  const legend = $derived(14 + keys.reduce((s, k) => s + textWidth(k[1], font) + 48, 0));
  const keyed = (e: KeyboardEvent, go: () => void) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      go();
    }
  };
</script>

{#snippet mark(s: FunctionState, x: number, y: number)}
  {#if s === 'shut'}
    <DrawPicto name="lock" x={x - 8} y={y - 8} size={16} />
  {:else if s === 'off'}
    <text class="m" {x} y={y + 4.5} text-anchor="middle">–</text>
  {:else}
    <rect class="mark {s}" x={x - 8} y={y - 8} width="16" height="16" rx="4" fill={s === 'complete' ? 'url(#gt-ok-chip)' : s === 'degraded' ? 'url(#gt-warn-chip)' : undefined} />
    {#if s === 'complete'}
      <path class="tick" d={`M${x - 4} ${y + 0.5}l3 3l5 -6`} />
    {:else if s === 'degraded'}
      <path class="dash" d={`M${x - 4} ${y}h8`} />
    {:else if s === 'closed'}
      <path class="cross" d={`M${x - 3.5} ${y - 3.5}l7 7m0 -7l-7 7`} />
    {:else}
      <text class="m" {x} y={y + 4.5} text-anchor="middle" font-size="12">?</text>
    {/if}
  {/if}
{/snippet}

<DrawBox label={t('krb.table')} minW={Math.max(900, legend)} minH={tall}>
  {#snippet children(w, h)}
    {@const gap = 26}
    {@const hw = (w - 28 - gap) / 2}
    {@const nw = w < 1000 ? 196 : w > 1300 ? 290 : 232}
    {@const n = cols.named.length + (cols.rest.length ? 1 : 0)}
    {@const cw = Math.min(130, (hw - nw) / n)}
    {@const pitch = Math.min(28, (h - Y0 - 34) / lines)}
    {#each parts as half, i (i)}
      {@const x = 14 + i * (hw + gap)}
      {@const cx = (j: number) => x + nw + (j + 0.5) * cw}
      {@const height = half.reduce((a, p) => a + p.functions.length, 0) * pitch + (half.length - 1) * 1.3 * pitch}
      {#each cols.named as o, j (o.id)}
        {@const [a, b] = head(o.name)}
        {#if o.id === c.id}
          <rect class="current" x={cx(j) - cw / 2 + 2} y={Y0 - 40} width={cw - 4} height={height + 42} rx="9" />
        {/if}
        <g class="pick" role="button" tabindex="0" aria-label={o.name} data-testid={i ? undefined : `rights-column-${o.id}`} onclick={() => onpick(o.id)} onkeydown={(e) => keyed(e, () => onpick(o.id))}>
          <title>{o.name}</title>
          <text class="b" class:bad={lacks(o) > 0} x={cx(j)} y={Y0 - 23} text-anchor="middle">{fitMiddle(a, cw - 6, bold)}</text>
          <text class="b" class:bad={lacks(o) > 0} x={cx(j)} y={Y0 - 7} text-anchor="middle">{fitMiddle(b, cw - 6, bold)}</text>
        </g>
      {/each}
      {#if cols.rest.length}
        <text class="b" x={cx(cols.named.length)} y={Y0 - 23} text-anchor="middle">{cols.rest.length}</text>
        <text class="b" x={cx(cols.named.length)} y={Y0 - 7} text-anchor="middle">{t('krb.tcol.others')}</text>
      {/if}
      {#each half as part, p (part.group)}
        {@const before = half.slice(0, p).reduce((a, q) => a + q.functions.length + 1.3, 0)}
        {@const top = Y0 + before * pitch}
        <text class="m" {x} y={p ? top - pitch * 0.35 : Y0 - 7}>{tk(`krb.tgroup.${part.group}`)}</text>
        {#each part.functions as f, k (f.id)}
          {@const y = top + (k + 0.5) * pitch}
          <g class:dim={!matches(f)}>
            <line class="rule" x1={x} x2={x + nw + n * cw} y1={y - pitch / 2} y2={y - pitch / 2} />
            <text class={f.state === 'closed' ? 'b bad' : ''} {x} y={y + 4.5}><title>{tk(`kr.fn.${f.id}`)}</title>{fitMiddle(tk(`kr.fn.${f.id}`), nw - 6, f.state === 'closed' ? bold : font)}</text>
            {#each cols.named as o, j (o.id)}
              {@const s = stateIn(o, f.id)}
              <g
                class="pick"
                role="button"
                tabindex="0"
                aria-label={`${o.name} : ${tk(`kr.fn.${f.id}`)} : ${tk(`kr.state.${s}`)}`}
                data-testid={`rights-cell-${o.id}-${f.id}`}
                data-state={s}
                onclick={() => onpick(o.id, f.id)}
                onkeydown={(e) => keyed(e, () => onpick(o.id, f.id))}
              >
                <rect class="hit" class:sel={o.id === c.id && f.id === selected} x={cx(j) - 14} y={y - 10} width="28" height="20" rx="6" />
                {@render mark(s, cx(j), y)}
              </g>
            {/each}
            {#if cols.rest.length}<text class="m" x={cx(cols.named.length)} y={y + 4.5} text-anchor="middle">{others(f.id)}</text>{/if}
          </g>
        {/each}
      {/each}
    {/each}
    {#each keys as k, i (k[0])}
      {@const x = 14 + keys.slice(0, i).reduce((s, o) => s + textWidth(o[1], font) + 48, 0)}
      {@render mark(k[0], x + 8, h - 15)}
      <text class="m" x={x + 22} y={h - 11}>{k[1]}</text>
    {/each}
  {/snippet}
</DrawBox>

<style>
  .current {
    fill: color-mix(in srgb, var(--accent) 5%, var(--surface));
    stroke: var(--accent);
    stroke-opacity: 0.35;
  }
  .rule {
    stroke: var(--border);
  }
  .pick {
    cursor: pointer;
  }
  .dim {
    opacity: 0.25;
  }
  .hit {
    fill: transparent;
  }
  .hit.sel {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .mark.complete {
    stroke: var(--ok);
  }
  .mark.degraded {
    stroke: var(--warn);
  }
  .mark.closed {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
  }
  .mark.unknown {
    fill: var(--surface);
    stroke: var(--mute);
    stroke-dasharray: 4 3;
  }
  .tick,
  .dash,
  .cross {
    fill: none;
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .tick {
    stroke: var(--ok-ink);
  }
  .dash {
    stroke: var(--warn-ink);
  }
  .cross {
    stroke: var(--bad);
  }
</style>
