<script lang="ts">
  // « Tu peux passer au suivant » or « attends »: the advice of the moment, computed by the server at each capture.
  import type { Operation, OperationAdvice, OperationDetail } from '../../lib/api';
  import { timeOfDay } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { adviceText, doneUnits, totalUnits } from '../../lib/operations';
  import Icon from '../Icon.svelte';

  let { op, detail, advice }: { op: Operation; detail: OperationDetail; advice: OperationAdvice | undefined } = $props();

  const units = $derived(detail.units ?? []);
  const first = $derived(units.length > 0 && units.every((u) => u.state === 'pending'));
  const stopped = $derived((advice?.touch ?? []).join(', '));
  const back = $derived(units.find((u) => (advice?.touch ?? []).includes(u.unit) && u.back)?.back);
  const done = $derived(units.filter((u) => u.state === 'checked' || u.state === 'worse' || u.state === 'marked').length);
  const total = $derived(units.length || totalUnits(op) || doneUnits(op));
  const tone = $derived(!advice ? 'none' : advice.kind === 'go' || advice.kind === 'done' ? 'go' : advice.kind === 'blocked' || advice.kind === 'over' ? 'bad' : 'wait');
</script>

<div class="adv {tone}" role="status" data-testid="operation-advice" data-kind={advice?.kind ?? 'none'}>
  <Icon name={tone === 'go' ? 'check' : tone === 'wait' ? 'pause' : 'bolt'} size={22} />
  <div>
    {#if !advice}
      <span class="ah">{t('operation.advice.none')}</span>
    {:else}
      <span class="ah" data-testid="operation-advice-head">{adviceText(advice, first, stopped)}</span>
      <p class="small">
        {t('operation.units.done', { done, total })}
        {#if advice.kind === 'wait_isr' && advice.eta}· {t('operation.advice.wait_isr.eta', { eta: timeOfDay(advice.eta) })}
        {:else if advice.kind === 'wait_isr'}· {t('operation.advice.wait_isr.noeta')}{/if}
        {#if back && stopped}· {t('operation.advice.back', { units: stopped, time: timeOfDay(back) })}{/if}
        {#if advice.touch?.length && advice.kind !== 'wait_isr'}· {t('operation.advice.touch', { units: advice.touch.join(', ') })}{/if}
        {#if advice.candidates?.some((c) => c.structural > 0)}· {t('operation.advice.structural', { n: advice.candidates.reduce((n, c) => n + c.structural, 0) })}{/if}
      </p>
    {/if}
  </div>
</div>
{#if detail.beyond?.length}
  <p class="banner warn" data-testid="operation-beyond">{t('operation.beyond', { units: detail.beyond.join(', ') })}</p>
{/if}

<style>
  .adv {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    margin-bottom: var(--s2);
  }
  .adv.go {
    border-color: var(--ok);
    background: color-mix(in srgb, var(--ok) 8%, transparent);
  }
  .adv.wait {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 10%, transparent);
  }
  .adv.bad {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, transparent);
  }
  .ah {
    font-weight: 600;
  }
  p {
    margin: var(--s1) 0 0;
  }
</style>
