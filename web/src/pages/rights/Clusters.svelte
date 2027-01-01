<script lang="ts" module>
  import type { ClusterRights } from '../../lib/api';

  const BOX = 70;
  const GAP = 10;
  const squares = (w: number) => Math.min(24, (w + 4) / 9);
  const restStates = (rest: readonly ClusterRights[]) =>
    (['bad', 'open', 'readOnly', 'unsure', 'unread'] as const).map((s) => ({ s, n: rest.filter((c) => stateOf(c) === s).length })).filter((x) => x.n);

  /** The height of the column under its head. */
  export function columnHeight(named: readonly ClusterRights[], rest: readonly ClusterRights[], w: number): number {
    const boxes = named.length * (BOX + GAP);
    return rest.length ? boxes + 30 + Math.ceil(rest.length / 9) * squares(w) + 20 + restStates(rest).length * 19 : boxes;
  }
</script>

<script lang="ts">
  // The column of the clusters: a box for each, or, in a crowd, for those that lack a right; the others are squares.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { fitMiddle } from '../../lib/fitText';
  import { t, tn } from '../../lib/i18n';
  import { stateOf, type ClusterState } from './shape';

  let { named, rest, current, x, y, w, onpick }: { named: ClusterRights[]; rest: ClusterRights[]; current: ClusterRights | undefined; x: number; y: number; w: number; onpick: (id: string) => void } = $props();

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const STATES = ['complete', 'degraded', 'closed', 'unknown', 'shut'] as const;
  const FILL = { complete: 'url(#gt-ok-chip)', degraded: 'url(#gt-warn-chip)', closed: 'url(#gd-stuck)', unknown: 'url(#gd-unknown)', shut: 'url(#gt-plain-chip)' };
  const EDGE = { complete: 'var(--ok)', degraded: 'var(--warn)', closed: 'var(--bad)', unknown: 'var(--mute)', shut: 'var(--mute)' };
  const KIND = { bad: 'closed', open: 'complete', readOnly: 'shut', unsure: 'unknown', unread: 'unknown' } as const;

  // On a narrow column only the first of the two counts is said: the bar tells the rest.
  function words(c: ClusterRights): string {
    const s = stateOf(c);
    if (s === 'unsure') return c.counts.unknown ? tn('krb.unsure', c.counts.unknown) : t('krb.failed');
    if (s !== 'bad') return t(s === 'open' ? 'krb.open' : s === 'readOnly' ? 'krb.readOnly' : 'krb.unread');
    const said = [c.counts.closed ? tn('krb.closed', c.counts.closed) : '', c.counts.degraded ? t('krb.partial', { n: c.counts.degraded }) : ''].filter(Boolean);
    return said.slice(0, w < 180 ? 1 : 2).join(', ');
  }
  function bar(c: ClusterRights) {
    const total = STATES.reduce((a, k) => a + c.counts[k], 0);
    let at = x + 12;
    return STATES.filter((k) => c.counts[k]).map((k) => {
      const wide = ((w - 24) * c.counts[k]) / total;
      const part = { k, x: at, w: Math.max(2, wide - 2) };
      at += wide;
      return part;
    });
  }
  const restWords = (s: ClusterState, n: number) =>
    s === 'unsure' ? tn('krb.rest.unsure', n) : s === 'bad' ? t('krb.rest.bad', { n }) : s === 'open' ? tn('krb.rest.ok', n) : s === 'readOnly' ? t('krb.rest.shut', { n }) : tn('krb.rest.unread', n);
  const step = $derived(squares(w));
  const top = $derived(y + named.length * (BOX + GAP));
  const below = $derived(top + 30 + Math.ceil(rest.length / 9) * step + 20);
</script>

{#each named as c, i (c.id)}
  {@const at = y + i * (BOX + GAP)}
  <g
    class="box"
    class:sel={current?.id === c.id}
    role="button"
    tabindex="0"
    aria-pressed={current?.id === c.id}
    data-testid={`rights-cluster-${c.id}`}
    onclick={() => onpick(c.id)}
    onkeydown={(e) => {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        onpick(c.id);
      }
    }}
  >
    <title>{c.name}</title>
    <rect class="frame" {x} y={at} width={w} height={BOX} rx="10" />
    <DrawPicto name="cluster" x={x + 11} y={at + 9} size={18} />
    <text class="b" x={x + 35} y={at + 23}>{fitMiddle(c.name, w - 42, `600 13px ${family}`)}</text>
    <text class={stateOf(c) === 'bad' ? 'b bad' : 'm'} x={x + 12} y={at + 44}>{words(c)}</text>
    {#each bar(c) as p (p.k)}
      <rect x={p.x} y={at + BOX - 16} width={p.w} height="7" rx="2" fill={FILL[p.k]} stroke={EDGE[p.k]} stroke-width=".8" />
    {/each}
  </g>
{/each}

{#if rest.length}
  <text class="b" {x} y={top + 18}>{tn('krb.rest.more', rest.length)}</text>
  {#each rest as c, i (c.id)}
    {@const kind = KIND[stateOf(c)]}
    <g class="box" role="button" tabindex="0" aria-label={c.name} data-testid={`rights-cluster-${c.id}`} onclick={() => onpick(c.id)} onkeydown={(e) => e.key === 'Enter' && onpick(c.id)}>
      <title>{c.name}&nbsp;: {words(c)}</title>
      <rect x={x + (i % 9) * step} y={top + 30 + Math.floor(i / 9) * step} width={step - 4} height={step - 4} rx="4" fill={FILL[kind]} stroke={EDGE[kind]} />
    </g>
  {/each}
  {#each restStates(rest) as s, i (s.s)}
    <text class="m" {x} y={below + i * 19}>{restWords(s.s, s.n)}</text>
  {/each}
{/if}

<style>
  .box {
    cursor: pointer;
  }
  .frame {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .sel .frame {
    fill: color-mix(in srgb, var(--accent) 5%, var(--surface));
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
