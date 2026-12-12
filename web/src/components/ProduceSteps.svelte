<script lang="ts">
  // The three steps of a gesture: the input, the preview that nothing is written before, the write.
  import { t } from '../lib/i18n';

  let { at }: { at: 'input' | 'preview' | 'write' } = $props();
  const order = ['input', 'preview', 'write'] as const;
  // The write is the last step: reached, it is done.
  const state = (s: (typeof order)[number]) => (s === at && s !== 'write' ? 'on' : order.indexOf(s) <= order.indexOf(at) ? 'done' : '');
</script>

<ol class="step" aria-label={t('produce.steps')} data-testid="produce-steps" data-at={at}>
  {#each order as s (s)}
    <li class={state(s)} aria-current={s === at ? 'step' : undefined} data-testid={`produce-step-${s}`}>
      {t(`produce.step.${s}`)}
      {#if s === 'preview' && at === 'preview'}<span class="muted small">{t('produce.step.preview.said')}</span>{/if}
    </li>
  {/each}
</ol>

<style>
  .step {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    flex: 1 1 100%;
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
    counter-reset: s;
  }
  li {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s2);
    border: 1px solid var(--border);
    border-radius: 999px;
    color: var(--muted);
  }
  li::before {
    counter-increment: s;
    content: counter(s);
    display: inline-grid;
    place-items: center;
    width: 1.2rem;
    height: 1.2rem;
    border-radius: 50%;
    background: var(--layer);
    font-size: var(--t1);
    font-weight: 600;
  }
  li.on {
    color: var(--pick-ink);
    border-color: var(--pick-border);
    background: var(--pick-bg);
    font-weight: 600;
  }
  li.on::before {
    background: var(--accent);
    color: #fff;
  }
  li.done {
    color: var(--ok-ink);
    border-color: color-mix(in srgb, var(--ok) 40%, var(--border));
  }
  li.done::before {
    content: '✓';
    background: var(--ok);
    color: #fff;
  }
  .small {
    font-size: var(--t1);
  }
</style>
