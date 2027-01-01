<script lang="ts">
  // The preview of a cancel of reassignments outside Koncierge: how many partitions go back, where one goes, what is left and why.
  // The notes (what is lost, the tool that can start again) are the ones of the plan, said by the preview around this view.
  import type { CancelView } from '../../lib/api';
  import { bytes, num, timeOfDay } from '../../lib/format';
  import { t, tk } from '../../lib/i18n';
  import { middle } from '../../lib/moves';
  import Info from '../Info.svelte';

  let { view }: { view: CancelView } = $props();

  const left = $derived(view.asked - view.partitions);
  const example = $derived.by(() => {
    for (const x of view.topics) if (x.parts[0]) return { topic: x.topic, ...x.parts[0] };
    return null;
  });
  const list = (l: number[]) => `[${l.join(' ')}]`;
  const reasons = $derived.by(() => {
    const out = new Map<string, string[]>();
    for (const l of view.left ?? []) out.set(l.reason, [...(out.get(l.reason) ?? []), `${l.topic}/${l.partition}`]);
    return [...out];
  });
</script>

<div class="cancel" data-testid="plan-cancel">
  <p class="sum" data-testid="plan-cancel-sum">
    <b>{t('cancel.sum', { n: num(view.partitions) })}</b>
    <span class="muted">{t('cancel.sumOf', { asked: num(view.asked), left: num(left) })}</span>
    {#if view.sized && view.copied > 0}<span>· {t('cancel.copied', { size: bytes(view.copied) })}</span>{/if}
    <span class="muted small">· {t('cancel.read', { time: timeOfDay(view.at) })}</span>
  </p>
  <ol class="ob">
    {#each view.topics as x (x.topic)}
      <li data-testid="plan-cancel-topic" data-topic={x.topic}><span class="nm">{middle(x.topic, 40)}</span>{#if x.sized && x.to_copy > 0}
          <span class="hb" data-testid="plan-cancel-bar" aria-hidden="true"><i class="c" style="width:{Math.min(100, (x.copied / x.to_copy) * 100)}%"></i><i class="g" style="width:{Math.max(0, 100 - (x.copied / x.to_copy) * 100)}%"></i></span>
          <span class="v">{t('cancel.topicBytes', { n: num(x.partitions), copied: bytes(x.copied), total: bytes(x.to_copy) })}</span>
        {:else}
          <span class="muted small" data-testid="plan-cancel-nosize">{t('cancel.sizeUnknown')}</span>
          <span class="v">{t('cancel.topicParts', { n: num(x.partitions) })}</span>
        {/if}</li>
    {/each}
  </ol>
  {#if view.topics_total > view.topics.length}<p class="muted small">{t('cancel.topicsMore', { n: num(view.topics_total - view.topics.length) })}</p>{/if}
  {#if example}
    <p class="small" data-testid="plan-cancel-example">
      {t('cancel.example', { topic: example.topic, partition: example.partition, now: list(example.now), back: list(example.back) })}
      <Info text={t('cancel.orderInfo')} />
    </p>
  {/if}
  {#each reasons as [reason, names] (reason)}
    <p class="muted small" data-testid="plan-cancel-left" data-reason={reason}>{tk(`cancel.left.${reason}`, {}, reason)}&nbsp;: {names.slice(0, 10).join(', ')}{names.length > 10 ? ` +${num(names.length - 10)}` : ''}</p>
  {/each}
</div>

<style>
  .sum {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin: var(--s1) 0;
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
    height: 100%;
  }
  .hb i.c {
    background: #6a5acd;
  }
  .hb i.g {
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
