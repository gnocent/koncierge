<script lang="ts">
  // How the group rebalanced over the last hour, under the figures of its page: the number (changes of
  // assignment for a group of the consumer protocol, KIP-848, where one restart makes 2) with the longest, a link to
  // the history of the group that lists them, and a banner when the group is in the problem group_rebalancing.
  // Nothing is drawn when the server does not know (a view at a date); a calm group says 0 in 1 h, without a banner.
  import type { RebalanceSummary } from '../lib/api';
  import { duration } from '../lib/format';
  import { t } from '../lib/i18n';
  import { enc, router } from '../lib/router.svelte';

  // part: the whole (default), the count alone, or the banner alone (the page lifts it above the thread); inline: the figure on one line, no card, for a header (the banner stays).
  let { rebalances, base, now, part = 'all' }: { rebalances: RebalanceSummary | undefined; base: string; now: number; part?: 'all' | 'count' | 'banner' | 'inline' } = $props();

  const epoch = $derived(rebalances?.source === 'epoch');
  const problem = $derived(!!rebalances?.over); // the server judges (diag/rebalance.go), the page only says it
  const history = $derived(`${base}/g/${enc(router.route.params.group ?? '')}?view=topics&sub=curves`);
  const last = $derived(rebalances?.last ? t('group.ago', { d: duration(now - rebalances.last) }) : '');
</script>

{#if rebalances}
  {#if part !== 'banner'}
  <div class="strip" class:panel={part !== 'inline'} class:inline={part === 'inline'} data-testid="group-rebalances" data-source={rebalances.source}>
    <div class="figure" class:warn={problem}>
      <b data-testid="group-rebalances-count">{t('group.rebalances.count', { n: rebalances.count })}</b>
      <span>{t(epoch ? 'group.rebalances.label.epoch' : 'group.rebalances.label')}</span>
      {#if rebalances.longest_ms > 0}<small>{t('group.rebalances.longest', { d: duration(rebalances.longest_ms) })}</small>{/if}
    </div>
    <a class="go" href={history} data-testid="group-rebalances-history">{t('group.rebalances.history')}</a>
  </div>
  {/if}
  {#if problem && part !== 'count' && part !== 'inline'}
    <div class="banner warn" data-testid="group-rebalances-banner">
      <b>{t(epoch ? 'group.rebalances.banner.epoch' : 'group.rebalances.banner', { n: rebalances.count })}</b>{#if rebalances.longest_ms > 0}, {t('group.rebalances.longest', { d: duration(rebalances.longest_ms) })}{/if}{#if last}, {t('group.rebalances.last', { ago: last })}{/if}.
      {#if rebalances.top_member}
        {t('group.rebalances.culprit', { id: rebalances.top_member, n: rebalances.top_member_moves ?? 0 })}
      {/if}
    </div>
  {/if}
{/if}

<style>
  .strip {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s5);
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
  }
  .figure small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .figure.warn b {
    color: var(--warn-ink);
  }
  .go {
    font-size: var(--t1);
  }
  .strip.inline {
    padding: 0;
    margin: 0 0 0 auto;
    flex-wrap: nowrap;
    white-space: nowrap;
  }
</style>
