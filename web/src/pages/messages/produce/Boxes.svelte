<script lang="ts">
  // The messages once checked: one box each, with what the server or Kafka said of it. A message without an answer is never offered to be
  // sent again here: it is read at the end of its partition first.
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import { t } from '../../../lib/i18n';

  export interface BoxItem {
    key: string;
    sub: string;
    place: string;
    state: 'ok' | 'written' | 'refused' | 'unknown';
    /** The message or the end of its partition, to read. */
    href?: string;
    link?: string;
    testid: string;
  }
  let { items, height }: { items: BoxItem[]; height: number } = $props();
</script>

<ul class:low={items.length > 5} data-testid="produce-checked">
  {#each items as b, i (i)}
    <li class={b.state} style:height={`${height}px`} data-testid={b.testid} data-state={b.state}>
      <CurveIcon name="messages" size={22} />
      <span class="what">
        <b title={b.key}>{b.key}</b>
        {#if b.state === 'unknown'}
          <small data-testid={`produce-result-maybe-${i}`} title={b.sub}>{b.sub}</small>
        {:else if b.state === 'refused'}
          <small data-testid={`produce-result-error-${i}`} title={b.sub}>{b.sub}</small>
        {:else}
          <small title={b.sub}>{b.sub}</small>
        {/if}
      </span>
      {#if b.href && b.state === 'unknown'}
        <a href={b.href} data-testid={`produce-result-check-${i}`}>{b.link}</a>
      {:else if b.href}
        <a href={b.href} data-testid={`produce-result-read-${i}`}>{b.link}</a>
      {/if}
      {#if b.place}<b class="place">{b.place}</b>{/if}
      {#if b.state === 'unknown'}
        <b class="doubt" aria-hidden="true">?</b>
      {:else}
        <svg class="mark" viewBox="-10 -10 20 20" width="20" height="20" aria-hidden="true"><circle r="9" /><path d={b.state === 'refused' ? 'M-3.5-3.5l7 7m0-7l-7 7' : 'M-4 0l3 3.5 5.5-6.5'} /></svg>
      {/if}
    </li>
  {/each}
</ul>

<style>
  ul {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  ul.low {
    gap: var(--s1);
  }
  li {
    box-sizing: border-box;
    flex: none;
    display: flex;
    align-items: center;
    gap: var(--s3);
    padding: 0 var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
  }
  li.refused {
    border: 2px solid var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  li.unknown {
    border: 2px dashed var(--warn);
    background: color-mix(in srgb, var(--warn) 8%, var(--surface));
  }
  .what {
    display: flex;
    flex: 1;
    flex-direction: column;
    /* The key stays readable beside a long place: the place takes a second line first. */
    min-width: 5em;
  }
  .what b,
  .what small {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .what small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .refused small {
    color: var(--bad-ink);
  }
  .unknown small,
  .doubt {
    color: var(--warn-ink);
  }
  .place {
    text-align: right;
  }
  .doubt {
    width: 20px;
    text-align: center;
    font-size: var(--t3);
  }
  .mark {
    flex: none;
  }
  .mark circle {
    fill: color-mix(in srgb, var(--ok) 14%, var(--surface));
    stroke: var(--ok);
    stroke-width: 1.4;
  }
  .mark path {
    fill: none;
    stroke: var(--ok);
    stroke-width: 2;
    stroke-linecap: round;
  }
  .refused .mark circle {
    fill: var(--surface);
    stroke: var(--bad);
  }
  .refused .mark path {
    stroke: var(--bad);
  }
</style>
