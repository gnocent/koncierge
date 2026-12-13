<script lang="ts">
  // The strip of the levels of one line (a cluster, a group...) over a span: one cell per slot, coloured by its level, a bubble per cell.
  // No click: it says, it does not lead.
  import type { FleetLevels } from '../../lib/api';
  import { dateTime } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { levels, label, testid='fleet-topo-strip', height = 14 }: { levels: FleetLevels; label?: string; testid?: string; height?: number } = $props();

  const n = $derived(Math.max(1, levels.slots.length));
  const step = $derived((levels.to_ms - levels.from_ms) / n);
  const state = (s: FleetLevels['slots'][number]) => (s.no_history ? 'none' : s.level || 'ok');
  const text = $derived(label ?? t('strip.label', { span: t(`strip.span.${levels.span}` as Key) }));
</script>

<div class="strip" role="img" aria-label={text} data-testid={testid} data-span={levels.span} data-thin={height <= 10 ? '' : undefined} style:height="{height}px">
  {#each levels.slots as s, i (i)}
    <i class={state(s)} data-state={state(s)} data-testid="fleet-topo-slot" use:tip={t('strip.slot', { from: dateTime(levels.from_ms + i * step), to: dateTime(levels.from_ms + (i + 1) * step), state: t(`strip.state.${state(s)}` as Key) })}></i>
  {/each}
</div>

<style>
  .strip {
    display: flex;
    gap: 0;
    border-radius: var(--r1);
    overflow: hidden;
  }
  /* A thin strip (the tile of the Topology view) has finer cells. */
  .strip[data-thin] {
    border-radius: 0;
  }
  i {
    flex: 1;
    min-width: 1px;
    background: var(--ok);
    box-shadow: inset -1px 0 0 var(--well);
  }
  i.high {
    background: var(--bad);
  }
  i.medium {
    background: var(--warn);
  }
  i.low {
    background: var(--accent);
  }
  i.unreachable {
    background: repeating-linear-gradient(135deg, var(--muted) 0 2px, transparent 2px 4px);
    box-shadow: inset 0 0 0 1px var(--border-strong);
  }
  i.none {
    background: var(--border);
  }
</style>
