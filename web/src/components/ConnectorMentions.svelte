<script lang="ts">
  // The connectors of Kafka Connect that work on a topic, or whose consumer group
  // is this one: a line of links to their screen. Nothing is drawn when the cluster
  // declares no Connect or when no connector is concerned: the page of the topic or
  // of the group stays as it was.
  import { untrack } from 'svelte';
  import { api, type ConnectorItem } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { t, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { keep } from '../lib/links';
  import CurveIcon from './CurveIcon.svelte';

  // row: drawn as a line of the summary of a group, each link followed by the arrow of a shortcut.
  let { cluster, base, topic, group, row = false }: { cluster: string; base: string; topic?: string; group?: string; row?: boolean } = $props();

  const MAX = 20;
  const declared = $derived(!!clusters.byId(cluster)?.connect);
  const poll = new Poll();
  let items = $state.raw<ConnectorItem[]>([]);
  let total = $state(0);

  $effect(() => {
    const where = { cluster, topic, group, on: declared };
    untrack(() => {
      items = [];
      total = 0;
    });
    if (!where.on) return;
    untrack(() =>
      poll.start(async (signal) => {
        const l = await api.connect(where.cluster, { topic: where.topic, group: where.group, limit: MAX, offset: 0 }, signal);
        if (signal.aborted) return;
        items = l.items ?? [];
        total = l.total;
      }, true, 30_000),
    );
    return () => poll.stop();
  });
</script>

{#if declared && items.length}
  <p class="mention small" class:row data-testid="connector-mentions">
    <span class="muted">{t(group ? 'connect.mention.group' : 'connect.mention.topic')}</span>
    {#each items as it (it.connect + '/' + it.name)}
      <a class="mono" class:bad={it.health === 'FAILED'} href={keep(`${base}/connect`, { connect: it.connect, connector: it.name })} data-testid="connector-mention" data-connector={it.name} data-health={it.health}
        ><CurveIcon name="plug" size={14} testid="connector-mention-icon" /> {it.name}</a
      ><span class="muted type">{t(`connect.type.${it.type}` as Key)}</span>
    {/each}
    {#if total > items.length}<span class="muted">{t('connect.mention.more', { n: total - items.length })}</span>{/if}
  </p>
{/if}

<style>
  .mention {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s2);
    margin: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
  }
  .type {
    margin-left: calc(-1 * var(--s1));
    font-size: var(--t1);
  }
  a.bad {
    color: var(--bad-ink);
  }
  .row a::after {
    content: ' ↗';
  }
</style>
