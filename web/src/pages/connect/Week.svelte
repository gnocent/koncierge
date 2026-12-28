<script lang="ts">
  // The last seven days of a connector as a strip: green while it runs, amber while it or a task waits, hatched red while something failed,
  // grey paused or stopped, hatched where nothing was followed. `DrawDefs` is in the same card.
  import type { ConnectorItem } from '../../lib/api/ecosystem';
  import { tint } from '../../lib/groupDraw';
  import { when } from '../../lib/groupSay';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { weekLook } from './frame';

  let { item, x0, x1, y, h, now }: { item: ConnectorItem; x0: number; x1: number; y: number; h: number; /** ms. */ now: number } = $props();

  const WEEK = 7 * 86_400_000;
  const from = $derived(now - WEEK);
  const at = (ms: number) => x0 + ((Math.max(ms, from) - from) / WEEK) * (x1 - x0);
  const PAINT = { ok: tint('ok', 'chip'), warn: tint('warn', 'chip'), bad: 'url(#gd-stuck)', off: 'url(#gd-off)', missing: 'url(#gd-missing)' };
  const said = $derived(
    item.failed_since === undefined
      ? t(item.health === 'FAILED' ? 'clist.week.failed' : item.failures_7d ? 'clist.week.failures' : 'clist.week.none', { n: item.failures_7d })
      : t(item.failed_since_at_least ? 'clist.row.sinceAtLeast' : 'clist.row.since', { time: when(item.failed_since / 1000, now / 1000) }),
  );
</script>

{#if item.week}
  <g use:tip={`${t('clist.head.week')} : ${said}`} data-anchor="semaine" data-testid="connect-week" data-connector={item.name}>
    <!-- Under the stretches: a moment that none covers was not followed. -->
    <rect x={x0} {y} width={x1 - x0} height={h} rx={Math.min(4, h / 3)} fill="url(#gd-missing)" opacity="0.5" />
    {#each item.week as s (s.from)}
      {@const w = Math.max(1.5, at(s.to) - at(s.from) - 0.6)}
      <!-- The tints let through: paper keeps the hatching out of a stretch that was followed. -->
      <rect class="paper" x={at(s.from)} {y} width={w} height={h} rx={Math.min(4, h / 3)} />
      <rect x={at(s.from)} {y} width={w} height={h} rx={Math.min(4, h / 3)} fill={PAINT[weekLook(s.kind, s.state)]} />
    {/each}
  </g>
{/if}

<style>
  .paper {
    fill: var(--surface);
  }
</style>
