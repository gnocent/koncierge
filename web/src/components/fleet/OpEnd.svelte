<script lang="ts">
  // What a reassignment of the fleet says of its end: the estimated hour when Koncierge runs it (the figure of the page of the job,
  // said as an estimate, its range in the bubble), or that it was started elsewhere and says nothing of its progress or its end.
  import type { FleetOperation } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import { endClock, endRange } from '../../lib/moves';

  let { o }: { o: FleetOperation } = $props();

  const clock = $derived(endClock(o));
  const range = $derived(endRange(o));
  const bubble = $derived(range ? t('fleet.opEndRange', { from: range.from, to: range.to }) : t('fleet.opEndHelp'));
</script>

{#if o.external}
  <span data-testid="fleet-op-external"> · {t('fleet.opExternal')}</span>
{:else if clock && (o.eta_state === 'running' || o.eta_state === 'bytes_unknown')}
  <span data-testid="fleet-op-end"> · <span class="est" title={bubble}>{t('fleet.opEnd', { clock })}</span></span>
{/if}

<style>
  .est {
    border-bottom: 1px dotted var(--muted);
    cursor: help;
  }
</style>
