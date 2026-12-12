<script lang="ts">
  // What lies under a dot, a pile or a stroke of the ribbon (v33, lot D4a, step 31): each element with its time, its kind, who did it and,
  // for a change, its old and new values. Time and distance only: no element is said to have caused another.
  import { markLinks } from '../lib/marksLinks';
  import AnnotationCard from './AnnotationCard.svelte';
  import { marksOf, valuesOf, whenKind, MARK_COLOURS, type Mark } from '../lib/marks';
  import type { Entry } from '../lib/ribbon';
  import { aclWords, markTitle } from '../lib/markTitle';
  import { dateTime, duration, timeOfDay } from '../lib/format';
  import { t, tn } from '../lib/i18n';

  let { entries, cluster, gestures, onclose, onchanged }: { entries: Entry[]; cluster: string; gestures: boolean; onclose: () => void; /** An annotation of a card was changed or removed. */ onchanged?: () => void } = $props();

  const mark = (e: Entry): Mark | undefined => marksOf({ items: [e.item] }, 'near')[0];
  const title = (e: Entry) => markTitle(e.kind, e.item.type ?? '', e.item.details);
  const word = (key: string, v: string) => (key.endsWith('.ms') && /^\d+$/.test(v) && Number(v) > 0 ? duration(Number(v)) : v);
  const when = (e: Entry) => {
    const k = whenKind({ source: e.item.source, at: e.at, from: e.from, ongoing: e.item.ongoing === true });
    return k === 'instant' ? timeOfDay(e.at, true) : k === 'since' ? t('marks.since', { from: timeOfDay(e.from || e.at) }) : t(k === 'between' ? 'marks.between' : 'marks.span', { from: timeOfDay(e.from), to: timeOfDay(e.at) });
  };
</script>

<div class="item" data-testid="act-item" data-count={entries.length}>
  {#if entries.length > 1}
    <h4>{t('act.items', { count: tn('before.count', entries.length), from: dateTime(entries[0].at), to: dateTime(entries[entries.length - 1].at) })}</h4>
  {/if}
  <ul>
    {#each entries as e (e.key)}
      {@const m = mark(e)}
      <li data-testid="act-item-row" data-kind={e.kind}>
        <span class="dot" style:--c={MARK_COLOURS[e.kind]}></span>
        <span class="when">{when(e)}</span>
        <b>{title(e)}</b>
        <span class="muted">{e.item.object.name}</span>
        {#if e.item.actor || e.item.author}<span class="muted">{t('marks.by', { who: e.item.actor || e.item.author || '' })}</span>{/if}
        {#if e.item.covers}<span class="muted" data-testid="act-item-covers">{aclWords(e.item.covers)}</span>{/if}
        {#if (e.kind === 'note' || e.kind === 'declared') && e.item.ref}<span class="card"><AnnotationCard {cluster} id={e.item.ref} {onchanged} /></span>{/if}
        {#if m}
          {#each markLinks(m, cluster, gestures) as l (l.id)}<a href={l.href} data-testid={`act-item-link-${l.id}`}>{t(l.label)}</a>{/each}
        {/if}
        {#if m && valuesOf(m)}
          {@const v = valuesOf(m)!}
          <span class="ba" data-testid="act-item-values"><span>{word(v.key, v.old)}</span> → <span>{word(v.key, v.now)}</span>{#if v.key} <span class="muted mono">{v.key}</span>{/if}</span>
        {/if}
      </li>
    {/each}
  </ul>
  <p class="muted small">{t('marks.nearTime')}</p>
  <button onclick={onclose} data-testid="act-item-close">{t('rail.close')}</button>
</div>

<style>
  .item {
    display: grid;
    gap: var(--s1);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
  }
  h4,
  p {
    margin: 0;
  }
  ul {
    display: grid;
    gap: var(--s1);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    align-items: baseline;
  }
  .dot {
    width: 0.7rem;
    height: 0.7rem;
    border-radius: 50%;
    background: var(--c);
  }
  .when {
    font-variant-numeric: tabular-nums;
  }
  .card {
    flex-basis: 100%;
  }
  .small {
    font-size: var(--t1);
  }
  button {
    justify-self: start;
  }
</style>
