<script lang="ts">
  // What is under way is not a problem: it has its own lines and counts for nothing in the verdict.
  import OpEnd from '../../../components/fleet/OpEnd.svelte';
  import type { Issues } from '../../../lib/api/home';
  import { bytes } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { declaredLine, kindLabel } from '../../../lib/operations';
  import type { PlaceProps } from '../screen';

  interface Props { operations: NonNullable<Issues['operations']>; base: string; keep: PlaceProps['keep'] }
  let { operations, base, keep }: Props = $props();
</script>

{#if operations.length}
  <ul data-testid="issue-operations">
    {#each operations as o (o.kind + (o.rate ?? ''))}
      {#if o.kind === 'declared'}
        <li data-testid="issue-op-declared">{t('operation.declared.line', { kind: kindLabel(o.op ?? ''), line: declaredLine(o) })} <a href={keep(`${base}/operations`)} data-testid="issue-op-link">↗</a></li>
      {:else if o.kind === 'reassignment'}
        <li data-testid="issue-op-reassignment">{tn('fleet.opReassignment', o.partitions ?? 0)}{o.percent !== undefined ? ` · ${o.percent} %` : ''}<OpEnd {o} /> <a href={keep(`${base}/moves`)} data-testid="issue-op-link">{t('fleet.opLink')} ↗</a></li>
      {:else if o.kind === 'throttle'}
        <li data-testid="issue-op-throttle">{t('fleet.opThrottle', { rate: bytes(o.rate), brokers: (o.brokers ?? []).join(', ') })} <a href={keep(`${base}/moves`)} data-testid="issue-op-link">{t('fleet.opLink')} ↗</a></li>
      {/if}
    {/each}
  </ul>
{/if}

<style>
  ul {
    margin: 0 0 var(--s2);
    padding: 0;
    list-style: none;
    font-size: var(--t2);
  }
  li {
    margin-bottom: var(--s1);
  }
</style>
