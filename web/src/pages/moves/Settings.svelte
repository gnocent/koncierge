<script lang="ts">
  // What can be changed on a job that goes on: the throttle, by notches or typed, and the copies at once. A reader, or a closed cluster, reads them.
  import Info from '../../components/Info.svelte';
  import { guardrails, jobActive, throttle, throttleMarks, toMib } from '../../lib/actions';
  import { PER_BROKER_CHOICES, type MoveJob, type MoveProgress } from '../../lib/api';
  import { bytes, num, timeOfDay } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { perBrokerOf } from '../../lib/moves';
  import { rateBlocks } from './settings';

  let {
    job,
    cluster,
    open,
    busy,
    faster,
    typed,
    chosenPer,
    ontype,
    onrate,
    onpick,
    onper,
  }: {
    job: MoveJob;
    cluster: string;
    /** The job can be changed by who reads the page. */
    open: boolean;
    busy: boolean;
    /** The next notch and the earliest end it would give; none when the job is paused or not read. */
    faster: MoveProgress['faster'];
    /** What is typed in the rate field, null while untouched. */
    typed: string | null;
    /** The concurrency chosen and not yet applied. */
    chosenPer: number | null;
    ontype: (v: string) => void;
    onrate: (e: SubmitEvent) => void;
    onpick: (n: number) => void;
    onper: () => void;
  } = $props();

  const current = $derived(toMib(job.rate));
  const blocks = $derived(rateBlocks(throttleMarks(guardrails(cluster)), current));
  const wanted = $derived(Number(typed?.replace(',', '.')));
  const chosen = $derived(typed === null ? current : wanted);
  const advised = $derived(faster ? toMib(faster.rate) : undefined);
</script>

{#if open}
  <form class="set" onsubmit={onrate}>
    <span class="lab">{t('movesp.settings.rate')}</span>
    <div class="blocks" role="group" aria-label={t('movesp.settings.rate')}>
      {#each blocks as n (n)}
        <button type="button" class:advised={n === advised} aria-pressed={chosen === n} disabled={busy} onclick={() => ontype(String(n))} data-testid={`move-rate-mark-${n}`}>{num(n)}</button>
      {/each}
    </div>
    <div class="typed">
      <input type="text" inputmode="decimal" autocomplete="off" aria-label={t('placement.rate')} value={typed ?? current} oninput={(e) => ontype(e.currentTarget.value)} data-testid="move-rate" />
      <button type="submit" class="act" disabled={busy || !(wanted > 0)} data-testid="move-rate-apply">{t('move.rateApply')}</button>
    </div>
    {#if faster}
      <p class="note" data-testid="move-faster">{t('movesp.settings.faster', { rate: `${bytes(faster.rate)}/s`, id: faster.broker, time: timeOfDay(faster.end_ms) })}</p>
    {/if}
  </form>
  <div class="set" data-testid="move-concurrency">
    <span class="lab">{t('movesp.settings.conc')} <Info text={t('move.conc.help')} /></span>
    <div class="blocks" role="group" aria-label={t('movesp.settings.conc')}>
      {#each PER_BROKER_CHOICES as n (n)}
        <button type="button" aria-pressed={(chosenPer ?? perBrokerOf(job)) === n} disabled={busy} onclick={() => onpick(n)} data-testid={`move-conc-${n}`}>{n}</button>
      {/each}
    </div>
    <button type="button" class="act" disabled={busy || chosenPer === null || chosenPer === perBrokerOf(job)} onclick={onper} data-testid="move-conc-apply">{t('move.conc.apply')}</button>
    {#if perBrokerOf(job) === 5}<p class="note">{t('move.conc.since', { n: 5 })}</p>{/if}
  </div>
{:else}
  <p class="note" data-testid="move-throttle">{t('move.throttle', { rate: throttle(job.rate) })}</p>
  {#if jobActive(job)}<p class="note" data-testid="move-conc-value">{t('move.conc.value', { n: perBrokerOf(job) })}</p>{/if}
{/if}

<style>
  .set {
    display: grid;
    /* The column is narrow: a long row of notches wraps, it does not widen it. */
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s1);
    margin: 0 0 var(--s3);
  }
  .lab {
    color: var(--muted);
  }
  .blocks {
    display: grid;
    /* Wide enough for a throttle of a few Kio/s, « 0,063 ». */
    grid-template-columns: repeat(auto-fit, minmax(3rem, 1fr));
    gap: var(--s1);
  }
  .blocks button {
    padding: var(--s1);
    border-radius: var(--r1);
    font-size: var(--t2);
    font-weight: 600;
  }
  .blocks button[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--accent);
  }
  .blocks button.advised {
    border-style: dashed;
    border-color: var(--warn);
  }
  .typed {
    display: flex;
    gap: var(--s2);
  }
  .typed input {
    flex: 1;
    min-width: 0;
    padding-block: var(--s1);
    font-size: var(--t2);
    color: var(--text);
  }
  .note {
    margin: 0 0 var(--s1);
    color: var(--muted);
  }
</style>
