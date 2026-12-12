<script lang="ts">
  // The Redémarrages pane of a broker (lot P3a): « Prêt à redémarrer ? » first, then its runs and what a restart would touch.
  // The page gives the broker and the date; `asked` is the counter of the asks (the bar's actions), a new value gives the focus to the answer.
  import RestartReady from '../../components/versions/RestartReady.svelte';
  import LeadershipAway from '../../components/versions/LeadershipAway.svelte';
  import { closed, closedWhy } from '../../lib/actions';
  import { t } from '../../lib/i18n';
  import BrokerRuns from '../../components/BrokerRuns.svelte';
  import BrokerImpact from '../../components/BrokerImpact.svelte';

  let {
    id,
    cluster,
    at,
    asked,
    lost = false,
    silentSince,
    onaway,
    onundo,
    undone = 0,
  }: {
    id: number;
    cluster: string;
    at?: number;
    /** Counter of the asks: 0 is the arrival on the pane (no focus taken), each new value gives the focus to the answer. */
    asked: number;
    lost?: boolean;
    silentSince?: number;
    onaway: (brokers: number[] | null) => void;
    /** « Rendre » opened in the band: the page closes the form of its bar. `undone` closes « Rendre » when the page opens a gesture. */
    onundo?: () => void;
    undone?: number;
  } = $props();

  // The same two guards as Opérations (the reader and the closed cluster); the date is the third, said in a line.
  const canElect = $derived(closed(cluster, undefined) === null);
  const awayWhy = $derived(closedWhy(closed(cluster, undefined)));
</script>

<RestartReady {cluster} unit={{ broker: id }} past={at !== undefined} focus={asked} {onaway} />

<section class="steps" data-testid="broker-three-steps" aria-label={t('phys.broker.steps.title')}>
  <div class="row">
    <h3>{t('phys.broker.steps.title')}</h3>
    <ol>
      {#each [1, 2, 3] as n, i (n)}
        {@const k = (['away', 'restart', 'back'] as const)[i]}
        <li title={t(`phys.broker.steps.${k}How`)}>
          <span class="no" aria-hidden="true">{n}</span>
          <b>{t(`phys.broker.steps.${k}`)}</b>
          <span class="sr">{t(`phys.broker.steps.${k}How`)}</span>
        </li>
      {/each}
    </ol>
  </div>
  <p class="muted who" data-testid="broker-three-steps-who" title={t('phys.broker.steps.who')}>{t('phys.broker.steps.who')}</p>
</section>

{#if at === undefined}
  <LeadershipAway {cluster} operates={canElect} shut={awayWhy} broker={id} {onundo} reset={undone} />
{:else}
  <p data-testid="broker-away-past">{t('phys.broker.awayPast')}</p>
{/if}

<BrokerRuns {cluster} {id} {at} {lost} {silentSince} />

<BrokerImpact {cluster} {id} {at} />

<style>
  .steps {
    margin-bottom: var(--s3);
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s4);
  }
  h3 {
    margin: 0;
    font-size: var(--t3);
  }
  ol {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s3);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--surface);
    font-size: var(--t2);
  }
  .no {
    display: inline-grid;
    place-items: center;
    width: var(--s5);
    height: var(--s5);
    border-radius: 50%;
    background: var(--accent-soft);
    color: var(--accent);
    font-size: var(--t1);
    font-weight: 600;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .who {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
