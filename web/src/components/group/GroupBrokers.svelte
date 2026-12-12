<script lang="ts">
  // The brokers that lead the partitions a group reads (v32, lot B3b, figure 8i): one sentence, then a bar for each broker (its share of the
  // partitions), with the way to its page and to the topology on that broker. The server gives them most partitions first.
  import type { GroupBroker } from '../../lib/api';
  import { brokersPhrase } from '../../lib/groupSuite';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { brokerHref, topologyHref } from '../../lib/topology';
  import { tip } from '../../lib/tip';
  import CurveIcon from '../CurveIcon.svelte';

  let { brokers, base, keep }: { brokers: GroupBroker[]; base: string; keep: (path: string, extra?: Record<string, string | undefined>) => string } = $props();

  const most = $derived(Math.max(1, ...brokers.map((b) => b.partitions)));
</script>

{#if brokers.length}
  <section class="brk" data-testid="group-brokers">
    <p class="said" data-testid="group-brokers-phrase"><CurveIcon name="rack" size={14} testid="group-brokers-icon" /> {brokersPhrase(brokers)}</p>
    {#if brokers.length > 1}
      <div class="bars">
        {#each brokers as b (b.id)}
          <div class="row" data-testid="group-brokers-row" data-broker={b.id}>
            <span class="who"
              ><a href={brokerHref(keep, base, b.id)} data-testid="group-brokers-link">{t('group.roles.broker', { id: b.id })}</a>{#if b.rack}<small>{b.rack}</small>{/if}</span
            >
            <span class="tr"><i style:width={`${(b.partitions / most) * 100}%`}></i></span>
            <span class="v"
              >{tn('unit.partitions', b.partitions)}{#if b.lag !== undefined}&nbsp;·&nbsp;<span data-testid="group-brokers-lag" use:tip={tn('flow.lag', b.lag)}>{num(b.lag)}</span>{/if}
              <a href={topologyHref(keep, base, { side: 'brokers', pick: String(b.id) })} aria-label={t('group.roles.topologyLink')} data-testid="group-brokers-topology">↗</a></span
            >
          </div>
        {/each}
      </div>
    {/if}
  </section>
{/if}

<style>
  .brk {
    margin: var(--s1) 0;
  }
  .said {
    margin: 0;
    display: flex;
    gap: var(--s1);
    align-items: center;
    font-size: var(--t1);
  }
  .bars {
    display: grid;
    gap: var(--s1);
    margin-top: var(--s1);
    max-width: 46rem;
  }
  .row {
    display: grid;
    grid-template-columns: minmax(7rem, 10rem) 1fr 11rem;
    gap: var(--s2);
    align-items: center;
    font-size: var(--t1);
  }
  .who {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .who small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .tr {
    height: 12px;
    border-radius: var(--r1);
    background: var(--well);
    position: relative;
  }
  .tr i {
    position: absolute;
    left: 0;
    top: 0;
    bottom: 0;
    border-radius: var(--r1);
    background: var(--series-4);
  }
  .v {
    font-variant-numeric: tabular-nums;
    font-size: var(--t1);
  }
</style>
