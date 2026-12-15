<script lang="ts">
  // The Description of a topic: what the topic is (who writes it, who reads it, its connectors, its catalogue card).
  import ConnectorMentions from '../../components/ConnectorMentions.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import FlowPanel from '../../components/FlowPanel.svelte';
  import Rate from '../../components/Rate.svelte';
  import Identity from './Identity.svelte';
  import DescSettings from './DescSettings.svelte';
  import DescPlacement from './DescPlacement.svelte';
  import TeamBadge from '../../components/TeamBadge.svelte';
  import TopicCatalog from '../../components/TopicCatalog.svelte';
  import TopicFlow from '../../components/topics/TopicFlow.svelte';
  import type { Identity as IdentityLine } from '../../lib/topicFilBand';
  import { api, type ClusterMap, type ConfigAnswer, type Flow, type FlowNode, type TopicDetail, type TopicSchema } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { groupsOf, nodeFacts, type RateWindow } from '../../lib/flow';
  import { rate } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { enc } from '../../lib/router.svelte';
  import { panelOf, topicFlowColumns } from '../../lib/topics/flow';

  let {
    topic,
    cluster,
    base,
    name,
    at,
    win,
    editable,
    keep,
    readOver,
    readers,
    identity,
    flow,
    map,
    load,
    onsaved,
  }: {
    topic: TopicDetail;
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    /** The period chosen in the band, null when none. */
    win: string | null;
    editable: boolean;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    readOver: RateWindow;
    /** The line of identity of the topic, the same as above the Activité band. */
    identity: IdentityLine;
    readers: FlowNode[];
    /** The flow of the topic (`api.flow` with `topic`), null while unknown or when it failed. */
    flow: Flow | null;
    /** The map of the cluster, null while unknown. */
    map: ClusterMap | null;
    /** Reads the configuration of the topic. */
    load: (signal: AbortSignal) => Promise<ConfigAnswer>;
    onsaved: (e: { description: string; tags: string[] }) => void;
  } = $props();

  const s = $derived(topic.summary);
  // The subjects of the key and of the value, read once per topic and only when the cluster has a registry.
  const withSchemas = $derived(!!clusters.byId(cluster)?.schema_registry);
  let schemas = $state.raw<TopicSchema[] | null>(null);
  let schemasError = $state<string | null>(null);
  $effect(() => {
    const [c, n, on] = [cluster, name, withSchemas];
    schemas = null;
    schemasError = null;
    if (!on) return;
    const ctrl = new AbortController();
    api
      .topicSchemas(c, n, ctrl.signal)
      .then((r) => {
        if (!ctrl.signal.aborted) schemas = r.items;
      })
      .catch((e: unknown) => {
        if (!ctrl.signal.aborted) schemasError = e instanceof Error ? e.message : String(e);
      });
    return () => ctrl.abort();
  });
  const subjectOf = (role: 'key' | 'value') => schemas?.find((x) => x.role === role)?.subject;
  const cols = $derived(topicFlowColumns(flow));
  let picked = $state<string | null>(null);
  const chosen = $derived(cols && picked ? ([...cols.producers, ...cols.middle, ...cols.groups].find((n) => n.id === picked) ?? null) : null);
  const panel = $derived(
    chosen && cols ? panelOf(chosen, cols, { href: (path, extra) => keep(`${base}${path}`, extra), t: (k, v) => t(k as never, v), rate, lag: (n) => tn('flow.lag', n) }) : null,
  );
</script>

<div class="description" data-testid="topic-description">
  <Identity id={identity} {topic} {base} {name} {keep} {at} />
  <section class="panel zone" aria-label={t('donnees.flow.label')} data-testid="topic-flow-block">
    <header><h2>{t('donnees.flow.label')}</h2>{#if win}<span class="muted" data-testid="topic-flow-instant">{t('donnees.flow.instant')}</span>{/if}</header>
    {#if cols}
      <div class="slot" class:open={!!panel}>
        <TopicFlow {cols} {base} bind:picked />
        {#if panel && flow}
          <FlowPanel
            node={panel.node}
            title={panel.title}
            live={flow.live}
            at={flow.at}
            zoom={panel.zoom}
            exits={panel.exits}
            curves={panel.curves}
            left={0}
            top={8}
            onclose={() => (picked = null)}
          />
        {/if}
      </div>
    {/if}
    <aside class="readers" aria-label={t('topic.readers')} data-testid="topic-readers">
      <h3>{t('topic.readers')}</h3>
      {#each readers as g (g.id)}
        {@const facts = nodeFacts(g, 'group')}
        <a class="reader {g.state ?? 'none'}" href={keep(`${base}/g/${enc(g.name)}`)} data-testid={`topic-reader-${g.name}`} data-state={g.state ?? 'none'}>
          <i class="dot"></i>
          <span class="who">
            <span class="name">{g.name}</span>
            <span class="facts"><Rate gesture="read" n={g.rate} groups={groupsOf(g, 'group')} over={readOver} />{facts ? ` · ${facts}` : ''}</span>
          </span>
        </a>
      {:else}
        {#each topic.groups ?? [] as g (g)}
          <a class="reader none" href={keep(`${base}/g/${enc(g)}`)}><i class="dot"></i><span class="who"><span class="name">{g}</span></span></a>
        {:else}
          <p class="muted nobody">{t('topic.noReader')}</p>
        {/each}
      {/each}
    </aside>
  </section>

  <DescPlacement {map} partitions={topic.partitions} {base} {keep} />
  <DescSettings {topic} {name} {base} {at} {keep} {load} />

  <div class="duo">
    <section class="panel zone" aria-label={t('desc.team.title')} data-testid="topic-desc-team" data-team={s.team ?? ''}>
      <header><h2>{t('desc.team.title')}</h2></header>
      {#if s.team}
        <TeamBadge team={s.team} href={keep(`${base}/org`, { tab: 'topics', team: s.team })} testid="topic-desc-team-link" go />
      {:else}
        <p class="muted none">{t('desc.team.none')}</p>
      {/if}
    </section>
    {#if withSchemas}
      <section class="panel zone" aria-label={t('desc.schema.title')} data-testid="topic-desc-schema" data-state={schemasError !== null ? 'error' : schemas === null ? 'loading' : 'ready'}>
        <header>
          <h2>{t('desc.schema.title')}</h2>
          {#if at !== undefined}<span class="muted" data-testid="topic-desc-schema-live">{t('desc.schema.live')}</span>{/if}
          <a class="go" href={keep(`${base}/t/${enc(name)}`, { tab: 'config', view: 'schemas' })} data-testid="topic-desc-schema-go">{t('topic.tab.schemas')} ↗</a>
        </header>
        {#if schemasError !== null}
          <p class="muted none" data-testid="topic-desc-schema-error">{t('common.error', { msg: schemasError })}</p>
        {:else if schemas === null}
          <p class="muted none">{t('common.loading')}</p>
        {:else}
          {#each ['key', 'value'] as const as role (role)}
            <p class="subj"><span class="muted">{t(`topic.schemas.${role}`)}</span> <b>{subjectOf(role) ?? t('desc.schema.none')}</b></p>
          {/each}
        {/if}
      </section>
    {/if}
  </div>

  {#if s.declared_by}
    <p class="declared small" data-testid="topic-declared-by" data-connect={s.declared_by}>
      <a href={keep(`${base}/connect`, { connect: s.declared_by })} data-testid="topic-declared-by-link"><CurveIcon name="plug" size={14} /> {t('connect.declared.topic', { connect: s.declared_by })} ↗</a>
    </p>
  {/if}
  <ConnectorMentions {cluster} {base} topic={name} />

  {#if (editable && at === undefined) || s.description || s.tags?.length}
    <TopicCatalog
      {cluster}
      topic={name}
      description={s.description ?? ''}
      tags={s.tags ?? []}
      editable={editable && at === undefined}
      tagHref={(tag) => keep(`${base}/org`, { tab: 'topics', tag })}
      {onsaved}
    />
  {/if}
</div>

<style>
  .description {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s3);
    align-items: start;
  }
  .duo {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(16rem, 1fr));
    gap: var(--s3);
    align-items: start;
  }
  .go {
    font-size: var(--t1);
  }
  .subj,
  .none {
    margin: 0 0 var(--s1);
  }
  .zone {
    padding: var(--s2) var(--s3) var(--s3);
    min-width: 0;
  }
  .zone header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0 auto 0 0;
    font-size: var(--t3);
  }
  .slot {
    position: relative;
  }
  .slot.open {
    min-height: 24rem;
  }
  .readers {
    margin-top: var(--s3);
  }
  h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  .reader {
    display: flex;
    align-items: flex-start;
    gap: var(--s2);
    padding: var(--s1) var(--s1);
    border-radius: var(--r1);
    color: var(--text);
  }
  .reader:hover {
    background: var(--layer);
    text-decoration: none;
  }
  .dot {
    flex: none;
    width: 0.62rem;
    height: 0.62rem;
    margin-top: var(--s1);
    border-radius: 50%;
    background: var(--role-follower);
  }
  .ok .dot {
    background: var(--ok);
  }
  .warn .dot {
    background: var(--warn);
  }
  .bad .dot {
    background: var(--bad);
  }
  .who {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .name {
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .facts {
    font-size: var(--t1);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .bad .facts {
    color: var(--bad-ink);
  }
  .warn .facts {
    color: var(--warn-ink);
  }
  .nobody {
    margin: 0;
  }
</style>
