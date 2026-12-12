<script lang="ts">
  // In a simulation, the topics hit take the place of "what is wrong".
  import type { Exposure } from '../lib/api';
  import { num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { tip } from '../lib/tip';
  import Icon from './Icon.svelte';
  import Info from './Info.svelte';

  let { exposure }: { exposure: Exposure } = $props();

  const topics = $derived(exposure.topics ?? []);
  const tone = $derived(exposure.offline > 0 ? 'severe' : exposure.under_min_isr > 0 ? 'warn' : 'good');
  const verdict = $derived.by(() => {
    const lines: string[] = [];
    if (exposure.offline > 0) lines.push(tn('sim.verdict.offline', exposure.offline));
    if (exposure.under_min_isr > 0) lines.push(tn('sim.verdict.min', exposure.under_min_isr));
    return lines.length ? lines.join(' ') : t('sim.verdict.safe');
  });
</script>

<section class="panel sim" aria-label={t('sim.topics')} data-testid="sim-panel">
  <div class="verdict {tone}" data-testid="sim-verdict">
    <span class="mark"><Icon name={tone === 'good' ? 'check' : tone === 'severe' ? 'cross' : 'losses'} size={20} /></span>
    <p>{verdict}</p>
  </div>
  <h2>{t('sim.topics')} <span class="count">{num(exposure.topics_total)}</span> <Info text={t('sim.topicHelp')} /></h2>
  {#if topics.length}
    <div class="columns muted" aria-hidden="true">
      <span>{t('sim.colOffline')}</span>
      <span>{t('sim.colMin')}</span>
      <span>{t('sim.colReplicated')}</span>
    </div>
    <ul>
      {#each topics as tp (tp.name)}
        <li data-testid="sim-topic">
          <span class="name" use:tip={tp.name}>{tp.name}</span>
          <span class="cells">
            <span class="n bad" class:zero={!tp.offline}>{tp.offline ? num(tp.offline) : '·'}</span>
            <span class="n warn" class:zero={!tp.under_min_isr}>{tp.under_min_isr ? num(tp.under_min_isr) : '·'}</span>
            <span class="n" class:zero={!tp.under_replicated}>{tp.under_replicated ? num(tp.under_replicated) : '·'}</span>
          </span>
        </li>
      {/each}
    </ul>
    {#if exposure.topics_total > topics.length}<p class="more">{tn('issue.others', exposure.topics_total - topics.length)}</p>{/if}
  {:else}
    <p class="none muted">{t('sim.noTopic')}</p>
  {/if}
</section>

<style>
  .sim {
    display: flex;
    flex-direction: column;
    width: 100%;
    max-height: var(--panel-max, none);
    overflow: hidden;
  }
  .verdict {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    padding: var(--s2) var(--s3);
    border-bottom: 1px solid var(--border);
  }
  .verdict p {
    margin: 0;
    font-weight: 500;
    line-height: 1.35;
  }
  .mark {
    display: inline-flex;
    flex: none;
  }
  .good .mark {
    color: var(--ok);
  }
  .warn .mark {
    color: var(--warn);
  }
  .severe .mark {
    color: var(--bad);
  }
  h2 {
    margin: 0;
    padding: var(--s2) var(--s3) var(--s1);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .count {
    font-variant-numeric: tabular-nums;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0 var(--s3) var(--s2);
    overflow-y: auto;
    min-height: 0;
  }
  li {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: var(--s2);
    align-items: baseline;
    padding: var(--s1) 0;
    border-bottom: 1px solid var(--tile-border);
  }
  li:last-child {
    border-bottom: none;
  }
  .name {
    font-family: var(--mono);
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .columns {
    display: grid;
    grid-template-columns: repeat(3, 3.1rem);
    justify-content: end;
    padding: 0 var(--s3) var(--s1);
    font-size: var(--t1);
    line-height: 1.15;
    text-align: right;
  }
  .cells {
    display: grid;
    grid-template-columns: repeat(3, 3.1rem);
    text-align: right;
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .n.bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .n.warn {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .n.zero {
    color: var(--muted);
    font-weight: 400;
  }
  .more,
  .none {
    margin: 0;
    padding: var(--s1) var(--s3) var(--s2);
    color: var(--muted);
  }
</style>
