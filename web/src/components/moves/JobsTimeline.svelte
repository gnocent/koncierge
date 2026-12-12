<script lang="ts">
  // v34 P4a r6: the jobs of the reassignments on a time axis. One line per job: its title (cut in the middle), the bar of its duration whose full part is the share done, its state
  // (a shape and the word) and a link to its sheet. Up to 50 jobs are listed by the server: the block scrolls in itself past six lines.
  import StatePill from '../frame/StatePill.svelte';
  import { jobTitle } from '../../lib/actions';
  import { num, shortDate } from '../../lib/format';
  import { t, tnk, type Key, type PluralKey } from '../../lib/i18n';
  import { middle } from '../../lib/moves';
  import type { Timeline } from '../../lib/physique/jobs';

  let { timeline, from, to, shown, href, beforeHref }: { timeline: Timeline; from: number; to: number; shown?: number; href: (id: number) => string; beforeHref?: string } = $props();

  const span = $derived(Math.max(1, to - from));
  // The bar is clipped to the period: its left edge and its width, in percent of the axis.
  const place = (start: number, end: number) => {
    const [a, b] = [Math.max(from, start), Math.min(to, end)];
    const left = ((a - from) / span) * 100;
    return { left, width: Math.max(1.5, ((Math.max(a, b) - a) / span) * 100) };
  };
</script>

<div class="timeline" data-testid="moves-timeline">
  <div class="axis muted"><span>{shortDate(from)}</span><span>{shortDate(to)}</span></div>
  {#if timeline.rows.length}
    <ol class="rows" data-testid="moves-timeline-rows">
      {#each timeline.rows as r (r.id)}
        {@const full = jobTitle(r.kind, r.target, r.request)}
        {@const p = place(r.start, r.end)}
        <li class:shown={r.id === shown} data-testid="moves-timeline-row-{r.id}" data-state={r.state}>
          <a class="title" href={href(r.id)} title={full} data-testid="moves-job-{r.id}" aria-current={r.id === shown ? 'true' : undefined}>
            {middle(full, 40)}{#if r.id === shown}<span class="mark" aria-label={t('phys.moves.tl.shown' as Key)} title={t('phys.moves.tl.shown' as Key)}>●</span>{/if}
          </a>
          <span class="track" aria-hidden="true">
            <span class="bar" class:live={r.running} style="left:{p.left}%;width:{p.width}%">
              <span class="fill" style="width:{Math.round((r.part ?? 0) * 100)}%"></span>
            </span>
          </span>
          <StatePill niveau={r.niveau} texte={t(`move.state.${r.state}` as Key)} testid="moves-job-{r.id}-state" />
          <span class="muted pct">{r.part === undefined ? '' : t('phys.moves.tl.done' as Key, { n: num(Math.round(r.part * 100)) })}</span>
        </li>
      {/each}
    </ol>
  {:else}
    <p class="muted" data-testid="moves-timeline-empty">{t('phys.moves.tl.empty' as Key)}</p>
  {/if}
  {#if timeline.before > 0}
    <p class="before">
      {#if beforeHref}<a href={beforeHref} data-testid="moves-timeline-before">{tnk('phys.moves.tl.before' as PluralKey, timeline.before, { n: num(timeline.before) })}</a>
      {:else}<span class="muted" data-testid="moves-timeline-before">{tnk('phys.moves.tl.before' as PluralKey, timeline.before, { n: num(timeline.before) })}</span>{/if}
    </p>
  {/if}
</div>

<style>
  .timeline {
    min-width: 0;
  }
  .axis {
    display: flex;
    justify-content: space-between;
    font-size: var(--t1);
    padding: 0 var(--s1) var(--s1);
  }
  .rows {
    list-style: none;
    margin: 0;
    padding: 0;
    max-height: calc(6 * 2.4rem);
    overflow-y: auto;
  }
  li {
    display: grid;
    grid-template-columns: minmax(8rem, 16rem) minmax(6rem, 1fr) auto 5rem;
    align-items: center;
    column-gap: var(--s3);
    min-height: 2.4rem;
    padding: 0 var(--s1);
    border-radius: var(--r1);
  }
  li.shown {
    background: var(--surface-2, var(--surface));
    outline: 1px solid var(--border-strong);
  }
  .title {
    font-size: var(--t2);
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .mark {
    margin-left: var(--s1);
    font-size: var(--t1);
  }
  .track {
    position: relative;
    height: 0.8rem;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .bar {
    position: absolute;
    top: 0;
    bottom: 0;
    border-radius: var(--r1);
    border: 1px solid var(--border-strong);
    background: var(--surface);
    overflow: hidden;
    box-sizing: border-box;
  }
  .fill {
    display: block;
    height: 100%;
    background: var(--border-strong);
  }
  .pct {
    font-size: var(--t1);
    text-align: right;
  }
  .before {
    margin: var(--s2) 0 0;
    font-size: var(--t2);
  }
  @media (max-width: 700px) {
    li {
      grid-template-columns: 1fr auto;
      row-gap: var(--s1);
      padding-top: var(--s1);
      padding-bottom: var(--s1);
    }
    .track {
      grid-column: 1 / -1;
      order: 3;
    }
  }
</style>
