<script lang="ts">
  // The nature of a group, beside its name: a sink of Connect (or its workers), a Kafka Streams application. An application has none.
  import { t } from '../lib/i18n';
  import { tip } from '../lib/tip';

  let { nature }: { nature?: 'connect' | 'streams' } = $props();
</script>

{#if nature}
  <span class="nat" data-testid="org-group-nature" data-nature={nature} use:tip={t(`lagtrend.nature.tip.${nature}`)}>{t(`lagtrend.nature.${nature}`)}</span>
{/if}

<style>
  .nat {
    margin-left: var(--s1);
    padding: 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
  }
</style>
