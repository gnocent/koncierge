<script lang="ts">
  // The jobs over: in time, how long each took against what was estimated when it started; or as a table. A row opens its job.
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { jobTitle } from '../../lib/actions';
  import type { MoveJob } from '../../lib/api';
  import { bytes, dateTime, duration, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { middle } from '../../lib/moves';
  import type { Picto } from '../../lib/pictos';
  import { router } from '../../lib/router.svelte';
  import { durationAxis, pastJobs, type PastJob } from './past';

  let {
    jobs,
    shown,
    table,
    period,
    href,
    allHref,
  }: {
    jobs: MoveJob[];
    /** The job open. */
    shown?: number;
    table: boolean;
    /** The period asked in the address; none: every job over. */
    period?: [number, number];
    href: (id: number) => string;
    /** Every job over, as a table. */
    allHref: string;
  } = $props();

  const list = $derived(pastJobs(jobs, period));
  const axis = $derived(durationAxis(list.rows));
  const at = (ms: number) => `${(ms / axis.most) * 100}%`;
  const tick = (ms: number) => (ms ? duration(ms).replace(/ 00$/, '') : '0');

  const PICTOS: Record<string, Picto> = { 'placement.drain': 'fence', 'placement.replication': 'copies', 'placement.leaders': 'crown' };
  const picto = (j: MoveJob): Picto => PICTOS[j.kind] ?? 'reassign';
  const title = (j: MoveJob) => jobTitle(j.kind, j.target, j.request);
  const ofAll = (r: PastJob) => t('movesp.of', { n: num(r.done), total: num(r.all) });
  const stateWord = (r: PastJob) => (r.cancelled ? t('movesp.past.cancelled') : r.failed ? tn('movesp.past.failures', r.failed) : t('movesp.past.done'));
  const tipOf = (r: PastJob) =>
    r.estimate ? t('movesp.past.tip', { title: title(r.job), took: duration(r.took), low: duration(r.estimate.low), high: duration(r.estimate.high) }) : `${title(r.job)} : ${duration(r.took)}`;

  let sort = $state('created');
  let down = $state(true);
  const KEYS: Record<string, (r: PastJob) => number> = { created: (r) => r.job.created, took: (r) => r.took, partitions: (r) => r.done, bytes: (r) => r.bytes };
  const sorted = $derived([...list.rows].sort((a, b) => (KEYS[sort](a) - KEYS[sort](b)) * (down ? -1 : 1)));
  const columns = $derived<Column<PastJob>[]>([
    { id: 'what', label: t('movesp.past.job'), text: (r) => title(r.job) },
    { id: 'state', label: t('col.state'), text: stateWord, tone: (r) => (r.failed ? 'bad' : r.cancelled ? 'unk' : 'ok') },
    { id: 'partitions', label: t('col.partitions'), num: true, sort: 'partitions', text: ofAll },
    { id: 'bytes', label: t('movesp.past.copied'), num: true, sort: 'bytes', text: (r) => bytes(r.bytes) },
    { id: 'actor', label: t('movesp.past.actor'), text: (r) => r.job.actor },
    { id: 'created', label: t('movesp.past.date'), sort: 'created', text: (r) => dateTime(r.job.created) },
    { id: 'took', label: t('movesp.past.took'), num: true, sort: 'took', text: (r) => duration(r.took) },
  ]);
</script>

{#snippet pic(j: MoveJob, size: number)}
  <svg width={size} height={size} aria-hidden="true"><DrawPicto name={picto(j)} x={0} y={0} {size} /></svg>
{/snippet}

{#snippet name(r: PastJob)}
  <a class="job" href={href(r.job.id)} title={title(r.job)} aria-current={r.job.id === shown ? 'true' : undefined}>{@render pic(r.job, 16)} <b>{title(r.job)}</b></a>
{/snippet}

{#if period && router.num('at') !== undefined}
  <p class="muted small" data-testid="moves-at-note">{t('move.tl.at', { time: dateTime(period[1]) })}</p>
{/if}

{#if !list.rows.length}
  <p class="muted" data-testid="moves-timeline-empty">{t('movesp.past.none')}</p>
{:else if table}
  <DataTable testid="moves-list" {columns} rows={sorted} {name} cle={(r) => String(r.job.id)} {sort} {down} onsort={(k, d) => ([sort, down] = [k, d])}
    choisi={shown === undefined ? undefined : String(shown)} onchoisi={(k) => router.go(href(Number(k)))}
    rowAttrs={(r) => ({ 'data-testid': `move-row-${r.job.id}`, 'data-state': r.job.state })} />
{:else}
  <div class="time" data-testid="moves-timeline">
    <div class="line heads muted"><span>{t('movesp.past.head')}</span><span>{t('movesp.past.lasted')}</span><span class="moved">{t('movesp.past.moved')}</span></div>
    <ol data-testid="moves-timeline-rows">
      {#each list.rows as r (r.job.id)}
        {@const full = title(r.job)}
        <li data-testid="moves-timeline-row-{r.job.id}" data-state={r.job.state} class:shown={r.job.id === shown}>
          <a class="line" href={href(r.job.id)} title={tipOf(r)} data-testid="moves-job-{r.job.id}" aria-current={r.job.id === shown ? 'true' : undefined}>
            <span class="who">
              {@render pic(r.job, 24)}
              <span><b>{middle(full, 42)}</b><span class="muted">{t('movesp.past.by', { date: dateTime(r.job.created), actor: r.job.actor })}</span></span>
            </span>
            <span class="lane">
              <span class="plot">
                {#each axis.ticks as v (v)}<i class="grid" style:left={at(v)}></i>{/each}
                <i class="bar" class:stopped={r.cancelled} style:width={at(r.took)}></i>
                {#if r.estimate}<i class="guess" style:left={at(r.estimate.low)} style:width={at(r.estimate.high - r.estimate.low)}></i>{/if}
                <b class="took" style:left={at(Math.max(r.took, r.estimate?.high ?? 0))}>{duration(r.took)}</b>
              </span>
            </span>
            <span class="moved">
              <b>{r.done === r.all ? `✓ ${tn('movesp.past.partitions', r.done)}` : ofAll(r)}</b>
              <span class={r.failed ? 'bad' : 'muted'}>{r.cancelled ? `${t('movesp.past.cancelled').toLowerCase()}, ` : r.failed ? `${t('movesp.past.failed', { n: num(r.failed) })}, ` : ''}{bytes(r.bytes)}</span>
            </span>
          </a>
        </li>
      {/each}
    </ol>
    <div class="line axis muted" aria-hidden="true">
      <span></span>
      <span class="lane"><span class="plot">{#each axis.ticks as v (v)}<span style:left={at(v)}>{tick(v)}</span>{/each}</span></span>
    </div>
    <p class="legend muted"><span><i class="key bar"></i>{t('movesp.past.real')}</span><span><i class="key guess"></i>{t('movesp.past.estimated')}</span><span><i class="key bar stopped"></i>{t('movesp.past.stopped')}</span></p>
  </div>
{/if}
{#if list.before > 0}
  <p class="before"><a href={allHref} data-testid="moves-timeline-before">{tn('movesp.past.before', list.before)}</a></p>
{/if}

<style>
  .job {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    color: var(--text);
  }
  .time {
    min-width: 0;
    font-size: var(--t2);
  }
  ol {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s2);
  }
  .line {
    display: grid;
    grid-template-columns: minmax(0, 22rem) minmax(0, 1fr) 10rem;
    align-items: center;
    column-gap: var(--s3);
    padding: 0 var(--s2);
    border: 1px solid transparent;
  }
  a.line {
    min-height: 4rem;
    border-color: var(--border);
    border-radius: var(--r2);
    color: var(--text);
  }
  a.line:hover {
    background: var(--row-hover);
    text-decoration: none;
  }
  .shown a.line {
    border-color: var(--accent);
    box-shadow: inset 0 0 0 1px var(--accent);
  }
  .heads {
    font-size: var(--t1);
    margin-bottom: var(--s1);
  }
  .who {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .who svg {
    flex: none;
  }
  .who > span,
  .moved {
    display: flex;
    flex-direction: column;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .who .muted,
  .moved {
    font-size: var(--t1);
  }
  .moved {
    text-align: right;
    align-items: flex-end;
    font-variant-numeric: tabular-nums;
  }
  .bad {
    color: var(--bad-ink);
  }
  /* The room kept at the right of the lane holds the duration of the longest job. */
  .lane {
    display: block;
    width: calc(100% - 4.5rem);
    align-self: stretch;
  }
  .plot {
    position: relative;
    display: block;
    height: 100%;
    min-height: 1.2rem;
  }
  .grid {
    position: absolute;
    top: 0;
    bottom: 0;
    border-left: 1px solid var(--border);
    opacity: 0.6;
  }
  .bar {
    border: 1px solid var(--rack-n);
    border-radius: var(--r1);
    background: linear-gradient(180deg, color-mix(in srgb, var(--rack-n) 10%, var(--surface)), color-mix(in srgb, var(--rack-n) 40%, var(--surface)));
  }
  .bar.stopped {
    border-color: var(--bad);
    background: repeating-linear-gradient(45deg, color-mix(in srgb, var(--bad) 45%, var(--surface)) 0 2px, var(--surface) 2px 6px);
  }
  .plot .bar {
    position: absolute;
    left: 0;
    top: 50%;
    transform: translateY(-50%);
    height: 1.4rem;
    min-width: 4px;
  }
  .guess {
    border: 1px dashed var(--text);
    border-top: 0;
  }
  .plot .guess {
    position: absolute;
    top: calc(50% - 1.2rem);
    height: 2.4rem;
  }
  .took {
    position: absolute;
    top: 50%;
    transform: translateY(-50%);
    padding-left: var(--s2);
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .axis {
    font-size: var(--t1);
  }
  .axis .plot > span {
    position: absolute;
    top: 0;
    transform: translateX(-50%);
    white-space: nowrap;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  .legend span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .key {
    display: inline-block;
    width: 1.6rem;
    height: 0.7rem;
  }
  .before {
    margin: var(--s2) 0 0;
    font-size: var(--t2);
  }
  @media (max-width: 700px) {
    .line {
      grid-template-columns: minmax(0, 1fr) auto;
      row-gap: var(--s1);
    }
    .lane {
      grid-column: 1 / -1;
      order: 3;
      height: 2.6rem;
    }
    .heads,
    .axis {
      display: none;
    }
  }
</style>
