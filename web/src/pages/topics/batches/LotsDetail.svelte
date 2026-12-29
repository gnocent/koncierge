<script lang="ts">
  // Topics, axis Lots, the topic chosen in the right column: what a lot holds, what a full one would, how many a second, the wait, then the ways
  // to its other screens (the same as on the other axes).
  import Around from '../../../components/frame/Around.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import type { BatchTopic } from '../../../lib/api/writes';
  import { bytes, written } from '../../../lib/format';
  import { DASH } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { aimed, attente, waitKeys } from './batches';

  let { topic, cluster, keep, at }: { topic: BatchTopic; cluster: string; at: number | undefined; keep: (path: string, extra?: Record<string, string | undefined>) => string } = $props();

  const dec = (v: number) => written(v, v % 1 ? 1 : 0);
  const lot = $derived(topic.messages_per_lot === undefined ? DASH : tn('tboard.lots.row.lot', topic.messages_per_lot, { m: dec(topic.messages_per_lot), b: bytes(topic.bytes_per_lot) }));
  const full = $derived.by(() => { const a = aimed(topic); return a ? tn('tboard.lots.row.lot', a.messages, { m: dec(a.messages), b: bytes(a.bytes) }) : DASH; });
  const rows = $derived([
    { label: t('tboard.lots.col.lot'), value: lot, testid: 'batches-row-lot' },
    { label: t('tboard.lots.row.full'), value: full, testid: 'batches-row-full' },
    { label: t('tboard.lots.col.rate'), value: t('tboard.lots.perSecond', { v: written(topic.lots, topic.lots < 10 ? 1 : 0) }), testid: 'batches-row-rate' },
    { label: t('tboard.lots.col.full'), value: topic.target_lots === undefined ? DASH : t('tboard.lots.perSecond', { v: written(topic.target_lots, topic.target_lots < 10 ? 1 : 0) }), testid: 'batches-row-target' },
    { label: t('tboard.lots.row.wait'), value: topic.wait_ms === undefined ? DASH : t(waitKeys(topic).cell, { s: written(attente(topic.wait_ms), topic.wait_ms < 1000 ? 2 : 1) }), testid: 'batches-row-wait' },
  ]);
</script>

<ObjectDetail icon="messages" title={topic.topic} {rows} links={[]}>
  {#snippet around()}
    <Around {cluster} target={{ kind: 'topic', name: topic.topic }} {keep} {at} testids={{ selfTestid: 'topic-detail-sheet', messagesTestid: 'topic-detail-messages', flowTestid: 'topics-flow-physical' }} />
  {/snippet}
</ObjectDetail>
