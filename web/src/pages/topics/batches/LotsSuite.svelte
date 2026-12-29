<script lang="ts">
  // Under the sentence of « Que faire ? » on the axis Lots: the settings to copy and what to know of them, or the way to what measures the lots.
  import WriteCommand from '../../place/map/WriteCommand.svelte';
  import { written } from '../../../lib/format';
  import { GITHUB } from '../../../lib/project';
  import { prefs } from '../../../lib/prefs.svelte';
  import { t } from '../../../lib/i18n';
  import type { LotAdvice } from './lotAdvice';

  let { advice }: { advice: LotAdvice } = $props();
  const seconds = (ms: number) => written(ms / 1000, ms < 10_000 ? 1 : 0);
  const doc = $derived(`${GITHUB}/blob/main/docs/${prefs.lang === 'en' ? 'en' : 'fr'}/3-configure/broker-host-metrics.md`);
</script>

{#if advice.kind === 'logstash'}
  <WriteCommand command={advice.command} />
  {#if advice.keyed}<p class="note" data-testid="batches-key">{t('tboard.lots.key.small')}</p>{/if}
  {#if advice.command?.includes('linger_ms =>')}<p class="note" data-testid="batches-linger"><b>linger_ms</b> {t('tboard.lots.cmd.linger')}</p>{/if}
  {#if advice.fill !== undefined}
    <p class="note" data-testid="batches-fill">
      {advice.fill4 === undefined ? t('tboard.lots.cmd.fillOne', { one: seconds(advice.fill) }) : t('tboard.lots.cmd.fill', { one: seconds(advice.fill), four: seconds(advice.fill4) })}
    </p>
  {/if}
  <p class="note" data-testid="batches-other">{advice.target === undefined ? t('tboard.lots.cmd.other') : t('tboard.lots.cmd.otherSize', { n: advice.target })}</p>
{:else if advice.kind === 'unmeasured'}
  <p class="note"><a href={doc} target="_blank" rel="noopener noreferrer" data-testid="batches-doc">{t('tboard.lots.todo.doc')} ↗</a></p>
{/if}

<style>
  .note {
    margin: var(--s2) 0 0;
    color: var(--muted);
  }
</style>
