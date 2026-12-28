<script lang="ts">
  // Before « Lire »: the day of production with the slice chosen, the partitions and their racks, and who reads them.
  // All from the collection: what it does not say is said, in grey.
  import type { ClusterMap } from '../../../lib/api';
  import type { ReadEstimate, TopicLog } from '../../../lib/api/messages';
  import type { TopicDetail, TopicTimeline } from '../../../lib/api/topics';
  import { bytes, duration, num, shortTime } from '../../../lib/format';
  import { rackTint, TINTS } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import type { Mode } from '../../../lib/messages/address';
  import { router } from '../../../lib/router.svelte';
  import type { again } from '../../../lib/again.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import { tip } from '../../../lib/tip';
  import { byRack, readersOf, sliceOf } from './before';
  import { dateAt, dayOf, fromDate, hoursOf, shapeOf } from './what';
  import { reading } from '../../../lib/readout';
  import { dayRead } from '../../../components/messages/dayRead';

  let { log, detail, map, timeline, estimate, lasts, mode, chosenParts, from, ag }: {
    log: TopicLog;
    detail: TopicDetail | null;
    map: ClusterMap | null;
    /** Null while asked; false when it could not be had. */
    timeline: TopicTimeline | null | false;
    estimate: ReadEstimate | null;
    /** ms; null: not known. */
    lasts: number | null;
    mode: Mode;
    chosenParts?: Set<number>;
    from: number | undefined;
    /** The clicks on the boxes (see lib/again.svelte.ts): the first chooses, the second narrows the sentence. */
    ag: ReturnType<typeof again>;
  } = $props();

  const chosen = $derived(router.query.get('lu'));

  /** The cells of a rack that are drawn; the others are counted. */
  const CELLS = 24;
  const H = 120;
  const TOP = 20;
  let width = $state(0);
  const day = $derived(timeline ? dayOf(timeline, chosenParts) : null);
  const shape = $derived(day && width ? shapeOf(day, width, H - TOP) : null);
  const slice = $derived(day && width ? sliceOf(mode, day, lasts, from, width) : null);
  // A click writes the date in the sentence; the reading stays on « Lire ».
  function choose(e: MouseEvent) {
    if (!day) return;
    const box = (e.currentTarget as SVGElement).getBoundingClientRect();
    const at = dateAt(day, e.clientX - box.left, box.width);
    if (at !== null) router.set(fromDate(at), false);
  }

  const racks = $derived(new Map((map?.racks ?? []).flatMap((r) => r.machines.flatMap((m) => m.brokers.map((b) => [b.id, r.name || null] as const)))));
  const names = $derived((map?.racks ?? []).map((r) => r.name).filter(Boolean));
  const zones = $derived(byRack((detail?.partitions ?? []).filter((p) => !chosenParts || chosenParts.has(p.id)), racks));
  const readers = $derived(readersOf(log.partitions));
  const said = $derived(
    [lasts === null ? '' : t('mread.before.lasts', { d: duration(lasts) }), estimate?.bytes === undefined ? '' : `≈ ${bytes(estimate.bytes)}`, estimate ? t('mread.before.atMost', { d: duration(estimate.duration_ms) }) : ''].filter(Boolean).join(', '),
  );
</script>

<div class="before" data-testid="messages-before">
  <p><b>{said || t('mread.before.label')}</b> <span class="muted">{t('mread.before.untouched')}</span></p>

  <div class="day" data-anchor="quand" bind:clientWidth={width}>
    {#if day && shape}
      <p class="muted"><b>{num(day.produced)}</b> {t('mread.panel.produced')}</p>
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions (the date field of the sentence says the same by the keyboard) -->
      <svg {width} height={H + 20} role="img" aria-label={t('mread.before.label')} onclick={choose} use:reading={{ n: day.total.length, x0: 0, x1: width, top: TOP, bottom: H, read: dayRead(day, t('mread.panel.produced')) }} data-testid="messages-before-day">
        <defs>
          <linearGradient id="before-fill" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity="0.12" /><stop offset="1" stop-color="var(--series-1)" stop-opacity="0.45" /></linearGradient>
          <linearGradient id="before-slice" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-2)" stop-opacity="0.9" /><stop offset="1" stop-color="var(--series-2)" stop-opacity="0.35" /></linearGradient>
          <pattern id="before-hole" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><line x1="0" y1="0" x2="0" y2="7" stroke="var(--border-strong)" stroke-width="2" /></pattern>
        </defs>
        {#each shape.holes ?? [] as [x0, x1] (x0)}<rect x={x0} y={TOP} width={x1 - x0} height={H - TOP} fill="url(#before-hole)"><title>{t('mread.panel.hole')}</title></rect>{/each}
        <g transform={`translate(0 ${TOP})`}>{#each shape as run (run.line)}<path d={run.area} fill="url(#before-fill)" /><path class="line" d={run.line} data-curve="produced" />{/each}</g>
        {#if slice}
          {@const w = Math.max(4, slice[1] - slice[0])}
          {@const x = Math.min(slice[0], width - w)}
          <rect {x} y={TOP - 4} width={w} height={H - TOP + 4} fill="url(#before-slice)" data-testid="messages-before-slice" />
          <text class="said" x={x > width / 2 ? x + w : x} y={TOP - 7} text-anchor={x > width / 2 ? 'end' : 'start'}>{mode === 'last' && lasts !== null ? t('mread.before.here', { d: duration(lasts) }) : t('mread.before.from')}</text>
        {/if}
        {#each hoursOf(day, width) as h (h.x)}<text class="hour" x={h.x} y={H + 16} text-anchor="middle">{shortTime(h.at)}</text>{/each}
        <text class="said" x={width} y={H + 16} text-anchor="end">{t('mread.panel.now')}</text>
      </svg>
    {:else}
      <p class="muted">{t(timeline === null ? 'mread.before.collecting' : 'mread.before.noDay')}</p>
    {/if}
  </div>

  <div class="two">
    <section data-anchor="partitions">
      <h4>{t('mread.before.partitions')}</h4>
      {#if !detail?.partitions}
        <p class="muted">{t('mread.before.collecting')}</p>
      {:else}
        <div class="zones">
          {#each zones as z (z.rack)}
            <div class="zone" style:--tint={z.rack === null ? 'var(--border-strong)' : TINTS[rackTint(z.rack, names)]}>
              <b>{z.rack ?? t('mread.before.rackUnread')}</b>
              {#each z.partitions.slice(0, CELLS) as p (p.id)}
                {@const lu = `partition:${p.id}`}
                <button type="button" class="cell" class:on={chosen === lu} aria-pressed={chosen === lu} onclick={() => ag.pick(lu)} data-testid={`messages-before-part-${p.id}`}>
                  <i>p{p.id}</i> <small>{p.broker === null ? t('mread.before.noLeader') : t('mread.before.leader', { n: p.broker })}</small>
                  {#if ag.opens(lu)}<span class="glass" use:tip={t('mread.before.againPart', { n: p.id })} data-testid="messages-before-glass"><svg width="20" height="20" aria-hidden="true"><Loupe x={10} y={10} /></svg></span>{/if}
                </button>
              {/each}
              {#if z.partitions.length > CELLS}<small class="muted">{tn('mread.before.more', z.partitions.length - CELLS, { n: num(z.partitions.length - CELLS) })}</small>{/if}
            </div>
          {/each}
        </div>
      {/if}
    </section>
    <section data-anchor="lecteurs">
      <h4>{t('mread.before.readers')}</h4>
      {#each readers as g (g.group)}
        {@const lu = `group:${g.group}`}
        <button type="button" class="reader" class:unknown={g.unread === null} class:on={chosen === lu} aria-pressed={chosen === lu} onclick={() => ag.pick(lu)} data-testid={`messages-before-reader-${g.group}`}>
          <b title={g.group}>{g.group}</b>
          <span>{g.unread === null ? t('mread.before.unknown') : g.unread ? tn('mread.before.ahead', g.unread, { n: num(g.unread) }) : t('mread.before.upToDate')}</span>
          {#if ag.opens(lu)}<span class="glass" use:tip={t('mread.before.againGroup')} data-testid="messages-before-glass"><svg width="20" height="20" aria-hidden="true"><Loupe x={10} y={10} /></svg></span>{/if}
        </button>
      {:else}
        <p class="muted">{t(log.groups_incomplete ? 'mread.top.groupsMissing' : 'mread.before.none')}</p>
      {/each}
      {#if readers.length && log.groups_incomplete}<p class="muted">{t('mread.top.groupsMissing')}</p>{/if}
    </section>
  </div>
</div>

<style>
  .before {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    padding: var(--s3);
  }
  p,
  h4 {
    margin: 0;
  }
  h4 {
    margin-bottom: var(--s2);
    font-size: var(--t2);
  }
  svg {
    cursor: pointer;
    display: block;
    font-size: var(--t1);
  }
  .line {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.6;
  }
  .said {
    fill: var(--text);
    font-weight: 600;
  }
  .hour {
    fill: var(--muted);
  }
  .two {
    display: grid;
    grid-template-columns: minmax(0, 3fr) minmax(0, 2fr);
    gap: var(--s3);
  }
  .zones {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: var(--s2);
  }
  .cell {
    position: relative;
    display: block;
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    text-align: left;
    cursor: pointer;
  }
  .cell.on i,
  .reader.on {
    border-color: var(--series-2);
    box-shadow: 0 0 0 1px var(--series-2);
  }
  .glass {
    display: inline-flex;
    vertical-align: middle;
  }
  .zone {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: var(--s1);
    min-width: 9rem;
    padding: var(--s2);
    border-left: 3px solid var(--tint);
    border-radius: var(--r2);
    background: linear-gradient(90deg, color-mix(in srgb, var(--tint) 14%, transparent), transparent);
    font-size: var(--t1);
  }
  i {
    display: inline-block;
    min-width: 2.6rem;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    font-style: normal;
    text-align: center;
  }
  small {
    font-size: var(--t1);
    color: var(--muted);
  }
  .reader {
    width: 100%;
    box-sizing: border-box;
    background: none;
    color: inherit;
    text-align: left;
    cursor: pointer;
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: var(--s2);
    margin-bottom: var(--s2);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-left: 3px solid var(--series-2);
    border-radius: var(--r2);
  }
  .reader b {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .unknown {
    border-left-color: var(--border-strong);
    color: var(--muted);
  }
  @media (max-width: 900px) {
    .two {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
