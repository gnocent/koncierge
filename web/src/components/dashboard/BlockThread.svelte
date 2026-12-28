<script lang="ts">
  // The body of a block of the form thread at its default size: the production above the axis, the reading under it, the lag as a lens on the axis
  // (the layout is dashboardThread.ts), and on the left the figures. Ribbons are gradients with a line on the crest, never a flat fill.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { minutesAt } from '../../lib/localDate';
  import { compactNumber } from '../../lib/dashboardFit';
  import { objectPath } from '../../lib/dashboardPage';
  import { bandRect, layoutThread, legendPlan, legendShort, readingAt } from '../../lib/dashboardThread';
  import { locale, sinceSaid } from '../../lib/format';
  import { fewest, reading, span, type ReadLine, type Reading } from '../../lib/readout';
  import { onHide } from './onHide';
  import { fitEnd, fitMiddle } from '../../lib/fitText';
  import { t, tn } from '../../lib/i18n';
  import { rateWords } from '../../lib/flow';
  import { inBytes } from '../../lib/volume';
  import { prefs } from '../../lib/prefs.svelte';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `th${Math.random().toString(36).slice(2, 8)}`;
  let w = $state(0);
  let h = $state(0);
  let face = $state('sans-serif');
  let sans = $state('sans-serif');
  $effect(() => {
    sans = getComputedStyle(document.documentElement).getPropertyValue('--font').trim() || 'sans-serif';
    face = getComputedStyle(document.documentElement).getPropertyValue('--font').trim() || 'sans-serif';
  });

  const model = $derived(data.thread ? layoutThread(data.thread, w, h, block.w, block.h, minutesAt) : undefined);
  const rate = (v: number | null) => (v === null ? '–' : rateWords(v));
  const lagText = (v: number | null) => (v === null ? '–' : t('dashboard.thread.msg', { n: compactNumber(v, locale()) }));
  // The lag as the left column says it: unknown when the server could not read it.
  const lagValue = (v: number | null) => (v === null ? t('dashboard.thread.lagUnknown') : lagText(v));
  const topicsOf = (n: number) => tn('dashboard.thread.topics', n);
  const lostText = $derived(t(block.object === 'group' ? 'dashboard.thread.lostGroup' : 'dashboard.thread.lostTopic'));
  // The top of a closed ribbon path without its way back along the axis: the line of the crest.
  const crest = (d: string) => d.replace(/^M[^L]*L/, 'M').replace(/L[^L]*Z$/, '');
  const partialNote = $derived(!!model && (model.partial || model.bands.some((b) => b.partial)));
  const peak = $derived(model?.bands[0]?.lagPeak ?? null);
  const peakAt = $derived(model?.bands[0]?.lagPeakAt ?? null);
  const peakText = $derived(peak === null ? '' : peakAt === null ? t('dashboard.thread.lagOf', { v: lagText(peak) }) : t('dashboard.thread.lagAt', { v: lagText(peak), when: sinceSaid(peakAt * 1000, Date.now(), (day, time) => t('dashboard.thread.dated', { day, time })) }));
  const TOPY = 13;
  // What the pointer reads: the column under it (a cursor line), its time, the production and, per reader, the reading and the lag.
  const cluster = $derived(block.clusters[0] ?? '');
  const subject = $derived(block.selection.names?.[0] ?? '');
  const subjectPath = $derived(objectPath(cluster, block.object, subject));
  const readerPath = (name: string) => objectPath(cluster, 'group', model && model.topics > 0 ? subject : name);
  let col = $state<number | null>(null);
  function readAt(c: number): Reading | null {
    const r = model ? readingAt(model, c) : null;
    col = r ? c : null;
    if (!model || !r) return null;
    const many = r.readers.length > 1;
    // A group of several topics has no mean size for what they produce: the bytes of "produced" are for a topic, or a group of one.
    const prodMean = block.object === 'topic' || model.topics === 1 ? data.thread?.mean_size : undefined;
    const lines: ReadLine[] = [{ key: 'produced', colour: 'var(--series-1)', name: t('dashboard.thread.produced'), value: r.produced === null ? null : rateWords(r.produced), also: inBytes(r.produced, prodMean) }];
    r.readers.forEach((x, i) => {
      const who = many ? `${x.name} · ` : '';
      lines.push({ key: `read${i}`, colour: 'var(--series-2)', name: `${who}${t('dashboard.thread.read')}`, value: x.read === null ? null : rateWords(x.read), also: inBytes(x.read, data.thread?.mean_size) });
      lines.push({ colour: 'var(--bad)', name: `${who}${t('dashboard.thread.lag')}`, value: x.lag === null ? null : lagText(x.lag) });
    });
    return { when: span(r.at * 1000, model.win.step * 1000), ...fewest(lines, 7) };
  }
  const nameWidth = $derived(model ? model.plot.x - 8 : 0);
  // The left column is written to its measured height (the lines that fit, by priority) and to its width (a figure is cut, whole in the bubble;
  // in a narrow column it drops its word, the colour says it).
  const plan = $derived(model ? legendPlan(model, h) : { prod: 0, bands: [], read: 0 });
  const short = $derived(legendShort(nameWidth));
  const FIG = $derived(`12px ${sans}`);
  const fig = (full: string, brief: string) => {
    const txt = short ? brief : full;
    return fitEnd(txt, nameWidth, FIG);
  };
  const lagFig = (v: number | null) => (v === null ? fig(lagValue(null), lagValue(null)) : fig(t('dashboard.thread.lagOf', { v: lagText(v) }), lagText(v)));
  const readFig = (v: number | null) => fig(t('dashboard.thread.reads', { v: rate(v) }), rate(v));
  const peakFig = (v: number | null) => fig(t('dashboard.thread.peak', { v: rate(v) }), rate(v));
  const plainFig = (txt: string) => fitEnd(txt, nameWidth, FIG);
</script>

<div class="fill" bind:clientWidth={w} bind:clientHeight={h} data-state={data.state} data-id={block.id} data-testid="dashboard-thread">
  {#if !model || model.empty}
    <p class="muted" data-testid="thread-empty">{model?.lost ? lostText : model?.producedNa ? t('dashboard.thread.prodNa') : t('dashboard.thread.empty')}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.form.thread')} use:reading={{ n: model.win.cols, x0: model.plot.x, x1: model.plot.x + model.plot.w, read: readAt }} use:onHide={() => (col = null)}>
      <defs>
        <linearGradient id="{uid}-p" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: var(--series-1); stop-opacity: 0.55" />
          <stop offset="1" style="stop-color: var(--series-1); stop-opacity: 0.08" />
        </linearGradient>
        <linearGradient id="{uid}-r" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: var(--series-2); stop-opacity: 0.08" />
          <stop offset="1" style="stop-color: var(--series-2); stop-opacity: 0.55" />
        </linearGradient>
        <linearGradient id="{uid}-l" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: var(--bad); stop-opacity: 0.85" />
          <stop offset="0.5" style="stop-color: var(--bad); stop-opacity: 0.45" />
          <stop offset="1" style="stop-color: var(--bad); stop-opacity: 0.85" />
        </linearGradient>
      </defs>

      <g transform="translate({model.plot.x} 0)">
        {#each model.ticks as k (k.col)}
          <line class="grid" x1={k.x} x2={k.x} y1={model.plot.y} y2={model.plot.y + model.plot.h} />
          <text class="tick" x={k.x} y={h - 4} text-anchor={k.x < 24 ? 'start' : k.x > model.plot.w - 24 ? 'end' : 'middle'}>{k.label}</text>
        {/each}
        <line class="axis" x1="0" x2={model.plot.w} y1={model.axisY} y2={model.axisY} />
        {#each model.produced.segments as s (s.from)}
          <path d={s.d} fill="url(#{uid}-p)" />
          <path class="crest p" d={crest(s.d)} data-curve="produced" />
        {/each}
        {#each model.bands as b, i (i)}
          {#if model.mode === 'maxi'}
            <line class="axis" x1="0" x2={model.plot.w} y1={b.axisY} y2={b.axisY} />
          {/if}
          {#each b.read.segments as s (s.from)}
            <path d={s.d} fill="url(#{uid}-r)" />
            <path class="crest r" d={crest(s.d)} data-curve="read{i}" />
          {/each}
          {#if b.lag}
            <path d={b.lag} fill="url(#{uid}-l)" class="lens" />
          {/if}
        {/each}
        {#if col !== null}
          <line class="cursor" data-testid="thread-cursor" x1={((col + 0.5) / model.win.cols) * model.plot.w} x2={((col + 0.5) / model.win.cols) * model.plot.w} y1={model.plot.y} y2={model.plot.y + model.plot.h} />
        {/if}
        <!-- The links lie over the drawing, drawn with nothing and not overlapping: the production half opens the object, the strip of a reader opens its group
             (the whole plot when nobody reads). The pointer is listened to on the svg, so the cursor and the bubble need no rectangle of their own. -->
        <a href={subjectPath} aria-label={subject} data-testid="thread-open" data-object={subject}>
          <rect class="hit" x="0" y={model.plot.y} width={model.plot.w} height={model.bands.length > 0 ? model.axisY - model.plot.y : model.plot.h} />
        </a>
        {#each model.bands as b, i (i)}
          {@const r = bandRect(model, i)}
          <a href={readerPath(b.reader.name)} aria-label={model.topics > 0 ? subject : b.reader.name} data-testid="thread-reader" data-reader={b.reader.name}>
            <rect class="hit" x="0" y={r.y} width={model.plot.w} height={r.h} />
          </a>
        {/each}
      </g>

      {#if model.mode === 'mini'}
        {#if peak !== null}
          <text class="lbl warn" x={w - 4} y={TOPY} text-anchor="end">{peakText}</text>
        {/if}
      {:else if model.plot.x > 0}
        <g class="left">
          {#if plan.prod > 0}<text class="lbl" x="0" y={model.axisY - model.half * 0.55}>{plainFig(t('dashboard.thread.produced'))}</text>{/if}
          {#if plan.prod > 1}<text class="val" x="0" y={model.axisY - model.half * 0.55 + 16}>{plainFig(model.producedNa ? t('dashboard.thread.prodNa') : rate(model.values.produced))}</text>{/if}
          {#if plan.prod > 2 && model.mode === 'maxi' && model.producedPeak !== null && !model.producedNa}
            <text class="val" x="0" y={model.axisY - model.half * 0.55 + 32}>{peakFig(model.producedPeak)}<title>{t('dashboard.thread.peak', { v: rate(model.producedPeak) })}</title></text>
          {/if}
          {#if model.mode === 'maxi'}
            {#each model.bands as b, i (i)}
              {@const n = plan.bands[i] ?? 0}
              {#if n > 0}<a href={readerPath(b.reader.name)} data-testid="thread-reader-name" data-reader={b.reader.name}><text class="name link" x="0" y={b.axisY - 2}>{model.topics > 0 ? topicsOf(model.topics) : fitMiddle(b.reader.name, nameWidth, `12px ${face}`)}<title>{b.reader.name}</title></text></a>{/if}
              {#if n > 1}<text class="val warn" x="0" y={b.axisY + 14}>{b.lagNow === null ? lagFig(null) : lagFig(b.lagNow)}<title>{b.lagNow === null ? lagValue(null) : t('dashboard.thread.lagOf', { v: lagText(b.lagNow) })}</title></text>{/if}
              {#if n > 2}<text class="val" x="0" y={b.axisY + 30}>{readFig(b.readNow)}<title>{t('dashboard.thread.reads', { v: rate(b.readNow) })}</title></text>{/if}
              {#if b.stopped}
                {#if n > 3}<text class="val warn" x="0" y={b.axisY + 46}>{plainFig(t('dashboard.thread.stopped'))}</text>{/if}
                {#if b.rising && n > 4}<text class="val warn" x="0" y={b.axisY + 60}>{plainFig(t('dashboard.thread.rising'))}</text>{/if}
              {/if}
            {/each}
            {#if model.bands.length === 0}
              <text class="val" x="0" y={model.axisY + 18}>{plainFig(t('dashboard.thread.noReader'))}</text>
            {/if}
            {#if model.more > 0}
              <text class="val" x="0" y={h - 22}>{plainFig(t('dashboard.thread.more', { n: model.more }))}</text>
            {/if}
          {:else if model.bands[0]}
            {@const b = model.bands[0]}
            {@const n = plan.bands[0] ?? 0}
            {#if n > 0}<text class="lbl warn" x="0" y={model.axisY - 2}>{plainFig(t('dashboard.thread.lag'))}</text>{/if}
            {#if n > 1}<text class="val warn" x="0" y={model.axisY + 14}>{plainFig(lagValue(model.values.lag))}<title>{lagValue(model.values.lag)}</title></text>{/if}
            {#if n > 2}<a href={readerPath(b.reader.name)} data-testid="thread-reader-name" data-reader={b.reader.name}><text class="name link" x="0" y={model.axisY + 30}>{model.topics > 0 ? plainFig(topicsOf(model.topics)) : fitMiddle(b.reader.name, nameWidth, `12px ${face}`)}<title>{model.topics > 0 ? subject : b.reader.name}</title></text></a>{/if}
            {#if b.stopped}
              {#if n > 3}<text class="val warn" x="0" y={model.axisY + 46}>{plainFig(t('dashboard.thread.stopped'))}</text>{/if}
              {#if b.rising && n > 4}<text class="val warn" x="0" y={model.axisY + 60}>{plainFig(t('dashboard.thread.rising'))}</text>{/if}
            {/if}
            {#if plan.read > 0}<text class="lbl" x="0" y={model.axisY + model.half * 0.55}>{plainFig(t('dashboard.thread.read'))}</text>{/if}
            {#if plan.read > 1}<text class="val" x="0" y={model.axisY + model.half * 0.55 + 16}>{plainFig(rate(model.values.read))}</text>{/if}
          {:else}
            <text class="val" x="0" y={model.axisY + 18}>{plainFig(t('dashboard.thread.noReader'))}</text>
          {/if}
        </g>
      {/if}
      {#if model.mode !== 'maxi' && model.bands.length === 0 && model.plot.x === 0}
        <text class="val" x="4" y={model.axisY + 16}>{t('dashboard.thread.noReader')}</text>
      {/if}
      {#if partialNote && model.partialOf}
        <text class="val" x={model.mode === 'mini' ? 4 : w - 4} y={model.plot.y + 12} text-anchor={model.mode === 'mini' ? 'start' : 'end'}>{t('dashboard.thread.partial', model.partialOf)}</text>
      {/if}
    </svg>
  {/if}
</div>

<style>
  .fill {
    position: relative;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  svg {
    position: absolute;
    inset: 0;
    display: block;
  }
  text {
    fill: var(--text);
  }
  .grid {
    stroke: var(--border);
    stroke-width: 1px;
  }
  .axis {
    stroke: var(--border-strong);
    stroke-width: 1px;
  }
  .tick {
    font-size: var(--t1);
    fill: var(--muted);
  }
  .crest {
    fill: none;
    stroke-width: 1.5px;
    stroke-linejoin: round;
  }
  .crest.p {
    stroke: var(--series-1);
  }
  .crest.r {
    stroke: var(--series-2);
  }
  .hit {
    fill: transparent;
    cursor: pointer;
  }
  .cursor {
    stroke: var(--muted);
    stroke-width: 1px;
    stroke-dasharray: 3 3;
    pointer-events: none;
  }
  .link {
    cursor: pointer;
  }
  a:hover .link,
  a:focus-visible .link {
    text-decoration: underline;
  }
  a:focus-visible {
    outline: 2px solid var(--accent, currentColor);
  }
  .lens {
    stroke: var(--bad);
    stroke-width: 1px;
  }
  .lbl {
    font-size: var(--t2);
    font-weight: 600;
  }
  .val,
  .name {
    font-size: var(--t1);
    fill: var(--muted);
  }
  .warn {
    fill: var(--bad-ink);
  }
</style>
