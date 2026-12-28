<script lang="ts">
  // The foot of the frame: 48 px, fixed at the bottom of the window. It holds the time band, folded to its pill; unfolded, the band opens above the foot.
  import type { Snippet } from 'svelte';
  import { t } from '../../lib/i18n';
  import { pageMark } from '../../lib/pageMark';

  let { children }: { children?: Snippet } = $props();
</script>

<footer class="foot" use:pageMark={'foot'} data-testid="foot" aria-label={t('frame.foot.label')}>
  <div class="inner">{@render children?.()}</div>
</footer>

<style>
  .foot {
    position: fixed;
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 20;
    height: var(--foot-h);
    background: var(--chrome);
    backdrop-filter: blur(16px) saturate(1.6);
    border-top: 1px solid var(--border);
  }
  .inner {
    position: relative;
    max-width: 2400px;
    height: 100%;
    margin: 0 auto;
    padding: 0 var(--s4);
  }
</style>
