<script lang="ts">
  // The drawing of the list: from what each application reads to what still waits, through its steps and its instances. Tall lines where
  // something is found, thin ones for the others. The geometry is `frame.ts`; this file puts the words and the paints on it.
  import Barrel from '../../components/streams/Barrel.svelte';
  import Seat from '../../components/streams/Seat.svelte';
  import StreamDefs from '../../components/streams/StreamDefs.svelte';
  import AgedArea from '../../components/group/draw/AgedArea.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import Pic from '../../components/group/draw/DrawPicto.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import type { StreamItem, StreamStep } from '../../lib/api/ecosystem';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { bytes } from '../../lib/format';
  import { agePaint, link, tint } from '../../lib/groupDraw';
  import { lateLevel } from '../../lib/groupFacts';
  import { count, kilo, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { recoveryShare } from '../../lib/streams';
  import { areaOf, type StreamPeriod } from '../../lib/streamsDraw';
  import { keptWhy, lagBubble, quiet, wrongs } from './facts';
  import { frame, type Line, type Tall } from './frame';
  import { stepAge } from './table';
  import { instancesOf } from './instances';
  import { whyText } from '../../lib/streamsWhy';
  import { lagRead } from '../../components/streams/lagRead';
  import { reading } from '../../lib/readout';

  let { stale = false, items, height, period, now, chosen, asked = null, onpick, live, computing }: { /** The application the address chooses: a second click opens it. */ asked?: string | null; /** The reading or its pass is old: nothing is said green. */ stale?: boolean; items: StreamItem[]; height: number; period: StreamPeriod; now: number; chosen: string | null; onpick: (name: string) => void; live: boolean; computing: boolean } = $props();

  let width = $state(0);
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const fit = (text: string, room: number, size = 13, bold = false) => fitMiddle(text, room, `${bold ? '600 ' : ''}${size}px ${family}`);
  const wide = (text: string, size = 13, bold = false) => textWidth(text, `${bold ? '600 ' : ''}${size}px ${family}`);

  /** Under the last line: what the drawing takes, its legend being that of the card. */
  const bottom = (f: ReturnType<typeof frame>) => {
    const last = f.rows.at(-1);
    if (last) return last.y + last.h + (f.hidden ? 28 : 8);
    const t = f.tall.at(-1);
    return t ? t.y + t.h + 8 : 38;
  };
  const whole = $derived(frame(items, Math.max(900, width), height));
  const most = $derived(Math.max(1, ...items.flatMap((a) => a.steps.flatMap((s) => s.stores.map((k) => k.bytes ?? 0)))));
  const head = $derived(t('slist.head.unread', { period: t(`band.win.${period}`) }));

  const sum = (s: StreamStep) => s.stores.reduce((n, k) => n + (k.bytes ?? 0), 0);
  const size = (s: StreamStep) => (s.stores.some((k) => k.bytes === null) ? (sum(s) ? `≥ ${bytes(sum(s))}` : '—') : bytes(sum(s)));
  const part = (b: number | null) => (b === null ? null : b / most);
  const stepTip = (s: StreamStep) =>
    s.stores.length ? t('slist.stepTip', { n: s.index, states: tn('slist.states', s.stores.length), size: size(s) }) : t('slist.stepTip.none', { n: s.index });
  /** The age of what waits for a step, for its tip; nothing when it is not known. */
  const age = (s: StreamStep) => {
    const v = stepAge(s.behind_ms);
    return v === null ? '' : v === 'upToDate' ? t('slist.upToDate') : t('slist.stepTip.age', { d: span(v / 1000) });
  };
  const oneCopy = (s: StreamStep) => s.stores.some((k) => k.copies === 1);
  const level = (a: StreamItem) => (a.findings?.some((f) => f.level === 'bad') ? 'bad' : a.findings?.length ? 'warn' : null);

  /** Why a curve or the instances are missing: the date of the view, the pass under way, or neither. */
  const why = $derived(t(!live ? 'slist.top.past' : computing ? 'slist.top.computing' : 'slist.top.unmeasured'));

  /** The words of what waits of an application. */
  function waiting(a: StreamItem) {
    const lag = !a.lag_known ? t('slist.lag.unmeasured') : t(a.lag === 1 ? 'slist.top.unread.one' : 'slist.top.unread.other', { v: kilo(a.lag) });
    const old = a.behind_ms != null && a.behind_ms >= 60_000;
    const age = a.behind_judged === false ? t('slist.notJudged') : old ? span(a.behind_ms! / 1000) : a.behind_ms != null || (a.lag_known && a.lag === 0) ? t('slist.upToDate') : a.lag_known ? t('slist.lag.noAge') : '';
    const tone = lateLevel(a.behind_ms);
    return { lag, old, age, long: old ? t('slist.lag.oldest', { d: age }) : age, cls: tone === 'bad' || tone === 'warn' ? tone : null };
  }

  /** What is wrong in words, at most `lines` of them, the rest counted. */
  function said(a: StreamItem, lines: number, narrow: boolean) {
    const all = wrongs(a, now, { t, tn }).map((w) => ({ level: w.level as string, text: narrow ? w.short : w.text }));
    const share = recoveryShare(a);
    if (share !== undefined && a.state !== 'Empty' && a.state !== 'Dead') all.push({ level: 'warn', text: t('slist.recovering', { p: Math.round(share * 100) }) });
    if (!all.length) {
      const q = quiet([a], stale);
      return [q === 'clean' ? { level: 'ok', text: t('slist.nothing') } : { level: 'm', text: q === 'unjudged' ? t('slist.unjudged') : '' }];
    }
    const shown = all.slice(0, lines);
    const left = all.length - shown.length;
    if (left) shown[shown.length - 1] = { ...shown.at(-1)!, text: shown.at(-1)!.text + t('slist.wrongMore', { n: left }) };
    return shown;
  }

  /** The count of the lines folded, with what may be said of them. */
  function others(f: ReturnType<typeof frame>) {
    const q = quiet(f.folded, stale);
    return tn(q === 'clean' ? 'slist.others.quiet' : q === 'unjudged' ? 'slist.others.unjudged' : 'slist.others', f.hidden);
  }

  /** The area of what waits over the period; null where nothing was measured. */
  function curve(a: StreamItem, x0: number, x1: number, h: number) {
    const s = areaOf(a.day, a.hours, period);
    if (!s || !s.lag.some((v) => v !== null)) return null;
    const max = Math.max(1, ...s.lag.map((v) => v ?? 0));
    return { cells: s.lag, ages: s.behind, x0, x1, k: h / max, from: s.from, step: s.step * 1000 };
  }
</script>

{#snippet area(a: StreamItem, x0: number, x1: number, base: number, h: number)}
  {@const c = curve(a, x0, x1, h)}
  {#if c}
    <g use:reading={{ n: c.cells.length, x0, x1, read: lagRead(c.from, c.step, c.ages, c.cells) }}>
      <AgedArea cells={c.cells} ages={c.ages} x0={c.x0} x1={c.x1} k={c.k} {base} curve="lag" />
      <rect class="read-zone" x={x0} y={base - h} width={Math.max(0, x1 - x0)} height={h} />
    </g>
    <line class="base" x1={x0} x2={x1} y1={base} y2={base} />
  {:else}
    <rect x={x0} y={base - h} width={x1 - x0} height={h} rx="4" fill="url(#gd-missing)" opacity="0.5"><title>{why}</title></rect>
    <!-- Words on the hatching where there is room for them; a thin line keeps its bubble. -->
    {#if h > 40 && wide(why) + 12 <= x1 - x0}
      <rect class="plate" x={(x0 + x1 - wide(why) - 12) / 2} y={base - h / 2 - 10} width={wide(why) + 12} height="20" rx="5" />
      <text class="m" x={(x0 + x1) / 2} y={base - h / 2 + 4.5} text-anchor="middle">{why}</text>
    {/if}
  {/if}
{/snippet}

{#snippet small(l: Line, c: number)}
  {#each l.steps as s, i (s.step.index)}
    <g>
      <title>{[stepTip(s.step), age(s.step)].filter(Boolean).join(' · ')}</title>
      <rect class="step" x={s.x} y={c - 8} width={s.w} height="16" rx="4" />
      {#if s.step.stores.length}<Barrel x={s.x + 8} base={c + 6} w={10} h={12} part={s.step.stores.some((k) => k.bytes === null) && !sum(s.step) ? null : Math.min(1, sum(s.step) / most)} red={oneCopy(s.step)} />{/if}
      {#if i}<path class="arrow" d="M{s.x - 8} {c}h6" />{/if}
    </g>
  {/each}
  {#if l.moreSteps}<text class="m" x={(l.steps.at(-1)?.x ?? whole.columns.c0) + 34} y={c + 4.5}>+{l.moreSteps}</text>{/if}
{/snippet}

{#snippet tall(f: ReturnType<typeof frame>, l: Tall)}
  {@const X = f.columns}
  {@const a = l.app}
  {@const c = l.y + l.h / 2}
  {@const roomy = l.roomy}
  {@const tone = level(a)}
  {@const tx = X.c0 + (roomy ? 50 : 42)}
  {@const lines = said(a, roomy && l.h > 140 ? 2 : 1, f.narrow)}
  {@const inst = instancesOf(a)}
  {@const w = waiting(a)}
  {#each l.topics as tp, i (tp.name)}
    {@const cy = tp.y + tp.h / 2}
    <path d={link(X.a1, cy - 6, X.c0, c - 6 + (i - (l.topics.length - 1) / 2) * 12 - 6, 12, 11)} fill={tint(a.state === 'Empty' || a.state === 'Dead' ? 'plain' : 'read', 'flow')} />
    <rect class="box" x={X.a0} y={tp.y} width={X.a1 - X.a0} height={tp.h} rx="8" />
    <Pic name="messages" x={X.a0 + 9} y={cy - 8} size={16} />
    <text x={X.a0 + 32} y={cy + 4.5}><title>{tp.name}</title>{fit(tp.name, X.a1 - X.a0 - 40)}</text>
  {/each}
  {#if l.moreTopics}<text class="m" font-size="12" x={X.a1} y={l.topics.at(-1)!.y + l.topics.at(-1)!.h + 15} text-anchor="end">{t('slist.more', { n: l.moreTopics })}</text>{/if}
  <DrawPick label={t('slist.pick', { name: a.name })} pressed={chosen === a.name} zoom={asked === a.name ? { x: X.c1 - 8, y: l.y + 8, name: a.name, open: true } : undefined} onpick={() => onpick(a.name)} data-testid="stream-row" data-app={a.name}>
    <rect class="app {tone ?? ''}" class:chosen={chosen === a.name} x={X.c0} y={l.y} width={X.c1 - X.c0} height={l.h} rx="11" />
    <Pic name="streams" x={X.c0 + 13} y={l.y + 10} size={roomy ? 26 : 20} />
    <text class="b" font-size="15" x={tx} y={l.y + 24}><title>{a.name}</title>{fit(a.name, X.c1 - tx - 90, 15, true)}</text>
    {#if a.confidence === 'probable'}<text class="m" x={X.c1 - 14} y={l.y + 24} text-anchor="end">{t('slist.probable')}</text>{/if}
    {#each lines as s, i (i)}
      <text class={s.level} x={tx} y={l.y + 43 + i * 18}><title>{s.text}</title>{fit(s.text, (roomy ? X.c1 - 14 : (l.steps[0]?.x ?? X.c1) - 8) - tx)}</text>
    {/each}
    {#if roomy}
      {@const cy = l.y + 43 + lines.length * 18}
      {@const ch = Math.min(74, l.y + l.h - 9 - cy)}
      {#each l.steps as s, i (s.step.index)}
        {@const kept = s.step.stores.length ? size(s.step) : s.w > 130 ? t('slist.stateless') : ''}
        <g>
          <title>{[stepTip(s.step), age(s.step), keptWhy(a, { t, tn })].filter(Boolean).join(' · ')}</title>
          <rect class="step" x={s.x} y={cy} width={s.w} height={ch} rx="8" />
          <text class="m" x={s.x + 9} y={cy + ch / 2 + 4.5}>{t('slist.step', { n: s.step.index })}</text>
        </g>
        {#each s.barrels as b (b.store.name)}
          <Barrel x={b.x} base={cy + ch - 6} w={17} h={ch - 12} part={part(b.store.bytes)} red={b.store.copies === 1} title={b.store.bytes === null ? t('slist.store.unsized', { name: b.store.name }) : t('slist.store', { name: b.store.name, size: bytes(b.store.bytes) })} />
        {/each}
        <text class="m" x={s.x + s.w - 8} y={cy + ch / 2 + 4.5} text-anchor="end">{s.moreStores ? `+${s.moreStores}` : wide(kept) <= s.w - 74 - s.barrels.length * 21 || !s.barrels.length ? kept : ''}</text>
        {#if i < l.steps.length - 1}<path class="arrow" d="M{s.x + s.w + 3} {cy + ch / 2}h15m-5 -4.5l6 4.5l-6 4.5" />{/if}
      {/each}
      {#if l.moreSteps}<text class="m" x={(l.steps.at(-1)?.x ?? X.c0) + (l.steps.at(-1)?.w ?? 0) + 6} y={cy + ch / 2 + 4.5}>+{l.moreSteps}</text>{/if}
    {:else}
      {@render small(l, c)}
    {/if}
  </DrawPick>
  <!-- its instances, and those that left -->
  {#each l.seats as s (s.x)}
    <Seat x={s.x} y={c - (roomy ? 30 : 22) + (26 - s.size) / 2} size={s.size} here={s.here} />
  {/each}
  {#if inst.here === null}
    {@const reason = a.instances?.why ? whyText(a.instances.why) : why}
    <text class="m" x={X.i0} y={roomy ? c + 16 : c + 19}><title>{reason}</title>{t('slist.inst.unknown')}</text>
    {#if roomy}<text class="m" font-size="12" x={X.i0} y={c + 34}><title>{reason}</title>{fit(reason, X.w0 - X.i0 - 8, 12)}</text>{/if}
  {:else if roomy}
    <text class="b" class:bad={!inst.here} x={X.i0} y={c + 16}>{inst.here ? tn('slist.top.instances', inst.here) : t('slist.inst.none')}</text>
    {#if inst.here || inst.before}<text class={inst.before && !inst.old ? 'warn' : 'm'} x={X.i0} y={c + 34}>{inst.before ? t('slist.inst.before', { n: inst.before }) : inst.machines ? tn('slist.inst.on', inst.machines) : ''}</text>{/if}
  {:else}
    <text class={!inst.here ? 'b bad' : inst.before && !inst.old ? 'warn' : 'm'} x={X.i0} y={c + 19}>{inst.before ? t('slist.inst.of', { n: inst.here, m: inst.before }) : !inst.here ? t('slist.inst.none') : tn('slist.top.instances', inst.here)}</text>
  {/if}
  <!-- what waits -->
  <g>
    {#if a.lag_rising}<title>{lagBubble(a, { t, tn })}</title>{/if}
    {#if roomy}
      {@const ah = Math.min(56, l.h - 62)}
      {@const base = c + ah / 2 - 14}
      {@render area(a, X.w0, X.w1, base, ah)}
      <text class="b {w.cls ?? ''}" font-size="15" x={X.w0} y={base + 20}>{w.lag}</text>
      <text class={w.cls ?? 'm'} x={X.w0} y={base + 38}>{w.long}</text>
    {:else}
      {@const tw = Math.max(wide(w.lag, 13, true), wide(w.age)) + 8}
      {@render area(a, X.w0, Math.max(X.w0 + 24, X.w1 - tw - 6), c + 17, 32)}
      <text class="b {w.cls ?? ''}" x={X.w1} y={c} text-anchor="end">{w.lag}</text>
      <text class={w.cls ?? 'm'} x={X.w1} y={c + 18} text-anchor="end">{w.age}</text>
    {/if}
  </g>
{/snippet}

<div class="rows" bind:clientWidth={width}>
  <StreamDefs />
  <DrawDefs />
  {#if width && width < 600}
    <!-- On a phone, one card an application: the four columns do not hold side by side. -->
    <ul class="cards">
      {#each items as a (a.name)}
        {@const inst = instancesOf(a)}
        {@const w = waiting(a)}
        <li>
          <button type="button" class="card {level(a) ?? ''}" aria-pressed={chosen === a.name} onclick={() => onpick(a.name)} data-testid="stream-row" data-app={a.name}>
            <b><svg width="16" height="16" aria-hidden="true"><Pic name="streams" x={0} y={0} size={16} /></svg> {a.name}</b>
            {#if a.confidence === 'probable'}<span class="muted">{t('slist.probable')}</span>{/if}
            {#each said(a, 2, false) as s, i (i)}<span class="said {s.level}">{s.text}</span>{/each}
            <span class="muted">{a.sources.length > 1 ? tn('slist.topics', a.sources.length) : (a.sources[0] ?? '')}{a.kept_total != null ? ` · ${bytes(a.kept_total)}` : ''}</span>
            <span class:bad={inst.here === 0}>{inst.here === null ? t('slist.inst.unknown') : inst.before ? t('slist.inst.of', { n: inst.here, m: inst.before }) : !inst.here ? t('slist.inst.none') : tn('slist.top.instances', inst.here)}</span>
            <span class={w.cls ?? ''}>{w.lag}{w.long ? ` · ${w.long}` : ''}</span>
          </button>
        </li>
      {/each}
    </ul>
  {:else if width}
    <DrawBox label={t('slist.draw')} h={bottom(whole)}>
      {#snippet children(w)}
        {@const f = frame(items, w, height)}
        {@const X = f.columns}
        <text class="m" x={X.a0} y="22">{t('slist.head.read')}</text>
        <text class="m" x={X.c0} y="22">{t('slist.head.app')}</text>
        <text class="m" x={X.i0} y="22">{t('slist.head.instances')}</text>
        <text class="m" x={X.w0} y="22">{head}</text>
        {#each f.tall as l (l.app.name)}{@render tall(f, l)}{/each}
        {#if f.rows.length}<line class="sep" x1={X.a0} x2={X.w1} y1={f.rows[0].y - 6} y2={f.rows[0].y - 6} />{/if}
        {#each f.rows as l (l.app.name)}
          {@const a = l.app}
          {@const c = l.y + l.h / 2}
          {@const inst = instancesOf(a)}
          {@const barW = f.narrow ? 60 : 92}
          <path d={link(X.a1, c - 6, X.c0 + 8, c - 6, 6, 6)} fill={tint('read', 'flow')} />
          <Pic name="messages" x={X.a0 + 6} y={c - 7} size={14} />
          <text x={X.a0 + 28} y={c + 4.5}><title>{a.sources.join(', ')}</title>{a.sources.length > 1 ? tn('slist.topics', a.sources.length) : fit(a.sources[0] ?? '', X.a1 - X.a0 - 34)}</text>
          <DrawPick label={t('slist.pick', { name: a.name })} pressed={chosen === a.name} zoom={asked === a.name ? { x: X.c1 - 8, y: l.y + 6, name: a.name, open: true } : undefined} onpick={() => onpick(a.name)} data-testid="stream-row" data-app={a.name}>
            <rect class="line" class:chosen={chosen === a.name} x={X.c0} y={l.y + 1} width={X.c1 - X.c0} height={l.h - 2} rx="6" />
            <Pic name="streams" x={X.c0 + 13} y={c - 7} size={14} />
            <text class={level(a) ?? ''} x={X.c0 + 34} y={c + 4.5}><title>{[a.name, ...wrongs(a, now, { t, tn }).map((x) => x.text)].join('\n')}</title>{fit(a.name, f.narrow ? 150 : 190)}</text>
            {@render small(l, c)}
            <text class="m" x={X.c1 - 13} y={c + 4.5} text-anchor="end"><title>{keptWhy(a, { t, tn })}</title>{a.kept_total != null ? bytes(a.kept_total) : '—'}</text>
          </DrawPick>
          <Pic name="host" x={X.i0} y={c - 7} size={14} />
          <text class={inst.here === 0 ? 'bad' : inst.before ? (inst.old ? 'm' : 'warn') : ''} x={X.i0 + 21} y={c + 4.5}>{inst.here === null ? '—' : inst.before ? t('slist.inst.of', { n: inst.here, m: inst.before }) : tn('slist.top.instances', inst.here)}</text>
          <rect x={X.w0} y={c - 4} width={barW} height="8" rx="3" fill={agePaint(a.behind_ms != null ? a.behind_ms / 1000 : a.lag_known && a.lag === 0 ? 0 : null)} opacity="0.8" />
          <text class="m" x={X.w1} y={c + 4.5} text-anchor="end">{a.lag_known ? t(a.lag === 1 ? 'slist.top.unread.one' : 'slist.top.unread.other', { v: count(a.lag) }) : '—'}</text>
        {/each}
        {#if f.hidden}<text class="b" x={X.c0 + 34} y={f.rows.at(-1)!.y + 44}>{others(f)}</text>{/if}
      {/snippet}
    </DrawBox>
  {/if}
</div>

<style>
  .read-zone {
    fill: transparent;
  }
  .rows {
    min-width: 0;
  }
  .cards {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .card {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--s1);
    width: 100%;
    min-width: 0;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    color: var(--text);
    font-family: inherit;
    font-size: var(--t2);
    text-align: left;
    overflow-wrap: anywhere;
  }
  .card.bad {
    border-color: var(--bad);
  }
  .card.warn {
    border-color: var(--warn);
  }
  .card[aria-pressed='true'] {
    border: 2px solid var(--accent);
  }
  .card .muted {
    color: var(--muted);
  }
  .card .bad {
    color: var(--bad-ink);
  }
  .card .warn {
    color: var(--warn-ink);
  }
  .card .ok {
    color: var(--ok-ink);
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .app {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .app.bad {
    fill: color-mix(in srgb, var(--bad) 6%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .app.warn {
    fill: color-mix(in srgb, var(--warn) 7%, var(--surface));
    stroke: var(--warn);
    stroke-width: 2;
  }
  .app.chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .plate {
    fill: var(--surface);
  }
  .line {
    fill: transparent;
  }
  .line.chosen {
    fill: var(--accent-soft);
  }
  .step {
    fill: var(--accent-soft);
    stroke: color-mix(in srgb, var(--accent) 30%, var(--surface));
  }
  .arrow {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.8;
  }
  .base,
  .sep {
    stroke: var(--border-strong);
  }
  text.ok {
    fill: var(--ok-ink);
  }
</style>
