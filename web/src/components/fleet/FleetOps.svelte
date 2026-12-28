<script lang="ts">
  // What is under way on a cluster, and not a problem: a reassignment (with its share when Koncierge runs it), a limit of rate on
  // some brokers, and the leaders away from their preferred replica. One line each; none is counted and none is an action.
  import type { FleetItem, FleetOperation } from '../../lib/api';
  import { percentLabel } from '../../lib/fleet';
  import OpEnd from './OpEnd.svelte';
  import { bytes } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { declaredLine, kindLabel } from '../../lib/operations';
  import { enc, href } from '../../lib/router.svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';

  let { c, operations, leadersOff }: { c: FleetItem; operations: FleetOperation[]; leadersOff?: number } = $props();
</script>

{#snippet link()}<a href={href(`/c/${enc(c.id)}/moves`)} data-testid={`fleet-op-link-${c.id}`}><Icon name="move" size={13} /> {t('fleet.opLink')} ↗</a>{/snippet}
{#each operations as o, i (i)}
  {#if o.kind === 'declared'}
    <span class="row" data-testid={`fleet-op-declared-${c.id}`}>{t('operation.declared.line', { kind: kindLabel(o.op ?? ''), line: declaredLine(o) })} <a href={href(`/c/${enc(c.id)}/operations`)} data-testid={`fleet-op-declared-link-${c.id}`}>{t('tab.operations')} ↗</a></span>
  {:else if o.kind === 'reassignment'}
    <span class="row" data-testid={`fleet-op-reassignment-${c.id}`}><CurveIcon name="reassign" size={13} testid="fleet-mark-reassignment" /> {tn('fleet.opReassignment', o.partitions ?? 0)}{o.percent !== undefined ? ` · ${o.percent} %` : ''}{#if o.percent !== undefined}<span class="prog" role="img" aria-label={`${o.percent} %`} data-testid="fleet-op-progress" data-part={o.percent}><i style:width={`${Math.min(100, o.percent)}%`}></i></span>{/if}<OpEnd {o} /> {@render link()}</span>
  {:else if o.kind === 'throttle'}
    <span class="row" data-testid={`fleet-op-throttle-${c.id}`}><CurveIcon name="gauge" size={13} testid="fleet-mark-throttle" /> {t('fleet.opThrottle', { rate: bytes(o.rate), brokers: (o.brokers ?? []).join(', ') })} {@render link()}</span>
  {/if}
{/each}
{#if leadersOff}
  <span class="row" data-testid={`fleet-leaders-${c.id}`}><CurveIcon name="crown" size={13} testid="fleet-mark-leaders" /> {t('fleet.leaders', { pct: percentLabel(leadersOff) })}</span>
{/if}

<style>
  .row {
    overflow-wrap: anywhere;
  }
  .prog {
    display: inline-block;
    width: 3.5rem;
    height: 6px;
    margin-left: var(--s1);
    border-radius: var(--r1);
    background: var(--border);
    vertical-align: middle;
    overflow: hidden;
  }
  .prog i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
</style>
