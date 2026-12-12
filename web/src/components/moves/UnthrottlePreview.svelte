<script lang="ts">
  // The preview of a removal of throttles outside Koncierge: the rate of each broker before and after, the replicas freed of each topic.
  // The notes (copies still under way, rate kept for all brokers) are the ones of the plan, said around this view.
  import type { UnthrottleView } from '../../lib/api';
  import { bytes, num, timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { middle } from '../../lib/moves';

  let { view }: { view: UnthrottleView } = $props();

  const rateOf = (b: { leader?: string; follower?: string }) => bytes(Math.max(Number(b.leader) || 0, Number(b.follower) || 0));
  /** The replicas a list names (`0:1,1:2`), or every one (`*`). */
  const freed = (x: { leader?: string; follower?: string }) => {
    if (x.leader === '*' || x.follower === '*') return t('unthrottle.freedAll');
    return t('unthrottle.freed', { n: num(new Set([...(x.leader ?? '').split(','), ...(x.follower ?? '').split(',')].filter(Boolean)).size) });
  };
</script>

<div data-testid="plan-unthrottle">
  <p class="sum">
    <b>{t('unthrottle.sum', { brokers: tn('outside.brokers', view.brokers.length), topics: tn('outside.topics', view.topics.length) })}</b>
    <span class="muted">{t('unthrottle.sumTail')}</span>
    <span class="muted small">· {t('unthrottle.read', { time: timeOfDay(view.at) })}</span>
  </p>
  {#if view.brokers.length}
    <div class="bn">
      {#each view.brokers as b (b.id)}
        <span class="b1" data-testid="plan-unthrottle-broker" data-broker={b.id}><b>{b.id}</b> <s>{rateOf(b)}/s</s> → <b>{t('unthrottle.rateGone')}</b></span>
      {/each}
    </div>
  {/if}
  {#if view.topics.length}
    <ol class="ob">
      {#each view.topics as x (x.topic)}
        <li data-testid="plan-unthrottle-topic" data-topic={x.topic}>
          <span class="nm">{middle(x.topic, 40)}</span>
          <span class="hb" aria-hidden="true"><i></i></span>
          <span class="v">{freed(x)}</span>
        </li>
      {/each}
    </ol>
  {/if}
  {#if view.clean + view.gone > 0}<p class="muted small">{t('unthrottle.clean', { n: num(view.clean + view.gone) })}</p>{/if}
</div>

<style>
  .sum {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin: var(--s1) 0;
  }
  .bn {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: var(--s1) 0;
    font-size: var(--t1);
  }
  .ob {
    list-style: none;
    margin: var(--s1) 0;
    padding: 0;
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .ob li {
    display: grid;
    grid-template-columns: minmax(0, 13rem) minmax(0, 1fr) minmax(6rem, auto);
    gap: var(--s1) var(--s2);
    align-items: center;
  }
  .hb {
    display: flex;
    height: 11px;
    border-radius: var(--r1);
    overflow: hidden;
    background: var(--layer);
    box-shadow: inset 0 0 0 1px var(--tile-border);
  }
  .hb i {
    display: block;
    width: 100%;
    background: var(--role-follower);
  }
  .nm {
    overflow-wrap: anywhere;
  }
  .v {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .small {
    font-size: var(--t1);
  }
</style>
