<script lang="ts">
  // The body of a block of the form events: the frise of the cluster, five lanes (alerts, brokers, topics, operations, notes) over the window,
  // drawn in SVG at the measured size of the body (the layout is dashboardEvents.ts). A bar is what lasts, hatched for the stop of a broker and
  // for a hole of the collection; a diamond is an instant; a numbered bubble is several marks too close to be told apart. The lanes stay when
  // nothing happened. At the small size (mini) only the pictograms and the marks stay; the tip of a mark is the bubble of the application, and
  // a click leads to the Activity of the cluster at that date (`before`).
  import type { ChronicleItem } from '../../lib/api/chronicle';
  import type { DashboardBlock, DashboardBlockData, DashboardEvents } from '../../lib/api';
  import { barBox, DIAMOND, genreOf, layoutEvents, lengthWord, markDate, pileTipOf, placeLabelsRoom, ruleOf, settleLabels, tipOf, windowOf, type EventsGenre, type EventsLane, type EventsLaneKey, type LabelShape, type TipWords } from '../../lib/dashboardEvents';
  import { hideTip, showTip } from '../../lib/tip';
  import { activityHref } from '../../lib/marksLinks';
  import { markTitle } from '../../lib/markTitle';
  import { fitMiddle } from '../../lib/fitText';
  import { dateTime, duration, shortDate, shortTime, tz } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { isGap, MARK_COLOURS } from '../../lib/marks';
  import { pictos, type Picto } from '../../lib/pictos';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `ev${Math.random().toString(36).slice(2, 8)}`;
  let w = $state(0);
  let h = $state(0);
  let sans = $state('sans-serif');
  $effect(() => {
    sans = getComputedStyle(document.documentElement).getPropertyValue('--font').trim() || 'sans-serif';
  });

  // The width of a text in a font, by the canvas (the same measure as fitMiddle).
  let ctx: CanvasRenderingContext2D | null | undefined;
  function width(text: string, font: string): number {
    ctx ??= typeof document === 'undefined' ? null : document.createElement('canvas').getContext('2d');
    if (!ctx) return text.length * 7;
    ctx.font = font;
    return ctx.measureText(text).width * 1.04 + 2; // a margin: the drawn text must not be wider than the measured one
  }

  const PICTOS: Record<EventsLaneKey, Picto> = { alerts: 'bell', brokers: 'broker', topics: 'cylinder', operations: 'operations', notes: 'annotation' };
  const GENRES: EventsGenre[] = ['change', 'gesture', 'declared', 'note', 'alert', 'operation', 'job', 'other'];
  const colour = (g: EventsGenre) => (g === 'other' ? 'var(--muted)' : MARK_COLOURS[g]);

  const events = $derived<DashboardEvents>(data.events ?? { from: 0, to: 1, lanes: [], partial: false });
  // The zone of the ticks: UTC when the person chose it, otherwise that of the browser (by name, so that a change of hour is followed).
  const zone = $derived(tz().timeZone === 'UTC' ? 'UTC' : Intl.DateTimeFormat().resolvedOptions().timeZone || 0);
  const lay = $derived(layoutEvents(events, { width: w, height: h, cols: block.w, rows: block.h }, zone));

  // The text of an element: its object and what happened to it.
  // The name in clear is the one of the tips and of the lines of Activity (markTitle); a note says its own text.
  function say(it: ChronicleItem): string {
    const d = it.details ?? {};
    const note = it.source === 'annotation' ? (typeof d.text === 'string' ? d.text : typeof d.title === 'string' ? d.title : '') : '';
    const g = genreOf(it);
    const what = note || (g !== 'other' ? markTitle(g, it.type, it.details) : isGap(it) ? t('dashboard.events.gap') : (it.type ?? ''));
    // A rule of the operators: the rule is named after the object it touched (the kind of the alert is only « threshold crossed »).
    return [it.object.name, ruleOf(it) || what].filter(Boolean).join(' · ');
  }
  const words: TipWords = {
    name: (it) => say(it),
    time: (ms) => dateTime(ms, true),
    dur: (ms) => duration(ms),
    ongoing: t('dashboard.events.ongoing'),
    more: (n) => t('dashboard.events.more', { n }),
  };
  const cluster = $derived(block.clusters[0] ?? '');
  const to = (items: ChronicleItem[]) => activityHref(cluster, 'cluster', '', { before: markDate(items) });
  const show = (e: Event, text: string) => showTip(e.currentTarget as Element, text);
  const hide = (e: Event) => hideTip(e.currentTarget as Element);
  const FONT = (k: string) => `${k} 12px ${sans}`;

  // What happened last on a lane, in a few words with its time: the late consumer groups counted, else the fact still going on, else the latest.
  const when = (ms: number) => (windowOf(events.from, events.to) === '24h' ? shortTime(ms) : shortDate(ms));
  function fact(items: ChronicleItem[]): string {
    const at = when(Math.max(...items.map((it) => it.ts_lo || it.ts)));
    const late = new Set(items.filter((it) => it.object.kind === 'group' && /lag/.test(it.type ?? '')).map((it) => it.object.name));
    if (late.size > 1) return `${tn('dashboard.events.late', late.size)}, ${at}`;
    const worst = [...items].sort((a, b) => Number(b.ongoing ?? false) - Number(a.ongoing ?? false) || b.ts - a.ts)[0];
    return `${say(worst)}, ${at}`;
  }

  // The labels of a lane: bars first, then the diamonds and the piles, in the order of the date.
  interface Shape extends LabelShape {
    text: string;
    y: number;
    tone: EventsGenre;
  }
  function shapesOf(l: EventsLane): Shape[] {
    const out: Shape[] = [];
    l.segments.forEach((s) => {
      const bx = barBox(l, s.row);
      // The length is for a real segment: on a pastille (a short episode) it is noise; the tip keeps it.
      const text = [say(s.item), s.wide ? lengthWord(s.item, words) : ''].filter(Boolean).join(' · ');
      out.push({ x0: s.x0, x1: s.x1, w: width(text, FONT('')), bar: true, text, y: l.y + bx.y + bx.h / 2, tone: s.genre });
    });
    l.instants.forEach((i) => out.push({ x0: i.x - DIAMOND, x1: i.x + DIAMOND, w: width(say(i.item), FONT('')), bar: false, text: say(i.item), y: l.y + l.h / 2, tone: i.genre }));
    l.piles.forEach((p) => {
      const text = `${p.items.length} · ${say(p.items[0])}`;
      out.push({ x0: p.x - 13, x1: p.x + 13, w: width(text, FONT('')), bar: false, text, y: l.y + l.h / 2, tone: p.genre });
    });
    // The last one on the lane says what happened; on a small block it is the only one written.
    const last = out.reduce((m, sh, k) => (m < 0 || sh.x1 > out[m].x1 ? k : m), -1);
    const items = [...l.segments.map((s) => [s.item]), ...l.instants.map((i) => [i.item]), ...l.piles.map((p) => p.items)];
    if (last >= 0 && lay.x0 > 40) {
      out[last].text = fact(items[last]);
      out[last].w = width(out[last].text, FONT(''));
    }
    if (lay.mode === 'mini') out.forEach((sh, k) => (sh.w = k === last && lay.x0 > 40 ? sh.w : 0));
    return out;
  }
  const laneLabels = $derived(
    lay.lanes.map((l) => {
      const shapes = shapesOf(l);
      const rooms = placeLabelsRoom(shapes, lay.x0, lay.x1);
      const spots = shapes.map((sh, k) => {
        const side = rooms[k].side;
        const room = Math.min(rooms[k].room, sh.w);
        const a = side === 'inside' ? sh.x0 + 6 : side === 'right' ? sh.x1 + 6 : sh.x0 - 6 - room;
        return { a, b: a + (side === 'inside' ? Math.min(sh.w, sh.x1 - sh.x0 - 12) : room), y: sh.y, shown: side !== 'none' };
      });
      const set = settleLabels(spots, l.y, l.h);
      shapes.forEach((sh, k) => (sh.y = set[k].y));
      return { shapes, sides: rooms.map((r, k) => (set[k].shown ? r.side : ('none' as const))), rooms: rooms.map((r) => r.room) };
    }),
  );
  const TICK_HALF = 20; // half a graduation text: the first one may reach left of the scale
  const tickLabel = (at: number, kind: 'hour' | 'day') => (kind === 'hour' ? shortTime(at) : shortDate(at));
  const ago = $derived(t(`dashboard.events.ago.${windowOf(events.from, events.to)}`));
  // The first graduation written stands clear of the words at the start of the axis.
  const clear = (x: number, text: string) => x - width(text, FONT('600')) / 2 > lay.x0 + width(ago, FONT('')) + 10;
  const diamond = (x: number, y: number) => `M${x},${y - DIAMOND - 1}l${DIAMOND},${DIAMOND + 1}-${DIAMOND},${DIAMOND + 1}-${DIAMOND},-${DIAMOND + 1}z`;
</script>

<div class="fill" bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-events" data-state={data.state} data-id={block.id} data-block-form={block.form}>
  {#if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.form.events')}>
      <defs>
        {#each GENRES as g}
          <linearGradient id="{uid}-g-{g}" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" style="stop-color: color-mix(in srgb, {colour(g)} 55%, white)" />
            <stop offset="1" style="stop-color: {colour(g)}" />
          </linearGradient>
        {/each}
        <linearGradient id="{uid}-lane" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: var(--surface)" />
          <stop offset="1" style="stop-color: color-mix(in srgb, var(--muted) 9%, var(--surface))" />
        </linearGradient>
        <pattern id="{uid}-hatch-stop" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <line x1="0" y1="0" x2="0" y2="6" style="stroke: var(--bad)" stroke-width="2.5" stroke-opacity="0.7" />
        </pattern>
        <pattern id="{uid}-hatch-gap" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <line x1="0" y1="0" x2="0" y2="6" style="stroke: var(--muted)" stroke-width="2.5" stroke-opacity="0.5" />
        </pattern>
      </defs>

      {#if lay.timed}
        <text class="tick" x={lay.x1} y={lay.axisY} text-anchor="end" data-testid="dashboard-events-now">{t('dashboard.events.now')}</text>
        <text class="tick" x={lay.x0} y={lay.axisY}>{ago}</text>
      {/if}

      {#each lay.lanes as l, i (l.key)}
        {@const lb = laneLabels[i]}
        <g data-testid="events-lane" data-lane={l.key}>
          <rect class="row" x="0.5" y={l.y} width={Math.max(0, w - 1)} height={l.h} rx="9" fill="url(#{uid}-lane)" />
          <svg class="pic" x="8" y={l.y + l.h / 2 - Math.min(10, l.h / 2)} width={Math.min(20, l.h)} height={Math.min(20, l.h)} viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos[PICTOS[l.key]]}</svg>
          {#if lay.x0 > 40}
            <text class="lname" x="34" y={l.y + l.h / 2 + 4}>{fitMiddle(t(`dashboard.events.lane.${l.key}`), lay.x0 - 34 - 6, FONT('600'))}</text>
          {/if}
          <line class="base" x1={lay.x0} x2={lay.x1} y1={l.y + l.h / 2} y2={l.y + l.h / 2} />

          {#each l.segments as s, si (s.item.key ?? `s${si}`)}
            {@const bx = barBox(l, s.row)}
            {@const bw = Math.max(0, s.x1 - s.x0)}
            {@const tx = tipOf(s.item, words)}
            <a href={to([s.item])} data-testid="events-mark" aria-label={tx} onpointerenter={(e) => show(e, tx)} onpointerleave={hide} onfocus={(e) => show(e, tx)} onblur={hide}>
            {#if s.look === 'bar'}
              <rect x={s.x0} y={l.y + bx.y} width={bw} height={bx.h} rx={Math.min(9, bx.h / 2)} fill="url(#{uid}-g-{s.genre})" data-testid="events-segment" data-genre={s.genre} />
              <line class="shine" x1={s.x0 + 5} x2={Math.max(s.x0 + 5, s.x1 - 5)} y1={l.y + bx.y + 2.2} y2={l.y + bx.y + 2.2} />
            {:else}
              <rect x={s.x0} y={l.y + bx.y} width={bw} height={bx.h} rx={Math.min(9, bx.h / 2)} fill="url(#{uid}-hatch-{s.look})" class="hatched {s.look}" data-testid="events-segment" data-genre={s.genre} data-look={s.look} />
            {/if}
            </a>
          {/each}
          {#each l.instants as i2, ii (i2.item.key ?? `i${ii}`)}
            {@const tx = tipOf(i2.item, words)}
            <a href={to([i2.item])} data-testid="events-mark" aria-label={tx} onpointerenter={(e) => show(e, tx)} onpointerleave={hide} onfocus={(e) => show(e, tx)} onblur={hide}>
              <path d={diamond(i2.x, l.y + l.h / 2)} fill="url(#{uid}-g-{i2.genre})" class="dia" data-testid="events-instant" data-genre={i2.genre} />
            </a>
          {/each}
          {#each l.piles as p, pi (p.items[0].key ?? `p${pi}`)}
            {@const tx = pileTipOf(p.items, words)}
            <a href={to(p.items)} data-testid="events-mark" aria-label={tx} onpointerenter={(e) => show(e, tx)} onpointerleave={hide} onfocus={(e) => show(e, tx)} onblur={hide}>
              <rect x={p.x - 13} y={l.y + l.h / 2 - 10} width="26" height="20" rx="10" fill="url(#{uid}-g-{p.genre})" class="dia" data-testid="events-pile" data-genre={p.genre} />
              <text class="count" x={p.x} y={l.y + l.h / 2 + 4} text-anchor="middle">{p.items.length}</text>
            </a>
          {/each}

          {#each lb.shapes as sh, k (k)}
            {@const side = lb.sides[k]}
            {#if side === 'inside'}
              <text class="lab in" x={sh.x0 + 6} y={sh.y + 4}>{fitMiddle(sh.text, sh.x1 - sh.x0 - 12, FONT(''))}</text>
            {:else if side === 'right'}
              <text class="lab" x={sh.x1 + 6} y={sh.y + 4}>{fitMiddle(sh.text, lb.rooms[k], FONT(''))}</text>
            {:else if side === 'left'}
              <text class="lab" x={sh.x0 - 6} y={sh.y + 4} text-anchor="end">{fitMiddle(sh.text, lb.rooms[k], FONT(''))}</text>
            {/if}
          {/each}
        </g>
      {/each}

      <!-- Over the lanes, under which the graduations would not be seen. Midnight carries its date and a plain line. -->
      {#each lay.ticks as k (k.at)}
        {@const midnight = k.kind === 'hour' && shortTime(k.at) === '00:00'}
        <line class="gl" class:midnight x1={k.x} x2={k.x} y1="3" y2={lay.timed ? lay.axisY - 14 : lay.axisY} />
        {@const said = midnight ? shortDate(k.at) : tickLabel(k.at, k.kind)}
        {#if lay.timed && clear(k.x, said)}<text class="tick" class:midnight x={k.x} y={lay.axisY} text-anchor="middle">{said}</text>{/if}
      {/each}
      {#if lay.empty}
        <text class="empty" x={(lay.x0 + lay.x1) / 2} y={h / 2} text-anchor="middle" data-testid="dashboard-events-empty">{fitMiddle(t('dashboard.events.empty', { window: t(`dashboard.events.window.${windowOf(events.from, events.to)}`) }), lay.x1 - lay.x0, FONT(''))}</text>
      {/if}
      {#if events.partial && lay.mode !== 'mini'}
        <!-- On the line of the graduations, left of the first one: the column of the lane names is free there. -->
        <text class="partial" x="8" y={lay.axisY} data-testid="dashboard-events-partial">{fitMiddle(t('dashboard.events.partial'), Math.max(0, lay.x0 - 8 - TICK_HALF), FONT(''))}<title>{t('dashboard.events.partial')}</title></text>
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
    font-size: var(--t1);
  }
  a {
    cursor: pointer;
  }
  a:focus-visible {
    outline: 2px solid var(--accent, currentColor);
    outline-offset: 2px;
  }
  .row {
    stroke: var(--border);
  }
  .lname {
    font-weight: 600;
  }
  .tick,
  .partial,
  .empty {
    fill: var(--muted);
  }
  .gl {
    stroke: var(--border);
    stroke-dasharray: 2 4;
    pointer-events: none;
  }
  .gl.midnight {
    stroke: var(--muted);
    stroke-dasharray: none;
    stroke-opacity: 0.5;
  }
  .tick.midnight {
    fill: var(--text);
    font-weight: 600;
  }
  .base {
    stroke: var(--border);
  }
  .shine {
    stroke: white;
    stroke-opacity: 0.5;
    stroke-width: 1.2;
    stroke-linecap: round;
  }
  .hatched.stop {
    stroke: var(--bad);
  }
  .hatched.gap {
    stroke: var(--muted);
  }
  .dia {
    stroke: var(--pic-line);
    stroke-width: 0.8;
  }
  .count {
    font-weight: 600;
    fill: white;
    pointer-events: none;
  }
  .lab.in {
    fill: white;
    font-weight: 600;
  }
  /* The pictograms follow the theme for their outline, paper and ink; their colours do not (as CurveIcon). */
  .pic :global(.k) {
    stroke: var(--pic-line);
  }
  .pic :global(.w) {
    fill: var(--pic-paper);
  }
  .pic :global(.i) {
    fill: var(--pic-line);
  }
  .pic :global(.a) {
    stroke: var(--pic-paper);
    stroke-width: 1.8;
  }
</style>
