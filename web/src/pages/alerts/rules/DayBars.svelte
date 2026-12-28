<script lang="ts">
  // One bar a day for the last days of a shipped rule: how many alerts it opened, written above the days that have some.
  import { shortDate } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { dayBars } from './days';

  let { days, now }: { days: number[] | undefined; now: number } = $props();
  const bars = $derived(dayBars(days, now));
</script>

{#if bars}
  <div class="days" data-testid="rules-days">
    <div class="bars" role="group" aria-label={t('rboard.d.days')}>
      {#each bars as b (b.at)}
        {@const said = `${shortDate(b.at)} : ${tn('rboard.d.alerts', b.n)}`}
        <span class="day" role="img" aria-label={said} use:tip={said} data-testid="rules-day" data-n={b.n}>
          <b>{b.n || ''}</b>
          <i class:none={!b.n} style:height={b.n ? `${Math.round(b.h * 100)}%` : undefined}></i>
        </span>
      {/each}
    </div>
    <p class="feet"><span>{shortDate(bars[0].at)}</span><span>{t('rboard.d.today')}</span></p>
  </div>
{/if}

<style>
  .days {
    margin: 0 0 var(--s2);
  }
  .bars {
    display: flex;
    align-items: stretch;
    gap: var(--s1);
    height: 56px;
  }
  .day {
    flex: 1 1 0;
    min-width: 0;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    align-items: center;
  }
  b {
    font-size: var(--t1);
    line-height: 1.2;
  }
  i {
    display: block;
    width: 100%;
    border-radius: var(--r1) var(--r1) 0 0;
    background: linear-gradient(to top, color-mix(in srgb, var(--warn) 25%, transparent), color-mix(in srgb, var(--warn) 60%, transparent));
    border-top: 2px solid var(--warn);
  }
  /* A day without alert: a dash on the line, not a bar. */
  i.none {
    height: 0;
    background: none;
    border-top: 2px dashed var(--border-strong);
    border-radius: 0;
  }
  .feet {
    display: flex;
    justify-content: space-between;
    margin: var(--s1) 0 0;
    color: var(--muted);
    font-size: var(--t1);
  }
</style>
