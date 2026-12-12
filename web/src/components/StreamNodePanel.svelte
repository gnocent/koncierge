<script lang="ts">
  // The detail of a node of the topology of a Streams application, in the column on the right: what it is (topic read, repartition topic,
  // store, topic written), its sub-topology, whether it is deduced or certain, then the ways out to the tabs where the same object is seen
  // (the pictogram of the tab, and ↗).
  import type { StreamApp } from '../lib/api';
  import { num } from '../lib/format';
  import { t, type Key } from '../lib/i18n';
  import { enc } from '../lib/router.svelte';
  import ObjectMenu, { type Entree } from './frame/ObjectMenu.svelte';

  /** The kind of a node of the drawing and its key in the address (`node=<kind>:<key>`). */
  export type StreamNodeKind = 'src' | 'rep' | 'store' | 'out';

  let {
    app,
    kind,
    id,
    base,
    keep,
    onclose,
  }: {
    app: StreamApp;
    kind: StreamNodeKind;
    /** The topic of a topic node, the name of a store. */
    id: string;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    onclose: () => void;
  } = $props();

  // What the reading holds of the node: its topic, its sub-topology, its partitions and lag when it has them, and how sure it is.
  const facts = $derived.by(() => {
    if (kind === 'store') {
      const s = app.stores.find((x) => x.name === id);
      if (!s) return null;
      return { topic: s.changelog, sub: s.subtopology as number | undefined, partitions: s.partitions as number | undefined, lag: undefined as number | undefined, certain: !s.approx as boolean | undefined };
    }
    if (kind === 'rep') {
      const r = app.repartitions.find((x) => x.topic === id);
      if (!r) return null;
      return { topic: r.topic, sub: undefined, partitions: r.partitions as number | undefined, lag: r.lag as number | undefined, certain: r.certain as boolean | undefined };
    }
    if (kind === 'src') {
      const s = app.sources.find((x) => x.topic === id);
      if (!s) return null;
      return { topic: s.topic, sub: undefined, partitions: s.partitions as number | undefined, lag: s.lag as number | undefined, certain: undefined };
    }
    return app.written.includes(id) ? { topic: id, sub: undefined, partitions: undefined, lag: undefined, certain: undefined } : null;
  });
  const rep = $derived(kind === 'rep' ? app.repartitions.find((x) => x.topic === id) : undefined);
  const topicHref = $derived(keep(`${base}/t/${enc(facts?.topic ?? id)}`));
  const messagesHref = $derived(keep(`${base}/t/${enc(facts?.topic ?? id)}`, { tab: 'messages' }));
  const groupHref = $derived(keep(`${base}/g/${enc(app.name)}`));
  // The three ways out leave the screen: all go under « Open ».
  const ouvrir = $derived<Entree[]>([
    { key: 'topic', picto: 'cylinder', label: t('streams.node.topic'), href: topicHref, testid: 'stream-node-topic-link', pictoTestid: 'stream-node-topic-icon' },
    { key: 'messages', picto: 'messages', label: t('streams.node.messages'), href: messagesHref, testid: 'stream-node-messages', pictoTestid: 'stream-node-messages-icon' },
    { key: 'group', picto: 'people', label: t('streams.node.group'), href: groupHref, testid: 'stream-node-group', pictoTestid: 'stream-node-group-icon' },
  ]);
</script>

{#if facts}
  <div class="np" role="dialog" aria-label={id} data-testid="stream-node-panel" data-kind={kind} data-node={id}>
    <div class="head">
      <b class="title" data-testid="stream-node-title">{id}</b>
      <span class="spacer"></span>
      <button class="x" type="button" aria-label={t('streams.node.close')} onclick={onclose} data-testid="stream-node-close">×</button>
    </div>
    <p class="kind muted" data-testid="stream-node-kind">{t(`streams.node.kind.${kind}` as Key)}</p>
    <dl class="rows">
      {#if kind === 'store'}
        <dt>{t('streams.node.changelog')}</dt>
        <dd class="mono" data-testid="stream-node-topic">{facts.topic}</dd>
      {/if}
      {#if facts.sub !== undefined}
        <dt>{t('streams.node.sub')}</dt>
        <dd data-testid="stream-node-sub">{t('streams.draw.sub', { n: facts.sub })}</dd>
      {/if}
      {#if rep}
        <dt>{t('streams.node.sub')}</dt>
        <dd data-testid="stream-node-sub">{t('streams.node.between', { a: rep.from, b: rep.to })}</dd>
      {/if}
      {#if facts.partitions}
        <dt>{t('streams.node.partitions')}</dt>
        <dd data-testid="stream-node-partitions">{num(facts.partitions)}</dd>
      {/if}
      {#if facts.lag !== undefined && app.lag_known}
        <dt>{t('streams.node.lag')}</dt>
        <dd data-testid="stream-node-lag">{t('streams.draw.lag', { n: num(facts.lag) })}</dd>
      {/if}
      {#if facts.certain !== undefined}
        <dt>{t('streams.node.sure')}</dt>
        <dd data-testid="stream-node-sure" data-certain={facts.certain}>{t(facts.certain ? 'streams.node.certain' : 'streams.node.deduced')}</dd>
      {/if}
    </dl>
    <div class="exits"><ObjectMenu {ouvrir} cle={`${kind}:${id}`} titre={id} testid="stream-node-menu" /></div>
  </div>
{/if}

<style>
  .np {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .head {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .title {
    overflow-wrap: anywhere;
  }
  .spacer {
    flex: 1;
  }
  .x {
    border: 0;
    background: none;
    color: var(--muted);
    font-size: var(--t4);
    cursor: pointer;
  }
  .kind {
    margin: 0;
    font-size: var(--t1);
  }
  .rows {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t2);
  }
  .rows dt {
    color: var(--muted);
  }
  .rows dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .exits {
    display: flex;
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
  }
</style>
