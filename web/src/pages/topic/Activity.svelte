<script lang="ts">
  // The Activité pane of a topic: its indicators (read from what the page already holds), the switch of its views (Frise, Courbes,
  // Historique, Changements: one at a time, the table of the changes last) and the view chosen. The page gives the topic, the date, the
  // window, the marks and the partition, and keeps what is shared between panes (`partition`, `marks`, `before`).
  import Activity from '../../components/Activity.svelte';
  import TimeStrip from '../../components/TimeStrip.svelte';
  import PartitionChrono from '../../components/PartitionChrono.svelte';
  import Indicators, { type Indicateur } from '../../components/frame/Indicators.svelte';
  import ViewSwitch, { type ViewItem } from '../../components/frame/ViewSwitch.svelte';
  import type { TopicDetail, TopicTimeline } from '../../lib/api';
  import { rateWords } from '../../lib/flow';
  import { bytes, num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { enc } from '../../lib/router.svelte';
  import Curves from './Curves.svelte';
  import type { MarksRead } from '../../lib/marksRead.svelte';
  import type { parseMarksScope } from '../../lib/marks';

  export type Mode = 'feed' | 'curves' | 'history' | 'changes';

  let {
    cluster,
    base,
    name,
    at,
    win,
    keep,
    topic,
    mode,
    partition,
    before,
    marksScope,
    markRead,
    produced,
    timeline,
    choose,
    onmode,
  }: {
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    win: string | null;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    topic: TopicDetail;
    mode: Mode;
    partition: number | undefined;
    before: number | undefined;
    marksScope: ReturnType<typeof parseMarksScope>;
    markRead: MarksRead;
    /** The rate produced (msg/s), as the page read it. */
    produced: number | undefined;
    timeline: TopicTimeline | null;
    choose: (id: number | null) => void;
    onmode: (m: Mode) => void;
  } = $props();

  // The partitions of the timeline added up by column: messages per point (a value under zero is a partition not read there).
  const points = $derived.by<number[]>(() => {
    const items = timeline?.items ?? [];
    const n = Math.max(0, ...items.map((i) => i.produced.length));
    return Array.from({ length: n }, (_, k) => items.map((i) => i.produced[k]).filter((v): v is number => v !== undefined && v >= 0).reduce((a, b) => a + b, 0));
  });
  const messages = $derived(points.reduce((a, b) => a + b, 0));
  const peak = $derived(timeline?.step && points.length ? Math.max(...points) / timeline.step : undefined);

  const to = (view: string) => keep(`${base}/t/${enc(name)}`, { tab: 'activity', view });
  const indicators = $derived<Indicateur[]>([
    { id: 'rate', valeur: produced === undefined ? '—' : rateWords(produced), libelle: t('donnees.act.ind.rate'), bulle: t('donnees.act.ind.rateTip'), href: to('curves'), testid: 'activity-ind-rate' },
    { id: 'messages', valeur: points.length ? num(Math.round(messages)) : '—', libelle: t('donnees.act.ind.messages'), bulle: t('donnees.act.ind.messagesTip'), href: to('curves'), testid: 'activity-ind-messages' },
    { id: 'peak', valeur: peak === undefined ? '—' : rateWords(peak), libelle: t('donnees.act.ind.peak'), bulle: t('donnees.act.ind.peakTip'), href: to('curves'), testid: 'activity-ind-peak' },
    { id: 'size', valeur: topic.summary.bytes === undefined ? '—' : bytes(topic.summary.bytes), libelle: t('donnees.act.ind.size'), bulle: at !== undefined && topic.summary.bytes === undefined ? t('reteff.liveOnly') : t('donnees.act.ind.sizeTip'), href: to('curves'), testid: 'activity-ind-size', ...(at !== undefined && topic.summary.bytes === undefined ? { niveau: 'mute' as const, detail: t('reteff.liveShort') } : {}) },
  ]);

  // The table of the changes is the last view; the identifiers of the views of v33 stay on their buttons.
  const items = $derived<ViewItem[]>([
    { id: 'feed', titre: t('donnees.act.view.feed'), picto: 'events', testid: 'activity-view-feed' },
    { id: 'curves', titre: t('donnees.act.view.curves'), picto: 'gauge', testid: 'topic-tab-curves' },
    { id: 'history', titre: t('donnees.act.view.history'), picto: 'reassign', testid: 'topic-tab-history' },
    { id: 'changes', titre: t('donnees.act.view.changes'), picto: 'configuration', testid: 'activity-view-changes' },
  ]);
</script>

<Indicators items={indicators} testid="activity-indicators" />
<div class="bar"><ViewSwitch {items} valeur={mode} onchange={(id) => onmode(id as Mode)} /></div>

{#if mode === 'history' || mode === 'changes'}
  <div data-testid={`activity-block-${mode}`}><PartitionChrono {cluster} topic={name} ids={(topic.partitions ?? []).map((p) => p.id)} {partition} {at} {win} table={mode === 'changes'} onpartition={choose} /></div>
{:else if mode === 'curves'}
  <div data-testid="activity-block-curves"><Curves {cluster} {base} {name} {at} {win} {keep} {topic} {partition} {marksScope} {markRead} {choose} /></div>
{:else}
  <section class="panel zone" aria-label={t('log.title')} data-testid="topic-log-block">
    <header><h2>{t('log.title')}</h2></header>
    {#if timeline}
      <TimeStrip tl={timeline} commits={new Map()} colours={new Map()} stateOf={() => undefined} lags={new Map()} aggregate={timeline.items.length > 12} canRead={false} />
    {:else}
      <p class="muted">{t('common.loading')}</p>
    {/if}
  </section>
  <div data-testid="activity-block-events"><Activity {cluster} kind="topic" {name} {at} {win} {before} /></div>
  <p class="more"><a href={keep(`${base}/events`, { subject: name, of: 'topic' })} data-testid="activity-events-link">{t('donnees.act.events')} ↗</a></p>
{/if}

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s3);
    margin-bottom: var(--s3);
    min-width: 0;
  }
  .zone header {
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .more {
    margin: var(--s2) 0 0;
  }
  .bar {
    display: flex;
    margin: var(--s2) 0;
  }
</style>
