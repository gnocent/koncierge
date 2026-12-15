<script lang="ts">
  // The line of identity of a topic (name of the shape, partitions, factor, retention, last message, readers, team), with the tools of the
  // page on its right. Shown above the Activité band and at the head of the Description: the same line in both panes. Wording only: the
  // figures come from the model (`Identity` of `topicFilBand`) and from the summary of the topic.
  import type { Snippet } from 'svelte';
  import type { TopicDetail } from '../../lib/api';
  import { duration, num } from '../../lib/format';
  import type { Niveau } from '../../lib/frame.svelte';
  import { t } from '../../lib/i18n';
  import { lastWriteFull } from '../../lib/lastWrite';
  import { headline } from '../../lib/retentionEffective';
  import { enc } from '../../lib/router.svelte';
  import type { Identity, Tone } from '../../lib/topicFilBand';

  let {
    tools,
    id,
    topic,
    base,
    name,
    keep,
    at,
    mute = false,
  }: {
    /** The tools of the page, on the right of the line of identity. */
    tools?: Snippet;
    id: Identity;
    topic: TopicDetail;
    base: string;
    name: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    at: number | undefined;
    /** Set when the source is silent: every mark says « sans état ». */
    mute?: boolean;
  } = $props();

  const s = $derived(topic.summary);
  const live = $derived(at === undefined);
  const goHref = (pane: string) => keep(`${base}/t/${enc(name)}`, { tab: pane });
  const level = (tone: Tone | undefined): Niveau | undefined => (mute ? 'mute' : tone ? tone : undefined);
  const trouble = $derived(
    [
      s.under_replicated > 0 ? `${num(s.under_replicated)} ${t('panel.underReplicated')}` : '',
      s.under_min_isr > 0 ? `${num(s.under_min_isr)} ${t('panel.underMin')}` : '',
      s.offline > 0 ? `${num(s.offline)} ${t('panel.offline')}` : '',
    ].filter(Boolean),
  );
  const lvPartitions = $derived<Tone>(s.under_min_isr > 0 || s.offline > 0 ? 'bad' : s.under_replicated > 0 ? 'warn' : 'ok');
  const partitionsText = $derived(
    `${id.partitions === 1 ? t('topic.fil.id.partOne') : t('topic.fil.id.partMany', { n: num(id.partitions) })} · ${t('donnees.topic.sum.factor', { r: num(id.replication), m: num(id.minIsr) })}${trouble.length ? ` · ${trouble.join(' · ')}` : ''}`,
  );
  const headRetention = $derived(live && (topic.retention || s.policy) ? headline(topic.retention, s.policy) : null);
  const retentionText = $derived(headRetention ? headRetention.value : id.retentionMs !== null ? duration(id.retentionMs) : null);
  const lastText = $derived(live ? lastWriteFull(s, topic.offsets_at ?? topic.at ?? Date.now()) : null);
  const readersText = $derived(id.readers === 0 ? t('topic.fil.id.readerNone') : id.readers === 1 ? t('topic.fil.id.readerOne') : t('topic.fil.id.readerMany', { n: num(id.readers) }));
  const fullLine = $derived(
    [
      partitionsText,
      retentionText ? t('topic.fil.id.retention', { v: retentionText }) : '',
      lastText ? t('topic.fil.id.last', { v: lastText }) : '',
      readersText,
      id.team ? t('topic.fil.id.team', { team: id.team }) : '',
    ]
      .filter(Boolean)
      .join(' · '),
  );
  const n = $derived(level(lvPartitions));
</script>

<div class="idrow">
<div class="identity" data-testid="topic-identity" title={fullLine}>
  <span class="fig" class:warn={s.under_replicated > 0} class:bad={s.under_min_isr > 0 || s.offline > 0} data-testid="topic-partitions-figure">
    {partitionsText}
    <span class="mark {n ?? ''}" data-testid="topic-mark-partitions" data-niveau={n} title={n ? t(`frame.state.${n}`) : undefined} role={n ? 'img' : undefined} aria-label={n ? t(`frame.state.${n}`) : undefined}>{#if n}<svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
      {#if n === 'ok'}
        <circle cx="6" cy="6" r="5" fill="currentColor" />
      {:else if n === 'warn'}
        <path d="M6 1 L11 11 H1 Z" fill="currentColor" />
      {:else if n === 'bad'}
        <rect x="1" y="1" width="10" height="10" fill="currentColor" />
      {:else}
        <circle cx="6" cy="6" r="4.5" fill="none" stroke="currentColor" stroke-width="1.5" />
      {/if}
    </svg>{/if}</span>
    <a class="go" href={goHref('partitions')} aria-label={t('topic.tab.partitions')} title={t('topic.tab.partitions')} data-testid="topic-go-partitions">↗</a>
  </span>
  {#if live}
    <span class="facts" data-testid="topic-facts">
      {#if headRetention}<span class="fact" class:bad={headRetention.bad} title={headRetention.label} data-testid="topic-retention">{t('topic.fil.id.retention', { v: headRetention.value })}</span>{/if}
      <span class="fact" data-testid="topic-last-message">{t('topic.fil.id.last', { v: lastText ?? '' })}</span>
    </span>
  {:else if retentionText}
    <span class="fact">{t('topic.fil.id.retention', { v: retentionText })}</span>
  {/if}
  <span class="fact">{readersText}</span>
  {#if id.team}<span class="fact">{t('topic.fil.id.team', { team: id.team })}</span>{/if}
</div>
{@render tools?.()}
</div>

<style>
  /* The tools wrap under the line when the room is short (narrow screen, long team name). */
  .idrow {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s3);
    margin-bottom: var(--s2);
    min-width: 0;
  }
  .identity {
    flex: 1 1 20rem;
    display: flex;
    align-items: baseline;
    gap: var(--s1) var(--s2);
    font-size: var(--t2);
    color: var(--muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .identity .fig {
    color: var(--text);
    font-weight: 600;
  }
  .identity .fig.warn {
    color: var(--warn-ink);
  }
  .identity .fig.bad {
    color: var(--bad-ink);
  }
  .facts {
    display: contents;
  }
  .fact::before {
    content: '·';
    margin-right: var(--s2);
  }
  .fact.bad {
    color: var(--bad-ink);
  }
  .go {
    text-decoration: none;
    font-size: var(--t2);
  }
  .mark {
    display: inline-flex;
    order: -1;
  }
  .mark.ok {
    color: var(--ok);
  }
  .mark.warn {
    color: var(--warn);
  }
  .mark.bad {
    color: var(--bad);
  }
  .mark.mute {
    color: var(--muted);
  }
</style>
