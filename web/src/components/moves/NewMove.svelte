<script module lang="ts">
  export type Which = 'rebalance' | 'drain' | 'move' | 'replication' | 'leaders';
</script>

<script lang="ts">
  // « New reassignment »: the five gestures that open the form of the placement. Those that bear on a broker or a topic ask which one
  // first (the blocks of the brokers of the map, the search of a topic); the others open at once.
  import { api, type ClusterMap, type TopicDetail } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import PlacementAction from '../PlacementAction.svelte';
  import TopicAdder from '../TopicAdder.svelte';

  // `start`: the gesture chosen when the form opens; without it, nothing is chosen.
  let { cluster, onclose, start }: { cluster: string; onclose: () => void; start?: Which } = $props();

  // svelte-ignore state_referenced_locally
  let which = $state<Which | null>(start ?? null);
  let broker = $state<number | null>(null);
  let topic = $state.raw<TopicDetail | null>(null);
  let map = $state.raw<ClusterMap | null>(null);
  let adding = $state(false);
  let q = $state('');
  let failed = $state(false);

  const choices = $derived<Choice<Which>[]>(
    (['rebalance', 'drain', 'move', 'replication', 'leaders'] as const).map((value) => ({ value, text: t(`move.new.${value}` as 'move.new.rebalance') })),
  );

  $effect(() => {
    if (which !== 'drain' || map) return;
    const ctrl = new AbortController();
    api.map(cluster, undefined, ctrl.signal).then((m) => (map = m), () => {});
    return () => ctrl.abort();
  });
  const brokers = $derived<Choice<number>[]>(
    (map?.racks ?? []).flatMap((r) => r.machines.flatMap((m) => m.brokers)).filter((b) => !b.lost).sort((a, b) => a.id - b.id)
      .map((b) => ({ value: b.id, text: String(b.id), tag: t('move.new.brokerHolds', { n: b.replicas }) })),
  );

  function choose(w: Which) {
    which = w;
    broker = null;
    topic = null;
    failed = false;
  }
  async function takeTopic(name: string) {
    failed = false;
    try {
      topic = await api.topic(cluster, name);
    } catch {
      failed = true;
    }
  }
  const needsTopic = $derived(which === 'move' || which === 'replication');
</script>

<div class="new" data-testid="move-new">
  <Blocks label={t('move.new.title')} choices={choices} value={which} onchange={choose} said={which ? t(`move.new.help.${which}` as 'move.new.help.rebalance') : ''} name="new-move" />

  {#if which === 'drain' && broker === null}
    <h4 class="step">{t('move.new.pickBroker')}</h4>
    {#if map}
      <Blocks label={t('move.new.pickBroker')} choices={brokers} value={broker} onchange={(v) => (broker = v)} name="new-broker" bare />
    {:else}
      <p class="muted loading">{t('common.loading')}</p>
    {/if}
  {:else if needsTopic && !topic}
    <h4 class="step">{t('move.new.pickTopic')}</h4>
    <TopicAdder {cluster} taken={[]} onadd={takeTopic} bind:open={adding} bind:q />
    {#if failed}<p class="muted small" role="alert" data-testid="new-topic-failed">{t('move.new.topicFailed')}</p>{/if}
  {/if}

  {#if which === 'rebalance'}
    {#key which}<PlacementAction {cluster} kind="rebalance" {onclose} />{/key}
  {:else if which === 'leaders'}
    {#key which}<PlacementAction {cluster} kind="leaders" {onclose} />{/key}
  {:else if which === 'drain' && broker !== null}
    {#key broker}<PlacementAction {cluster} kind="drain" {broker} {onclose} />{/key}
  {:else if which === 'move' && topic}
    {#key topic.summary.name}<PlacementAction {cluster} kind="move" topic={topic.summary.name} partitions={(topic.partitions ?? []).map((p) => ({ id: p.id, replicas: p.replicas }))} {onclose} />{/key}
  {:else if which === 'replication' && topic}
    {#key topic.summary.name}<PlacementAction {cluster} kind="replication" topic={topic.summary.name} replication={topic.summary.replication} minIsr={topic.summary.min_isr} {onclose} />{/key}
  {/if}
</div>

<style>
  .new {
    display: grid;
    gap: var(--s2);
    margin-bottom: var(--s2);
  }
</style>
