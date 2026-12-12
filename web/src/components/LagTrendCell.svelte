<script lang="ts">
  // The slope of a lag in a cell: the arrow and the net speed first, then its base, the bubble gives it in messages per second. Never an
  // invented figure: a speed not measured says so, and a group up to date says it is. The colour is that of the slope, red for a rise
  // (with the group's health in mind: a healthy group keeps a neutral arrow), blue for a fall, never an alert colour for what is not measured.
  import type { CatchUp, LagContext } from '../lib/api';
  import { coincidesView, trendView } from '../lib/lagtrendText';
  import { t } from '../lib/i18n';
  import { tip } from '../lib/tip';

  // `unreadable`: the positions of the group cannot be read (the right DESCRIBE is missing): nothing is said of its slope, never a 0.
  // `staleAt`: the reading is older than it should be; the bubble dates it, and nothing is extrapolated from it.
  // `context`: what coincides with the rise of a group to deal with (live only): a coincidence, never a cause, or why no habit is known.
  let {
    catchup,
    health,
    now,
    testid = 'org-group-trend',
    unreadable = false,
    staleAt,
    context,
  }: { catchup: CatchUp | undefined; health?: string; now: number; testid?: string; unreadable?: boolean; staleAt?: string; context?: LagContext } = $props();
  const v = $derived(unreadable ? { kind: 'unmeasured' as const, arrow: '', main: '—', sub: t('lagtrend.state.unreadable'), tip: '' } : trendView(catchup, now));
  const bubble = $derived([v?.tip, staleAt ? t('lagtrend.state.staleTip', { at: staleAt }) : ''].filter(Boolean).join('\n') || undefined);
  const calm = $derived(health === 'ok');
  const co = $derived(unreadable ? undefined : coincidesView(context, catchup?.topic));
</script>

{#if !v}
  —
{:else}
  <span class="lt {v.kind}" class:calm data-testid={testid} data-trend={v.kind} use:tip={bubble}>
    <b>{#if v.arrow}<span class="ar" aria-hidden="true">{v.arrow}</span> {/if}{v.main}</b>
    {#if v.sub}<span class="sub">{v.sub}</span>{/if}
  </span>
  <!-- Beside the slope, not inside it: the bubble of the slope answers on its whole surface. -->
  {#if co}<span class="sub co" data-testid="org-group-coincides" use:tip={t('lagtrend.co.help')}><b>{co.tag}</b> {co.text}</span>{/if}
{/if}

<style>
  .lt {
    display: inline-block;
    vertical-align: top;
    max-width: 8rem;
  }
  .lt b {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .sub {
    display: block;
    font-size: var(--t1);
    color: var(--muted);
    white-space: normal;
    min-width: 5rem;
    max-width: 8rem;
  }
  .rising:not(.calm) b {
    color: var(--bad-ink);
  }
  .falling b {
    color: var(--accent);
  }
  .stable:not(.calm) b {
    color: var(--warn-ink);
  }
  .co b {
    display: inline;
    font-weight: 600;
    color: var(--text);
  }
  .unmeasured b,
  .up_to_date b {
    font-weight: 500;
    color: var(--muted);
  }
</style>
