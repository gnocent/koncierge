<script lang="ts">
  // The pictogram of a level, the same four shapes everywhere: a disc (healthy), a triangle (to watch), a square (to treat),
  // a dotted circle (no measure). Without a level it stays an empty span, so its place and its test id are kept.
  import type { Niveau } from '../../lib/frame.svelte';
  import { t } from '../../lib/i18n';

  let { niveau, testid }: { niveau?: Niveau; testid?: string } = $props();
</script>

<span class="mark {niveau ?? ''}" data-testid={testid} data-niveau={niveau} title={niveau ? t(`frame.state.${niveau}`) : undefined} role={niveau ? 'img' : undefined} aria-label={niveau ? t(`frame.state.${niveau}`) : undefined}>
  {#if niveau}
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
  {/if}
</span>

<style>
  .mark {
    display: inline-flex;
    flex: none;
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
    color: var(--mute);
  }
</style>
