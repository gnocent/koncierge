<script lang="ts">
  // The settings of a topic: its retention, its batches, the editor of the settings and the table of them. The editor and the reason
  // that blocks it live here; the page gives the topic, the date, the plan to seed the editor with, and what loads the settings.
  import Indicators, { type Indicateur } from '../../components/frame/Indicators.svelte';
  import ConfigEditor from '../../components/ConfigEditor.svelte';
  import ConfigGaps from '../../components/config/ConfigGaps.svelte';
  import ConfigList from '../../components/ConfigList.svelte';
  import ConfigPanel from '../../components/ConfigPanel.svelte';
  import RetentionEffective from '../../components/RetentionEffective.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import TopicBatches from '../../components/TopicBatches.svelte';
  import type { Closed } from '../../lib/actions';
  import type { ConfigAnswer, ConfigEntry, TopicDetail } from '../../lib/api';
  import { configDuration, readableText } from '../../lib/configReadable';
  import { gaps } from '../../lib/config/gaps';
  import { bytes } from '../../lib/format';
  import { t, tk } from '../../lib/i18n';
  import { timeOfDay } from '../../lib/format';
  import { enc } from '../../lib/router.svelte';

  let {
    cluster,
    base,
    name,
    at,
    keep,
    topic,
    shut,
    configSeed,
    load,
    view = null,
  }: {
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    topic: TopicDetail;
    /** Why no write is allowed: null when the cluster is open. */
    shut: Closed | null;
    configSeed: Record<string, string | null> | undefined;
    load: (signal: AbortSignal) => Promise<ConfigAnswer>;
    /** The block to put first: `retention`, `list` (the settings) or `batches`; anything else leaves the order of the model. */
    view?: string | null;
  } = $props();

  let editor = $state<ConfigEditor>();
  // Why the settings cannot be changed now: the cluster does not answer, or refuses the reading of them.
  let configBlocked = $state('');
  // The settings set on this topic, known once the reading of the pane has answered (the pane makes no other reading): undefined before, and when it failed.
  let posed = $state<number | undefined>(undefined);
  const first = $derived(view === 'retention' || view === 'list' || view === 'batches' ? view : null);

  // The batches are folded: the block says its title, one click examines them. The address that asks for them (`view=batches`) opens the fold.
  let batchesOpen = $state(false);
  $effect(() => {
    if (first === 'batches') batchesOpen = true;
  });

  const own = (source: string) => source === 'DYNAMIC_TOPIC_CONFIG';
  // The bars are the way in; the list of every setting is the last view.
  const inList = $derived(first === 'list');
  const shownValue = (items: ConfigEntry[], key: string) => {
    const e = items.find((x) => x.key === key);
    return !e ? '' : e.sensitive ? '••••••••' : readableText(e.readable, e.key) || e.value || t('config.empty');
  };
  const originOf = (items: ConfigEntry[], key: string, staleAt?: number) => {
    const e = items.find((x) => x.key === key);
    return !e ? '' : e.source ? tk(`config.source.${e.source}`, {}, e.source) : staleAt ? t('config.source.collected', { time: timeOfDay(staleAt) }) : '';
  };

  const settings = (extra: Record<string, string>) => keep(`${base}/t/${enc(name)}`, { tab: 'config', ...extra });
  // The indicators read the collection (the retention of the detail of the topic); only « réglages posés » waits for the reading of the pane.
  // At a past date the collection gives the retention time (`retention_set_ms` of the summary) but not the size limit, which the detail
  // of the topic reads live only: that indicator says so and goes mute, instead of a bare dash.
  const indicators = $derived.by<Indicateur[]>(() => {
    const r = topic.retention;
    const past = at !== undefined;
    const none = t('retention.unlimited');
    const setMs = r?.set_ms ?? topic.summary.retention_set_ms;
    const live = { niveau: 'mute' as const, detail: t('reteff.liveShort'), bulle: t('reteff.liveOnly') };
    return [
      { id: 'retention', valeur: setMs === undefined ? '—' : setMs < 0 ? none : configDuration(setMs), libelle: t('donnees.set.ind.retention'), bulle: t('donnees.set.ind.retentionTip'), href: settings({ view: 'retention' }), testid: 'config-ind-retention', ...(past && setMs === undefined ? live : {}) },
      { id: 'size', valeur: r ? (r.set_bytes < 0 ? t('donnees.set.ind.sizeNone') : bytes(r.set_bytes)) : '—', libelle: t('donnees.set.ind.size'), bulle: t('donnees.set.ind.sizeTip'), href: settings({ view: 'retention' }), testid: 'config-ind-size', ...(past && !r ? live : {}) },
      { id: 'minisr', valeur: String(topic.summary.min_isr), libelle: t('donnees.set.ind.minIsr'), bulle: t('donnees.set.ind.minIsrTip'), href: settings({ view: 'list' }), testid: 'config-ind-min-isr' },
      { id: 'posed', valeur: posed === undefined ? '—' : String(posed), libelle: t('donnees.set.ind.posed'), bulle: t('donnees.set.ind.posedTip'), href: settings({ view: 'list' }), testid: 'config-ind-posed' },
    ];
  });
</script>

<div class="pane" data-first={first ?? ''}>
  <Indicators items={indicators} testid="config-indicators" />

    <div class="blk" class:first={first === 'retention'} data-block="retention">
    <RetentionEffective retention={topic.retention} {at} curvesHref={keep(`${base}/t/${enc(name)}`, { tab: 'activity', view: 'curves' })}
      partitionHref={(p) => keep(`${base}/t/${enc(name)}`, { tab: 'activity', view: 'curves', partition: String(p) })}
      onpropose={shut === null ? (n) => editor?.edit({ key: 'retention.bytes', value: String(n), source: 'DYNAMIC_TOPIC_CONFIG' }) : undefined}
      blocked={configBlocked}
    />
    </div>
    <div class="blk" class:first={first === 'list'} data-block="list">
    <section class="panel zone" aria-label={t('topic.tab.config')}>
      {#if shut === 'reader'}
        <div class="banner warn" data-testid="config-reader-only"><b>{t('config.readerOnly.title')}</b><p>{t('config.readerOnly.body')}</p></div>
      {/if}
      {#if shut === null}<ConfigEditor {cluster} topic={name} bind:this={editor} blocked={configBlocked} seed={configSeed} />{/if}
      <ConfigPanel
        {at}
        {load}
        dated={topic.config}
        datedSource="DYNAMIC_TOPIC_CONFIG"
        set={own}
        nothingSet={t('config.nothingOnTopic')}
        object="topic"
        onanswer={(a) => {
          configBlocked = a?.reason ? t(`action.config.blocked.${a.reason}`) : '';
          posed = a && !a.reason ? a.items.filter((e) => own(e.source)).length : undefined;
        }}
        onedit={shut === null ? (e) => editor?.edit(e) : undefined}
      >
        {#snippet body(p)}
          {#if inList && p.state === 'ready'}
            <a class="back" href={settings({})} data-testid="config-gaps-back">{t('donnees.set.gaps.back')}</a>
            {#if !p.reason || p.items.length}
              <ConfigList items={p.items} set={own} nothingSet={t('config.nothingOnTopic')} onedit={p.onedit} staleAt={p.staleAt} />
            {/if}
          {:else if p.state === 'ready' && !p.items.length && (p.reason || at !== undefined)}
            <!-- Nothing to draw bars from: the block says why, in one sentence, instead of « no setting read ». -->
            <p class="muted" data-testid="config-gaps-unread" data-why={p.reason ?? 'past'}>{t(`donnees.set.gaps.unread.${p.reason ?? 'past'}`)}</p>
          {:else}
            <ConfigGaps
              state={p.state}
              gaps={gaps({ items: p.items }, own)}
              text={(k) => shownValue(p.items, k)}
              origin={(k) => originOf(p.items, k, p.staleAt)}
              listHref={settings({ view: 'list' })}
              message={p.message}
              readAt={p.readAt}
              onretry={p.retry}
            />
          {/if}
        {/snippet}
      </ConfigPanel>
    </section>
    </div>
    <div class="blk" class:first={first === 'batches'} data-block="batches">
      <details class="fold" bind:open={batchesOpen} data-testid="config-batches-fold">
        <summary><CurveIcon name="messages" size={16} /> <b>{t('batches.title')}</b></summary>
        <TopicBatches {cluster} {name} {at} bare flowHref={keep(`${base}/flow`, { topic: name })} />
      </details>
    </div>
</div>

<style>
  .pane {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    min-width: 0;
  }
  .blk {
    min-width: 0;
  }
  /* The block that the address asks for comes right under the indicators. */
  .blk.first {
    order: -1;
  }
  .pane > :global(.indicateurs) {
    order: -2;
  }
  .fold {
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    padding: var(--s2);
  }
  .fold > summary {
    display: flex;
    align-items: center;
    gap: var(--s2);
    cursor: pointer;
    font-size: var(--t2);
  }
  .fold[open] > summary {
    margin-bottom: var(--s2);
  }
  .back {
    display: inline-block;
    margin-bottom: var(--s2);
    font-size: var(--t2);
  }
  .zone {
    padding: var(--s2) var(--s2) var(--s2);
    min-width: 0;
  }
</style>
