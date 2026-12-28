<script lang="ts">
  // What a reassignment of the fleet says of its end: the estimated hour when Koncierge runs it (the figure of the page of the job,
  // said as an estimate, its range in the bubble), and that it was started elsewhere (its end, the same estimate, follows).
  import type { FleetOperation } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import { endClock, endRange } from '../../lib/moves';

  let { o }: { o: FleetOperation } = $props();

  const clock = $derived(endClock(o));
  const ended = $derived(!!clock && (o.eta_state === 'running' || o.eta_state === 'bytes_unknown'));
  const range = $derived(endRange(o));
  const bubble = $derived(range ? t('fleet.opEndRange', { from: range.from, to: range.to }) : t('fleet.opEndHelp'));
</script>

{#if o.external}
  <span data-testid="fleet-op-external">{' · '}{t(ended ? 'fleet.opExternalEnd' : 'fleet.opExternal')}</span>
{/if}
{#if ended}
  <span data-testid="fleet-op-end"> · <span class="est" title={bubble}>{t('fleet.opEnd', { clock: clock ?? '' })}</span></span>
{/if}

<style>
  .est {
    border-bottom: 1px dotted var(--muted);
    cursor: help;
  }
</style>
