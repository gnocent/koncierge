<script lang="ts">
  // The pastille of the header: whether Koncierge manages to watch, never whether a cluster is well. Always "Surveillance"
  // then the state in words (green, orange, red, or grey when the server does not answer): shape and word say it too, not
  // the colour alone. The bubble says what is at stake first, then what the pastille does not say.
  import { health } from '../lib/health.svelte';
  import { tip } from '../lib/tip';
  import { tk, t } from '../lib/i18n';
  import { router } from '../lib/router.svelte';

  const s = $derived(health.summary);
  const state = $derived(tk(`kh.badge.${s.level}`));
  const bubble = $derived([s.title, ...s.lines, '', t('kh.badge.reminder'), t('kh.badge.click')].join('\n'));
  const current = $derived(router.route.name === 'konciergeHealth');
</script>

<a class="health {s.level}" class:cur={current} href="/koncierge/health" use:tip={bubble} data-testid="health-badge" data-level={s.level} aria-label={`${t('kh.badge.label')} ${state}`}>
  <svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true">
    <path d="M1.5 12S5.5 5 12 5s10.5 7 10.5 7-4 7-10.5 7S1.5 12 1.5 12Z" class="eye" />
    <circle cx="12" cy="12" r="4" class="iris" />
    <circle cx="12" cy="12" r="1.7" class="pupil" />
  </svg>
  <span class="lbl">{t('kh.badge.label')}</span>
  <span class="state"><i class="dot"></i><span class="txt">{state}</span></span>
</a>

<style>
  .health {
    --c: var(--ok);
    --ci: var(--ok-ink);
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    flex: none;
    min-width: max-content;
    height: 30px;
    padding: 0.2rem 0.65rem 0.2rem 0.5rem;
    border-radius: 999px;
    border: 1px solid color-mix(in srgb, var(--c) 55%, var(--border));
    background: color-mix(in srgb, var(--c) 10%, var(--surface));
    color: var(--text);
    font-size: 0.85rem;
    white-space: nowrap;
  }
  .health.warn {
    --c: var(--warn);
    --ci: var(--warn-ink);
  }
  .health.bad {
    --c: var(--bad);
    --ci: var(--bad-ink);
  }
  .health.unknown {
    --c: var(--muted);
    --ci: var(--muted);
    border-style: dashed;
  }
  .health:hover,
  .health.cur {
    border-color: var(--c);
  }
  /* The pastille never shrinks: the other elements of the line give way. Under 1700 px it is its eye and its point; the words stay for the
     readers of screens and in the bubble. */
  @media (max-width: 1700px) {
    .lbl,
    .txt {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
    .health {
      position: relative;
    }
  }
  .state {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    font-weight: 600;
    color: var(--ci);
  }
  .dot {
    width: 0.5rem;
    height: 0.5rem;
    border-radius: 50%;
    background: var(--c);
  }
  /* Orange is a triangle of points, red a square, grey hollow: the shape tells it when the colour cannot. */
  .warn .dot {
    border-radius: 2px 50% 2px 50%;
  }
  .bad .dot {
    border-radius: 1px;
  }
  .unknown .dot {
    background: transparent;
    border: 1.5px dashed var(--muted);
  }
  svg {
    flex: none;
  }
  .eye {
    fill: var(--pic-paper);
    stroke: var(--pic-line);
    stroke-width: 1.4;
    stroke-linejoin: round;
  }
  .iris {
    fill: var(--accent-2);
    stroke: var(--pic-line);
    stroke-width: 1;
  }
  .pupil {
    fill: var(--pic-line);
  }
  /* Under 900 px the word of the state is not rendered at all (koncierge-v29-fixes reads it hidden): the bubble and the label say it. */
  @media (max-width: 900px) {
    .state .txt {
      display: none;
    }
  }
</style>
