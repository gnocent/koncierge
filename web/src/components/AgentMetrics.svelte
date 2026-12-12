<script lang="ts">
  // The metrics that the agent of a broker (jmx_exporter or Jolokia), or of a machine
  // (node_exporter), gives: the state of the agent first, with what is silent and what is
  // absent said plainly, then the curves, which follow the date of the view. A cluster that
  // declares no agent shows nothing here.
  import { untrack } from 'svelte';
  import { ApiError, api, type MetricsAnswer } from '../lib/api';
  import { dateTime, duration } from '../lib/format';
  import { t, type Key } from '../lib/i18n';
  import { ruleLines } from '../lib/clusterRules.svelte';
  import { brokerCurves, brokerHealthCurves, brokerKey, hostCurves, hostKey, type CurveDef } from '../lib/metrics';
  import type { Band } from '../lib/period';
  import { Poll } from '../lib/poll.svelte';
  import Curve from './Curve.svelte';
  import Info from './Info.svelte';
  import Saturation from './Saturation.svelte';

  let {
    cluster,
    broker,
    host,
    at,
    win,
    bands,
  }: {
    cluster: string;
    /** The broker whose metrics are shown... */
    broker?: number;
    /** ...or the machine, by its name on the map. */
    host?: string;
    at: number | undefined;
    win: string | null;
    /** The work of the period (operations, restarts seen, jobs), drawn on the curves of a broker. */
    bands?: Band[];
  } = $props();

  const poll = new Poll();
  let answer = $state.raw<MetricsAnswer | null>(null);
  /** The cluster declares no agent for this: the section does not exist. */
  let absent = $state(false);

  $effect(() => {
    const [c, b, h, d] = [cluster, broker, host, at];
    untrack(() => {
      answer = null;
      absent = false;
      poll.start(async (signal) => {
        try {
          const r = b !== undefined ? await api.brokerMetrics(c, b, d, signal) : await api.hostMetrics(c, h ?? '', d, signal);
          if (!signal.aborted) answer = r;
        } catch (e) {
          if (e instanceof ApiError && e.code === 'no_metrics') absent = true;
          else throw e;
        }
      }, d === undefined);
    });
    return () => poll.stop();
  });

  const agent = $derived(answer?.state);
  const isHost = $derived(host !== undefined);
  const defs = $derived<{ curves: CurveDef[]; cut: number }>(isHost ? hostCurves(answer?.items ?? []) : { curves: brokerCurves, cut: 0 });
  // The fold "Santé interne": the curves are drawn once it is open, not read before.
  let healthOpen = $state(false);
  const names = $derived((agent?.missing ?? answer?.lacking?.map((l) => l.metric) ?? []).filter(Boolean));
  const source = $derived(isHost ? 'node_exporter' : (answer?.source ?? ''));
  const since = $derived(agent?.since && answer ? duration(answer.at - agent.since) : '');
  const key = (d: CurveDef) => (d.kind === 'broker_metric' ? brokerKey(broker ?? 0, d.metric) : hostKey(host ?? '', d.metric, d.item ?? ''));
  const title = (d: CurveDef) => t(d.title, { item: d.item ?? '' });
  // The thresholds of the operators that are about a curve: of the broker (by its id) or of the machine, named
  // "<host>" or "<host>:<item>" as the rules name them. The brokers a machine runs are known live only.
  const lines = (d: CurveDef) =>
    ruleLines(cluster, {
      kind: d.kind,
      metric: d.metric,
      object: broker !== undefined ? String(broker) : d.item ? `${host}:${d.item}` : (host ?? ''),
      brokers: broker !== undefined ? [broker] : agent?.brokers,
    });
</script>

{#if poll.status === 'notfound' || absent}
  <!-- Nothing to say: the cluster reads no agent, or this object has none. -->
{:else if answer}
  <section class="panel zone" aria-label={isHost ? t('metrics.hostTitle') : t('metrics.title')} data-testid="agent-metrics" data-anchor="metrics">
    <header>
      <h2>{isHost ? t('metrics.hostTitle') : t('metrics.title')}</h2>
      {#if source}<span class="badge" data-testid="agent-source">{t(`metrics.source.${source}` as Key)}</span>{/if}
      {#if agent?.controller}<span class="badge">{t('metrics.controller')}</span>{/if}
      <Info text={isHost ? t('metrics.hostHelp') : t('metrics.help')} />
    </header>
    {#if isHost && agent?.brokers?.length}
      <p class="muted small" data-testid="agent-brokers">{t('metrics.hostBrokers', { ids: agent.brokers.join(', ') })}</p>
    {/if}
    {#if agent}
      {#if agent.ok}
        <p class="muted small" data-testid="agent-state" data-state="ok">{t('metrics.agent.ok', { address: agent.address, time: dateTime(agent.ok_at, true) })}</p>
      {:else if !agent.tried}
        <p class="muted small" data-testid="agent-state" data-state="waiting">{t('metrics.agent.waiting', { address: agent.address })}</p>
      {:else}
        <div class="banner warn" data-testid="agent-state" data-state="silent">
          <p>{t('metrics.agent.silent', { since, address: agent.address })}</p>
          {#if agent.denied}<p>{t('metrics.agent.denied')}</p>{/if}
          {#if agent.error}<p class="mono small" data-testid="agent-error">{t('metrics.agent.reason', { error: agent.error })}</p>{/if}
        </div>
      {/if}
      {#if names.length}
        <p class="missing" data-testid="agent-missing">
          {t('metrics.missing', { names: names.join(', ') })}
          <span class="muted small">{t('metrics.missingHelp')}</span>
        </p>
      {/if}
    {:else if !answer.live}
      <p class="muted small" data-testid="agent-past">{t('metrics.past')}</p>
    {/if}
    <div class="curves" data-testid="agent-curves">
      {#if isHost}<Saturation {cluster} scope="host" name={host ?? ''} {at} />{/if}
      {#each defs.curves as d (`${d.kind}|${d.metric}|${d.item ?? ''}`)}
        <Curve {cluster} kind={d.kind} key={key(d)} title={title(d)} name={`${d.metric}${d.item ? `@${d.item}` : ''}`} {at} {win} {bands} format={d.format} gesture={d.gesture} ceil={d.ceil} icon={d.icon} thresholds={d.thresholds} rules={lines(d)} />
      {/each}
    </div>
    {#if defs.cut}<p class="muted small">{t('metrics.more', { n: defs.cut })}</p>{/if}
    {#if !isHost}
      <details class="health" data-testid="agent-health" ontoggle={(e) => (healthOpen = e.currentTarget.open)}>
        <summary>{t('metrics.health', { n: brokerHealthCurves.length })}</summary>
        {#if healthOpen}
          <p class="muted small">{t('metrics.healthHelp')}</p>
          <div class="curves" data-testid="agent-health-curves">
            {#each brokerHealthCurves as d (d.metric)}
              <Curve {cluster} kind={d.kind} key={key(d)} title={title(d)} name={d.metric} {at} {win} {bands} format={d.format} ceil={d.ceil} icon={d.icon} rules={lines(d)} />
            {/each}
          </div>
        {/if}
      </details>
    {/if}
  </section>
{/if}

<style>
  .zone {
    margin-top: var(--s2);
    padding: var(--s2) var(--s3) var(--s2);
    min-width: 0;
  }
  .zone header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  p {
    margin: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
  }
  .missing {
    font-size: var(--t1);
  }
  .health {
    margin-top: var(--s2);
  }
  .health summary {
    cursor: pointer;
    font-weight: 600;
    font-size: var(--t2);
  }
  .banner p {
    margin: var(--s1) 0;
  }
  /* A curve is as wide as its comparison blocks need to stand on one line (about 33 rem, the root being 14 px): as many columns as fit, all of one width. */
  .curves {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(38rem, 1fr));
    gap: var(--s3);
    margin-top: var(--s2);
  }
  @media (max-width: 640px) {
    .curves {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
