<script lang="ts">
  // The silences of the cluster in the column: the form that adds one, then those running with « Lever ». A reader sees them without either.
  import Blocks from '../../../components/Blocks.svelte';
  import SilenceFrieze from '../../../components/exploitation/SilenceFrieze.svelte';
  import type { AlertSilence } from '../../../lib/api';
  import { t } from '../../../lib/i18n';

  let {
    silences,
    now,
    canSilence,
    busy,
    object = $bindable(),
    minutes = $bindable(),
    reason = $bindable(),
    onadd,
    onlift,
    onclose,
  }: {
    silences: AlertSilence[] | null;
    now: number;
    canSilence: boolean;
    busy: boolean;
    object: string;
    minutes: number;
    reason: string;
    onadd: () => void;
    onlift: (id: number) => void;
    onclose: () => void;
  } = $props();

  // The durations offered, in minutes: 1 h, 4 h, 24 h, 7 days.
  const durations = $derived([
    { value: 60, text: t('create.hours', { n: 1 }) },
    { value: 240, text: t('create.hours', { n: 4 }) },
    { value: 1440, text: t('create.hours', { n: 24 }) },
    { value: 10080, text: t('create.days', { n: 7 }) },
  ]);
  const focus = (el: HTMLInputElement) => el.focus();
</script>

<section class="silences" data-testid="silence-panel" aria-label={t('alerts.silences')}>
  <h3>{t('alerts.silences')}<button type="button" onclick={onclose} data-testid="silence-close">{t('al.sheet.close')}</button></h3>
  {#if canSilence}
    <form onsubmit={(e) => (e.preventDefault(), onadd())}>
      <label>{t('alerts.object')}<input use:focus bind:value={object} placeholder={t('alerts.objectHint')} data-testid="silence-object" /></label>
      <Blocks label={t('alerts.duration')} choices={durations} value={minutes} onchange={(v) => (minutes = v)} name="silence-minutes" />
      <label>{t('alerts.reason')}<input bind:value={reason} data-testid="silence-reason" /></label>
      <button type="submit" disabled={busy} data-testid="silence-add">{t('alerts.add')}</button>
    </form>
  {/if}
  <SilenceFrieze {silences} {now} canLift={canSilence} {busy} {onlift} />
</section>

<style>
  h3 {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  h3 button {
    font-size: var(--t2);
    font-weight: 400;
  }
  form {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    gap: var(--s2);
    margin-bottom: var(--s3);
  }
  label {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
