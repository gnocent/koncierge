<script lang="ts">
  // The last three readings of this topic, as buttons: one brings back what it found without reading again. It says what it keeps, and that it
  // stays in this tab only.
  import { t } from '../../lib/i18n';
  import type { KeptRead } from '../../lib/messages/lastReads.svelte';
  import { readingLabel } from '../../lib/messages/summary';
  import { tip } from '../../lib/tip';

  let { reads, current, gone, onpick }: { reads: KeptRead[]; /** The moment of the reading on screen. */ current: number | undefined; /** A reading that was dropped because the masking changed. */ gone: boolean; onpick: (r: KeptRead) => void } = $props();
</script>

{#if reads.length || gone}
  <section class="last" data-testid="last-reads">
    <h3>{t('messages.lastReads.title')} <span class="muted small" use:tip={t('messages.lastReads.memory')}>?</span></h3>
    <ol>
      {#each reads as r, i (r.at)}
        <li>
          <button type="button" aria-pressed={current === r.at} onclick={() => onpick(r)} data-testid={`last-read-${i}`}><b>{i + 1}</b> {readingLabel(r.request, r.page, r.at)}</button>
        </li>
      {/each}
    </ol>
    {#if gone}<p class="muted small gone" role="status" data-testid="last-reads-gone">{t('messages.lastReads.gone')}</p>{/if}
  </section>
{/if}

<style>
  .last {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    margin: var(--s1) 0;
    font-size: var(--t1);
  }
  h3 {
    margin: 0;
    font-size: var(--t1);
    font-weight: 500;
  }
  .gone {
    flex-basis: 100%;
    margin: 0;
  }
  ol {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  button {
    padding: 0 var(--s2);
    border-radius: 999px;
    font-size: var(--t1);
    font-weight: 400;
  }
  button[aria-pressed='true'] {
    border-color: var(--accent);
    color: var(--accent);
  }
  .small {
    font-size: var(--t1);
  }
</style>
