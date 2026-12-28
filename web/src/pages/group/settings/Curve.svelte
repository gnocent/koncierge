<script lang="ts">
  // In the middle of the top row: what is not read, its height in messages and its colour the age of the oldest, or the rebalances over a sliding
  // hour past their threshold. On it: when the lag began, when somebody was told, the time lost between the two, and the rule proposed.
  import { reading, span as span5, type Reading } from '../../../lib/readout';
  import { lagReading } from '../lag/read';
  import AgedArea from '../../../components/group/draw/AgedArea.svelte';
  import { minutesAt } from '../../../lib/localDate';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import TimeMarks from '../../../components/group/draw/TimeMarks.svelte';
  import { textWidth } from '../../../lib/fitText';
  import { area, timeAxis } from '../../../lib/groupDraw';
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, hour, kilo, span } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import { prefs } from '../../../lib/prefs.svelte';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import type { RuleLine } from '../../../lib/ruleLines';
  import { place, thresholds, type Box, type Word } from './curve';
  import type { WatchFacts } from './watch';

  let { model, facts, rises, at, rules = [] }: { model: GroupModel; facts: WatchFacts; rises: number | null; at: number | undefined; rules?: RuleLine[] } = $props();
  const uid = $props.id();

  const FOLD = 96;
  const GUTTER = 42;
  const loop = $derived(!facts.ringing.length ? (facts.over[0]?.loop?.often && facts.over[0].loop.hourly.length ? facts.over[0].loop : null) : null);
  const first = $derived(facts.ringing[0]?.since ?? null);

  const wide = (text: string) => textWidth(text, '600 13px sans-serif');
  /** A round step under the greatest value: two to four of them. */
  const steps = (max: number) => {
    const p = 10 ** Math.floor(Math.log10(max)), s = [0.2, 0.25, 0.5, 1, 2, 5].map((v) => v * p).find((v) => max / v < 4.5)!;
    return Array.from({ length: Math.floor(max / s) }, (_, i) => (i + 1) * s);
  };
  /** What the retention deleted unread, at every column: only where nothing was read since before the first one. */
  const erased = $derived.by(() => {
    if (!model.total.lost || model.rows.some((r) => r.lastAdvance !== null && r.lastAdvance > model.win.from)) return null;
    return Array.from({ length: model.win.cols }, (_, i) => {
      const l = model.rows.map((r) => r.lostCells[i]).filter((v): v is number => v !== null && v !== undefined);
      return l.length ? l.reduce((a, v) => a + v, 0) : null;
    });
  });

  /** A column of the unread messages, or a slice of five minutes of the rebalances. */
  function said(i: number): Reading | null {
    if (loop) {
      const v = loop.hourly[i];
      return v ? { when: span5((v.t - 300) * 1000, 300_000), lines: [{ key: 'turns', colour: 'var(--warn)', name: t('gsettings.read.rebalances'), value: v.count === null ? null : count(v.count) }] } : null;
    }
    const lag = lagReading(model.win, i, model.total.lagCells[i], model.total.behindCells[i], model.total.open);
    const gone = erased?.[i];
    return gone ? { ...lag, lines: [...lag.lines, { colour: 'var(--bad)', name: t('gsettings.read.erased'), value: `${count(gone)} msg` }] } : lag;
  }

  function frame(w: number, h: number) {
    const a0 = GUTTER + (model.cut ? FOLD : 0), x1 = w - 2, top = 56, base = h - 28;
    const read = timeAxis({ from: model.win.from, now: model.now, past: at !== undefined && Date.now() / 1000, short: model.cut, x0: a0, x1, offsetMin: minutesAt });
    // In a narrow frame over a short time, the round hours would touch: only those with room for their text are written.
    let edge = -Infinity;
    const axis = { ...read, hours: read.hours.filter((v) => v.x - edge >= 44 && ((edge = v.x), true)) };
    const cells = loop ? loop.hourly.map((v) => v.count) : model.total.lagCells;
    const max = loop ? Math.max(loop.threshold, ...loop.hourly.map((v) => v.count ?? 0)) : Math.max(1000, ...cells.map((v) => v ?? 0));
    const k = (base - top) / max;
    const last = loop ? (loop.hourly.at(-1)?.count ?? null) : model.total.lag;
    const lastY = base - (cells.at(-1) ?? 0) * k - 8;

    // ── the lines and their words
    const inside = (v: number | null | undefined) => v !== null && v !== undefined && v >= model.win.from && v <= model.now;
    const began = !loop && inside(facts.began) ? axis.x(facts.began!) : null;
    const told = !loop && inside(first) ? axis.x(first!) : null;
    const again = !loop && inside(rises) ? axis.x(rises!) : null;
    const offer = !loop && facts.proposed?.drawn ? axis.x(facts.proposed.at) : null;
    const taken: Box[] = [];
    const limits = loop ? [] : thresholds(rules, { x0: a0, base, max, k, wide, label: (v) => t('gsettings.curve.threshold', { n: kilo(v) }) });
    for (const l of limits) taken.push({ x0: l.x, x1: l.x + wide(l.text) + 14, y0: l.y - 22, y1: l.y - 3 });
    const lastText = last === null ? '' : count(last);
    let lastX = x1;
    if (told !== null && told > x1 - wide(lastText) - 8) lastX = told - 8;
    if (lastText) taken.push({ x0: lastX - wide(lastText) - 2, x1: lastX, y0: lastY - 13, y1: lastY + 3 });
    // The time lost, between the two lines where it fits; the headline says it anyway.
    const lost = began !== null && told !== null && told - began > 62 && facts.wait !== null ? { a: began, b: told, text: span(Math.round(facts.wait / 60) * 60) } : null;
    if (lost) taken.push({ x0: (lost.a + lost.b) / 2 - 26, x1: (lost.a + lost.b) / 2 + 26, y0: 0, y1: 20 });
    const words: Word[] = [];
    if (began !== null) words.push({ id: 'began', at: began, prefer: 'left', forms: [[t('gsettings.curve.began', { time: hour(facts.began!) })], [t('gsettings.curve.began1'), t('gsettings.curve.began2', { time: hour(facts.began!) })]] });
    if (told !== null) words.push({ id: 'told', at: told, prefer: 'right', sign: 24, forms: [[t('gsettings.curve.told', { time: hour(first!) })], [t('gsettings.curve.told1'), t('gsettings.curve.told2', { time: hour(first!) })]] });
    if (again !== null) words.push({ id: 'rises', at: again, prefer: 'left', forms: [[t('gsettings.curve.rises', { time: hour(rises!) })], [t('gsettings.curve.rises1'), t('gsettings.curve.rises2', { time: hour(rises!) })]] });
    const marks = [began, told, again].filter((v): v is number => v !== null);
    const placed = place(words, { x0: 0, x1: w, top: 4, taken, rules: marks, wide });
    const foot = Math.max(20, ...placed.map((p) => p.box.y1));
    // A line starts under the words it would cross.
    const from = (x: number) => Math.max(4, ...placed.filter((p) => p.box.x0 < x && x < p.box.x1).map((p) => p.box.y1 + 2));
    return { a0, x1, base, top, axis, k, cells, max, lastText, lastX, lastY, began, told, again, offer, lost, limits, placed, from, offerY: Math.min(foot + 8, base - 8) };
  }
</script>

<DrawBox label={t(loop ? 'gsettings.curve.loopLabel' : 'gsettings.curve.label')} minW={260} minH={170}>
  {#snippet children(w, h)}
    {@const f = frame(w, h)}
    <g use:reading={{ n: loop ? loop.hourly.length : model.win.cols, x0: f.a0, x1: f.x1, top: f.top, bottom: f.base, read: said }}>
    <rect class="surface" x={f.a0} y={f.top} width={Math.max(0, f.x1 - f.a0)} height={Math.max(0, f.base - f.top)} />
    {#each steps(f.max) as v (v)}
      <path class="grid" data-v={v} d="M{f.a0} {f.base - v * f.k}H{f.x1}" />
      <text class="m" x={GUTTER - 6} y={f.base - v * f.k + 4} font-size="12" text-anchor="end">{kilo(v).replace('000 000', 'M')}</text>
    {/each}
    {#if loop}
      <linearGradient id="gs-turns-{uid}" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="warn" stop-opacity="0.22" /><stop offset="1" class="warn" stop-opacity="0.8" /></linearGradient>
      {#each area(f.cells, { x0: f.a0, x1: f.x1, base: f.base, k: f.k }) as s (s.line)}<path d={s.fill} fill="url(#gs-turns-{uid})" /><path data-curve="turns" class="turns" d={s.line} />{/each}
      {@const y = f.base - loop.threshold * f.k}
      {@const label = t('gsettings.curve.threshold', { n: loop.threshold })}
      {#if loop.since !== null}
        <rect x={f.a0} y={f.top} width={Math.max(0, f.axis.x(loop.since) - f.a0)} height={f.base - f.top} fill="url(#gd-missing)"><title>{t('gsettings.curve.unread', { time: hour(loop.since) })}</title></rect>
      {/if}
      <path class="rule" d="M{f.a0} {y}H{f.x1}" />
      <rect class="plate" x={f.x1 - wide(label) - 26} y={y - 24} width={wide(label) + 14} height="19" rx="6" />
      <text class="b" x={f.x1 - 19} y={y - 10} text-anchor="end">{label}</text>
    {:else}
      <AgedArea cells={model.total.lagCells} ages={model.total.behindCells} x0={f.a0} x1={f.x1} base={f.base} k={f.k} curve="lag" />
      {#if erased}
        {#each area(erased, { x0: f.a0, x1: f.x1, base: f.base, k: f.k }) as s (s.line)}<path d={s.fill} fill="url(#gd-stuck)" /><path class="gone" d={s.line} />{/each}
        {@const gone = erased[0] ?? 0}
        {@const pills = [{ y: f.base - (gone * f.k) / 2, text: t('gsettings.curve.lost', { n: count(model.total.lost) }) }, { y: f.base - ((gone + (model.total.lagCells[0] ?? gone)) * f.k) / 2, text: t('gsettings.curve.readable', { n: count((model.total.lag ?? 0) - (model.total.lost ?? 0)) }) }]}
        {#each pills as p (p.text)}
          <rect class="plate" x={f.a0 + 12} y={p.y - 10} width={wide(p.text) + 14} height="19" rx="6" />
          <text class="b" x={f.a0 + 19} y={p.y + 4}>{p.text}</text>
        {/each}
      {/if}
    {/if}
    <path class="floor" d="M{f.a0} {f.base}H{f.x1}" />
    <TimeMarks axis={f.axis} y={h - 9} folded={model.cut ? { from: model.win.from, y0: f.top, y1: f.base } : undefined} />
    {#each f.limits as l (l.name)}
      <g data-testid="group-settings-threshold" data-name={l.name} data-value={l.value}>
        <path class="limit" d="M{f.a0} {l.y}H{f.x1}" />
        <rect class="plate" x={l.x} y={l.y - 22} width={wide(l.text) + 14} height="19" rx="6" />
        <text class="b" x={l.x + 7} y={l.y - 8}>{l.text}</text>
      </g>
    {/each}
    {#if f.began !== null}<path class="rule" d="M{f.began} {f.from(f.began)}V{f.base}" />{/if}
    {#if f.told !== null}<path class="told" d="M{f.told} {f.from(f.told)}V{f.base}" />{/if}
    {#if f.again !== null}<path class="rule" d="M{f.again} {f.from(f.again)}V{f.base}" />{/if}
    {#if f.offer !== null}
      <path class="offer" d="M{f.offer} {f.offerY}V{f.base}" /><circle class="dot" cx={f.offer} cy={f.offerY} r="4" />
    {/if}
    {#if f.lost}
      <path class="bracket" d="M{f.lost.a + 4} 12H{f.lost.b - 4}M{f.lost.a + 4} 7v10M{f.lost.b - 4} 7v10" />
      <rect class="paper" x={(f.lost.a + f.lost.b) / 2 - 24} y="3" width="48" height="18" />
      <text class="m" x={(f.lost.a + f.lost.b) / 2} y="16.5" text-anchor="middle">{f.lost.text}</text>
    {/if}
    {#each f.placed as p (p.id)}
      {#if p.id === 'told'}<Pic name="bell" x={p.side === 'right' ? p.box.x0 : p.box.x1 - 20} y={p.box.y0} size={20} />{/if}
      {#each p.lines as line, i (i)}
        <text class="b" class:bad={p.id === 'told'} x={p.x} y={p.y + i * 17} text-anchor={p.side === 'left' ? 'end' : 'start'}>{line}</text>
      {/each}
    {/each}
    {#if f.lastText}<text class="b halo" x={f.lastX} y={f.lastY} text-anchor="end">{f.lastText}</text>{/if}
    </g>
  {/snippet}
</DrawBox>

<style>
  path {
    fill: none;
  }
  .surface {
    fill: transparent;
  }
  .grid {
    stroke: var(--border);
  }
  .floor {
    stroke: var(--border-strong);
  }
  .rule {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .limit {
    stroke: var(--text);
    stroke-width: 1.5;
    stroke-dasharray: 7 4;
  }
  .told {
    stroke: var(--bad);
    stroke-width: 2;
  }
  .gone {
    stroke: var(--bad);
  }
  .turns {
    stroke: var(--warn);
    stroke-width: 2;
  }
  .warn {
    stop-color: var(--warn);
  }
  .offer {
    stroke: var(--accent);
    stroke-width: 2;
    stroke-dasharray: 4 4;
  }
  .dot {
    fill: var(--surface);
    stroke: var(--accent);
    stroke-width: 2;
  }
  .bracket {
    stroke: var(--bad);
    stroke-width: 1.4;
  }
  .plate,
  .paper {
    fill: var(--surface);
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
  }
</style>
