<script lang="ts">
  // The line of the page of a group that is a Kafka Streams application: a link to its topology,
  // how sure Koncierge is, and what the topology holds in a few words. The page of the group
  // draws it only for a group that its answer says is one (streams_app): no other group is asked about.
  import { untrack } from 'svelte';
  import { api, type StreamApp } from '../lib/api';
  import { t, tn } from '../lib/i18n';
  import { enc } from '../lib/router.svelte';
  import { structureUnknown } from '../lib/streams';
  import CurveIcon from './CurveIcon.svelte';

  let {
    cluster,
    base,
    name,
    at,
    keep,
    row = false,
  }: {
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    row?: boolean;
  } = $props();

  let app = $state.raw<StreamApp | null>(null);

  // Read once for the group and the date: the page of the group does not follow it.
  $effect(() => {
    const [c, n, d] = [cluster, name, at];
    const ctrl = new AbortController();
    untrack(() => (app = null));
    api
      .streamApp(c, n, d, ctrl.signal)
      .then((a) => (app = a))
      .catch(() => {});
    return () => ctrl.abort();
  });
  const facts = $derived(
    app && !structureUnknown({ subtopologies: app.subtopologies.length, stores: app.stores.length })
      ? `${tn('streams.mention.sub', app.subtopologies.length)}, ${tn('streams.draw.stores', app.stores.length)}`
      : '',
  );
</script>

{#if app}
  <p class="mention small" class:row data-testid="stream-mention">
    <span class="muted">{t('streams.mention')}</span>
    <a href={keep(`${base}/streams/${enc(name)}`)} data-testid="stream-mention-link"><CurveIcon name="streams" size={14} testid="stream-mention-icon" /> <b>{t('streams.mention.link')}</b></a>
    <span class="badge" class:ok={app.confidence === 'certain'} data-testid="stream-mention-confidence" data-confidence={app.confidence}>{t(`streams.conf.${app.confidence}`).toLowerCase()}</span>
    {#if facts}<span class="muted">{facts}</span>{/if}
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
  .badge.ok {
    border-color: var(--ok);
    color: var(--ok-ink);
  }
  .row a::after {
    content: ' ↗';
  }
</style>
