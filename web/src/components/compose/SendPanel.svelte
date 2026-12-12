<script lang="ts">
  // « Relire et envoyer » (figure 4): the sheet read, the addresses of the moment, and one button. Nothing is sent but the token of the
  // reading shown here; the answer is kept by draft (outside this panel) and any gap closes the panel: a new reading is needed.
  import { draft } from '../../lib/draft.svelte';
  import { type MessageDraft, type MessagePreview } from '../../lib/api';
  import { bytes } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let { d, preview, onback, onclose }: { d: MessageDraft; preview: MessagePreview; onback: () => void; onclose: (stale: boolean) => void } = $props();

  let busy = $state(false);
  const note = $derived(draft.results[d.id]);
  const size = $derived(bytes(new TextEncoder().encode(preview.html).length));
  const canSend = $derived(preview.token !== '' && preview.count > 0 && !(note?.kind === 'unknown' && note.final));

  async function go() {
    if (busy || !canSend) return;
    busy = true;
    try {
      const r = await draft.send(d.id, preview);
      if (r !== 'open') onclose(r === 'stale');
    } finally {
      busy = false;
    }
  }
</script>

<section class="send" data-testid="send-panel">
  {#if preview.token === ''}
    <p class="warn" data-testid="send-reader">
      {#if preview.reason === 'not_operator'}{t('compose.send.noRelayFree')}
      {:else if preview.reason === 'no_relay'}{t('compose.send.noRelay')}
      {:else if preview.missing?.length}{t('compose.send.reader', { clusters: preview.missing.join(', ') })}
      {:else}{t('compose.send.readerNoName')}{/if}
    </p>
  {:else if preview.count === 0}
    <p class="warn" data-testid="send-none">{t('compose.to.none')}</p>
  {:else}
    <p data-testid="send-will">{tn('compose.will', preview.count, { n: preview.count, photos: tn('compose.sheet.photos', preview.pieces, { n: preview.pieces }), size })}</p>
    {#if preview.recipients?.length}<p class="addr" data-testid="send-addresses">{t('compose.will.addresses', { addresses: preview.recipients.join(', ') })}</p>{/if}
  {/if}
  <div class="row">
    <button type="button" class="go" disabled={busy || !canSend} data-testid="send-go" onclick={go}>
      {busy ? t('compose.send.sending') : tn('compose.send', preview.count, { n: preview.count })}
    </button>
    <button type="button" disabled={busy} data-testid="send-back" onclick={onback}>{t('compose.back')}</button>
  </div>
</section>

<style>
  .send {
    display: grid;
    gap: var(--s2);
    padding: var(--s3) var(--s4);
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    box-shadow: var(--shadow);
  }
  p {
    margin: 0;
  }
  .addr {
    font-size: var(--t1);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .warn {
    color: var(--warn);
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    align-items: center;
  }
  .go {
    font-weight: 600;
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
  }
</style>
