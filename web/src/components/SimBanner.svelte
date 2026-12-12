<script lang="ts">
  // The simulation says what it is, in the whole width: nothing is written.
  // It speaks another language than a real incident (accent, dashes, no red
  // frame), so that nobody takes one for the other.
  import type { Exposure } from '../lib/api';
  import { num } from '../lib/format';
  import { t, type Key } from '../lib/i18n';
  import type { Sim } from '../lib/reading.svelte';
  import Icon from './Icon.svelte';

  let { sim, exposure, failed, onexit }: { sim: Sim; exposure: Exposure | null; failed: boolean; onexit: () => void } = $props();
</script>

<div class="banner-sim" data-testid="sim-banner" role="status">
  <span class="ico"><Icon name="bolt" size={18} /></span>
  <div class="what">
    <strong>{t('sim.banner')}</strong>
    <span>{failed ? t('sim.unknown') : t(`sim.if.${sim.scope}` as Key, { name: sim.name })}</span>
  </div>
  {#if exposure}
    <div class="figures">
      <div class="figure" class:bad={exposure.offline > 0} data-testid="sim-offline"><b>{num(exposure.offline)}</b><span>{t('sim.offline')}</span></div>
      <div class="figure" class:warn={exposure.under_min_isr > 0} data-testid="sim-under-min"><b>{num(exposure.under_min_isr)}</b><span>{t('sim.underMin')}</span></div>
      <div class="figure" data-testid="sim-under-replicated"><b>{num(exposure.under_replicated)}</b><span>{t('sim.underReplicated')}</span></div>
      <div class="figure"><b>{num(exposure.leaders_moved)}</b><span>{t('sim.leadersMoved')}</span></div>
    </div>
  {/if}
  <button class="exit" data-testid="sim-exit" onclick={onexit}><Icon name="cross" size={15} /> {t('sim.exit')}</button>
</div>

<style>
  .banner-sim {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.4rem 1rem;
    padding: 0.4rem 0.8rem;
    margin-bottom: 0.7rem;
    border: 2px dashed var(--accent);
    border-radius: var(--radius-lg);
    background: color-mix(in srgb, var(--accent) 9%, var(--panel));
  }
  .ico {
    margin: 0;
  }
  .what {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .what strong {
    font-weight: 600;
  }
  .what span {
    color: var(--muted);
    font-size: 0.84rem;
  }
  .figures {
    display: flex;
    gap: 1.3rem;
    margin-left: auto;
  }
  .figure.bad b {
    color: var(--bad-ink);
  }
  .figure.warn b {
    color: var(--warn-ink);
  }
  .exit {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    font-weight: 500;
    background: var(--panel);
    white-space: nowrap;
  }
</style>
