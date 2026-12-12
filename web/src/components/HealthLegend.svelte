<script lang="ts">
  // Legend of the health band (HealthBand).
  import { t } from '../lib/i18n';
</script>

<div class="legend small">
  <span><span class="sw" style:background="var(--ok)"></span>{t('legend.green')}</span>
  <span><span class="sw" style:background="var(--warn)"></span>{t('legend.yellow')}</span>
  <span><span class="sw" style:background="var(--bad)"></span>{t('legend.red')}</span>
  <span><span class="sw hatch"></span>{t('legend.unknown')}</span>
  <span><span class="sw empty"></span>{t('legend.none')}</span>
  <span><span class="sw bar"></span>{t('legend.events')}</span>
  <span><span class="sw bar severe"></span>{t('legend.severe')}</span>
</div>

<style>
  .small {
    gap: 0.15rem 0.7rem;
    font-size: 0.76rem;
    margin: 0;
  }
  .small .sw {
    width: 0.7rem;
    height: 0.7rem;
    margin-right: 0.25rem;
  }
  .hatch {
    background: repeating-linear-gradient(45deg, var(--grey) 0 2px, var(--surface-2) 2px 4px);
  }
  .empty {
    background: var(--surface-2);
  }
  .bar {
    width: 0.3rem !important;
    background: var(--muted);
  }
  .severe {
    background: var(--bad);
  }
</style>
