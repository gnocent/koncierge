<script lang="ts">
  // The essential settings of a topic, six cards; the ones set on the topic itself carry « ≠ défaut ». The reading is that of the configuration pane.
  import ConfigPanel from '../../components/ConfigPanel.svelte';
  import type { ConfigAnswer, ConfigEntry, TopicDetail } from '../../lib/api';
  import { readableText } from '../../lib/configReadable';
  import { t } from '../../lib/i18n';
  import { enc } from '../../lib/router.svelte';

  let {
    topic,
    name,
    base,
    at,
    keep,
    load,
  }: {
    topic: TopicDetail;
    name: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    load: (signal: AbortSignal) => Promise<ConfigAnswer>;
  } = $props();

  const KEYS = ['retention.ms', 'retention.bytes', 'cleanup.policy', 'min.insync.replicas', 'max.message.bytes', 'compression.type'] as const;
  const own = (source: string) => source === 'DYNAMIC_TOPIC_CONFIG';
  const shown = (e: ConfigEntry) => (e.value === '-1' ? t('config.code.unlimited') : readableText(e.readable, e.key) || e.value || t('config.empty'));
</script>

<section class="panel zone" aria-label={t('desc.set.title')} data-testid="topic-desc-settings">
  <header>
    <h2>{t('desc.set.title')}</h2>
    <a class="go" href={keep(`${base}/t/${enc(name)}`, { tab: 'config' })} data-testid="topic-desc-settings-go">{t('topic.tab.config')} ↗</a>
  </header>
  <ConfigPanel {at} {load} dated={topic.config} datedSource="DYNAMIC_TOPIC_CONFIG" set={own} nothingSet={t('config.nothingOnTopic')} object="topic">
    {#snippet body(p)}
      {#if p.state === 'waiting'}
        <p class="muted">{t('common.loading')}</p>
      {:else if p.state === 'failed'}
        <p class="banner warn">{t('common.error', { msg: p.message })}</p>
      {:else if !KEYS.some((k) => p.items.some((x) => x.key === k))}
        <p class="muted" data-testid="topic-desc-settings-none">{t('config.nothingOnTopic')}</p>
      {:else}
        <div class="cards">
          {#each KEYS as k (k)}
            {@const e = p.items.find((x) => x.key === k)}
            {#if e}
              <div class="card" class:diff={own(e.source)} data-testid="topic-desc-setting" data-key={k} data-diff={own(e.source)}>
                <span class="k" title={k}>{t(`desc.set.${k}`)}</span>
                <b class="v">{e.sensitive ? '••••••••' : shown(e)}</b>
                {#if own(e.source)}<span class="mark">{t('desc.set.diff')}</span>{/if}
              </div>
            {/if}
          {/each}
        </div>
        {#if at !== undefined && KEYS.some((k) => !p.items.some((x) => x.key === k))}
          <p class="muted small" data-testid="topic-desc-settings-defaults">{t('desc.set.defaults')}</p>
        {/if}
      {/if}
    {/snippet}
  </ConfigPanel>
</section>

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s3);
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    gap: var(--s3);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0 auto 0 0;
    font-size: var(--t3);
  }
  .go {
    font-size: var(--t1);
  }
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(11rem, 1fr));
    gap: var(--s2);
  }
  .card {
    display: grid;
    gap: var(--s1);
    padding: var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
  }
  .card.diff {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .k {
    font-size: var(--t1);
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .v {
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mark {
    font-size: var(--t1);
    color: var(--accent);
    font-weight: 600;
  }
</style>
