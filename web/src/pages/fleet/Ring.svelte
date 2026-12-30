<script lang="ts">
  // The ring of a card: its points of attention as arcs, by gravity: to act on, to watch, to come (hatched). A cluster that is not read has
  // no number, a dashed ring and what it waits for; a cluster with no point, a tick.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { FleetItem } from '../../lib/api/home';
  import { t, tn } from '../../lib/i18n';
  import type { Gravity } from './gravity';

  interface Props {
    /** `ok` is read. */
    state: FleetItem['state'];
    counts: Record<Gravity, number>;
    /** The diameter. */
    size: number;
  }

  let { state, counts, size: d }: Props = $props();

  const edge = $derived(Math.max(4, d * 0.125));
  const r = $derived(d / 2 - edge / 2 - 0.5);
  const m = $derived(d / 2);
  const round = $derived(2 * Math.PI * r);
  const n = $derived(counts.act + counts.watch + counts.ahead);
  const gap = $derived([counts.act, counts.watch, counts.ahead].filter(Boolean).length > 1 ? 2 : 0);
  const arcs = $derived.by(() => {
    let at = 0;
    return ([['act', 'url(#gd-ring-bad)'], ['watch', 'url(#gd-ring-warn)'], ['ahead', 'url(#gd-soon)']] as const)
      .filter(([g]) => counts[g])
      .map(([g, fill]) => {
        const len = (round * counts[g]) / n;
        const arc = { g, fill, len: Math.max(1, len - gap), off: -at - gap / 2 };
        at += len;
        return arc;
      });
  });
  const lostTone = $derived(state === 'reading' ? 'var(--muted)' : state === 'never' ? 'var(--warn)' : 'var(--bad)');
  const inner = $derived(d * 0.42);
  const text = $derived(Math.max(12, Math.round(d * (n > 99 ? 0.28 : 0.38))));
</script>

{#if state !== 'ok'}
  <svg width={d} height={d} aria-hidden="true">
    <circle cx={m} cy={m} {r} fill="none" stroke={lostTone} stroke-width={edge * 0.7} stroke-dasharray="5 4" />
    <DrawPicto name={state === 'reading' ? 'hourglass' : 'plug'} x={m - inner / 2} y={m - inner / 2} size={inner} />
  </svg>
{:else if !n}
  <svg width={d} height={d} role="img" aria-label={t('park.row.clear')}>
    <circle cx={m} cy={m} {r} fill="none" style:stroke="color-mix(in srgb, var(--ok) 42%, var(--surface))" stroke-width={edge} />
    <path class="tick" d="M{m - d * 0.13} {m + d * 0.01}l{d * 0.09} {d * 0.09}l{d * 0.18} {-d * 0.19}" stroke-width={Math.max(2, d * 0.055)} />
  </svg>
{:else}
  <svg width={d} height={d} role="img" aria-label={tn('park.ring.label', n)}>
    <circle cx={m} cy={m} {r} fill="none" stroke="var(--surface-2)" stroke-width={edge} />
    {#each arcs as a (a.g)}
      <circle cx={m} cy={m} {r} fill="none" stroke={a.fill} stroke-width={edge} stroke-dasharray="{a.len} {round}" stroke-dashoffset={a.off} transform="rotate(-90 {m} {m})" />
    {/each}
    <text x={m} y={m + text * 0.36} text-anchor="middle" font-size={text} font-weight="600" fill="var(--text)">{n}</text>
  </svg>
{/if}

<style>
  .tick {
    fill: none;
    stroke: var(--ok);
    stroke-linecap: round;
    stroke-linejoin: round;
  }
</style>
