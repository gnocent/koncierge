<script lang="ts">
  // The objects of the problem taken: for each its name, which leads to its page, then what the problem says of it.
  import Named from '../../../components/frame/Named.svelte';
  import { api } from '../../../lib/api';
  import type { Issue } from '../../../lib/api/home';
  import { windowHelp } from '../../../lib/flow';
  import { duration, num, rate, timeOfDay } from '../../../lib/format';
  import { t, tk, tn } from '../../../lib/i18n';
  import { futureLine, itemPath, itemValue, lagLine, partialLabel, rebalanceLine, retentionLine, stuckLine, unbalancedLine } from '../../../lib/issues';
  import { relativeReading, ruleReading } from '../../../lib/rules';
  import { enc, router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import type { PlaceProps } from '../screen';
  import { linkName } from './problemLink';
  import { kindKey } from '../../../lib/groupFacts';

  interface Props { issue: Issue; at: number; base: string; keep: PlaceProps['keep'] }
  let { issue, at, base, keep }: Props = $props();

  const SHOWN = 5;
  let all = $state(false);
  const items = $derived(issue.items ?? []);
  const shown = $derived(all ? items : items.slice(0, SHOWN));
  const link = (name: string) => {
    const to = itemPath(issue, base, name);
    return { href: keep(to.path, to.query), text: linkName(to.path, name, (id) => t('broker.title', { id })) };
  };

  // Where a stopped consumer group stopped: the messages of its most late topic, read at the click only.
  async function stoppedAt(name: string) {
    const at = router.query.get('at');
    const g = await api.group(decodeURIComponent(base.split('/')[2] ?? ''), name, at ? Number(at) : undefined).catch(() => null);
    const worst = [...(g?.positions ?? [])].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0))[0];
    router.go(worst ? keep(`${base}/t/${enc(worst.topic)}`, { tab: 'messages', group: name }) : keep(`${base}/g/${enc(name)}`));
  }
</script>

<ul class="objects">
  {#each shown as o (`${o.source ?? ''}/${o.for ?? ''}/${o.name}`)}
    <li>
      {#if issue.kind === 'controller_lost'}
        <!-- A controller has no screen. -->
        <b data-testid="issue-controller"><Named text={o.name} /></b>
        {#if o.since}<span data-testid="issue-controller-since">{t('issue.controller_lost.line', { at: timeOfDay(o.since) })}</span>{/if}
      {:else if issue.kind === 'collection_partial'}
        <!-- An error, not an object: what could not be read, the text of the broker in the bubble. -->
        <b use:tip={o.name} data-testid="issue-partial-line">{partialLabel(o.name)}</b>
      {:else}
        {@const to = link(o.name)}
        <a href={to.href} use:tip={o.name}><b><Named text={to.text} /></b>&nbsp;↗</a>
        {#if issue.kind === 'rule_crossed'}
          {@const rel = relativeReading(issue, o)}
          {#if rel}
            <span data-testid="issue-reading" data-relative><strong>{rel.value}</strong>{#if rel.slice}{' '}<span class="in" data-testid="issue-reading-window" title={windowHelp('slice')}>{rel.slice}</span>{/if} {rel.against}</span>
          {:else if o.reading !== undefined}<span data-testid="issue-reading">{ruleReading(issue, o.reading)}</span>
          {:else if issue.rule?.vs}<span data-testid="issue-awaiting">{t('rule.rel.awaiting')}</span>{/if}
        {:else if issue.kind === 'producer_silent'}
          <span data-testid="issue-silent-line">{t('issue.producer_silent.line', { d: duration(o.value ?? 0), silence: duration(o.silence_ms ?? 0), rate: rate(o.reading ?? 0) })}</span>
        {:else if issue.kind === 'future_timestamp'}
          <span data-testid="issue-future-line">{futureLine(o)}</span>
        {:else if issue.kind === 'group_rebalancing'}
          <span data-testid="issue-rebalance-line">{rebalanceLine(o)}</span>
        {:else if issue.kind === 'retention_risk' && retentionLine(o)}
          <span data-testid="issue-retention-line">{retentionLine(o)}</span>
        {:else if issue.kind === 'group_stuck'}
          <span data-testid="issue-stuck-line">{stuckLine(o, at)}</span>
        {:else if issue.kind === 'members_unbalanced'}
          <span data-testid="issue-unbalanced-line">{unbalancedLine(o)}</span>
        {:else if issue.kind === 'stopped_with_lag' && o.verdict}
          <span><span data-testid="issue-verdict" data-verdict={o.verdict}>{tk(kindKey(o.verdict), {}, o.verdict)}</span>{o.value !== undefined ? ` · ${itemValue(issue, o.value)}` : ''}</span>
        {:else if itemValue(issue, o.value)}
          <span>{itemValue(issue, o.value)}</span>
        {/if}
        {#if (issue.kind === 'growing_lag' || issue.kind === 'group_late' || issue.kind === 'stopped_with_lag' || issue.kind === 'retention_risk') && lagLine(o, at)}
          <span data-testid="issue-lag-line" data-trend={o.trend}>{lagLine(o, at)}</span>
        {/if}
        {#if issue.kind === 'stopped_with_lag'}<button type="button" data-testid="issue-stopped-messages" onclick={() => stoppedAt(o.name)}>{t('issue.stopped.messages')} ↗</button>{/if}
      {/if}
    </li>
  {/each}
</ul>
{#if !all && items.length > SHOWN}
  <button type="button" aria-expanded="false" data-testid="issue-more" onclick={() => (all = true)}>{tn('issue.others', items.length - SHOWN)}</button>
{/if}
{#if issue.total > items.length}<p data-testid="issue-total">{t('issue.total', { n: num(issue.total) })}</p>{/if}

<style>
  ul {
    margin: var(--s1) 0 var(--s2) var(--s3);
    padding: 0;
    list-style: none;
  }
  li {
    margin-bottom: var(--s2);
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  li > b,
  li > a {
    display: block;
  }
  li > span {
    display: block;
    font-size: var(--t1);
    color: var(--muted);
  }
  .in {
    white-space: nowrap;
  }
  button {
    margin: 0 0 var(--s1) var(--s3);
    padding: 0;
    border: 0;
    background: none;
    font-family: inherit;
    font-size: var(--t2);
    color: var(--accent);
    cursor: pointer;
  }
  li button {
    margin: 0;
    font-size: var(--t1);
  }
  p {
    margin: 0 0 var(--s2) var(--s3);
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
