<script lang="ts">
  // The one button of every export, at the same place on every screen. It offers the formats of
  // the view as blocks, a click on "Export" makes one file. A view with a single format has no
  // choice to make: the button makes the file at once, and its bubble says the format.
  //
  // A list is read page by page, which takes a while: the progress says which page, and no file
  // is written before the last one is in. A page that fails stops the reading, says which, and
  // "Resume" goes on from that page. What makes the file is the job of lib/export.ts.
  //
  // A job that is one request (`once`: the messages of a reading, which the server reads to the end) has no progress to tell:
  // the box says it is in progress, and a failure offers to try again, nothing is saved. A file that holds only the start
  // of what was asked (the cap) is saved, and the box says where it stopped.
  import { onDestroy, untrack } from 'svelte';
  import { ApiError, MASKING_UNAVAILABLE } from '../lib/api';
  import { exportName, ListChanged, save, type Format, type Job, type Progress } from '../lib/export';
  import { dateTime, num, written } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { popOut } from '../lib/popOut';
  import Blocks, { type Choice } from './Blocks.svelte';

  let {
    cluster,
    view,
    title,
    at,
    filters,
    formats,
    start,
    probe,
    what,
    rows,
    scope,
    off,
    compact = false, name,
  }: {
    cluster: string;
    /** What is exported, in the name of the file: topics, groups, acls... */
    view: string;
    /** The heading of the open button: "Export the filtered list". */
    title: string;
    /** The date of the view; none when it is live, and the moment of the reading counts. */
    at: number | undefined;
    /** What the screen filters on, said as it is sent to the API. */
    filters: Record<string, unknown>;
    formats: { id: Format; tag?: string }[];
    /** Makes the job of a format, for the date the file is dated. */
    start: (format: Format, at: number) => Job;
    /** How many lines the list has, asked when the button opens. */
    probe?: (signal: AbortSignal) => Promise<number | undefined>;
    /** A sentence on what is in the file. */
    what?: string;
    /** For a view whose lines are not those of a list (the points of a curve): their name, and how they are counted. */
    rows?: { label: string; text: (n: number | undefined) => string };
    /** The part of the view that is exported (a window of messages), told beside the filters. */
    scope?: string;
    /** Why there is nothing to export yet: the button is off, and says it. */
    off?: string;
    /** Only the icon, for a bar with no room left: the name goes to the tooltip and the label. */
    compact?: boolean;
    /** The name of the button, where « Exporter » is already said beside it. */
    name?: string;
  } = $props();

  type State = 'idle' | 'choose' | 'running' | 'failed' | 'done';
  let phase = $state<State>('idle');
  let format = $state<Format>(untrack(() => formats[0].id));
  let lines = $state<number | undefined>(undefined);
  let progress = $state<Progress | null>(null);
  let failure = $state('');
  let job: Job | null = null;
  let began = 0;
  let stamp = 0;
  let made = $state<{ name: string; rows?: number; ms?: number; said?: string[]; cut?: { stopped: 'cap' | 'time'; next: number } } | null>(null);
  // Only the reading of a list takes time worth telling; a curve, the map or the flow are made at once.
  let reading = $state(false);
  let once = $state(false);
  // A reading that lasts: its box comes after SLOW_MS, so that a list of one page does not flash it.
  const SLOW_MS = 300;
  let slow = $state(false);
  let slowTimer: ReturnType<typeof setTimeout> | undefined;
  // A list that changed during the reading: it starts again from its first page, and what was read is gone.
  let changed = $state(false);
  let control: AbortController | null = null;

  const single = $derived(formats.length === 1);
  const dated = $derived(at ?? Date.now());
  const shownFilters = $derived(
    Object.entries(filters)
      .filter(([, v]) => v !== undefined && v !== null && v !== '' && v !== false)
      .map(([k, v]) => `${k}=${typeof v === 'object' ? JSON.stringify(v) : String(v)}`)
      .join(' · '),
  );
  const choices = $derived<Choice<Format>[]>(formats.map((f) => ({ value: f.id, text: f.id.toUpperCase(), tag: f.tag })));

  onDestroy(() => {
    control?.abort();
    clearTimeout(slowTimer);
  });

  // Where the box would leave the window on the left, it hangs from the left of its button instead; at the bottom, it opens upward
  // (neither goes back). Where that is not enough (a column that scrolls cuts it), it is fixed to the window from its button, in the top
  // layer: the column has a blurred background, which would hold a plain `position: fixed` inside it.
  let leftward = $state(false);
  let upward = $state(false);
  const EDGE = 8;
  function cut(node: HTMLElement): boolean {
    const r = node.getBoundingClientRect();
    if (r.left < 0 || r.right > document.documentElement.clientWidth) return true;
    for (let el = node.parentElement; el && el !== document.body; el = el.parentElement) {
      if (getComputedStyle(el).overflow === 'visible') continue;
      const c = el.getBoundingClientRect();
      if (r.left < c.left || r.right > c.right || r.top < c.top || r.bottom > c.bottom) return true;
    }
    return false;
  }
  function fit(node: HTMLElement) {
    const xp = node.parentElement!;
    const b = xp.getBoundingClientRect();
    if (node.getBoundingClientRect().left < EDGE) {
      leftward = true;
      node.classList.add('left');
    }
    if (node.getBoundingClientRect().bottom > window.innerHeight && b.top > window.innerHeight - b.bottom) upward = true;
    node.classList.toggle('up', upward);
    if (!cut(node)) return;
    return popOut(node, xp, { leftward, upward });
  }

  function open() {
    // A reading in progress or interrupted is dealt with in its own box first.
    if (phase === 'running' || phase === 'failed') return;
    if (single) {
      void go();
      return;
    }
    phase = 'choose';
    lines = undefined;
    if (probe) {
      control?.abort();
      const c = (control = new AbortController());
      probe(c.signal).then(
        (n) => {
          if (!c.signal.aborted) lines = n;
        },
        () => {},
      );
    }
  }

  async function go() {
    control?.abort();
    format = single ? formats[0].id : format;
    stamp = at ?? Date.now();
    job = start(format, stamp);
    reading = !!job.reading;
    once = !!job.once;
    progress = null;
    began = Date.now();
    slow = false;
    clearTimeout(slowTimer);
    slowTimer = setTimeout(() => (slow = true), SLOW_MS);
    await run();
  }

  async function run() {
    if (!job) return;
    phase = 'running';
    failure = '';
    changed = false;
    const c = (control = new AbortController());
    try {
      const file = await job.run(c.signal, (p) => (progress = p));
      if (c.signal.aborted) return;
      save(file);
      made = { name: file.name, rows: file.rows, ms: reading ? Date.now() - began : undefined, said: file.said, cut: file.cut };
      phase = 'done';
      job = null;
    } catch (e) {
      if (c.signal.aborted) return;
      changed = e instanceof ListChanged;
      // The masking changed while the messages were read: the file would hold what the rules of before masked, so none is made.
      failure = e instanceof ApiError ? (e.code === 'masking_changed' ? t('export.masking') : e.code === MASKING_UNAVAILABLE ? e.message : e.code === 'value_as_masked' ? t('messages.valueAs.refused') : t('export.answered', { status: e.status, msg: e.message })) : (e as Error).message;
      phase = 'failed';
    }
  }

  function abandon() {
    control?.abort();
    job = null;
    progress = null;
    phase = 'idle';
  }

  const rowsWords = (n: number) => tn('export.lines', n);
  const pct = $derived(progress?.total ? Math.min(100, Math.round((progress.rows / progress.total) * 100)) : progress?.pages ? Math.round(((progress.page - 1) / progress.pages) * 100) : 0);
  const where = $derived(progress ? (progress.pages ? t('export.pageOf', { page: progress.page, pages: progress.pages }) : t('export.page', { page: progress.page })) : '');
  const secs = (ms: number) => `${written(ms / 1000, 1, 1)} s`;
  const label = $derived(single ? t('export.buttonAs', { format: formats[0].id.toUpperCase() }) : (name ?? t('export.button')));
</script>

<div class="xp">
  <button type="button" class="act xbtn" class:compact aria-label={label} aria-expanded={phase !== 'idle' && phase !== 'done'} disabled={!!off} title={off ?? (compact || single ? label : undefined)} onclick={open} data-testid="export-button">
    <svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true"
      ><path d="M2 10v3.2h12V10" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /><path d="M8 1.5v6.5" stroke="currentColor" stroke-width="2" stroke-linecap="round" /><path
        d="M4.6 6.8L8 10.4l3.4-3.6z"
        fill="currentColor"
      /></svg
    >
    {#if !compact}{name ?? t('export.button')}{/if}
  </button>

  {#if phase === 'choose'}
    <div class="pop" class:left={leftward} class:up={upward} use:fit role="dialog" aria-label={title} data-testid="export-pop">
      <h4>{title}</h4>
      <Blocks label={t('export.format')} {choices} value={format} onchange={(v) => (format = v)} name="export-format" />
      <dl>
        <dt>{rows?.label ?? t('export.rows')}</dt>
        <dd data-testid="export-lines">{rows ? rows.text(lines) : lines === undefined ? t('export.allUnknown') : t('export.all', { n: tn('export.lines', lines) })}</dd>
        {#if scope}
          <dt>{t('export.scope')}</dt>
          <dd data-testid="export-scope">{scope}</dd>
        {/if}
        <dt>{t('export.filters')}</dt>
        <dd class="mono" data-testid="export-filters">{shownFilters || t('export.noFilter')}</dd>
        <dt>{t('export.date')}</dt>
        <dd>{at === undefined ? t('export.live') : dateTime(at, true)}</dd>
        <dt>{t('export.file')}</dt>
        <dd class="mono" data-testid="export-file">{exportName(cluster, view, dated, format)}</dd>
      </dl>
      {#if what}<p class="what">{what}</p>{/if}
      <div class="row">
        <button type="button" class="confirm" onclick={go} data-testid="export-go">{t('export.go', { format: format.toUpperCase() })}</button>
        <button type="button" onclick={() => (phase = 'idle')} data-testid="export-close">{t('export.cancel')}</button>
      </div>
    </div>
  {:else if phase === 'running' && once}
    <div class="pop" class:left={leftward} class:up={upward} use:fit role="status" data-testid="export-running">
      <h4>{t('export.running')}</h4>
      <div class="row">
        <button type="button" onclick={abandon} data-testid="export-cancel">{t('export.cancel')}</button>
        <span class="muted small">{t('export.atEnd')}</span>
      </div>
    </div>
  {:else if phase === 'running' && reading && slow}
    <div class="pop" class:left={leftward} class:up={upward} use:fit role="status" data-testid="export-running">
      <h4>{t('export.reading')}</h4>
      <div class="bar"><i style:width={`${pct}%`}></i></div>
      {#if progress}
        <p data-testid="export-progress">{where} · {progress.total !== undefined ? t('export.rowsOf', { rows: rowsWords(progress.rows), total: num(progress.total) }) : rowsWords(progress.rows)}</p>
      {/if}
      <div class="row">
        <button type="button" onclick={abandon} data-testid="export-cancel">{t('export.cancel')}</button>
        <span class="muted small">{t('export.atEnd')}</span>
      </div>
    </div>
  {:else if phase === 'failed' && once}
    <div class="pop bad" class:left={leftward} class:up={upward} use:fit role="alert" data-testid="export-failed">
      <h4>{t('export.failed')}</h4>
      <p class="mono small err" data-testid="export-error">{failure}</p>
      <p><b>{t('export.noFile')}</b></p>
      <div class="row">
        <button type="button" class="confirm" onclick={run} data-testid="export-retry">{t('export.retry')}</button>
        <button type="button" onclick={abandon} data-testid="export-abandon">{t('export.abandon')}</button>
      </div>
    </div>
  {:else if phase === 'failed'}
    <div class="pop bad" class:left={leftward} class:up={upward} use:fit role="alert" data-testid="export-failed">
      <h4>{t('export.interrupted')}</h4>
      <div class="bar bad"><i style:width={`${pct}%`}></i></div>
      <p class="mono small err" data-testid="export-error">{changed ? '' : `${where.toLowerCase()} : `}{failure}</p>
      <p>
        {#if !changed}{progress?.total !== undefined ? t('export.readOf', { n: num(progress.rows), total: num(progress.total) }) : t('export.readOnly', { n: num(progress?.rows ?? 0) })}{/if}
        <b>{t('export.noFile')}</b>
      </p>
      <div class="row">
        <button type="button" class="confirm" onclick={() => ((slow = true), run())} data-testid="export-resume">{t('export.resume', { page: progress?.page ?? 1 })}</button>
        <button type="button" onclick={abandon} data-testid="export-abandon">{t('export.abandon')}</button>
      </div>
    </div>
  {:else if phase === 'done' && made}
    <div class="pop done" class:left={leftward} class:up={upward} use:fit role="status" data-testid="export-done">
      {#if made.cut}
        <span data-testid="export-cut"><b>{made.said?.[0]}</b>, {t(`export.cut.${made.cut.stopped}`, { offset: num(made.cut.next) })}</span>
        <span class="small muted cutline"><span class="mono" data-testid="export-name">{made.name}</span> {t('export.cut.saved')}{made.said && made.said.length > 1 ? ` ${made.said.slice(1).join(' · ')}` : ''}</span>
      {:else}
        <span class="mono" data-testid="export-name">{made.name}</span>
        {t('export.saved')}{made.said ? ` · ${made.said.join(' · ')}` : made.rows !== undefined ? ` · ${rowsWords(made.rows)}` : ''}{made.ms !== undefined ? ` · ${t('export.took', { time: secs(made.ms) })}` : ''}
      {/if}
      <button type="button" class="x" onclick={() => (phase = 'idle')} aria-label={t('common.close')} data-testid="export-done-close">×</button>
    </div>
  {/if}
</div>

<style>
  .xp {
    position: relative;
    display: inline-block;
  }
  .cutline {
    flex-basis: 100%;
  }
  .xbtn.compact {
    padding: 0 var(--s1);
  }
  /* The box hangs from the right of its button; where that would push it off the left of the window (a curve in the left column), it hangs from the left. */
  .pop.left {
    left: 0;
    right: auto;
  }
  .pop {
    position: absolute;
    right: 0;
    top: calc(100% + 0.35rem);
    z-index: 30;
    width: min(30rem, 92vw);
    padding: 0.6rem 0.75rem;
    border: 1px solid var(--accent);
    border-radius: var(--radius-lg);
    background: var(--panel);
    box-shadow: var(--shadow);
    font-size: 0.84rem;
  }
  .pop.up {
    top: auto;
    bottom: calc(100% + 0.35rem);
  }
  .pop:global(.out) {
    position: fixed;
    margin: 0;
    overflow-y: auto;
    color: var(--text);
  }
  .pop.bad {
    border-color: var(--bad);
  }
  .pop.done {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.3rem 0.5rem;
    border-color: var(--accent-ring);
    background: color-mix(in srgb, var(--accent) 7%, var(--surface));
    font-size: 0.8rem;
  }
  h4 {
    margin: 0 0 0.3rem;
    font-size: 0.86rem;
  }
  p {
    margin: 0.3rem 0;
  }
  dl {
    margin: 0.4rem 0 0;
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 0.1rem 0.7rem;
    font-size: 0.78rem;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .what {
    margin: 0.4rem 0 0;
    font-size: 0.76rem;
    color: var(--muted);
  }
  .row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.3rem 0.75rem;
    margin-top: 0.5rem;
  }
  .small {
    font-size: 0.76rem;
  }
  .err {
    color: var(--bad-ink);
    overflow-wrap: anywhere;
  }
  .confirm {
    font-weight: 600;
    border-color: var(--go-border);
    background: var(--go-bg);
    color: var(--go-ink);
    box-shadow: var(--go-shadow);
  }
  .bar {
    height: 8px;
    margin: 0.35rem 0;
    overflow: hidden;
    border: 1px solid var(--border);
    border-radius: 4px;
    background: var(--layer);
  }
  .bar i {
    display: block;
    height: 100%;
    background: linear-gradient(90deg, color-mix(in srgb, var(--accent) 45%, var(--surface)), var(--accent));
  }
  .bar.bad i {
    background: var(--bad);
  }
  .x {
    margin-left: auto;
    padding: 0 0.4rem;
    line-height: 1.2;
  }
</style>
