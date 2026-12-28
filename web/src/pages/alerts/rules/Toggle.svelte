<script lang="ts">
  // The switch of a rule, drawn in an SVG. Locked, it says why and does nothing.
  import { t } from '../../../lib/i18n';

  let { on, locked, name, x = 0, y = 9, onflip }: { on: boolean; locked?: string; name: string; x?: number; y?: number; onflip: () => void } = $props();

  const flip = () => {
    if (!locked) onflip();
  };
  function key(e: KeyboardEvent) {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      flip();
    }
  }
</script>

<g class:on class:locked={!!locked} role="switch" tabindex="0" aria-checked={on} aria-disabled={!!locked} aria-label={name} data-testid="rules-toggle" onclick={flip} onkeydown={key}>
  <title>{locked ?? (on ? t('rboard.sw.on') : t('rboard.sw.off'))}</title>
  <rect class="track" {x} y={y - 8} width="30" height="16" rx="8" />
  <circle cx={on ? x + 22 : x + 8} cy={y} r="6" />
</g>

<style>
  g {
    cursor: pointer;
  }
  .locked {
    cursor: not-allowed;
    opacity: 0.55;
  }
  .track {
    fill: var(--border-strong);
  }
  .on .track {
    fill: var(--accent);
  }
  circle {
    fill: var(--surface);
  }
</style>
