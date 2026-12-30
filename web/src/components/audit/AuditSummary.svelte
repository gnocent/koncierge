<script lang="ts">
  // What the journal counts under its filters (GET /audit/summary): the strip of time (a click on a column narrows the period) and the
  // bars of who and where (a click on a bar keeps it). It counts what the list lists, and says when it cannot: a text search, a period
  // longer than the counts bear, a cluster whose changes were not counted. The list never waits for it.
  import Icon from '../Icon.svelte';
  import type { AuditSummary } from '../../lib/api';
  import { columnBounds, slotsOf, whoOf, type AuditFilters } from '../../lib/audit';
  import { dateTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import Info from '../Info.svelte';

  let {
    summary,
    filters,
    onchange,
    fixedCluster = false,
    me = '',
    nameOf,
    readers = false,
    part = 'time',
    flush = false,
  }: {
    summary: AuditSummary;
    filters: AuditFilters;
    onchange: (f: AuditFilters) => void;
    /** The page is the journal of one cluster: no bars "Where". */
    fixedCluster?: boolean;
    me?: string;
    nameOf: (cluster: string) => string;
    /** The readings of one object: only who read it, in words. */
    readers?: boolean;
    /** « time » is the one carrier of the summary (the strip of time, the readers of an object, what the counts cannot say); « bars » the bars « Qui » and « Où » only. */
    part?: 'time' | 'bars';
    /** The strip sits on the track of the frieze: no panel around it, the page of the frieze gives it its abscissa. */
    flush?: boolean;
  } = $props();

  // The natures, in the order of the strip, with the colour of each (the colours of the legend are those of the lines).
  const NATURES = [
    { id: 'gesture', show: 'actions', color: 'var(--series-1)' },
    { id: 'read', show: 'reads', color: 'var(--accent-2)' },
    { id: 'change', show: 'changes', color: 'var(--warn)' },
    { id: 'denied', show: 'denied', color: 'var(--bad)' },
  ] as const;
  // The strip is drawn on the abscissa of the period (`from` to `to` of the summary): a column sits at its start, whatever the frieze below it.
  const W = 1000;
  const H = 80;
  const slots = $derived(slotsOf(summary));
  const peak = $derived(Math.max(1, ...slots.map((s) => s.total)));
  const span = $derived(Math.max(1, summary.to - summary.from));
  const bw = $derived(Math.max(1, (summary.width / span) * W));
  const gap = $derived(slots.length > 60 ? 0.5 : bw > 6 ? 2 : 0);
  const who = $derived(whoOf(summary));
  const whoMax = $derived(Math.max(1, ...who.map((w) => w.count)));
  const where = $derived(summary.clusters);
  const whereMax = $derived(Math.max(1, ...where.map((w) => w.count)));
  const when = (start: number) => dateTime(start, false);

  const narrow = (start: number, end: number) => onchange({ ...filters, period: 'other', periodChosen: true, ...columnBounds(summary, start, end) });
  const pickActor = (name: string) => onchange({ ...filters, actor: name });
  const pickCluster = (id: string) => onchange({ ...filters, clusters: [id] });
  const pickSeen = () => onchange({ ...filters, show: 'changes', actor: '' });
  const missing = $derived((summary.missing ?? []).map(nameOf).join(', '));
</script>

{#if part === 'bars'}
  {#if summary.counts && !readers}
    <div class="side-bars">
      <div>
        <h4><Icon name="users" size={14} /> {t('audit.sum.who')}</h4>
        <div class="bars" data-testid="audit-bars-who">
          {#each who as w (w.kind + w.name)}
            <div class="bar" data-testid="audit-bar-who" data-count={w.count}>
              {#if w.kind === 'actor'}
                <button type="button" class="bl pick" title={t('audit.sum.pick', { name: w.name })} onclick={() => pickActor(w.name)}>{w.name}{#if w.name === me}{' '}<span class="muted small me">{t('audit.sum.me')}</span>{/if}</button>
              {:else if w.kind === 'seen'}
                <button type="button" class="bl pick unk" onclick={pickSeen}>{t('audit.sum.seen')}</button>
              {:else}
                <span class="bl">{t('audit.sum.others', { n: w.count })}</span>
              {/if}
              <span class="bt"><i style:width={`${(100 * w.count) / whoMax}%`} style:background={w.kind === 'seen' ? 'var(--warn)' : 'var(--series-1)'}></i></span>
              <span class="bn">{w.count}</span>
            </div>
          {/each}
        </div>
      </div>
      {#if !fixedCluster}
        <div>
          <h4><Icon name="cluster" size={14} /> {t('audit.sum.where')}</h4>
          <div class="bars" data-testid="audit-bars-where">
            {#each where as w (w.name)}
              <div class="bar" data-testid="audit-bar-where" data-count={w.count}>
                <button type="button" class="bl pick" title={t('audit.sum.pick', { name: nameOf(w.name) })} onclick={() => pickCluster(w.name)}>{nameOf(w.name)}</button>
                <span class="bt"><i style:width={`${(100 * w.count) / whereMax}%`} style:background="var(--series-1)"></i></span>
                <span class="bn">{w.count}</span>
              </div>
            {/each}
          </div>
        </div>
      {/if}
    </div>
  {/if}
{:else}
<section class="summary" class:panel={!flush} class:flush data-testid="audit-summary" data-total={summary.total}>
  {#if !summary.counts}
    <p class="muted none" data-testid="audit-summary-none">{t(summary.no_counts === 'text' ? 'audit.sum.no.text' : 'audit.sum.no.unknown')}</p>
  {:else if readers}
    <div class="bars" data-testid="audit-readers">
      <h4><Icon name="read" size={14} /> {t('audit.sum.readers', { object: filters.object, period: t(`audit.period.${filters.period}` as 'audit.period.all') })}
        {#if summary.clamped}<span data-testid="audit-summary-clamped"><Info text={t('audit.sum.clamped', { days: summary.days })} /></span>{/if}</h4>
      {#each who as w (w.kind + w.name)}
        <div class="bar" data-testid="audit-bar-who" data-count={w.count}>
          <span class="bl">{#if w.kind === 'actor'}{w.name}{:else if w.kind === 'others'}{t('audit.sum.others', { n: '' }).trim()}{/if}</span>
          <span class="bt"><i style:width={`${(100 * w.count) / whoMax}%`} style:background="var(--accent-2)"></i></span>
          <span class="bn">{w.count}</span>
        </div>
      {/each}
    </div>
    <p class="muted small side">{t('audit.sum.readers.note')}</p>
  {:else}
    <div>
      <h4><Icon name="events" size={14} /> {t(summary.width < 86_400_000 ? 'audit.sum.byHour' : 'audit.sum.byDay')}
        <span data-testid="audit-summary-note"><Info text={t('audit.sum.note')} /></span>
        {#if summary.clamped}<span data-testid="audit-summary-clamped"><Info text={t('audit.sum.clamped', { days: summary.days })} /></span>{/if}</h4>
      <svg class="frise" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label={t(summary.width < 86_400_000 ? 'audit.sum.byHour' : 'audit.sum.byDay')} data-testid="audit-frise">
        {#each slots as s (s.start)}
          {@const x = ((s.start - summary.from) / span) * W}
          {@const cw = Math.max(1, ((s.end - s.start) / span) * W)}
          {@const label = t('audit.sum.column', { count: s.total, date: when(s.start) })}
          <g class="col" role="button" tabindex="0" aria-label={label} data-testid="audit-col" data-start={s.start} data-total={s.total} onclick={() => narrow(s.start, s.end)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && narrow(s.start, s.end)}>
            <title>{label}</title>
            <rect class="hit" {x} y="0" width={cw} height={H} />
            {#each NATURES as n, k (n.id)}
              {@const h = ((s.natures[n.id] ?? 0) / peak) * (H - 4)}
              {@const below = NATURES.slice(0, k).reduce((sum, m) => sum + ((s.natures[m.id] ?? 0) / peak) * (H - 4), 0)}
              {#if h > 0}<rect {x} y={H - below - h} width={Math.max(1, cw - gap)} height={h} fill={n.color} />{/if}
            {/each}
          </g>
        {/each}
      </svg>
      <div class="legend">
        {#each NATURES as n (n.id)}<span><i style:background={n.color}></i>{t(`audit.show.${n.show}` as 'audit.show.all')}</span>{/each}
        <span class="muted">{t('audit.sum.hint')}</span>
      </div>
    </div>
  {/if}
  {#if missing}<p class="banner warn note" data-testid="audit-summary-missing">{t('audit.sum.missing', { names: missing })}</p>{/if}
</section>
{/if}

<style>
  .summary {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(16rem, 1fr));
    gap: var(--s2) var(--s5);
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
  }
  .summary.flush {
    display: block;
    padding: 0;
    margin: 0 0 var(--s2);
  }
  .side-bars {
    display: grid;
    gap: var(--s3);
    margin-bottom: var(--s3);
  }
  .side-bars .bar {
    grid-template-columns: minmax(0, 1fr) 4rem 2.2rem;
  }
  h4 {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .frise {
    width: 100%;
    height: 5rem;
    display: block;
  }
  .col {
    cursor: pointer;
  }
  .hit {
    fill: transparent;
  }
  .col:hover .hit,
  .col:focus-visible .hit {
    fill: var(--tint-2);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    font-size: var(--t1);
  }
  .legend i {
    display: inline-block;
    width: 0.65rem;
    height: 0.65rem;
    border-radius: var(--r1);
    margin-right: var(--s1);
  }
  .bars {
    display: grid;
    gap: var(--s1);
  }
  .bar {
    display: grid;
    grid-template-columns: minmax(6rem, 10rem) 1fr 3rem;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .bl {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    text-align: left;
  }
  .pick {
    all: unset;
    cursor: pointer;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .pick:hover,
  .pick:focus-visible {
    text-decoration: underline;
  }
  .unk {
    color: var(--warn);
  }
  .bt {
    height: 0.6rem;
    background: var(--tint-2);
    border-radius: var(--r1);
    overflow: hidden;
  }
  .bt i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
  }
  .bn {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .note,
  .none,
  .side {
    grid-column: 1 / -1;
    margin: 0;
  }
  .side {
    align-self: center;
    grid-column: auto;
  }
</style>
