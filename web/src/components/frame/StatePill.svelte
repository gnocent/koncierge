<script lang="ts">
  // The state of a screen: a shape and the words, in four states, so that no color is alone to say it.
  import { t } from '../../lib/i18n';
  import type { Niveau } from '../../lib/frame.svelte';

  let { niveau, texte, bulle, testid = 'state-pill' }: { niveau: Niveau; texte: string; bulle?: string; testid?: string } = $props();
</script>

<span class="pill {niveau}" title={bulle ?? texte} role="status" aria-label="{t(`frame.state.${niveau}`)} : {texte}" data-testid={testid} data-niveau={niveau}>
  <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
    {#if niveau === 'ok'}
      <circle cx="6" cy="6" r="5" fill="currentColor" />
    {:else if niveau === 'warn'}
      <path d="M6 1 L11 11 H1 Z" fill="currentColor" />
    {:else if niveau === 'bad'}
      <rect x="1" y="1" width="10" height="10" fill="currentColor" />
    {:else}
      <circle cx="6" cy="6" r="4.5" fill="none" stroke="currentColor" stroke-width="1.5" />
    {/if}
  </svg>
  <span class="words">{texte}</span>
</span>

<style>
  .pill {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid;
    font-size: var(--t1);
    font-weight: 600;
    white-space: nowrap;
    max-width: 100%;
  }
  .words {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  /* The words in the dark ink of the state, the shape and the outline in its bright color. */
  .ok {
    --mark: var(--ok);
    color: var(--ok-ink);
  }
  .warn {
    --mark: var(--warn);
    color: var(--warn-ink);
  }
  .bad {
    --mark: var(--bad);
    color: var(--bad-ink);
  }
  .mute {
    --mark: var(--muted);
    color: var(--muted);
  }
  .pill {
    border-color: var(--mark);
  }
  svg {
    flex: none;
    color: var(--mark);
  }
</style>
