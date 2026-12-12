<script lang="ts">
  // What to read, as blocks: the last messages, from a date, or at an offset. One at a time; the body of the mode chosen
  // is drawn by the form. A mode can be shut, with its reason: « Autour d'un offset » on « Toutes » (an offset names a message
  // on one partition only), « Les derniers » on a topic of more partitions than a reading of the last ones goes over.
  import { t } from '../../lib/i18n';
  import type { Mode } from '../../lib/messages/address';

  let { mode, shut, onpick }: { mode: Mode; shut: (m: Mode) => string | undefined; onpick: (m: Mode) => void } = $props();
  const MODES: Mode[] = ['last', 'date', 'offset', 'tail'];
</script>

{#snippet pic(m: Mode)}
  <!-- The span of the log that the mode reads, drawn as ticks: the last ones, from a date, around an offset, the live end. -->
  {@const [from, to] = m === 'last' ? [11, 15] : m === 'date' ? [6, 15] : m === 'offset' ? [6, 9] : [13, 15]}
  <svg class="pic" viewBox="0 0 120 24" preserveAspectRatio="none" aria-hidden="true">
    {#each Array.from({ length: 16 }, (_, i) => i) as i (i)}
      <rect x={i * 7.5 + 1} y={i >= from && i <= to ? 4 : 10} width="4" height={i >= from && i <= to ? 16 : 4} rx="1" fill={i >= from && i <= to ? 'var(--accent)' : 'var(--border-strong)'} />
    {/each}
    {#if m === 'date'}<path d="M50 4v16" stroke="var(--accent)" stroke-width="1.5" />{/if}
    {#if m === 'tail'}<circle cx="114" cy="12" r="4" fill="var(--ok)" />{/if}
  </svg>
{/snippet}

<div class="modes" role="group" aria-label={t('messages.how')} data-testid="messages-how">
  {#each MODES as m (m)}
    {@const why = shut(m)}
    {@const off = !!why}
    <button type="button" class="mode" aria-pressed={mode === m} aria-disabled={off} onclick={() => !off && onpick(m)} data-testid={`messages-how-${m}`}>
      {@render pic(m)}
      <b>{t(`messages.how.${m}` as 'messages.how.last')}</b>
      <span class="sub" title={t(`messages.how.${m}Says` as 'messages.how.lastSays')}>{t(`messages.how.${m}Says` as 'messages.how.lastSays')}</span>
      {#if why}<span class="why" data-testid={`messages-how-${m}-why`}>{why}</span>{/if}
    </button>
  {/each}
</div>

<style>
  .modes {    display: grid;    grid-template-columns: repeat(4, minmax(0, 1fr));    gap: var(--s2);  }
  @media (max-width: 900px) {    .modes {      grid-template-columns: minmax(0, 1fr);    }  }
  .mode {    display: grid;    grid-template-columns: 3.5rem minmax(0, 1fr);    gap: 0 var(--s2);    align-items: center;    padding: 0 var(--s2);    text-align: left;    border-radius: var(--r2);  }
  .mode .pic {    grid-column: 1;    grid-row: 1 / span 2;    width: 100%;    height: 1.5rem;  }
  .mode b {    grid-column: 2;  }
  .mode .sub {    grid-column: 2;    min-width: 0;    white-space: nowrap;    overflow: hidden;    text-overflow: ellipsis;    font-size: var(--t1);    font-weight: 400;    color: var(--muted);  }
  .mode[aria-pressed='true'] .sub {    color: inherit;    opacity: 0.8;  }
  .mode[aria-disabled='true'] {    opacity: 0.55;    cursor: not-allowed;    border-style: dashed;  }
  .mode .why {    grid-column: 1 / -1;    font-size: var(--t1);    color: var(--warn-ink);    font-weight: 500;  }
</style>
