<script lang="ts" module>
  import type { LogGroup } from '../lib/api';

  export type GroupState = 'ok' | 'late' | 'stopped';

  /** Up to date, behind, or stopped with something left to read. */
  export const stateOf = (g: LogGroup): GroupState => (g.lag !== undefined && g.lag <= 0 ? 'ok' : g.active ? 'late' : 'stopped');

  const SEPARATORS = '.-_';

  /** The ends of a name at its separators, the shortest first, the name last. */
  function ends(name: string): string[] {
    const out: string[] = [];
    for (let i = name.length - 1; i > 0; i--) if (SEPARATORS.includes(name[i - 1])) out.push(name.slice(i));
    return [...out, name];
  }

  // The colours of the groups, --series-1 to --series-8 in app.css.
  const SERIES = 8;

  /**
   * A colour per group, in the order of their names: the same from one reading
   * to the next. Beyond eight they come round again, and the tags still tell
   * the groups apart.
   */
  export function coloursOf(names: string[]): Map<string, string> {
    return new Map([...new Set(names)].sort((a, b) => a.localeCompare(b)).map((n, i) => [n, `var(--series-${(i % SERIES) + 1})`]));
  }

  /** The end of each name that tells it from the others: `catalog.events.mailer` is `mailer` beside `catalog.events.indexer`. */
  export function shortNames(names: string[]): Map<string, string> {
    const taken = new Map<string, number>();
    for (const n of names) for (const e of new Set(ends(n))) taken.set(e, (taken.get(e) ?? 0) + 1);
    return new Map(names.map((n) => [n, ends(n).find((e) => taken.get(e) === 1) ?? n]));
  }

  /** The names written beside markers that stand together, and where. */
  export interface Tag {
    /** The groups, in the order of their markers. */
    names: string[];
    /** Pixels from the start of the track. */
    at: number;
    /** The tag ends at the markers (left) or starts there (right). */
    side: 'left' | 'right';
    /** The room it has, in pixels. */
    room: number;
  }

  /** A marker: its group, the words of its tag, and where it stands, in pixels. */
  export interface Mark {
    name: string;
    label: string;
    x: number;
  }

  // Between a marker and its tag, and between two tags.
  const GAP = 5;
  // Closer than this, in pixels, markers would cover each other: the widest is 7.
  const TOUCH = 7;

  /**
   * Where each marker stands in the height of its line: markers that would
   * cover each other share it, one above the other, in their order along the
   * line, so that each colour shows.
   */
  export function stacksOf(marks: Mark[]): Map<string, { i: number; n: number }> {
    const sorted = [...marks].sort((a, b) => a.x - b.x || a.name.localeCompare(b.name));
    const piles: Mark[][] = [];
    for (const m of sorted) {
      const last = piles[piles.length - 1];
      if (last && m.x - last[last.length - 1].x < TOUCH) last.push(m);
      else piles.push([m]);
    }
    return new Map(piles.flatMap((p) => p.map((m, i) => [m.name, { i, n: p.length }] as const)));
  }
  // Narrower than this, a tag says nothing.
  const LEAST = 14;

  /**
   * The tags of the markers of a track `width` pixels wide: each tag goes on
   * the side of its markers where it has room, and markers whose tags would
   * run into each other, or into another marker, share one tag, in their order.
   */
  export function tagsOf(marks: Mark[], width: number, wide: (text: string) => number): Tag[] {
    let groups = [...marks].sort((a, b) => a.x - b.x).map((m) => [m]);
    const place = (g: Mark[]) => {
      const [from, to] = [g[0].x, g[g.length - 1].x];
      const need = wide(g.map((m) => m.label).join(' · '));
      const [left, right] = [from - GAP, width - to - GAP];
      const side: Tag['side'] = right >= need && (left < need || from <= width / 2) ? 'right' : left >= need || left > right ? 'left' : 'right';
      const room = side === 'left' ? left : right;
      const len = Math.min(need, room);
      return { side, room, from: side === 'left' ? from - GAP - len : from, to: side === 'left' ? to : to + GAP + len };
    };
    for (let merged = true; merged && groups.length > 1; ) {
      merged = false;
      for (let i = 0; i + 1 < groups.length; i++) {
        if (place(groups[i]).to + GAP > place(groups[i + 1]).from) {
          groups = [...groups.slice(0, i), [...groups[i], ...groups[i + 1]], ...groups.slice(i + 2)];
          merged = true;
          break;
        }
      }
    }
    return groups.flatMap((g) => {
      const p = place(g);
      if (p.room < LEAST) return [];
      return [{ names: g.map((m) => m.name), at: p.side === 'left' ? g[0].x - GAP : g[g.length - 1].x + GAP, side: p.side, room: p.room }];
    });
  }
</script>

<script lang="ts">
  // The log of a topic, partition by partition, from its start to its end, and
  // where each group stands on it. A click anywhere reads at that place: it is
  // the way in, and what no other console shows. A preview of offsets draws the
  // same strip with the move of the group on it: where it stands, where it goes.
  import { NONE } from '../lib/actions';
  import type { OffsetChange, TopicLog } from '../lib/api';
  import { num } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { tip } from '../lib/tip';

  let {
    log,
    selected,
    reading,
    canRead,
    moves,
    reader,
    lit,
    before = 0,
    onpick,
    onread,
  }: {
    log: TopicLog;
    /** The group shown alone, if any. */
    selected: string | undefined;
    /** What is being read: the window drawn on its partition. */
    reading: { partition: number; from: number; to: number } | null;
    canRead: boolean;
    /** The move of one group, by partition: the strip then shows nothing else. */
    moves?: Map<number, OffsetChange>;
    /** The group whose position the buttons of the lines read around. */
    reader?: string;
    /** The group pointed at in the list beside: its markers light up. */
    lit?: string;
    /** How many messages they read before it. */
    before?: number;
    onpick?: (partition: number, offset: number) => void;
    onread?: (partition: number, offset: number) => void;
  } = $props();

  // Partitions of similar sizes share a scale: their lengths then say something.
  // When one dwarfs the others, each takes the full width, or most would be dots.
  const FULL_WIDTH_RATIO = 4;

  const rows = $derived(
    log.partitions.map((p) => {
      const start = p.start ?? 0;
      const end = p.end ?? start;
      return { ...p, start, end, known: p.end !== undefined, span: Math.max(0, end - start), groups: p.groups ?? [] };
    }),
  );
  const spans = $derived(rows.map((r) => r.span).filter((s) => s > 0));
  const biggest = $derived(Math.max(1, ...spans));
  const shared = $derived(spans.length > 0 && biggest / Math.min(...spans) <= FULL_WIDTH_RATIO);

  const place = (r: (typeof rows)[number], offset: number) => (r.span > 0 ? Math.min(1, Math.max(0, (offset - r.start) / r.span)) : 1);

  // The colour of a marker says which group it is, as its tag does; its width
  // says the state. A character of a tag, in pixels, a little more than most are.
  const CHAR = 6.4;
  const names = $derived([...new Set(rows.flatMap((r) => r.groups.map((g) => g.group)))]);
  const short = $derived(shortNames(names));
  const colours = $derived(coloursOf(names));
  let lane = $state(0);
  const shown = (g: LogGroup) => selected === undefined || selected === g.group;
  // The markers of a line, once per line: the stacks and the tags read the same.
  function marksOf(r: (typeof rows)[number]): { width: number; marks: Mark[] } {
    const width = Math.max(4, lane * (shared ? r.span / biggest : 1));
    return { width, marks: r.groups.filter(shown).map((g) => ({ name: g.group, label: short.get(g.group) ?? g.group, x: place(r, g.offset) * width })) };
  }
  const wide = (s: string) => s.length * CHAR;

  let hover = $state<{ x: number; y: number; offset: number } | null>(null);

  function offsetAt(e: MouseEvent, r: (typeof rows)[number]): number {
    const box = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const f = Math.min(1, Math.max(0, (e.clientX - box.left) / box.width));
    return Math.min(r.end - 1, Math.max(r.start, Math.round(r.start + f * r.span)));
  }

  function over(e: PointerEvent, r: (typeof rows)[number]) {
    hover = r.span > 0 ? { x: e.clientX, y: e.clientY, offset: offsetAt(e, r) } : null;
  }

  function pick(e: MouseEvent, r: (typeof rows)[number]) {
    if (canRead && r.span > 0) onpick?.(r.partition, offsetAt(e, r));
  }

  const word = (s: GroupState) => t(`log.state.${s}` as Key);
  const end = (o: number) => (o === NONE ? t('action.noOffset') : num(o));
</script>

<div class="rows" class:moving={!!moves} class:reads={!!onread} data-testid="log-strip" data-scale={shared ? 'shared' : 'full'}>
  <!-- The width of a lane, the same on every line, for the tags. -->
  <div class="row sizer" aria-hidden="true"><span></span><span></span><div bind:clientWidth={lane}></div></div>
  {#each rows as r (r.partition)}
    <div class="row">
      <span class="p">{r.partition}</span>
      <span class="edge start">{r.known ? num(r.start) : '—'}</span>
      <div class="lane">
        <button
          class="track"
          class:readable={canRead && r.span > 0}
          disabled={!canRead || r.span === 0}
          style:width={`${(shared ? r.span / biggest : 1) * 100}%`}
          data-testid={`log-partition-${r.partition}`}
          data-start={r.start}
          data-end={r.end}
          aria-label={t('log.lane', { p: r.partition, start: num(r.start), end: num(r.end) })}
          onclick={(e) => pick(e, r)}
          onpointermove={(e) => over(e, r)}
          onpointerleave={() => (hover = null)}
        >
          {#if moves}
            {@const m = moves.get(r.partition)}
            {#if m}
              {@const a = place(r, m.old) * 100}
              {@const b = place(r, m.new) * 100}
              {#if m.old !== NONE && m.new !== NONE}
                <i class="shift" class:back={m.new < m.old} style:left={`${Math.min(a, b)}%`} style:width={`${Math.abs(b - a)}%`}></i>
              {/if}
              {#if m.old !== NONE}<i class="ghost" class:gone={m.new === NONE} style:left={`${a}%`} data-testid={`move-old-${r.partition}`} data-offset={m.old}></i>{/if}
              {#if m.new !== NONE}<i class="marker moved" style:left={`${b}%`} style:--from={`${m.old === NONE ? b : a}%`} data-testid={`move-new-${r.partition}`} data-offset={m.new}></i>{/if}
            {/if}
          {:else}
            {@const placed = marksOf(r)}
            {@const stacks = stacksOf(placed.marks)}
            {#each r.groups as g (g.group)}
              {@const s = stateOf(g)}
              {@const k = stacks.get(g.group) ?? { i: 0, n: 1 }}
              {#if selected === g.group && (g.lag ?? 0) > 0}
                <i class="unread {s}" style:left={`${place(r, g.offset) * 100}%`} style:right="0"></i>
              {/if}
              {#if shown(g)}
                <i
                  class="marker {s}"
                  class:lit={lit === g.group}
                  class:dim={lit !== undefined && lit !== g.group}
                  style:left={`${place(r, g.offset) * 100}%`}
                  style:--who={colours.get(g.group)}
                  style:top={k.n > 1 ? `${(k.i / k.n) * 100}%` : undefined}
                  style:bottom={k.n > 1 ? `${((k.n - k.i - 1) / k.n) * 100}%` : undefined}
                  data-testid={`log-marker-${g.group}`}
                  data-offset={g.offset}
                  data-state={s}
                  data-lit={lit === g.group}
                  use:tip={t('log.marker', { group: g.group, offset: num(g.offset), lag: g.lag === undefined ? '–' : num(g.lag) })}
                ></i>
              {/if}
            {/each}
            {#each tagsOf(placed.marks, placed.width, wide) as tag (tag.names.join(' '))}
              <span class="tag" class:dim={lit !== undefined && !tag.names.includes(lit)} style:left={`${tag.at}px`} style:max-width={`${tag.room}px`} style:transform={tag.side === 'left' ? 'translateX(-100%)' : undefined} data-testid="log-tag" data-groups={tag.names.join(' ')}>
                {#each tag.names as n, i (n)}{i ? ' · ' : ''}<b class:lit={lit === n}>{short.get(n) ?? n}</b>{/each}
              </span>
            {/each}
          {/if}
          {#if reading?.partition === r.partition}
            <i class="window" style:left={`${place(r, reading.from) * 100}%`} style:width={`max(3px, ${(place(r, reading.to) - place(r, reading.from)) * 100}%)`} data-testid="log-window"></i>
          {/if}
        </button>
      </div>
      <span class="edge end">{r.known ? num(r.end) : '—'}</span>
      {#if moves}
        {@const m = moves.get(r.partition)}
        <span class="figures" data-testid={`move-figures-${r.partition}`}>{m ? `${end(m.old)} → ${end(m.new)}` : ''}</span>
      {/if}
      {#if onread}
        {@const stands = r.groups.find((g) => g.group === reader)}
        <span class="readcell">
          {#if stands}
            <button
              class="read"
              onclick={() => onread(r.partition, stands.offset)}
              use:tip={t('log.readTip', { n: before, group: stands.group, offset: num(stands.offset) })}
              data-testid={`log-read-${r.partition}`}>{t('log.readBefore', { offset: num(stands.offset) })}</button
            >
          {/if}
        </span>
      {/if}
    </div>
  {/each}
</div>
{#if hover && canRead}
  <div class="tip-bubble shown" style:left={`${Math.min(hover.x + 12, innerWidth - 180)}px`} style:top={`${hover.y + 14}px`} data-testid="log-hover">{t('log.readAt', { offset: num(hover.offset) })}</div>
{/if}

<style>
  .rows {
    display: grid;
    gap: 3px;
    max-height: 340px;
    overflow-y: auto;
    padding: 3px 0.2rem 3px 0;
  }
  .row {
    display: grid;
    grid-template-columns: 2rem 5rem minmax(0, 1fr) 5rem;
    gap: 0.5rem;
    align-items: center;
    font-size: 0.76rem;
    font-variant-numeric: tabular-nums;
  }
  .reads .row {
    grid-template-columns: 2rem 5rem minmax(0, 1fr) 5rem 8.5rem;
  }
  .read {
    width: 100%;
    padding: 0 0.3rem;
    font-size: 0.74rem;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .moving .row {
    grid-template-columns: 2rem 5rem minmax(0, 1fr) 5rem 8.5rem;
  }
  .figures {
    text-align: right;
    font-weight: 500;
    white-space: nowrap;
  }
  .p {
    text-align: right;
    font-weight: 600;
  }
  .edge {
    color: var(--muted);
    white-space: nowrap;
  }
  .edge.start {
    text-align: right;
  }
  .lane {
    min-width: 0;
  }
  /* The log itself: a plain ribbon; only what the groups do has a colour. */
  .track {
    position: relative;
    display: block;
    height: 18px;
    min-width: 4px;
    padding: 0;
    border: none;
    border-radius: 3px;
    box-shadow: none;
    background: var(--well);
    outline: 1px solid var(--tile-border);
    outline-offset: -1px;
    cursor: default;
    transition: none;
  }
  button.track:disabled {
    opacity: 1;
  }
  .track.readable {
    cursor: crosshair;
  }
  .track.readable:hover {
    background: var(--layer);
    outline-color: var(--border-strong);
  }
  .track:active {
    transform: none;
  }
  .track i {
    position: absolute;
    top: 0;
    bottom: 0;
  }
  .unread {
    background: color-mix(in srgb, var(--warn) 22%, transparent);
    pointer-events: none;
  }
  .unread.stopped {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--bad) 30%, transparent) 0 4px, transparent 4px 8px);
  }
  /* The colour of the group, and three widths for its state. Markers that
     would cover each other share the height of the line (stacksOf). */
  .marker {
    width: 3px;
    margin-left: -1px;
    border-radius: 1px;
    background: var(--who, var(--ok));
  }
  .marker.late {
    width: 5px;
    margin-left: -2px;
  }
  .marker.stopped {
    width: 7px;
    margin-left: -3px;
  }
  /* The group pointed at in the list: its markers stand out, the others fade. */
  .marker.lit {
    outline: 2px solid var(--text);
    outline-offset: 1px;
    z-index: 1;
  }
  .marker.dim,
  .tag.dim {
    opacity: 0.3;
  }
  .sizer {
    height: 0;
    margin-bottom: -3px;
    overflow: hidden;
  }
  /* The short name of a group beside its marker, on the side where it has room. */
  .tag {
    position: absolute;
    top: 0;
    overflow: hidden;
    font-size: 0.66rem;
    line-height: 18px;
    white-space: nowrap;
    text-overflow: ellipsis;
    color: var(--text);
    pointer-events: none;
  }
  .tag b {
    font-weight: 500;
  }
  .tag b.lit {
    font-weight: 700;
    text-decoration: underline;
  }
  /* The move: where the group stands stays hollow, where it goes is the marker
     itself, sliding there once. What it leaves behind is the band between them. */
  .ghost {
    width: 7px;
    margin-left: -3px;
    border: 1.5px dashed var(--text);
    border-radius: 1px;
  }
  .ghost.gone {
    border-color: var(--bad-ink);
  }
  .moved {
    width: 7px;
    margin-left: -3px;
    background: var(--accent);
    animation: slide 700ms var(--ease) backwards;
  }
  @keyframes slide {
    from {
      left: var(--from);
    }
  }
  .shift {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 34%, transparent) 0 4px, transparent 4px 8px);
  }
  .shift.back {
    background: color-mix(in srgb, var(--accent) 26%, transparent);
  }
  .window {
    top: -2px !important;
    bottom: -2px !important;
    border: 2px solid var(--text);
    border-radius: 2px;
    pointer-events: none;
  }
  .shown {
    display: block;
  }
</style>
