<script lang="ts">
  // The registry did not answer: it can be asked again, or the values read without it, in one format. A rule on the value refuses the second.
  import Blocks from '../../../components/Blocks.svelte';
  import type { Message, ValueFormat } from '../../../lib/api/messages';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { VALUE_FORMATS } from '../../../lib/messages/valueFormat';
  import { silentOf } from './silent';

  let { items, forced, masked, onforce }: {
    items: Message[];
    /** The format the values were read in without the registry; empty: with it. */
    forced: string;
    masked: boolean;
    onforce: (format: ValueFormat | '') => void;
  } = $props();

  const silent = $derived(silentOf(items));
  let as = $state<ValueFormat>('json');
  const choices = $derived(VALUE_FORMATS.map((f) => ({ value: f, text: t(`messages.valueAs.${f}` as Key), off: masked, why: masked ? t('messages.valueAs.masked') : undefined })));
</script>

{#if forced}
  <p class="box" data-testid="messages-forced">{t('messages.valueAs.forced', { f: t(`messages.valueAs.${forced}` as Key) })} <button type="button" class="btn" onclick={() => onforce('')} data-testid="messages-forced-back">{t('messages.valueAs.retry')}</button></p>
{:else if silent.n}
  <div class="box" data-testid="messages-registry-silent">
    <p><b>{t('messages.registryDown')}</b> {tn('messages.registryDownCount', silent.n, { ids: silent.ids.map((id) => `#${id}`).join(', ') || '—' })}</p>
    <p class="muted">{t('messages.valueAs.ask')}</p>
    <Blocks label={t('messages.valueAs.label')} name="messages-valueas" {choices} value={as} onchange={(f) => (as = f)} />
    <p class="acts">
      <button type="button" class="btn" onclick={() => onforce('')} data-testid="messages-retry-registry">{t('messages.valueAs.retry')}</button>
      <button type="button" class="btn" disabled={masked} onclick={() => onforce(as)} data-testid="messages-force">{t('messages.valueAs.go', { f: t(`messages.valueAs.${as}` as Key) })}</button>
    </p>
  </div>
{/if}

<style>
  .box {
    margin: var(--s2) var(--s3);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--warn-ink);
    border-radius: var(--r1);
    background: var(--surface);
  }
  p {
    margin: 0 0 var(--s1);
  }
  p.box {
    margin: var(--s2) var(--s3);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: var(--s2) 0 0;
  }
</style>
