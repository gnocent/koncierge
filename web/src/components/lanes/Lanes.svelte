<script lang="ts">
  // The frieze of what is past: four lanes on one clock, one of them open, the three others thin as context. A moment may be opened in a
  // frame, where the clock goes slower. Holes of the collection are hatched and said. The screen poses
  // `<DrawDefs />` (posed here too, its ids would be there twice): without it the grounds and the hatches are empty.
  // The marks are one stop of the tabulation: the arrows, Home and End move among them, Escape gives the choice back.
  import type { Snippet } from 'svelte';
  import { duration, locale, num, shortTime, sinceClock, tz } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import { prefs } from '../../lib/prefs.svelte';
  import DrawBox from '../group/draw/DrawBox.svelte';
  import DrawPicto from '../group/draw/DrawPicto.svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import AlertsThin from './AlertsThin.svelte';
  import EventsThin from './EventsThin.svelte';
  import GesturesThin from './GesturesThin.svelte';
  import OperationsThin from './OperationsThin.svelte';
  import { DAY, clock, framable, lensFor, ticks, type Clock } from './clock';
  import { ORDER, TOP, TOP_BARE, UNDER, apart, fitted, heights, step, type LanePlace } from './layout';
  import type { LaneKey, LanesData, TallCtx } from './types';

  let {
    data,
    open,
    chosen,
    onpick,
    onfocus,
    tall,
    header,
    need,
    zoom,
  }: {
    data: LanesData;
    open: LaneKey;
    chosen?: string;
    onpick: (id: string | null) => void;
    /** A click outside the frame: the moment to open there. */
    onfocus?: (at: number) => void;
    tall: Snippet<[TallCtx]>;
    header?: Snippet;
    /** The height the open lane asks for: the drawing then takes no more, where it would fill its box. */
    need?: number;
    /** The mark chosen that a second click shows alone, with the name of what it shows. */
    zoom?: { id: string; name: string };
  } = $props();

  // In a low window that holds its screen, the drawing follows the height offered, so that its hours stay in sight.
  let innerWidth = $state(1440);
  let innerHeight = $state(900);
  const short = $derived(innerWidth > 1100 && innerHeight < 900);
  const floor = $derived(short ? 320 : 460);
  const most = $derived(need === undefined ? undefined : fitted(data, open, data.focus ? TOP : TOP_BARE, need, short));

  const ICON: Record<LaneKey, Picto> = { alerts: 'bell', events: 'events', operations: 'operations', gestures: 'gesture' };

  // Where each lane put what a link may start from. Anchors are told while drawing: the links are drawn again just after.
  const anchors = new Map<string, { x: number; y: number; h?: number }>();
  let moved = $state(0);
  let told = false;
  function tell() {
    if (told) return;
    told = true;
    queueMicrotask(() => {
      told = false;
      moved++;
    });
  }
  // Each one takes back what it told: a link to a line that is gone is not drawn.
  function anchor(id: string, x: number, y: number, h?: number) {
    let mine = anchors.get(id);
    if (!mine || mine.x !== x || mine.y !== y || mine.h !== h) {
      mine = { x, y, h };
      anchors.set(id, mine);
      tell();
    }
    return () => {
      if (anchors.get(id) !== mine) return;
      anchors.delete(id);
      tell();
    };
  }
  function origin(id: string | undefined) {
    void moved;
    return id === undefined ? undefined : anchors.get(id);
  }

  const offset = (ms: number) => (prefs.zone === 'utc' ? 0 : -new Date(ms).getTimezoneOffset());
  const day = (ms: number) => new Date(ms).toLocaleDateString(locale(), { weekday: 'short', day: 'numeric', ...tz() });
  const wide = (s: string) => s.length * 6.6;

  function context(c: Clock, at: LanePlace, names: number): TallCtx {
    return {
      ...data,
      x: c.x,
      inside: c.inside,
      lens: c.lens,
      y: at.y,
      h: at.h,
      a: c.a,
      b: c.b,
      x0: c.x0,
      x1: c.x1,
      names,
      chosen,
      pick: onpick,
      zoom,
      anchor,
      focusAt: onfocus && framable(data.from, data.to, data.now) ? onfocus : undefined,
    };
  }

  // A click on a column or on nothing, outside the frame, asks for the moment there.
  function elsewhere(e: MouseEvent, c: Clock, top: number, bottom: number) {
    if (!onfocus || !framable(data.from, data.to, data.now) || (e.target as Element).closest('[role="button"]')) return;
    const box = (e.currentTarget as SVGGElement).ownerSVGElement!.getBoundingClientRect();
    const x = e.clientX - box.left;
    const y = e.clientY - box.top;
    if (x < c.x0 || x > c.x1 || y < top || y > bottom || (c.lens && x >= c.a && x <= c.b)) return;
    onfocus(c.at(x));
  }

  // One mark at most takes the tabulation: the last one reached, else the chosen one, else the first.
  function keyboard(root: HTMLElement) {
    const marks = () => [...root.querySelectorAll<SVGGElement>('svg.draw [role="button"]')];
    let last: string | undefined;
    function rove(on?: Element) {
      const all = marks();
      const at = all.find((m) => m === on) ?? all.find((m) => m.getAttribute('tabindex') === '0' && m.dataset.id === last) ?? all.find((m) => last !== undefined && m.dataset.id === last) ?? all.find((m) => m.getAttribute('aria-pressed') === 'true') ?? all[0];
      for (const m of all) m.setAttribute('tabindex', m === at ? '0' : '-1');
    }
    // Where a mark is: the left of its shape, its date, and the middle of its height, its line.
    function spot(m: Element) {
      const shape = m.querySelector('.bar > path.body, .glyph, rect, circle, svg') ?? m;
      const r = shape.getBoundingClientRect();
      return { x: r.left, y: r.top + r.height / 2 };
    }
    function focused(e: FocusEvent) {
      const m = (e.target as Element).closest<SVGGElement>('svg.draw [role="button"]');
      if (!m) return;
      last = m.dataset.id;
      rove(m);
    }
    function keys(e: KeyboardEvent) {
      const all = marks();
      const i = all.indexOf(e.target as SVGGElement);
      if (i < 0) return;
      if (e.key === 'Escape') {
        if (chosen === undefined) return;
        e.preventDefault();
        onpick(null);
        return;
      }
      const go = step(all.map(spot), i, e.key);
      if (go === undefined) return;
      e.preventDefault();
      all[go].focus();
    }
    const seen = new MutationObserver(() => rove());
    seen.observe(root, { childList: true, subtree: true });
    root.addEventListener('focusin', focused);
    root.addEventListener('keydown', keys);
    rove();
    return {
      destroy() {
        seen.disconnect();
        root.removeEventListener('focusin', focused);
        root.removeEventListener('keydown', keys);
      },
    };
  }

  function holes(c: Clock) {
    return data.gaps
      .filter((g) => g.to > c.from && g.from < c.to)
      .map((g) => {
        const x = c.x(g.from);
        return { ...g, x, w: c.x(g.to) - x };
      });
  }

  const holeSays = (g: { from: number; to: number; ongoing?: boolean }) => (g.ongoing ? t('lanes.gap.since', { time: sinceClock(g.from, data.now) }) : t('lanes.gap.for', { duration: duration(g.to - g.from) }));

  // What the holes say: one sentence for those too close for each to have its own.
  function holesSaid(c: Clock, gaps: ReturnType<typeof holes>) {
    return apart(gaps, (group) => {
      const [first, last] = [group[0], group[group.length - 1]];
      const before = c.lens && last.to < c.focus!.from;
      const after = c.lens && first.from > c.focus!.to;
      const length = duration(group.reduce((s, g) => s + g.to - g.from, 0));
      const n = group.length;
      const long =
        n > 1 && last.ongoing
          ? t('lanes.gap.sinceAfter', { time: sinceClock(last.from, data.now), n: num(n - 1) })
          : n > 1 ? t('lanes.gap.times', { n: num(n), duration: length }) : holeSays(first);
      // Too narrow a side of the frame for the sentence: the length alone, so that it stays clear of the names.
      const words = wide(long) + 22 > (before ? c.a : c.x1) - (after ? c.b : c.x0) ? length : long;
      const tw = wide(words) + 16;
      const mid = (first.x + last.x + last.w) / 2;
      return { words, tw, tx: Math.min((before ? c.a : c.x1) - tw - 6, Math.max(after ? c.b + 6 : c.x0, mid - tw / 2)) };
    });
  }

  const title = (key: LaneKey) => t(`lanes.${key}` as Key);
  /** The middle of the line of a name. */
  const nameAt = (p: { y: number; h: number }, key: LaneKey) => (key === open ? p.y + 19 : p.h > 60 ? p.y + 21 : p.y + p.h / 2);
  let seen = $state(0);
  // Too narrow, the drawing opens on the moment in its frame, else on what is recent.
  const fromEnd = $derived.by(() => {
    const w = Math.max(seen, 900);
    const c = clock({ from: data.from, to: data.to, now: data.now, focus: data.focus, x0: 218, x1: w - 16, full: lensFor(w) });
    return c.lens ? Math.max(1, c.a - 52) : true;
  });
</script>

<svelte:window bind:innerWidth bind:innerHeight />

<div class="lanes" style={most === undefined ? undefined : `flex: 0 1 ${most}px; height: auto; max-height: ${most}px`} data-testid="lanes" use:keyboard bind:clientWidth={seen}>
  <DrawBox label={t('lanes.label')} minH={Math.min(floor, most ?? floor)} {fromEnd}>
    {#snippet children(w, H)}
      {@const names = w < 1060 ? 204 : 212}
      {@const c = clock({ from: data.from, to: data.to, now: data.now, focus: data.focus, x0: names + 14, x1: w - 16, full: lensFor(w) })}
      {@const top = c.lens ? TOP : TOP_BARE}
      {@const at = heights(data, open, H, top, short)}
      {@const bottom = H - UNDER}
      {@const gaps = holes(c)}
      {@const events = at.events}
      <!-- The pointer's shortcut: the keyboard goes by the marks. -->
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <g onclick={(e) => elsewhere(e, c, top, bottom)}>
      <rect class="ground" x={c.x0} y={top} width={Math.max(0, c.x1 - c.x0)} height={Math.max(0, bottom - top)} />
      {#each ORDER as key (key)}
        {@const p = at[key]}
        <g data-testid="lane-{key}" data-anchor="bandes">
          {#if key === open}
            <rect class="open" x="14" y={p.y} width={w - 28} height={p.h} rx="12" />
          {:else}
            <rect class="thin" x="14" y={p.y} width={w - 28} height={p.h} rx="8" />
            <rect class="edge" x="14" y={p.y} width="4" height={p.h} rx="2" />
          {/if}
        </g>
      {/each}
      {#if c.lens}
        {@const f = c.focus!}
        {@const long = c.to - c.from > 2 * DAY}
        {@const words = `${long ? `${day(f.from)}, ` : ''}${t('lanes.enlarged', { from: shortTime(f.from), to: shortTime(f.to) })}`}
        {@const lw = wide(words) + 56}
        {@const mid = (c.a + c.b) / 2}
        <g data-testid="lane-focus" data-anchor="loupe">
          <rect class="frame" x={c.a} y={TOP - 8} width={c.b - c.a} height={bottom - TOP + 37} rx="10" />
          <rect class="label" x={mid - lw / 2} y={TOP - 21} width={lw} height="24" rx="12" />
          <DrawPicto name="zoom" x={mid - lw / 2 + 12} y={TOP - 16} size={14} />
          <text class="b" x={mid + 9} y={TOP - 4.5} text-anchor="middle">{words}</text>
        </g>
      {/if}
      {#each gaps as g (g.x)}
        <g>
          <title>{holeSays(g)}</title>
          {#if open !== 'gestures'}<rect class="hatch" x={g.x} y={at[open].y + 32} width={g.w} height={Math.max(0, at[open].h - 38)} rx="4" />{/if}
          {#if open !== 'events'}<rect class="hatch" x={g.x} y={events.y + 6} width={g.w} height={Math.max(0, events.h - 12)} rx="4" />{/if}
        </g>
      {/each}
      {#if data.focus?.kind === 'cause'}
        {@const f = data.focus}
        <line class="stop" x1={c.x(f.at)} x2={c.x(f.at)} y1={top} y2={bottom + 6} />
        {#if f.end !== undefined && f.end <= f.to}<line class="back" x1={c.x(f.end)} x2={c.x(f.end)} y1={top} y2={events.y + 36} />{/if}
      {/if}
      {#if open !== 'alerts' && data.lanes.alerts.total !== null}<AlertsThin ctx={context(c, at.alerts, names)} {origin} />{/if}
      {#if open !== 'events' && data.lanes.events.total !== null}<EventsThin ctx={context(c, events, names)} {origin} />{/if}
      {#if open !== 'operations' && data.lanes.operations.total !== null}<OperationsThin ctx={context(c, at.operations, names)} {origin} />{/if}
      {#if open !== 'gestures' && (data.lanes.gestures.total !== null || data.lanes.gestures.items.length)}<GesturesThin ctx={context(c, at.gestures, names)} {origin} />{/if}
      {#if data.lanes[open].total !== null}{@render tall(context(c, at[open], names))}{/if}
      {#each ORDER as key (key)}
        {@const p = at[key]}
        {@const lane = data.lanes[key]}
        {@const big = key === open}
        {@const mid = nameAt(p, key)}
        <DrawPicto name={ICON[key]} x={24} y={mid - 9} size={18} />
        <text class="b" x="50" y={mid + 5} font-size={big ? 15 : 13}>{title(key)}</text>
        {#if lane.total !== null}
          <text class={big ? 'b' : 'm'} x={names - 6} y={mid + 5} text-anchor="end">{num(lane.total)}</text>
        {:else if lane.why}
          <!-- At the right end: what anyone may see (the annotations) stands on its dates. -->
          <text class="m" x={lane.items.length ? c.x1 - 8 : c.x0 + 8} y={p.y + p.h / 2 + 4.5} text-anchor={lane.items.length ? 'end' : 'start'}>{lane.why}</text>
        {/if}
      {/each}
      {#each holesSaid(c, gaps) as { group, label: g } (group[0].x)}
        {@const y = open === 'gestures' ? events.y + 6 : at[open].y + 7}
        <g data-testid="lane-gap">
          <rect class="said" x={g.tx} {y} width={g.tw} height="20" rx="6" />
          <text x={g.tx + g.tw / 2} y={y + 14} font-size="12" text-anchor="middle">{g.words}</text>
        </g>
      {/each}
      </g>
      {#each ticks(c, offset) as k (k.at)}
        <line class="tick" x1={k.x} x2={k.x} y1={bottom + 4} y2={bottom + 9} />
        <text class={k.fine ? 'b' : 'm'} x={k.x} y={bottom + 21} font-size="12" text-anchor="middle">{k.day ? day(k.at) : shortTime(k.at)}</text>
      {/each}
      <text class="b" x={c.lens ? c.x1 - 6 : c.x1} y={bottom + 21} font-size="12" text-anchor="end">{data.past ? sinceClock(c.to, Date.now()) : t('lanes.now')}</text>
    {/snippet}
    {#snippet over(w, H)}
      <!-- Scrolled to what is recent, the drawing leaves its names behind: the picture of each lane stays at the left, over the one of its name. -->
      {#if seen && w > seen}
        {@const c = clock({ from: data.from, to: data.to, now: data.now, focus: data.focus, x0: 0, x1: w, full: lensFor(w) })}
        {@const at = heights(data, open, H, c.lens ? TOP : TOP_BARE, short)}
        <div class="stay" aria-hidden="true">
          {#each ORDER as key (key)}
            <span style="top: {nameAt(at[key], key) - 13}px" title={title(key)}><CurveIcon name={ICON[key]} size={18} /></span>
          {/each}
        </div>
      {/if}
    {/snippet}
  </DrawBox>
  {#if header}<div class="header">{@render header()}</div>{/if}
</div>

<style>
  .lanes {
    position: relative;
    display: flex;
    flex: 1 1 auto;
    flex-direction: column;
    width: 100%;
    min-width: 0;
    height: 100%;
  }
  .header {
    position: absolute;
    top: var(--s2);
    right: var(--s3);
  }
  .stay {
    position: sticky;
    left: 0;
    width: 0;
    height: 100%;
  }
  .stay > span {
    position: absolute;
    left: 20px;
    display: grid;
    place-items: center;
    width: 26px;
    height: 26px;
    border-radius: 50%;
    background: var(--surface);
  }
  .ground {
    fill: transparent;
  }
  .open {
    fill: url(#gd-body);
    stroke: var(--border-strong);
  }
  /* The same place as elsewhere (Zone): a very pale ground and a bar of its colour. */
  .thin {
    fill: var(--rack-n);
    opacity: 0.08;
  }
  .edge {
    fill: var(--rack-n);
    opacity: 0.75;
  }
  .frame {
    fill: color-mix(in srgb, var(--surface) 86%, transparent);
    stroke: var(--accent);
    stroke-width: 2;
  }
  .label {
    fill: var(--accent-soft);
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .hatch {
    fill: url(#gd-missing);
    opacity: 0.7;
  }
  .said {
    fill: var(--surface);
    stroke: color-mix(in srgb, var(--muted) 55%, var(--surface));
  }
  .stop {
    stroke: var(--text);
    stroke-width: 1.4;
  }
  .back {
    stroke: var(--text);
    stroke-dasharray: 2 4;
    opacity: 0.55;
  }
  .tick {
    stroke: var(--border-strong);
  }
</style>
