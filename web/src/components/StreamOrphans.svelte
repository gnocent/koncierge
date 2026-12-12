<script lang="ts">
  // The orphan internal topics (step 39, figures 5b and 5c), below the applications: internal topics with nothing written for 7 days or more and no
  // application known to use them, on a shelf of boxes as tall as their size. Koncierge deletes nothing here: each topic opens, its deletion keeps its
  // preview and its approval. What cannot be judged is said, never shown as "none". Nothing is asked of the cluster: the list already holds all of it.
  import type { StreamOrphans } from '../lib/api';
  import { bytes, shortDate } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import CurveIcon from './CurveIcon.svelte';

  let { orphans, base, keep }: { orphans: StreamOrphans | null | undefined; base: string; keep: (path: string, extra?: Record<string, string | undefined>) => string } = $props();

  const items = $derived(orphans?.items ?? []);
  const parts = $derived(items.reduce((n, o) => n + (o.partitions ?? 0), 0));
  const sized = $derived(items.every((o) => o.bytes !== null));
  const total = $derived(items.reduce((n, o) => n + (o.bytes ?? 0), 0));
  const most = $derived(Math.max(0, ...items.map((o) => o.bytes ?? 0)));
  /** The box is 60 px high at least, 150 at most, in proportion to the largest. */
  const height = (b: number | null) => (b === null || most <= 0 ? 60 : 60 + Math.round((b / most) * 90));
  const why = (o: StreamOrphans['items'][number]) =>
    !o.abandoned ? t('streams.orphans.nogroup') : o.last_write > 0 ? t('streams.orphans.since', { d: shortDate(o.last_write) }) : t('streams.orphans.old');
  const line = (o: StreamOrphans['items'][number]) => (o.partitions === null ? why(o) : `${why(o)} · ${tn('unit.partitions', o.partitions)}`);
  const topicHref = (topic: string) => keep(`${base}/t/${encodeURIComponent(topic)}`);
</script>

{#if !orphans}
  <span hidden data-slot="orphans"></span>
{:else if !orphans.judged}
  <p class="muted note" data-testid="streams-orphans-unjudged" data-reason={orphans.reason}>
    {orphans.reason === 'short_history' ? t('streams.orphans.short', { n: orphans.history_days }) : t('streams.orphans.partial')}
  </p>
{:else if items.length === 0}
  <p class="muted note" data-testid="streams-orphans-none">{t('streams.orphans.none')}</p>
{:else}
  <section class="panel orph" data-testid="streams-orphans">
    <p class="say">
      <b>{tn('streams.orphans.say', items.length)}</b> : {sized ? t('streams.orphans.sum', { p: tn('unit.partitions', parts), b: bytes(total) }) : t('streams.orphans.sum.unknown', { p: tn('unit.partitions', parts) })}
    </p>
    <div class="shelf">
      {#each items as o (o.topic)}
        <div class="bx" style="min-height:{height(o.bytes)}px" data-testid="streams-orphan" data-topic={o.topic} data-abandoned={o.abandoned}>
          <b class="mono" title={o.topic}>{o.topic}</b>
          <small>{line(o)}</small>
          <span>{o.bytes === null ? t('streams.orphans.size.unknown') : bytes(o.bytes)}</span>
          <a class="go" href={topicHref(o.topic)} data-testid="streams-orphan-topic"><CurveIcon name="cylinder" size={14} /> {t('streams.checks.topic')}</a>
        </div>
      {/each}
    </div>
    <p class="all"><a class="go" href={keep(`${base}/org`, { tab: 'topics', nature: 'streams' })} data-testid="streams-orphans-all"><CurveIcon name="cylinder" size={14} /> {t('streams.orphans.all')}</a></p>
    <p class="banner warn small" data-testid="streams-orphans-note">{t('streams.orphans.note')}</p>
  </section>
{/if}

<style>
  .note {
    margin: var(--s3) 0 0;
    font-size: var(--t1);
  }
  .orph {
    margin-top: var(--s3);
    padding: var(--s2) var(--s3);
  }
  .say {
    margin: 0 0 var(--s2);
  }
  .shelf {
    display: flex;
    gap: var(--s2);
    align-items: flex-end;
    flex-wrap: wrap;
    border-bottom: 4px solid var(--border-strong);
    padding: 0 var(--s1);
    /* At the foot of the list: a long shelf scrolls in its block, the page does not grow with it. */
    max-height: 22rem;
    overflow-y: auto;
  }
  .bx {
    display: grid;
    align-content: end;
    box-sizing: border-box;
    width: 20rem;
    max-width: 100%;
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    border: 1.5px solid var(--border-strong);
    border-bottom: 0;
    border-radius: var(--r1) var(--r1) 0 0;
    background: color-mix(in srgb, #f0bf63 22%, var(--panel));
  }
  .bx b {
    overflow-wrap: anywhere;
  }
  .bx small {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
  }
  .all {
    margin: var(--s2) 0 var(--s1);
  }
  .banner {
    margin: var(--s1) 0 0;
  }
</style>
