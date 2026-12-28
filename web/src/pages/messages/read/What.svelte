<script lang="ts">
  // The panel of « what to read »: the four ways, how many, « Aller à », the day of production, then what the way chosen
  // takes and how the bytes are decoded. It writes the address; nothing is read before « Lire ».
  import Blocks from '../../../components/Blocks.svelte';
  import KeyFormatBlocks from '../../../components/messages/KeyFormat.svelte';
  import SchemaContext from '../../../components/messages/SchemaContext.svelte';
  import type { TopicTimeline } from '../../../lib/api/topics';
  import { bytes, dateTime, duration, num, shortCount, shortTime } from '../../../lib/format';
  import { t } from '../../../lib/i18n';
  import { CAPS, LASTS, spanMs, type Address, type Mode } from '../../../lib/messages/address';
  import { spanText, understand } from '../../../lib/messages/jump';
  import { keepKeyFormat } from '../../../lib/messages/keyFormat';
  import { INTERNAL_FORMATS, isInternalTopic, VALUE_FORMATS } from '../../../lib/messages/valueFormat';
  import { clockWord, local, localMoment } from '../../../lib/localDate';
  import { prefs } from '../../../lib/prefs.svelte';
  import { tip } from '../../../lib/tip';
  import { router } from '../../../lib/router.svelte';
  import { countPatch, dateAt, formatShut, dayOf, fromDate, hoursOf, jumpPatch, modeOf, MODES, pick, shapeOf, shutOf, windowOf, windowPatch, WINDOWS, xOf, type Patch, type Window } from './what';
  import { reading } from '../../../lib/readout';
  import { dayRead } from '../../../components/messages/dayRead';

  let { cluster, topic, addr, ids, chosenParts, end, timeline, covered, contexts, keyMasked, valueMasked }: {
    cluster: string;
    topic: string;
    addr: Address;
    ids: number[];
    /** The partitions of the sentence; absent: all of them. */
    chosenParts?: Set<number>;
    /** The end of the log of the one partition chosen. */
    end?: number;
    /** Null while asked; false when it could not be had. */
    timeline: TopicTimeline | null | false;
    /** The duration (ms) that the last reading covers, when one was made. */
    covered: number | null;
    contexts: string[];
    keyMasked: boolean;
    valueMasked: boolean;
  } = $props();

  const mode = $derived(modeOf(addr));
  // The clock that the dates asked are written on, by its name: UTC, or the zone of the browser.
  const clock = $derived(prefs.zone === 'utc' ? t('messages.clockUtc') : t('messages.clockLocal', { zone: Intl.DateTimeFormat().resolvedOptions().timeZone }));
  const write = (p: Patch) => router.set(p, false);
  // Where the four drawings light up, out of 12 ticks.
  const LIT: Record<Mode, [number, number]> = { last: [9, 11], date: [4, 11], offset: [4, 7], tail: [10, 11] };

  const day = $derived(timeline ? dayOf(timeline, chosenParts) : null);
  let width = $state(0);
  const H = 130;
  const TOP = 22;
  const shape = $derived(day && width ? shapeOf(day, width, H - TOP) : null);
  const from = $derived(addr.fromSpan ? Date.now() - spanMs(addr.fromSpan)! : addr.from);
  const mark = $derived(!day || !width ? null : mode === 'date' && from !== undefined ? xOf(day, from, width) : mode === 'last' ? width - 4 : null);
  const hours = $derived(!day || !width ? [] : hoursOf(day, width).map((h) => ({ x: h.x, text: shortTime(h.at) })));
  function choose(e: MouseEvent) {
    if (!day) return;
    const box = (e.currentTarget as SVGElement).getBoundingClientRect();
    const at = dateAt(day, e.clientX - box.left, box.width);
    if (at !== null) write(fromDate(at));
  }

  let typed = $state('');
  const jump = $derived(understand(typed, ids, addr.partition));
  const problem = $derived(jump.kind === 'ask' ? t('messages.jump.ask', { offset: num(jump.offset) }) : jump.kind === 'bounds' ? t('messages.jump.bounds', { p: jump.partition, min: jump.min, max: jump.max }) : '');
  function go() {
    const p = jumpPatch(jump);
    if (p) write(p);
  }

  const field = (ms: number | undefined) => (ms === undefined || !Number.isFinite(ms) ? '' : local(ms));
  function setDate(name: 'from' | 'until', value: string) {
    const ms = localMoment(value).ms;
    write({ [name]: Number.isFinite(ms) ? ms : null, cursor: null, wait: 1 });
  }
  function setNumber(name: 'offset' | 'until_offset' | 'around' | 'before' | 'after', value: string) {
    write({ [name]: /^\d+$/.test(value.trim()) ? Number(value) : null, ...(name === 'offset' ? { around: null } : {}), ...(name === 'around' ? { offset: null } : {}), wait: 1 });
  }
  const formats = $derived(isInternalTopic(topic) ? INTERNAL_FORMATS : VALUE_FORMATS);
  const formatChoices = $derived(
    ['auto', ...formats].map((f) => {
      const shut = formatShut(f, keyMasked, valueMasked);
      return { value: f as string, text: f === 'auto' ? t('mread.panel.registry') : f, off: !!shut, why: shut ? t(`messages.valueAs.${shut}`) : undefined };
    }),
  );

  // A block fills « Du » and « Au »; it stays taken while the address holds the dates it wrote.
  let taken = $state.raw<{ window: Window; from: number; until: number }>();
  const shown = $derived(taken && taken.from === addr.from && taken.until === addr.until ? taken.window : null);
  function takeWindow(window: Window) {
    const [a, b] = windowOf(window, Date.now(), prefs.zone === 'utc');
    taken = { window, from: a, until: b };
    write(windowPatch(a, b));
  }
</script>

{#snippet number(name: 'offset' | 'until_offset' | 'around' | 'before' | 'after', label: string, value: number | undefined)}
  <label><b>{label}</b><input inputmode="numeric" value={value ?? ''} onchange={(e) => setNumber(name, e.currentTarget.value)} data-testid={`messages-${name.replace('_', '-')}`} /></label>
{/snippet}

<div class="what">
  <div class="modes" role="group" aria-label={t('messages.how')} data-testid="messages-how">
    {#each MODES as m (m)}
      {@const why = shutOf(m, addr, ids.length, router.num('at') !== undefined)}
      {@const [a, b] = LIT[m]}
      <button type="button" class="mode" aria-pressed={mode === m} disabled={!!why} use:tip={m === 'tail' && addr.partition === undefined && !addr.parts ? t('messages.tailAll') : ''} onclick={() => write(pick(m, end))} data-testid={`messages-how-${m}`}>
        <svg viewBox="0 0 92 26" width="92" height="26" aria-hidden="true">
          {#each Array.from({ length: 12 }, (_, i) => i) as i (i)}
            <rect class:lit={i >= a && i <= b} x={i * 7.6 + 1} y={i >= a && i <= b ? 3 : 9} width="5" height={i >= a && i <= b ? 20 : 8} rx="2" />
          {/each}
          {#if m === 'date'}<path class="start" d="M29 0v26" />{/if}
          {#if m === 'tail'}<circle cx="87" cy="13" r="4.5" />{/if}
        </svg>
        <span><b>{t(`mread.panel.${m}`)}</b><small data-testid={why ? `messages-how-${m}-why` : undefined}>{why ? t(`mread.panel.shut.${why}`) : t(`mread.panel.${m}Sub`)}</small></span>
      </button>
    {/each}
  </div>

  <div class="row">
    {#if mode !== 'tail'}
      {@const said = mode === 'last' ? (addr.last ?? CAPS[0]) : addr.limit}
      <b>{t(mode === 'last' ? 'mread.panel.howMany' : 'mread.panel.atMost')}</b>
      {#each mode === 'last' ? LASTS : CAPS as n (n)}
        <button type="button" class="block" aria-pressed={said === n} onclick={() => write(countPatch(mode, n))} data-testid={`messages-count-${n}`}>{num(n)}</button>
      {/each}
    {/if}
    <label class="to"><b>{t('messages.jump.label')}</b><input autocomplete="off" bind:value={typed} placeholder={t('mread.panel.jumpPh')} onkeydown={(e) => e.key === 'Enter' && !e.ctrlKey && (e.preventDefault(), go())} data-testid="messages-jump-input" /></label>
    {#if problem}<span class="bad" data-testid="messages-jump-problem">{problem}</span>{/if}
  </div>

  <div class="day" bind:clientWidth={width} data-testid="messages-day">
    {#if day && shape}
      <p class="muted"><b>{shortCount(day.produced)}</b> {t('mread.panel.produced')}</p>
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions (« Aller à » and the date field say the same by the keyboard) -->
      <svg {width} height={H + 20} onclick={choose} use:reading={{ n: day.total.length, x0: 0, x1: width, top: TOP, bottom: H, read: dayRead(day, t('mread.panel.produced')) }} data-testid="messages-day-curve" data-from={day.from} data-to={day.from + day.step * day.total.length}>
        <defs>
          <linearGradient id="what-fill" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity="0.12" /><stop offset="1" stop-color="var(--series-1)" stop-opacity="0.45" /></linearGradient>
          <pattern id="what-hole" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><line x1="0" y1="0" x2="0" y2="7" stroke="var(--border-strong)" stroke-width="2" /></pattern>
        </defs>
        <rect x="0" y={TOP} {width} height={H - TOP} fill="transparent" />
        {#each shape.holes ?? [] as [x0, x1] (x0)}<rect x={x0} y={TOP} width={x1 - x0} height={H - TOP} fill="url(#what-hole)"><title>{t('mread.panel.hole')}</title></rect>{/each}
        <g transform={`translate(0 ${TOP})`}>{#each shape as run (run.line)}<path d={run.area} fill="url(#what-fill)" /><path class="line" d={run.line} data-curve="produced" />{/each}</g>
        {#if mark !== null}
          {#if mode === 'date'}<rect class="span" x={mark} y={TOP} width={Math.max(4, width - mark)} height={H - TOP} />{/if}
          <rect class="mark" x={mark} y={TOP} width="4" height={H - TOP} />
          {#if mode === 'date' && from !== undefined}
            <text class="said" x={mark > width / 2 ? mark - 8 : mark + 12} y={TOP + 14} text-anchor={mark > width / 2 ? 'end' : 'start'}>{t('mread.say.since', { time: shortTime(from) })}</text>
          {:else if covered !== null}
            <text class="said" x={width - 10} y={TOP + 12} text-anchor="end">{t('mread.panel.readHere', { d: duration(covered) })}</text>
          {/if}
        {/if}
        {#each hours as h (h.x)}<text class="hour" x={h.x} y={H + 16} text-anchor="middle">{h.text}</text>{/each}
        <text class="said" x={width} y={H + 16} text-anchor="end">{t('mread.panel.now')}</text>
      </svg>
    {:else}
      <p class="muted" data-testid="messages-day-unknown">{t(timeline === false ? 'mread.panel.noDay' : 'mread.panel.dayAsked')}</p>
    {/if}
  </div>

  {#if mode === 'date'}
    <div class="row" title={clockWord()}>
      <label><b>{t('mread.panel.since')}</b><input type="datetime-local" step="1" value={field(from)} onchange={(e) => setDate('from', e.currentTarget.value)} data-testid="messages-from" /></label>
      <label><b>{t('mread.panel.until')}</b><input type="datetime-local" step="1" value={field(addr.until)} onchange={(e) => setDate('until', e.currentTarget.value)} data-testid="messages-until" /></label>
      {#if from !== undefined}<span class="muted">{dateTime(from, true)}</span>{/if}
      <span class="muted" data-testid="messages-zone">{clock}</span>
    </div>
    <div class="row">
      <Blocks bare label={t('messages.window')} name="messages-window" choices={WINDOWS.map((w) => ({ value: w, text: t(`messages.window.${w}`) }))} value={shown} onchange={takeWindow} />
    </div>
    {#if addr.fromSpan}<p class="muted span" data-testid="messages-span">{t('messages.span', { span: spanText(addr.fromSpan) })}{router.num('at') !== undefined ? ` ${t('messages.spanPast')}` : ''}</p>{/if}
  {:else if mode === 'offset'}
    <div class="row">
      {@render number('around', t('mread.panel.around'), addr.around)}
      {@render number('before', t('mread.panel.before'), addr.around === undefined ? undefined : addr.aroundBefore)}
      {@render number('after', t('mread.panel.after'), addr.around === undefined ? undefined : addr.aroundAfter)}
      {@render number('offset', t('mread.panel.start'), addr.offset)}
      {@render number('until_offset', t('mread.panel.stop'), addr.untilOffset)}
    </div>
  {/if}

  <div class="row decode">
    <b>{t('mread.panel.decode')}</b>
    <KeyFormatBlocks {topic} value={addr.keyAs as ''} masked={keyMasked} onchange={(f) => (keepKeyFormat(cluster, topic, f), write({ key_as: f, wait: 1 }))} />
    <Blocks label={t('messages.valueAs.label')} name="messages-valueas" value={addr.valueAs || 'auto'} choices={formatChoices} onchange={(f: string) => write({ value_as: f === 'auto' ? null : (f as (typeof formats)[number]), wait: 1 })} />
    <SchemaContext {contexts} value={addr.schemaContext} onchange={(c) => write({ schema_context: c || null, wait: 1 })} />
  </div>
</div>

<style>
  .span {
    margin: 0;
  }
  .what {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
  }
  .modes {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: var(--s2);
  }
  .mode {
    display: flex;
    align-items: center;
    gap: var(--s3);
    min-height: 62px;
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    color: var(--text);
    text-align: left;
  }
  .mode[aria-pressed='true'] {
    border: 2px solid var(--accent);
    background: var(--accent-soft);
  }
  .mode:disabled {
    border-style: dashed;
    cursor: not-allowed;
  }
  .mode:disabled b {
    color: var(--muted);
  }
  .mode:disabled svg {
    opacity: 0.5;
  }
  .mode svg {
    flex: none;
  }
  .mode rect {
    fill: var(--border);
    stroke: var(--border-strong);
  }
  .mode rect.lit {
    fill: color-mix(in srgb, var(--series-2) 34%, var(--surface));
    stroke: var(--series-2);
  }
  .start {
    stroke: var(--accent);
    stroke-width: 2.4;
  }
  circle {
    fill: var(--ok);
    stroke: var(--surface);
  }
  b,
  small {
    display: block;
  }
  small {
    font-size: var(--t1);
    color: var(--muted);
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
  }
  label {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .to {
    margin-left: var(--s3);
  }
  .decode {
    align-items: flex-end;
  }
  input[inputmode] {
    width: 9rem;
  }
  .block {
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
  }
  .block[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 600;
  }
  .bad {
    color: var(--warn-ink);
  }
  p {
    margin: 0;
  }
  .day svg {
    display: block;
    cursor: pointer;
    font-size: var(--t1);
  }
  .line {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.6;
  }
  .span {
    fill: var(--series-2);
    fill-opacity: 0.2;
  }
  .mark {
    fill: var(--series-2);
  }
  .said {
    fill: var(--text);
    font-weight: 600;
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4px;
    stroke-opacity: 0.8;
  }
  .hour {
    fill: var(--muted);
  }
  @media (max-width: 900px) {
    .modes {
      grid-template-columns: minmax(0, 1fr);
    }
    .to {
      margin-left: 0;
    }
  }
</style>
