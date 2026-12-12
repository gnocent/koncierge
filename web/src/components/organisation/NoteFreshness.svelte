<script lang="ts">
  // How fresh a note is, on a small gauge: full when it was saved today, emptier each day, grey after three months.
  import { tn } from '../../lib/i18n';

  let { days, wide = false }: { days: number; wide?: boolean } = $props();
  const tone = $derived(days <= 7 ? 'ok' : days > 90 ? 'mute' : '');
</script>

<span class="gauge {tone}" class:wide title={tn('notes.fresh', days)} data-testid="note-fresh" data-days={days}><span class="fill" style:width="{Math.max(6, 100 - days * 0.8)}%"></span></span>

<style>
  .gauge {
    flex: none;
    display: inline-block;
    width: 16px;
    height: 6px;
    margin-top: var(--s2);
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .gauge.wide {
    width: 44px;
    margin-top: 0;
  }
  .fill {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .ok .fill {
    background: var(--ok);
  }
  .mute .fill {
    background: var(--muted);
  }
</style>
