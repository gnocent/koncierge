<script lang="ts">
  // The open lane of what people did: a row an account (or an object), a sign a gesture, named inside the frame where there is room; too
  // many outside it become columns of lilac. The opened gesture stands under its row, with its before and after. `DrawDefs` is on the screen.
  import { textWidth } from '../../lib/fitText';
  import { num, shortTime } from '../../lib/format';
  import { tn } from '../../lib/i18n';
  import DrawObject from '../group/draw/DrawObject.svelte';
  import DrawPick from '../group/draw/DrawPick.svelte';
  import DrawPicto from '../group/draw/DrawPicto.svelte';
  import Beside from './Beside.svelte';
  import Glyph from './Glyph.svelte';
  import LaneRow from './LaneRow.svelte';
  import Link from './Link.svelte';
  import { NATURE_COLOR, STACK, type Stack } from '../../lib/auditStack';
  import { arrange, bins, panelHeight, type Others, type PlacedRow } from './gestures';
  import type { Cell, GestureRow, Mark, Panel, TallCtx, Tone } from './types';

  let {
    ctx,
    rows,
    rest,
    opened,
    history = [],
    rowPick,
    stack,
  }: {
    ctx: TallCtx;
    rows: GestureRow[];
    rest?: Others;
    opened?: { id: string; title: string; sub: string; tone: Tone; panel?: Panel };
    /** How many over time, drawn beside the name of the lane; `n` is written where `counted`. */
    history?: { from: number; to: number; n: number; bad: number; unsure?: number; title: string; counted: boolean }[];
    /** The rows whose name can be chosen. */
    rowPick?: (row: GestureRow) => { pressed: boolean; onpick: () => void; zoom?: string } | undefined;
    /** The same, stacked by nature, as the summary counts them; it replaces `history` where given. */
    stack?: Stack | null;
  } = $props();

  const stacked = $derived.by(() => {
    if (!stack) return undefined;
    const most = Math.max(1, ...stack.columns.map((c) => c.total));
    const place = (from: number, to: number) => {
      const room = ctx.x(to) - ctx.x(from);
      const w = Math.max(2, Math.min(22, room - 2));
      return { x: ctx.x(from) + Math.max(0, room - w) / 2, w };
    };
    const columns = stack.columns.map((c) => {
      const h = 3 + (19 * c.total) / most;
      let up = 0;
      const parts = c.parts.map((p) => {
        const ph = Math.max(1.5, (h * p.n) / c.total);
        const part = { ...p, h: ph, up };
        up += ph;
        return part;
      });
      return { ...c, ...place(c.from, c.to), h, parts };
    });
    const pk = stack.peak && place(stack.peak.from, stack.peak.to);
    // Written on the right of the column, or on its left when the line ends there.
    const peak = stack.peak && pk && { text: stack.peak.text, ...pk, flip: pk.x + pk.w + 12 + textWidth(stack.peak.text, FONT) > ctx.x1 };
    return { columns, peak };
  });

  const peak = $derived(Math.max(1, ...history.map((c) => c.n)));
  const columnsOfTime = $derived(
    history.map((c) => {
      const room = ctx.x(c.to) - ctx.x(c.from);
      const w = Math.max(2, Math.min(22, room - 2));
      const h = 3 + (19 * c.n) / peak;
      const flagged = c.bad || c.unsure || 0;
      return { ...c, x: ctx.x(c.from) + Math.max(0, room - w) / 2, w, h, part: flagged ? Math.max(4, (h * flagged) / c.n) : 0, written: c.counted && room >= 60 };
    }),
  );

  const FONT = '12px sans-serif';
  /** More gestures than this outside the frame, on one row: columns. */
  const DENSE = 14;

  const placed = $derived(arrange({ rows, rest, opened, chosen: ctx.chosen, y: ctx.y, h: ctx.h }));
  const a = $derived(ctx.lens ? ctx.a : ctx.x0);
  const b = $derived(ctx.lens ? ctx.b : ctx.x1);
  const bad = (m: Mark) => m.tone === 'bad' || m.tone === 'refused';

  const fromCells = (cells: Cell[]) => cells.map((c) => ({ x: ctx.x(c.at), n: c.n, bad: c.bad ?? 0, off: (c.off ?? 0) + (c.warn ?? 0) }));

  interface Said {
    x: number;
    anchor: 'start' | 'end';
    text: string;
  }

  // One row: its signs, the words there is room for, and its columns.
  function draw(p: PlacedRow) {
    const row = p.row;
    const mid = p.opened ? p.y + 13 : p.y + p.h / 2;
    const items = [...row.items].sort((q, r) => q.at - r.at);
    const inner = items.filter((m) => ctx.inside(m.at));
    const outer = items.filter((m) => !ctx.inside(m.at));
    const dense = (row.cells?.length ? row.total - inner.length : outer.length) > DENSE;
    // The sign chosen is drawn and ringed even where the others are columns.
    const signs = [...(dense ? outer.filter((m) => m.id === ctx.chosen) : outer), ...inner].map((m) => ({ m, x: ctx.x(m.at), words: undefined as Said | undefined }));
    const busy = signs.map((s) => [s.x - 7, s.x + 7]);
    // Writes beside the signs from `x` to `last`, on the side that is free between `lo` and `hi`.
    const say = (x: number, last: number, text: string, lo: number, hi: number): Said | undefined => {
      const w = textWidth(text, FONT) + 2;
      for (const [from, anchor, at] of [[last + 9, 'start', last + 9], [x - 9 - w, 'end', x - 9]] as const) {
        if (from >= lo && from + w <= hi && !busy.some(([p, q]) => from < q && from + w > p)) {
          busy.push([from, from + w]);
          return { x: at, anchor, text };
        }
      }
    };
    // In the frame, what is close and alike is said once, with its count.
    const near: { s: (typeof signs)[number]; last: number; n: number }[] = [];
    for (const s of signs.filter((s) => ctx.inside(s.m.at) && !s.m.note && !s.m.minor && s.m.id !== opened?.id)) {
      const before = near.at(-1);
      if (before && before.s.m.text === s.m.text && s.x - before.last < 14) {
        before.n++;
        before.last = s.x;
      } else near.push({ s, last: s.x, n: 1 });
    }
    for (const g of near) {
      const text = g.n > 1 ? `${g.n} ${g.s.m.text}` : g.s.m.text;
      g.s.words = say(g.s.x, g.last, text, a + 4, b - 4) ?? (g.s.m.short ? say(g.s.x, g.last, g.s.m.short, a + 4, b - 4) : undefined);
    }
    // Outside it, only what went wrong is said; everything where no moment is opened.
    for (const s of signs.filter((s) => !ctx.inside(s.m.at) && (bad(s.m) || s.m.tone === 'warn' || !ctx.lens) && !s.m.note && !s.m.minor)) {
      const [lo, hi] = !ctx.lens ? [ctx.x0, ctx.x1] : s.x < a ? [ctx.x0, a - 4] : [b + 4, ctx.x1];
      s.words = say(s.x, s.x, s.m.short ?? s.m.text, lo, hi);
    }
    let columns: ReturnType<typeof fromCells> = [];
    if (dense && row.cells?.length) {
      const all = fromCells(row.cells);
      const framed = (c: { x: number }) => ctx.lens && c.x >= a && c.x < b;
      // The frame keeps its columns when its signs do not list all that is counted there.
      const listed = all.filter(framed).reduce((n, c) => n + c.n, 0) <= inner.length;
      columns = listed ? all.filter((c) => !framed(c)) : all;
    } else if (dense) columns = bins(outer, ctx.x, ctx.x0);
    return { ...p, mid, signs, columns };
  }

  const lines = $derived(placed.rows.map(draw));

  const others = $derived.by(() => {
    const r = placed.rest;
    if (!r) return undefined;
    const columns = r.cells?.length ? fromCells(r.cells) : bins(r.rows.flatMap((x) => x.items), ctx.x, ctx.x0);
    return { ...r, columns };
  });

  const at = $derived(new Map(lines.flatMap((l) => l.signs.map((s) => [s.m.id, { x: s.x, y: l.mid }] as const))));
  $effect(() => {
    const off = [...at].map(([id, p]) => ctx.anchor(id, p.x, p.y));
    return () => off.forEach((take) => take());
  });

  // The opened gesture: its box under its sign, before and after beside it, on the side that has the room.
  const box = $derived.by(() => {
    if (!opened) return undefined;
    const line = lines.find((l) => l.opened);
    const x = at.get(opened.id)?.x;
    if (!line || x === undefined) return undefined;
    const tall = panelHeight(opened.panel);
    const top = line.y + 26 + Math.max(0, line.h - 26 - Math.max(46, tall) - 8) / 2;
    const after = b - x - 26;
    const flip = !!opened.panel && after < 170 && x - a > after;
    const w = Math.max(120, Math.min(184, flip ? b - x - 8 : x - a - 8));
    const bx = flip || x - w < ctx.x0 ? x : x - w;
    const px = flip ? Math.max(ctx.x0, x - 18 - Math.min(260, x - 18 - ctx.x0)) : Math.max(x, bx + w) + 18;
    const level = opened.tone === 'bad' || opened.tone === 'refused' ? ('bad' as const) : opened.tone === 'off' || opened.tone === 'warn' ? ('warn' as const) : undefined;
    return { x, bx, w, top, y: top + Math.max(0, (tall - 46) / 2), mid: line.mid, px, pw: flip ? Math.min(260, x - 18 - ctx.x0) : b - 8 - px, flip, tall, level };
  });

  const hours = (p: PlacedRow) => (p.row.usual ?? []).map((u) => ({ x: ctx.x(u.from), w: ctx.x(u.to) - ctx.x(u.from) }));
  const top = (columns: { n: number }[]) => Math.max(1, ...columns.map((c) => c.n));
</script>

{#snippet crowd(columns: { x: number; n: number; bad: number; off: number }[], y: number, h: number)}
  {@const most = top(columns)}
  {#each columns as c (c.x)}
    {@const high = 3 + ((h - 3) * c.n) / most}
    {@const part = c.bad || c.off ? Math.max(5, (high * (c.bad || c.off)) / c.n) : 0}
    <rect class="column" x={c.x} y={y + h - high} width="5.5" height={high} rx="1.8" />
    {#if part}<rect class={c.bad ? 'wrong' : 'odd'} x={c.x} y={y + h - part} width="5.5" height={part} rx="1.8" />{/if}
  {/each}
{/snippet}

{#if stacked}
  <defs>
    {#each STACK as n (n.id)}
      <linearGradient id="gt-stack-{n.id}" x1="0" y1="0" x2="0" y2="1">
        <stop offset="0" stop-color={n.color} stop-opacity="0.95" />
        <stop offset="1" stop-color={n.color} stop-opacity="0.45" />
      </linearGradient>
    {/each}
  </defs>
  {#each stacked.columns as c (c.from)}
    <g data-testid="lane-stack" data-n={c.total} data-peak={stacked.peak && c.from === stack?.peak?.from ? '' : undefined}>
      <title>{c.title}</title>
      {#each c.parts as p (p.id)}
        <rect x={c.x} y={ctx.y + 29 - p.up - p.h} width={c.w} height={p.h} rx="2" fill="url(#gt-stack-{p.id})" stroke={NATURE_COLOR[p.id]} stroke-width="0.7" data-nature={p.id} />
      {/each}
    </g>
  {/each}
  {#if stacked.peak}
    <text class="peak" x={stacked.peak.flip ? stacked.peak.x - 6 : stacked.peak.x + stacked.peak.w + 6} y={ctx.y + 17} text-anchor={stacked.peak.flip ? 'end' : 'start'} font-size="12" data-testid="lane-stack-peak">{stacked.peak.text}</text>
  {/if}
{/if}

{#each stacked ? [] : columnsOfTime as c (c.from)}
  <g data-testid="lane-history" data-n={c.n}>
    <title>{c.title}</title>
    <rect class="column" x={c.x} y={ctx.y + 29 - c.h} width={c.w} height={c.h} rx="2" />
    {#if c.part}<rect class={c.bad ? 'wrong' : 'odd'} x={c.x} y={ctx.y + 29 - c.part} width={c.w} height={c.part} rx="2" />{/if}
    {#if c.written}<text class="m" x={c.x + c.w + 4} y={ctx.y + 27} font-size="12">{num(c.n)}</text>{/if}
  </g>
{/each}

{#each lines as l (l.row.key)}
  <LaneRow {ctx} y={l.y} h={l.opened ? 26 : l.h} icon={l.row.icon} name={l.row.name} total={l.row.total} bad={l.row.bad} unsure={l.row.unsure} pick={rowPick?.(l.row)} />
  {#each hours(l) as u, i (i)}<rect class="usual" x={u.x} y={l.y + 2} width={Math.max(0, u.w)} height={(l.opened ? 26 : l.h) - 4} rx="4" />{/each}
  {#if l.row.blind}
    {#each ctx.gaps as g (g.from)}<rect class="hatch" x={ctx.x(g.from)} y={l.y + 3} width={Math.max(0, ctx.x(g.to) - ctx.x(g.from))} height={Math.max(0, l.h - 6)} rx="4" />{/each}
  {/if}
  {@render crowd(l.columns, l.y + 3, (l.opened ? 26 : l.h) - 6)}
{/each}

{#each lines as l (l.row.key)}
  {#each l.signs as s (s.m.id)}
    {@const from = s.m.tie && s.m.from ? at.get(s.m.from) : undefined}
    {#if from}<Link from={{ ...from, h: 0 }} to={{ x: s.x - 7, y: l.mid }} tie={s.m.tie!} n={s.m.count} />{/if}
  {/each}
{/each}

{#each lines as l (l.row.key)}
  {#each l.signs as s (s.m.id)}
    {@const picked = ctx.chosen === s.m.id}
      <DrawPick label={s.m.title} pressed={picked} onpick={() => ctx.pick(s.m.id)} zoom={ctx.zoom?.id === s.m.id ? { x: s.x + 8, y: l.mid - 8, name: ctx.zoom.name } : undefined} data-testid="lane-mark" data-id={s.m.id} data-tone={s.m.tone}>
        <title>{s.m.title}</title>
        {#if s.m.note}
          <DrawPicto name="annotation" x={s.x - 8} y={l.mid - 8} />
        {:else}
          <g class:faint={s.m.minor}><Glyph tone={s.m.tone} x={s.x} y={l.mid} r={s.m.minor ? 4 : 5.5} /></g>
        {/if}
        {#if s.words}<text class={bad(s.m) ? 'b bad' : s.m.tone === 'warn' ? 'b warn' : ''} x={s.words.x} y={l.mid + 4.2} font-size="12" text-anchor={s.words.anchor}>{s.words.text}</text>{/if}
        {#if picked}<circle class="chosen" cx={s.x} cy={l.mid} r="9" />{/if}
      </DrawPick>
  {/each}
{/each}

{#if box && opened}
  <g data-testid="lane-opened">
    <path class="stem {box.level ?? ''}" d="M{box.x} {box.mid + 6}V{box.top + 4}{box.tall > 60 ? `V${box.y + 10}` : ''}" />
    <g>
      <title>{opened.title}, {opened.sub || shortTime(ctx.focus?.at ?? ctx.to)}</title>
      <DrawObject x={box.bx} y={box.y} w={box.w} h={46} icon="gesture" title={opened.title} sub={opened.sub} level={box.level} on={!box.level} size={13} />
    </g>
    {#if opened.panel && box.pw > 80}
      {#if !box.flip}<path class="to" d="M{box.px - 14} {box.top + box.tall / 2}h9m-3.5 -3.5l3.5 3.5l-3.5 3.5" />{/if}
      <Beside panel={opened.panel} x={box.px} y={box.top} w={box.pw} />
    {/if}
  </g>
{/if}

{#if others}
  <LaneRow {ctx} y={others.y} h={others.h} icon="people" name={tn('lanes.rows.others', others.n)} total={others.total} bad={others.bad} unsure={others.unsure} />
  {@render crowd(others.columns, others.y + 4, Math.max(8, others.h - 6))}
{/if}

<style>
  .column {
    fill: url(#gt-read-chip);
    stroke: color-mix(in srgb, var(--series-2) 45%, var(--accent));
    stroke-width: 0.7;
  }
  .wrong {
    fill: var(--bad);
  }
  .peak {
    fill: var(--bad);
    font-weight: 600;
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
  }
  .odd {
    fill: var(--warn);
  }
  .usual {
    fill: color-mix(in srgb, var(--series-2) 16%, transparent);
  }
  .hatch {
    fill: url(#gd-missing);
    opacity: 0.7;
  }
  .faint {
    opacity: 0.55;
  }
  .chosen {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
  .stem,
  .to {
    fill: none;
    stroke: color-mix(in srgb, var(--series-2) 45%, var(--accent));
    stroke-width: 1.6;
  }
  .stem.bad {
    stroke: var(--bad);
  }
  .stem.warn {
    stroke: var(--warn);
  }
</style>
