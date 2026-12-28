<script lang="ts">
  // What Koncierge itself says of the topic, under the detail: the critical mark, the description and tags, the owning team.
  import CriticalMark from '../../../components/CriticalMark.svelte';
  import TopicCatalog from '../../../components/TopicCatalog.svelte';
  import type { TopicRow } from '../../../lib/api';
  import { t } from '../../../lib/i18n';
  import { lastWriteFull, lastWriteOdd } from '../../../lib/lastWrite';

  let { cluster, name, base, keep, at, now, summary: s, editable, patch, notes }: {
    cluster: string;
    name: string;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    at: number | undefined;
    /** The date of the reading: the last write is said from it. */
    now: number;
    summary: TopicRow;
    /** The person operates this cluster and the view is live. */
    editable: boolean;
    patch: (summary: Partial<TopicRow>) => void;
    /** How many notes are written of the topic; null while read, -1 when the reading failed. */
    notes: number | null;
  } = $props();

  const written = $derived(!!s.description || !!s.tags?.length);
  let writing = $state(false);
  $effect(() => {
    void name;
    writing = false;
  });
</script>

<div class="kept" data-testid="topic-about-kept">
  <!-- Live, and only what the drawing cannot say with an age: a write that is open, unknown or never was, the latest timestamp of the messages and whose clock it is. -->
  {#if at === undefined && lastWriteOdd(s)}<p class="muted" data-testid="topic-last-message">{t('topic.fil.id.last', { v: lastWriteFull(s, now) })}</p>{/if}
  {#if written || writing}
    <TopicCatalog {cluster} topic={name} description={s.description ?? ''} tags={s.tags ?? []} {editable} begun={writing} onclose={() => (writing = false)}
      tagHref={(tag) => keep(`${base}/org`, { tab: 'topics', tag })} onsaved={patch} />
  {:else if notes !== null || s.internal}
    <div class="said" data-testid="topic-catalog">
      <p class="muted" data-testid="catalog-empty">{t(notes === 0 ? 'tabout.card.nothing' : 'tabout.card.noDescription')}</p>
      {#if editable}<button type="button" class="act" data-testid="catalog-edit" onclick={() => (writing = true)}>{t(notes === 0 ? 'tabout.card.writeThem' : 'tabout.card.writeIt')}</button>{/if}
    </div>
  {/if}
  <div class="said">
    <p class="muted">{t(s.critical ? 'tabout.card.critical' : 'tabout.card.notCritical')}</p>
    <CriticalMark {cluster} kind="topic" {name} critical={s.critical === true} {editable} badge={false} link={t(s.critical ? 'tabout.card.unmark' : 'tabout.card.mark')} onchanged={(critical) => patch({ critical })} />
  </div>
</div>

<style>
  .kept {
    margin-top: var(--s3);
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .kept :global(.catalog) {
    margin: 0;
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
  }
  p {
    margin: var(--s1) 0 0;
  }
  /* What is not written, and the gesture that writes it, on one line. */
  .said {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--s1) var(--s2);
    margin-top: var(--s1);
  }
  .said p {
    margin: 0;
  }
</style>
