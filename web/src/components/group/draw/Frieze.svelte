<script lang="ts">
  // One scale of time for a whole screen: one band per measure, its name at the left, its values at the right; what happens at an instant
  // crosses them all. A band may instead be a section of named lines (`FriezeSection`). The curves of a band are drawn by the snippet `band`, with the tools it is handed. `DrawDefs` is on the screen.
  // Under 640 px the name stands over its band, with its first value only.
  import { untrack, type Snippet } from 'svelte';
  import type { Cells } from '../../../lib/fil';
  import { shortDate, sinceClock } from '../../../lib/format';
  import { textWidth } from '../../../lib/fitText';
  import { minutesAt } from '../../../lib/localDate';
  import { clearSpot, columns, friezeAxis, groupPills, placePills } from '../../../lib/frieze';
  import { area, tint, TINTS, type Tint } from '../../../lib/groupDraw';
  import { foldMarks, heights } from '../../../lib/friezeLayout';
  import { cut } from '../../../lib/lineLabels';
  import { aim, dotsAt, edge, hideReading, nearest, rings, showReading, span } from '../../../lib/readout';
  import { tip } from '../../../lib/tip';
  import DrawBox from './DrawBox.svelte';
  import DrawPick from './DrawPick.svelte';
  import DrawPicto from './DrawPicto.svelte';
  import FriezeSection from './FriezeSection.svelte';
  import TimeMarks from './TimeMarks.svelte';
  import type { CurveLook, FriezeBand, FriezeBox, FriezeHole, FriezeMark, FriezePill, FriezeTools } from './frieze.types';

  let {
    label,
    from,
    end,
    now,
    n,
    at = $bindable(null),
    bands,
    band,
    h,
    chosen = '',
    chosenBand = '',
    onpick = () => {},
    onpill = () => {},
    pills,
    pillsName,
    pillsEmpty,
    marks = [],
    holes = [],
    before,
    rightNote,
    sides = { names: 192, values: 206 },
    tools,
    needed = $bindable(0),
  }: {
    label: string;
    from: number;
    end: number;
    now: number;
    n: number;
    at?: number | null;
    bands: FriezeBand[];
    band: Snippet<[id: string, box: FriezeBox]>;
    /** The height of the drawing. */
    h?: number;
    /** The pill that is open, and the band or lane that is chosen. */
    chosen?: string;
    chosenBand?: string;
    onpick?: (id: string) => void;
    /** The changes of the pill picked: several when they stand too close to be told apart. */
    onpill?: (ids: string[]) => void;
    pills?: FriezePill[];
    pillsName?: string;
    /** Said on the first line when nothing changed. */
    pillsEmpty?: string;
    marks?: FriezeMark[];
    holes?: FriezeHole[];
    before?: string;
    rightNote?: string;
    /** Given back: the least height the drawing takes, with the row of the words of its marks. */
    needed?: number;
    /** The width kept at the left for the names, at the right for the values. */
    sides?: { names: number; values: number };
    /** HTML at the right of the title of a section, over the drawing: a field, a way back. */
    tools?: Snippet<[id: string]>;
  } = $props();

  const GAP = 13;
  const HEAD = 36;
  const FOOT = 30;
  const TITLE = 25;
  const NAME = 18;

  let seen = $state(0);
  // Wider names hold more letters before they are cut.
  /** The width of the second column of values: that of its heading or of its longest value. */
  const columnOf = (q: FriezeBand) => Math.max(58, ...(q.head ?? []).slice(1).map((name) => textWidth(name, '13px sans-serif') + 12), ...q.rows.flatMap((row) => row.values.slice(1).map((v) => textWidth(v, '600 13px sans-serif') + 12)));
  /** The side of the values, wider when a row of two values would touch its own name. */
  const asks = $derived(Math.max(sides.values, ...bands.flatMap((q) => q.rows.filter((row) => row.values.length > 1).map((row) => Math.ceil(textWidth(row.name, '13px sans-serif') + textWidth(row.values[0], '600 13px sans-serif') + columnOf(q) + 40)))));
  // Kept while an instant is read: the values change with it, the scale of time does not move under the pointer.
  let rest = 0;
  const right = $derived.by(() => (at === null || !rest ? (rest = asks) : rest));
  const nameChars = $derived(Math.max(17, Math.floor((sides.names - 80) / 9)));
  const sized = $derived(bands.some((b) => b.min !== undefined || b.lanes?.some((l) => l.min !== undefined)));
  const wanted = $derived(h ?? (pills ? 34 : 0) + 30 + FOOT + bands.length * 110);
  // What stands over a band, and over each of its lines, in a box of that width.
  const above = (b: FriezeBand, narrow: boolean) => (b.section ? TITLE : narrow ? HEAD : 0);
  const named = (b: FriezeBand, narrow: boolean) => (b.section && narrow ? NAME : 0);
  const sizes = $derived(bands.map((b) => ({ min: b.min ?? 0, most: b.most ?? b.min ?? 0, common: b.section?.common, lanes: b.lanes?.map((l) => ({ min: l.min ?? 22, most: l.most ?? l.min ?? 22, span: l.span })) })));
  // Never lower than the least its bands ask.
  const tall = $derived.by(() => {
    if (!sized) return wanted;
    const narrow = seen > 0 && seen < 640;
    const least = bands.reduce((s, b, i) => s + above(b, narrow) + (b.lanes?.length ?? 0) * named(b, narrow) + (sizes[i].lanes?.reduce((a, l) => a + l.min, 0) ?? sizes[i].min), 0);
    return Math.max(wanted, floor(least));
  });
  const floor = (least: number) => (pills ? 34 : 0) + (marks.length || before ? 38 : 8) + GAP * (bands.length - 1) + FOOT + least;
  $effect(() => {
    if (!sized) return;
    const narrow = seen > 0 && seen < 640;
    needed = floor(bands.reduce((s, b, i) => s + above(b, narrow) + (b.lanes?.length ?? 0) * named(b, narrow) + (sizes[i].lanes?.reduce((a, l) => a + l.min, 0) ?? sizes[i].min), 0));
  });
  const shown = $derived((pills ?? []).filter((p) => !p.shut).sort((p, q) => p.from - q.from));
  // What the bands say at the instant, for a screen reader.
  const spoken = $derived(
    bands
      .map((b) => ({ name: b.name, said: (b.section ? (b.lanes ?? []).map((l) => `${l.name} ${(l.cells ?? []).map((c) => c.words).join(' · ')}`) : b.rows.map((r) => `${r.name} ${r.values.join(' · ')}`)).join(', ') }))
      .filter((b) => b.said)
      .map((b) => `${b.name} : ${b.said}`),
  );

  function layout(w: number) {
    const narrow = w < 640;
    const a = narrow ? 8 : sides.names, b = narrow ? w - 8 : w - right;
    const time = columns(from, end, n, a, b);
    // The words of the marks take a second row when they would run into each other.
    const ends: number[] = [before ? a + before.length * 7 + 24 : 0, 0];
    const shownMarks = foldMarks(marks, time.x);
    const heads = [...shownMarks]
      .filter((m) => m.words)
      .sort((p, q) => p.at - q.at)
      .map((m) => {
        const px = time.x(m.at), wide = m.words!.length * 7.6 + 8;
        // The side asked for, unless its words would leave the drawing and the other side holds them.
        const fits = { left: px >= wide, right: px + wide <= w };
        const left = m.side ? (fits[m.side] ? m.side === 'left' : fits.left) : px - a > wide + 4 || (!fits.right && fits.left);
        const x0 = left ? px - wide : px;
        const row = x0 >= ends[0] ? 0 : 1;
        ends[row] = x0 + wide;
        return { ...m, px, left, row };
      });
    const top = pills ? 34 : 0;
    const head = heads.some((m) => m.row) ? 38 : heads.length || before ? 22 : 8;
    const first = top + head;
    const foot = tall - FOOT;
    const taken = bands.reduce((s, q) => s + above(q, narrow) + (q.lanes?.length ?? 0) * named(q, narrow), 0);
    const room = Math.max(0, foot - first - GAP * (bands.length - 1) - taken);
    const parts = bands.reduce((s, q) => s + (q.part ?? 0), 0) || 1;
    const fit = sized ? heights(sizes, room) : undefined;
    let y = first;
    const boxes = bands.map((q, j) => {
      const height = fit ? fit[j].band : Math.round((room * (q.part ?? 0)) / parts);
      const over = above(q, narrow), line = named(q, narrow);
      let under = y + over;
      const lanes = (q.lanes ?? []).map((l, i) => {
        const each = fit ? fit[j].lanes[i] : height / q.lanes!.length;
        const at = under + line;
        under = at + each;
        return { ...l, y: at, h: each };
      });
      const all = height + lanes.length * line;
      const box = { band: q, y: y + over, h: all, top: y, c: y + over + all / 2, lanes, k: fit?.[j].k };
      y += over + all + GAP;
      return box;
    });
    const groups = groupPills(shown.map((p) => time.x(p.from))).map((ranks) => {
      const all = ranks.map((i) => shown[i]);
      const [one] = all;
      const many = all.length > 1;
      return {
        ids: all.map((p) => p.id),
        px: time.x(one.from),
        icon: many ? ('events' as const) : one.icon,
        words: many ? String(all.length) : one.words,
        short: many ? String(all.length) : one.short,
        title: all.map((p) => p.words).join(' · '),
        tone: all.some((p) => p.tone === 'bad') ? 'bad' : all.find((p) => p.tone)?.tone,
        on: all.some((p) => p.id === chosen),
      };
    });
    const places = placePills(groups, a - 6, b + 6);
    const lines = [...shownMarks.map((m) => time.x(m.at)), ...shown.flatMap((p) => [time.x(p.from), ...(p.to === undefined ? [] : [time.x(p.to)])])];
    return { narrow, a, b, time, shownMarks, heads, first, foot, boxes, groups, places, lines, axis: friezeAxis({ from, end, now, a, b, offsetMin: minutesAt, today: Date.now() }) };
  }

  const clamp = (i: number) => Math.min(n - 1, Math.max(0, i));

  // What the band under the pointer says beside it (`lib/readout`); the hour under the axis is kept for the bands that say nothing.
  let root = $state<SVGGElement>();
  let speaking = $state(false);
  let asked: { g: ReturnType<typeof layout>; at?: { x: number; y: number } } | null = null;
  let frame = 0;

  function move(e: PointerEvent, g: ReturnType<typeof layout>) {
    const svg = (e.currentTarget as SVGGElement).ownerSVGElement!.getBoundingClientRect();
    const x = e.clientX - svg.left;
    at = x >= g.a && x <= g.b ? g.time.col(x) : null;
    // From the corner of the drawing: what scrolls before the next image moves both.
    asked = { g, at: { x, y: e.clientY - svg.top } };
    later();
  }

  const later = () => (frame ||= requestAnimationFrame(speak));

  function hush() {
    cancelAnimationFrame(frame);
    frame = 0;
    if (root) hideReading(root);
    speaking = false;
  }

  function speak() {
    frame = 0;
    if (at === null || !asked || !root?.ownerSVGElement) return hush();
    const { g } = asked;
    const r = root.ownerSVGElement.getBoundingClientRect();
    // From the keyboard: the band chosen, else the first one that reads.
    const held = (bx: (typeof g.boxes)[number]) => bx.band.id === chosenBand || bx.lanes.some((l) => l.id === chosenBand);
    const y = asked.at?.y ?? null;
    const bx = y === null ? (g.boxes.find((q) => q.band.read && held(q)) ?? g.boxes.find((q) => q.band.read)) : g.boxes.find((q) => y >= q.top - 5 && y <= q.y + q.h + 5);
    // The band as it is now: `g` holds the one of the last move.
    const band = bands.find((b) => b.id === bx?.band.id);
    if (!bx || !band?.read) return hush();
    const lane = y === null ? bx.lanes.find((l) => l.id === chosenBand) : bx.lanes.find((l) => y >= l.y && y < l.y + l.h);
    const x = r.left + g.time.mid(at);
    const py = r.top + (y ?? (lane ? lane.y + lane.h / 2 : bx.c));
    const drawn = root.querySelector(`[data-testid="frieze-${CSS.escape(band.id)}"]`);
    const dots = drawn ? dotsAt(drawn, x, (g.b - g.a) / n) : [];
    const aimed = nearest(dots, py);
    const said = band.read(at, aimed, lane?.id);
    const { lines, more } = Array.isArray(said) ? { lines: said, more: undefined } : said;
    if (!lines.length) return hush();
    const step = (end - from) / n;
    showReading(root, { x, y: py, right: edge(r.left + g.b, g.b - g.a), dots: rings(dots, lines) }, { when: span(from + at * step, step), lines: aim(lines, aimed), more });
    speaking = true;
  }

  // What is read again, or walked to, is said again where the bubble stands.
  $effect(() => {
    void [bands, at];
    untrack(() => speaking && later());
  });
  $effect(() => {
    const el = root;
    if (!el) return;
    const gone = (e: Event) => {
      speaking = false;
      // The arrows laid both: the Escape that closes the bubble takes its instant with it.
      if ((e as CustomEvent<boolean>).detail && !asked?.at) at = null;
    };
    el.addEventListener('readouthide', gone);
    return () => {
      el.removeEventListener('readouthide', gone);
      cancelAnimationFrame(frame);
      frame = 0;
      hideReading(el);
    };
  });

  function key(e: KeyboardEvent, g: ReturnType<typeof layout>) {
    if (e.key === 'Escape' && at !== null) at = null;
    else if (e.key === 'ArrowLeft') at = clamp((at ?? n) - 1);
    else if (e.key === 'ArrowRight') at = clamp((at ?? n - 2) + 1);
    else return;
    e.preventDefault();
    asked = { g };
    if (at === null) hush();
    else later();
  }

  function leave(e: PointerEvent) {
    if (e.pointerType !== 'mouse') return;
    at = null;
    hush();
  }

  const fill = (paint: Tint, down: boolean) => (down && paint === 'read' ? 'url(#gd-read)' : tint(paint, 'bed'));
</script>

{#snippet over(w: number)}
  {@const g = layout(w)}
  {#each g.boxes as bx (bx.band.id)}
    <!-- Narrow, the title leaves it no room: the screen puts it elsewhere. -->
    {#if bx.band.section && !g.narrow}<div class="tools" style="top: {bx.top - 4}px; right: {w - g.b}px">{@render tools!(bx.band.id)}</div>{/if}
  {/each}
{/snippet}

<div data-testid="frieze" bind:clientWidth={seen}>
  <DrawBox {label} h={tall} minW={280} over={tools ? over : undefined}>
    {#snippet children(w)}
      {@const g = layout(w)}
      <!-- The arrows move the instant from whatever is focused inside; the slider at the foot is the stop of the keyboard. -->
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <g bind:this={root} onpointermove={(e) => move(e, g)} onpointerdown={(e) => move(e, g)} onpointerleave={leave} onkeydown={(e) => key(e, g)} onfocusout={() => asked && !asked.at && hush()}>
        <rect x="0" y="0" width={w} height={tall} fill="transparent" />
        {#each g.axis.hours as t (t.t)}<line class="grid" x1={t.x} x2={t.x} y1={g.first} y2={g.foot} />{/each}

        {#each shown as p (p.id)}
          {#if p.to !== undefined}
            <rect x={g.time.x(p.from)} y={g.first} width={Math.max(0, g.time.x(p.to) - g.time.x(p.from))} height={g.foot - g.first} fill={tint(p.tone ?? 'plain', 'chip')} opacity="0.35" />
          {/if}
        {/each}
        {#each g.shownMarks as m, i (i)}
          {#if m.to !== undefined}
            <rect x={g.time.x(m.at)} y={g.first} width={Math.max(0, g.time.x(m.to) - g.time.x(m.at))} height={g.foot - g.first} fill={tint(m.tone ?? 'plain', 'chip')} opacity="0.35" />
          {/if}
        {/each}
        {#each holes as q, i (i)}
          {@const l = Math.max(g.a, g.time.x(q.from))}
          {@const width = Math.max(0, Math.min(g.b, g.time.x(q.to)) - l)}
          {#each g.boxes.filter((bx) => !q.bands || q.bands.includes(bx.band.id)) as bx (bx.band.id)}
            <rect x={l} y={bx.y} {width} height={bx.h} rx="6" fill="url(#gd-missing)" opacity="0.55" />
          {/each}
        {/each}

        {#each g.boxes as bx, i (bx.band.id)}
          {#if i}<line class="sep" x1="14" x2={w - 14} y1={bx.top - GAP / 2} y2={bx.top - GAP / 2} />{/if}
          {#snippet level(y: number, words: string, o?: { rule?: boolean })}
            {@const inside = g.narrow || o?.rule || (words.length > 7 && Math.abs(y - bx.c) < 22)}
            <line class={o?.rule ? 'rule' : 'sep'} x1={g.a} x2={g.b} y1={y} y2={y} />
            <text class="m" class:halo={inside} x={inside ? g.a + 6 : g.a - 8} y={inside ? y - 4 : y + 4} font-size="12" text-anchor={inside ? 'start' : 'end'}>{words}</text>
          {/snippet}
          {#snippet base(y: number)}<line class="base" x1={g.a} x2={g.b} y1={y} y2={y} />{/snippet}
          {#snippet sep(y: number)}<line class="sep" x1={g.a} x2={g.b} y1={y} y2={y} />{/snippet}
          {#snippet curve(cells: Cells, y0: number, height: number, max: number, look?: CurveLook)}
            {@const plot = { x0: g.a, x1: g.b, base: y0, k: height / (max || 1) }}
            {@const paint = look?.paint ?? 'plain'}
            {#each area(cells, plot) as s, k (k)}
              {#if !look?.dash}<path d={s.fill} fill={fill(paint, height < 0)} />{/if}
              <path data-curve={look?.key} d={s.line} fill="none" stroke={TINTS[paint]} stroke-width={look?.width ?? 1.75} stroke-dasharray={look?.dash ? '4 3' : undefined} />
            {/each}
            {#if look?.past}
              {#each area(look.past, plot) as s, k (k)}<path class="past" data-curve={look.key && `past:${look.key}`} d={s.line} />{/each}
            {/if}
          {/snippet}
          {#snippet peak(cells: Cells, y0: number, height: number, max: number, say: (v: number, col: number) => string, paint: Tint = 'plain')}
            {@const top = Math.max(...cells.map((v) => v ?? -Infinity))}
            {#if Number.isFinite(top)}
              {@const col = cells.indexOf(top)}
              {@const px = g.time.mid(col)}
              {@const py = y0 - top * (height / (max || 1))}
              {@const words = say(top, col)}
              {@const half = words.length * 3.6}
              {@const tx = clearSpot(px, half, g.lines, g.a, g.b)}
              {#if tx !== null}
                <circle class="dot" cx={px} cy={py} r="3.5" stroke={TINTS[paint]} />
                <text class="b halo" x={tx} y={py + (height < 0 ? 19 : Math.abs(tx - px) < half + 6 ? -9 : 4)} text-anchor="middle">{words}</text>
              {/if}
            {/if}
          {/snippet}
          {#snippet dot(y: number, paint: Tint = 'produced')}
            {#if at !== null}<circle class="dot" cx={g.time.mid(at)} cy={y} r="4" stroke={TINTS[paint]} />{/if}
          {/snippet}
          {#snippet hole(since: number, until: number, y: number, height: number)}
            {@const l = Math.max(g.a, g.time.x(since))}
            <rect x={l} {y} width={Math.max(0, Math.min(g.b, g.time.x(until)) - l)} {height} rx="4" fill="url(#gd-missing)" opacity="0.55" />
          {/snippet}
          {@const F = { a: g.a, b: g.b, at, col: at ?? n - 1, x: g.time.x, mid: g.time.mid, level, base, sep, curve, peak, said, dot, hole }}
          {#if bx.band.pickable}
            <DrawPick label={bx.band.name} pressed={chosenBand === bx.band.id} onpick={() => onpick(bx.band.id)} data-testid="frieze-{bx.band.id}" data-anchor={bx.band.anchor}>
              {@render body(w, g, bx, F)}
            </DrawPick>
          {:else}
            <g data-testid="frieze-{bx.band.id}" data-anchor={bx.band.anchor}>{@render body(w, g, bx, F)}</g>
          {/if}
          {#if bx.band.section}{@render section(w, g, bx, true)}{/if}
          {#each bx.band.section ? [] : bx.lanes as l (l.id)}
            {#if l.pickable}
              <DrawPick label={l.name} pressed={chosenBand === l.id} onpick={() => onpick(l.id)} data-testid="frieze-{l.id}">{@render lane(w, g, l)}</DrawPick>
            {:else}
              <g data-testid="frieze-{l.id}">{@render lane(w, g, l)}</g>
            {/if}
          {/each}
          {#if bx.band.action}{@render button(g, bx, bx.band.action)}{/if}
        {/each}

        {#each holes as q, i (i)}
          {#if q.words}
            {@const covered = g.boxes.filter((bx) => !q.bands || q.bands.includes(bx.band.id))}
            {@const wide = q.words.length * 7.6 + 24}
            <!-- The words of a hole much narrower than they are would only hide the readings around it, which say it when pointed at. -->
            {#if covered.length && (q.from === q.to || Math.min(g.b, g.time.x(q.to)) - Math.max(g.a, g.time.x(q.from)) >= wide / 3)}
              {@const middle = Math.min(g.b - wide / 2, Math.max(g.a + wide / 2, (g.time.x(q.from) + g.time.x(q.to)) / 2))}
              {@const c = covered[Math.floor((covered.length - 1) / 2)].c}
              <rect class="plate" x={middle - wide / 2} y={c - 15} width={wide} height="30" rx="8" />
              <text class="b" x={middle} y={c + 5} text-anchor="middle">{q.words}</text>
            {/if}
          {/if}
        {/each}

        {#each g.shownMarks as m, i (i)}
          <line class="mark" class:thin={m.fold} x1={g.time.x(m.at)} x2={g.time.x(m.at)} y1={g.first - 4} y2={g.foot + (m.fold ? 0 : 4)} />
          {#if m.kind === 'operation' && m.to !== undefined}<rect class="span" x={g.time.x(m.at)} y={g.first - 12} width={Math.max(6, g.time.x(m.to) - g.time.x(m.at))} height="16" rx="6" />{/if}
          {#if m.kind === 'gesture'}<circle class="point" cx={g.time.x(m.at)} cy={g.first - 4} r="5" />{/if}
          {#if m.tip ?? m.words}<g use:tip={m.tip ?? m.words}><line class="hit" x1={g.time.x(m.at)} x2={g.time.x(m.at)} y1={g.first - 4} y2={g.foot} /></g>{/if}
          {#if m.to !== undefined && !m.fold}<line class="mark" x1={g.time.x(m.to)} x2={g.time.x(m.to)} y1={g.first - 4} y2={g.foot + 4} />{/if}
        {/each}
        {#each g.heads as m, i (i)}
          <text class="b halo {m.tone ?? ''}" x={m.px + (m.left ? -8 : 8)} y={g.first - 8 - (g.heads.some((q) => q.row) && !m.row ? 16 : 0)} text-anchor={m.left ? 'end' : 'start'}><title>{m.words}</title>{m.words}</text>
        {/each}
        {#if before}<text class="m" x={g.a} y={g.first - 8 - (g.heads.some((q) => q.row) ? 16 : 0)}>← {before}</text>{/if}

        {#if at !== null}
          <line class="cursor" x1={g.time.mid(at)} x2={g.time.mid(at)} y1={g.first} y2={g.foot + 4} />
        {/if}

        {#if pills}{@render firstLine(w, g)}{/if}

        <TimeMarks axis={g.axis} y={g.foot + 17} />
        {#if at !== null && !speaking}
          {@const x = Math.min(g.b - 46, Math.max(g.a + 46, g.time.mid(at)))}
          <rect class="plate edge" {x} y={g.foot + 7} width="92" height="19" rx="6" transform="translate(-46 0)" />
          <text class="b" {x} y={g.foot + 20} font-size="12" text-anchor="middle">{sinceClock(g.time.when(at), now)}</text>
        {/if}
        <rect
          class="slider"
          x={g.a}
          y={g.foot + 2}
          width={g.b - g.a}
          height={FOOT - 4}
          fill="transparent"
          role="slider"
          tabindex="0"
          aria-label={label}
          aria-valuemin={0}
          aria-valuemax={n - 1}
          aria-valuenow={at ?? n - 1}
          aria-valuetext={[`${shortDate(g.time.when(at ?? n - 1))} ${sinceClock(g.time.when(at ?? n - 1), g.time.when(at ?? n - 1))}`, ...spoken].join(' ; ')}
        />
      </g>
    {/snippet}
  </DrawBox>
</div>

{#snippet body(w: number, g: ReturnType<typeof layout>, bx: ReturnType<typeof layout>['boxes'][number], F: FriezeTools)}
  {@const q = bx.band}
  {@const on = chosenBand === q.id}
  <rect x="3" y={bx.top - 5} width={w - 6} height={bx.y + bx.h - bx.top + 10} rx="9" fill={on ? 'var(--tint)' : 'transparent'} />
  {#if q.section}
    {@render section(w, g, bx, false)}
  {:else if g.narrow}
    <DrawPicto name={q.icon} x={g.a} y={bx.top + 6} size={18} />
    <g use:tip={q.name.length > 20 ? q.name : ''}>
      <text class="b" x={g.a + 24} y={bx.top + 20}>{cut(q.name, 20)}</text>
    </g>
    {#if q.rows[0]}
      <text x={g.b} y={bx.top + 20} text-anchor="end"><tspan class="m">{q.rows[0].name}</tspan><tspan class="b {q.rows[0].level ?? ''}" dx="5">{q.rows[0].values.join(' · ')}</tspan></text>
    {/if}
  {:else}
    <DrawPicto name={q.icon} x={14} y={bx.c - 13} size={24} />
    <g use:tip={q.tip ?? (q.name.length > nameChars ? q.name : '')}>
      <text class="b" x="48" y={q.sub ? bx.c - 2 : bx.c + 5} font-size="15">{cut(q.name, nameChars)}</text>
    </g>
    {#if q.sub}
      <g use:tip={q.sub.length > 20 ? q.sub : ''}>
        <text class="m" x="48" y={bx.c + 15}>{cut(q.sub, 20)}</text>
      </g>
    {/if}
    {@const two = q.rows.some((row) => row.values.length > 1)}
    {@const step = q.rows.length > 2 ? 19 : 22}
    {@const first = bx.c - ((q.rows.length - (q.head ? 0 : 1)) * step) / 2 + 4.5}
    <!-- A heading longer than its column pushes the one before it; the values keep clear of the name of their row. -->
    {@const column = columnOf(q)}
    {#if q.head}
      {#each q.head as name, i (i)}
        <text class="m" x={w - 14 - (q.head.length - 1 - i) * column} y={first} text-anchor="end">{name}</text>
      {/each}
    {/if}
    {#each q.rows as row, i (i)}
      {@const y = first + (i + (q.head ? 1 : 0)) * step}
      <text class="m" x={w - right + 16} {y}>{row.name}</text>
      {#each row.values as value, k (k)}
        <text class="b {row.level ?? ''}" x={w - 14 - (two ? row.values.length - 1 - k : 0) * column} {y} text-anchor="end">{value}</text>
      {/each}
    {/each}
  {/if}
  {@render band(q.id, { x: g.a, y: bx.y, h: bx.h, F, lanes: bx.lanes.map(({ id, y, h }) => ({ id, y, h })), k: bx.k })}
  {#if on}<rect class="chosen" x="3" y={bx.top - 5} width={w - 6} height={bx.y + bx.h - bx.top + 10} rx="9" />{/if}
{/snippet}

{#snippet section(w: number, g: ReturnType<typeof layout>, bx: ReturnType<typeof layout>['boxes'][number], front: boolean)}
  <FriezeSection band={bx.band} lanes={bx.lanes} top={bx.top} {front} {w} a={g.a} narrow={g.narrow} values={right} x={g.time.x} chosen={chosenBand} {onpick} />
{/snippet}

{#snippet lane(w: number, g: ReturnType<typeof layout>, l: ReturnType<typeof layout>['boxes'][number]['lanes'][number])}
  {@const y = l.y + l.h / 2 + 4}
  <rect x={g.a} y={l.y} width={w - g.a - 6} height={l.h} rx="6" fill={chosenBand === l.id ? 'var(--tint)' : 'transparent'} />
  <g use:tip={l.name.length > 16 ? l.name : ''}>
    <text class="m" class:halo={g.narrow} x={g.narrow ? g.a + 4 : g.a - 8} {y} font-size="12" text-anchor={g.narrow ? 'start' : 'end'}>{cut(l.name, 16)}</text>
  </g>
  <text class="b {l.level ?? ''}" class:halo={g.narrow} x={g.narrow ? g.b - 4 : w - 14} {y} font-size="12" text-anchor="end">{l.values.join(' · ')}</text>
  {#if chosenBand === l.id}<rect class="chosen" x={g.a} y={l.y} width={w - g.a - 6} height={l.h} rx="6" />{/if}
{/snippet}

{#snippet button(g: ReturnType<typeof layout>, bx: ReturnType<typeof layout>['boxes'][number], act: NonNullable<FriezeBand['action']>)}
  <!-- Narrow: after the name, on its line. -->
  {@const x = g.narrow ? g.a + 34 + cut(bx.band.name, 20).length * 8 : 48}
  {@const y = g.narrow ? bx.top + 20 : bx.c + (bx.band.sub ? 33 : 24)}
  <DrawPick label={act.words} pressed={act.pressed ?? false} onpick={act.onpick} data-testid={act.testid}>
    <rect x={x - 4} y={y - 14} width={act.words.length * 7.6 + 8} height="20" rx="6" fill="transparent" />
    <text class="b link" {x} {y}>{act.words}</text>
  </DrawPick>
{/snippet}

{#snippet firstLine(w: number, g: ReturnType<typeof layout>)}
  <line class="sep" x1={g.a} x2={g.b} y1="17" y2="17" />
  {#if !g.narrow && pillsName}
    <DrawPicto name="events" x={14} y={5} size={24} />
    <text class="b" x="48" y="22" font-size="15">{cut(pillsName, 17)}</text>
  {/if}
  {#if !g.narrow && rightNote}<text class="m" x={w - right + 16} y="22">{rightNote}</text>{/if}
  {#if !shown.length && pillsEmpty}<text class="m halo" x={g.a + 8} y="22">{pillsEmpty}</text>{/if}
  {#each shown as p (p.id)}
    {@const on = chosen === p.id}
    <line class="from" class:on x1={g.time.x(p.from)} x2={g.time.x(p.from)} y1="29" y2={g.foot + 4} />
    {#if p.to !== undefined}<line class="from" class:on x1={g.time.x(p.to)} x2={g.time.x(p.to)} y1={g.first} y2={g.foot + 4} />{/if}
  {/each}
  {#each g.groups as p, i (p.ids[0])}
    {@const q = g.places[i]}
    <DrawPick label={p.title} pressed={p.on} onpick={() => onpill(p.ids)} data-testid="frieze-{p.ids[0]}">
      <g use:tip={q.mode === 'words' && p.ids.length === 1 ? '' : p.title}>
        <rect class="pill {p.tone ?? ''}" class:on={p.on} x={q.x} y="5" width={q.w} height="24" rx="8" />
        <DrawPicto name={p.icon} x={q.x + 4} y={9} />
        {#if q.mode !== 'icon'}<text class="b" x={q.x + 26} y="21.5">{q.mode === 'words' ? p.words : p.short}</text>{/if}
      </g>
    </DrawPick>
  {/each}
{/snippet}


{#snippet said(x: number, y: number, words: string, o?: { end?: boolean; muted?: boolean })}
  <text class="halo" class:m={o?.muted} class:b={!o?.muted} {x} {y} text-anchor={o?.end ? 'end' : 'start'}>{words}</text>
{/snippet}

<style>
  .tools {
    position: absolute;
  }
  .grid,
  .sep {
    stroke: var(--border);
  }
  .base {
    stroke: var(--border-strong);
  }
  .rule {
    stroke: var(--text);
    stroke-opacity: 0.6;
    stroke-dasharray: 4 3;
  }
  .past {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.25;
  }
  .mark {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .span {
    fill: color-mix(in srgb, var(--accent) 16%, var(--surface));
    stroke: var(--accent);
  }
  .point {
    fill: color-mix(in srgb, var(--accent-2) 55%, var(--surface));
    stroke: var(--accent-2);
    stroke-width: 1.5;
  }
  .hit {
    stroke: transparent;
    stroke-width: 12;
  }
  .mark.thin {
    stroke-width: 1;
  }
  .cursor {
    stroke: var(--accent);
    stroke-width: 1.5;
    pointer-events: none;
  }
  .from {
    stroke: var(--text);
    stroke-opacity: 0.55;
    stroke-width: 1.25;
  }
  .from.on {
    stroke: var(--accent);
    stroke-opacity: 1;
    stroke-width: 2;
  }
  .pill {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .pill.warn {
    stroke: var(--warn);
  }
  .pill.bad {
    stroke: var(--bad);
  }
  .pill.on {
    fill: var(--accent-soft);
    stroke: var(--accent);
    stroke-width: 2;
  }
  .dot {
    fill: var(--surface);
    stroke-width: 2;
  }
  .plate {
    fill: var(--surface);
  }
  .edge {
    stroke: var(--accent);
  }
  .chosen {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
    pointer-events: none;
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
    stroke-linejoin: round;
  }
  text.b.link {
    fill: var(--accent);
  }
  .slider:focus-visible {
    outline: 2px solid var(--accent);
  }
</style>
