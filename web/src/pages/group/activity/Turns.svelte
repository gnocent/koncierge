<script lang="ts">
  // One line per rebalance, at its hour: only when there were some.
  import { t } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import type { DayFrame } from './frame';
  import { DASH, hour, span } from './say';

  let { f, since = null }: { f: DayFrame; /** Seconds: the events before it were not read. */ since?: number | null } = $props();
  const unread = $derived(since !== null && since > f.model.win.from);

  const band = $derived(f.y.turns!);
  const turns = $derived(f.story.turns);
  const name = (id: string) => f.model.members.find((m) => m.id === id)?.label ?? id.replace(/-[0-9a-f-]{32,36}$/, '');
  const said = (e: (typeof turns)[number]) =>
    [hour(e.at), ...e.left.map((id) => t('gactivity.turns.left', { name: name(id) })), ...e.joined.map((id) => t('gactivity.turns.joined', { name: name(id) })), e.durationMs === null ? '' : e.bound ? t('gactivity.turns.atLeast', { d: span(e.durationMs / 1000) }) : span(e.durationMs / 1000)]
      .filter(Boolean)
      .join(', ');
  // A duration served is a lower bound unless the server saw the rebalance end: « at least » then, never « at most ».
  const longest = $derived.by(() => {
    const d = turns.filter((e) => e.durationMs !== null);
    if (!d.length) return null;
    const max = Math.max(...d.map((e) => e.durationMs!));
    return { s: max / 1000, bound: d.some((e) => e.durationMs === max && e.bound) };
  });
  // A share of the time is said only of a group that stops everyone; a floor says « at least ».
  const share = $derived(f.model.stop === 'all' && f.story.busy >= 0.05);
  const mid = $derived(band.y + band.h / 2);
</script>

<g data-testid="activity-turns">
<text class="b" x="14" y={mid + 4.5}>{t('gactivity.turns')}</text>
<rect class="track" x={f.x.x0} y={band.y} width={Math.max(0, f.x.xn - f.x.x0)} height={band.h} rx="5" />
{#if unread}
  <rect data-testid="activity-turns-unread" x={f.x.x0} y={band.y} width={Math.max(0, f.axis.x(since!) - f.x.x0)} height={band.h} rx="5" fill="url(#gd-missing)" />
{/if}
<!-- No key: two rebalances may be read at the same second. -->
{#each turns as e}
  {@const x = f.axis.x(e.at)}
  <g data-testid="activity-turn" use:tip={said(e)}>
    <line class="hit" x1={x} x2={x} y1={band.y} y2={band.y + band.h} />
    <line class="turn" class:restless={f.story.restless} x1={x} x2={x} y1={band.y + 4} y2={band.y + band.h - 4} />
  </g>
{/each}
<text class="b" x={f.x.v0} y={mid - 3.5}>{longest === null ? DASH : longest.bound ? t('gactivity.turns.atLeast', { d: span(longest.s) }) : turns.length > 1 ? t('gactivity.turns.longest', { d: span(longest.s) }) : span(longest.s)}</text>
<text class="m" x={f.x.v0} y={mid + 13.5}
  >{share ? t(unread || f.story.busyAtLeast ? 'gactivity.turns.shareAtLeast' : 'gactivity.turns.share', { p: Math.round(100 * f.story.busy) }) : t('gactivity.turns.last', { time: hour(turns.at(-1)!.at) })}</text>
</g>

<style>
  .track {
    fill: var(--surface);
    stroke: var(--border);
  }
  .turn {
    stroke: var(--text);
    stroke-width: 2;
    stroke-linecap: round;
  }
  .turn.restless {
    stroke: var(--warn);
  }
  .hit {
    stroke: transparent;
    stroke-width: 6;
  }
</style>
