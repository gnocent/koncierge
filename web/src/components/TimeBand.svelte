<script lang="ts" module>
  import { BAND, onEscape } from '../lib/keys';
  import { bandDefault } from '../lib/bandDefault.svelte';
  const minute = 60_000;
  const hour = 60 * minute;
  const day = 24 * hour;

  // The windows of the band, and the spacing of their labels.
  const windows = [
    { id: '1h', ms: hour, step: 5 * minute },
    { id: '6h', ms: 6 * hour, step: 30 * minute },
    { id: '24h', ms: day, step: 2 * hour },
    { id: '7d', ms: 7 * day, step: day },
    { id: '15d', ms: 15 * day, step: day },
  ];
  const DEFAULT_WINDOW = windows[2];

  // The window of an id; without one, that of the screen when it declares its own, else that of the band.
  const windowOf = (id: string | null) => windows.find((w) => w.id === (id ?? bandDefault.on)) ?? DEFAULT_WINDOW;

  /** Length of a window, in ms; the default one when unknown. */
  export function windowMs(id: string | null): number {
    return windowOf(id).ms;
  }

  // A slice stays readable under the pointer, whatever the width of the band.
  const SLICE_PX = 7;

</script>

<script lang="ts">
  import { tip } from '../lib/tip';
  import HealthLegend from './HealthLegend.svelte';
  import Icon from './Icon.svelte';
  import Info from './Info.svelte';
  // Time band of every cluster screen: health + event density over a
  // window, a cursor at T. Dragging moves the cursor; the date is committed
  // on release (the view is re-rendered once). "Now" is the live view. The
  // window, from one hour to 15 days, is in the address (?win=). The play
  // button replays an interval (lib/player.svelte.ts).
  import type { Bucket } from '../lib/api';
  import { dateTime, utc, shortDate, shortTime } from '../lib/format';
  import { local, localMoment, offsetText } from '../lib/localDate';
  import { prefs } from '../lib/prefs.svelte';
  import { t, type Key } from '../lib/i18n';
  import type { PlayState } from '../lib/player.svelte';
  import CompareFoot from './frame/CompareFoot.svelte';
  import UnitFoot from './frame/UnitFoot.svelte';
  import HealthBand from './HealthBand.svelte';
  import TimeRail from './TimeRail.svelte';

  let {
    at,
    win,
    onwin,
    onchange,
    load,
    play,
    onplay,
    onstop,
    off,
    cluster,
    foldable = false,
  }: {
    at: number | undefined;
    /** Id of the window; the default one when unknown. */
    win: string | null;
    /** Null for the period the screen opens on by itself (`lib/bandDefault`): it stays out of the address. */
    onwin: (id: string | null) => void;
    onchange: (at: number | undefined) => void;
    /** Fetches the slices of the window; without it the band stays empty. */
    load?: (from: number, to: number, buckets: number, signal: AbortSignal) => Promise<Bucket[]>;
    /** State of the replay; without it there is no play button. */
    play?: { state: PlayState; frame: number; total: number };
    onplay?: () => void;
    onstop?: () => void;
    /** Why the date does not apply to the screen shown: the band stays, greyed, so that nothing moves. */
    off?: string;
    /** The cluster whose annotations the rail under the band shows; without it, no rail. */
    cluster?: string;
    /** Folded to a pill and a micro-frieze of the health, unfolded by a click on the pill (Escape folds it again). Without it, the band is always open. */
    foldable?: boolean;
  } = $props();

  let open = $state(false);
  const folded = $derived(foldable && !open);

  const span = $derived(windowOf(win));

  // Now, taken again when T changes, at each action and regularly in live: as
  // often as the window can show it, so as not to fetch the band for nothing.
  const period = $derived(span.ms <= 6 * hour ? 10_000 : minute);
  let bump = $state(0);
  const now = $derived.by(() => {
    void at;
    void bump;
    return Math.floor(Date.now() / period) * period;
  });
  $effect(() => {
    if (at !== undefined) return;
    const id = setInterval(() => bump++, period);
    return () => clearInterval(id);
  });
  const cursor = $derived(at ?? now);

  // In live the window ends at now. From a date it is centred on it, never
  // beyond now, then it stays where it is while the date moves inside it: a
  // click, or a replay, does not pull the band from under the eyes. A date
  // that leaves it brings it along. `held` is the memory of that choice.
  let held: { from: number; to: number } | null = null;
  const range = $derived.by(() => {
    if (at === undefined) return (held = { from: now - span.ms, to: now });
    if (held && held.to - held.from === span.ms && at >= held.from && at <= held.to) return held;
    const to = Math.min(now, at + span.ms / 2);
    return (held = { from: to - span.ms, to });
  });
  const from = $derived(range.from);
  const to = $derived(range.to);

  let buckets = $state.raw<Bucket[]>([]);
  let drag = $state<number | null>(null);
  let el = $state<HTMLDivElement>();
  let mini = $state<HTMLDivElement>();
  let width = $state(0);

  $effect(() => {
    // The micro-frieze when folded, the track when open: the slices are fetched for the one that is drawn.
    const target = folded ? mini : el;
    if (!target) return;
    const ro = new ResizeObserver(([e]) => (width = e.contentRect.width));
    ro.observe(target);
    return () => ro.disconnect();
  });
  // By fours, so that resizing a little does not fetch the band again.
  const slices = $derived(Math.max(4, Math.round(width / SLICE_PX / 4) * 4));

  $effect(() => {
    if (!load || width === 0) return;
    const ctrl = new AbortController();
    load(from, to, slices, ctrl.signal).then((b) => (buckets = b), () => {});
    return () => ctrl.abort();
  });

  const shown = $derived(drag ?? cursor);
  const pos = $derived(((shown - from) / (to - from)) * 100);

  // Up to 6 h the cursor aims at the minute.
  function dateAt(clientX: number): number {
    const r = el!.getBoundingClientRect();
    const f = Math.min(1, Math.max(0, (clientX - r.left) / r.width));
    const d = from + f * (to - from);
    return span.ms <= 6 * hour ? Math.round(d / minute) * minute : Math.round(d);
  }

  // The field refused an hour the clock skips.
  let skipped = $state(false);

  // A date at or after now (give or take `slack`) is "now".
  function commit(d: number | undefined, slack = 0) {
    bump++;
    skipped = false;
    onchange(d === undefined || d >= Date.now() - slack ? undefined : d);
  }

  function down(e: PointerEvent) {
    el?.setPointerCapture(e.pointerId);
    bump++;
    drag = dateAt(e.clientX);
  }
  function move(e: PointerEvent) {
    if (drag !== null) drag = dateAt(e.clientX);
  }
  function up() {
    if (drag === null) return;
    const d = drag;
    drag = null;
    commit(d, 60_000);
  }

  function step(ms: number) {
    commit((at ?? Date.now()) + ms);
  }
  const arrow = $derived(span.ms <= hour ? minute : 5 * minute);

  // Labels on round values of the clock of the zone chosen (the browser's, or UTC): hours and minutes up
  // to a day (the date at midnight), days beyond.
  const ticks = $derived.by(() => {
    const utcClock = prefs.zone === 'utc';
    // The wall clock of the zone: the getters and setters of the local clock, or the UTC ones.
    const H = (d: Date) => (utcClock ? d.getUTCHours() : d.getHours());
    const M = (d: Date) => (utcClock ? d.getUTCMinutes() : d.getMinutes());
    const setH = (d: Date, h: number) => (utcClock ? d.setUTCHours(h, 0, 0, 0) : d.setHours(h, 0, 0, 0));
    const setM = (d: Date, m: number) => (utcClock ? d.setUTCMinutes(m, 0, 0) : d.setMinutes(m, 0, 0));
    const out: { at: number; label: string }[] = [];
    if (span.step >= day) {
      const d = new Date(from);
      setH(d, 24);
      const nextDay = () => (utcClock ? d.setUTCDate(d.getUTCDate() + 1) : d.setDate(d.getDate() + 1));
      for (; d.getTime() < to; nextDay()) out.push({ at: d.getTime(), label: shortDate(d.getTime()) });
      return out;
    }
    // On the wall clock, by setHours and setMinutes: a change of DST keeps the
    // hours round and the tick of midnight.
    const stepH = span.step >= hour ? span.step / hour : 0;
    const stepM = span.step / minute;
    const d = new Date(from);
    if (stepH) setH(d, H(d) - (H(d) % stepH));
    else setM(d, M(d) - (M(d) % stepM));
    for (; d.getTime() < to; ) {
      const x = d.getTime();
      if (x >= from) out.push({ at: x, label: H(d) === 0 && M(d) === 0 ? shortDate(x) : shortTime(x) });
      if (stepH) setH(d, H(d) - (H(d) % stepH) + stepH);
      else setM(d, M(d) - (M(d) % stepM) + stepM);
    }
    return out;
  });

  function input(e: Event) {
    const v = (e.target as HTMLInputElement).value;
    if (!v) return;
    // An hour the clock skips is refused: the date stays, and the field says so.
    const when = localMoment(v);
    skipped = when.gap;
    if (Number.isFinite(when.ms)) commit(when.ms);
  }

  /** The zone of the fields, for the bubble of its offset: `Europe/Paris`, or `UTC`. */
  const zoneName = () => {
    if (prefs.zone === 'utc') return 'UTC';
    try {
      return Intl.DateTimeFormat().resolvedOptions().timeZone;
    } catch {
      return '';
    }
  };

  // The value of the field, on the clock of the zone chosen (to the minute).
  const localValue = (ms: number): string => local(ms).slice(0, 16);

  const playing = $derived(play?.state === 'playing');
  const paused = $derived(play?.state === 'paused');
  const pill = $derived(at === undefined ? `${t('common.now')} · ${t(`band.win.${span.id}` as Key)}` : dateTime(at, true));

  // A field or a dialog that is not the band's keeps its own Escape.
  let card = $state<HTMLDivElement>();
  $effect(() =>
    onEscape(BAND, (e) => {
      const at = e.target as Element;
      // A list open over the screen closes first, by itself.
      if (!open || document.querySelector('[popover]:not([popover="manual"]):popover-open') || (at.closest?.('input, textarea, select, dialog, [role="dialog"]') && !card?.contains(at))) return false;
      open = false;
      return true;
    }),
  );
</script>

<div class="timeband card" data-anchor="date" bind:this={card} class:off={!!off} class:foldable class:folded data-testid="time-band" data-off={off ? 'true' : 'false'}>
  {#if foldable}
    <div class="pillrow">
      <button class="pill" data-testid="band-pill" aria-expanded={open} use:tip={t('frame.time.toggle')} onclick={() => (open = !open)}>{pill}</button>
      <CompareFoot />
      <UnitFoot />
      {#if off}<span class="pilloff muted" data-testid="time-band-off">{off}</span>{/if}
      {#if folded}<div class="mini" bind:this={mini} data-testid="band-mini"><HealthBand {buckets} height={12} /></div>{/if}
    </div>
  {/if}
  {#if off && !foldable}<p class="why"><span data-testid="time-band-off">{off}</span></p>{/if}
  {#if !folded}
  <div class="body" class:deck={foldable} inert={!!off}>
  <div class="row controls">
    <span class="muted">{t('band.viewAt')}</span>
    <strong use:tip={utc(shown)}>{at === undefined && drag === null ? t('common.now') : dateTime(shown, true)}</strong>
    {#if play}
      <span class="player">
        <button class="play" data-testid="play" data-state={play.state} onclick={onplay} use:tip={t('play.help')}>
          <Icon name={playing ? 'pause' : 'play'} size={14} />
          {playing ? t('play.pause') : paused ? t('play.resume') : t('play.start')}
        </button>
        {#if playing || paused}
          <button class="stop" onclick={onstop} aria-label={t('play.stop')} use:tip={t('play.stop')}><Icon name="stop" size={14} /></button>
          <span class="frame mono muted" data-testid="play-frame">{t('play.frame', { i: play.frame + 1, n: play.total })}</span>
        {/if}
      </span>
    {/if}
    <div class="row tabs win" role="group" aria-label={t('band.window')} use:tip={t('band.window')}>
      {#each windows as w (w.id)}
        <button data-testid={`win-${w.id}`} aria-pressed={w === span} onclick={() => onwin(w.id === bandDefault.on ? null : w.id)}>{t(`band.win.${w.id}` as Key)}</button>
      {/each}
    </div>
    <span class="spacer"></span>
    <button onclick={() => step(-hour)} use:tip={t('band.back1h')}>{t('band.step.back1h')}</button>
    <button onclick={() => step(-300_000)} use:tip={t('band.back5m')}>{t('band.step.back5m')}</button>
    <button onclick={() => step(300_000)} use:tip={t('band.fwd5m')}>{t('band.step.fwd5m')}</button>
    <button onclick={() => step(hour)} use:tip={t('band.fwd1h')}>{t('band.step.fwd1h')}</button>
    <input type="datetime-local" value={localValue(cursor)} onchange={input} aria-label={t('band.date')} aria-invalid={skipped} title={skipped ? t('action.reset.gap') : undefined} />
    <span class="zone muted" use:tip={zoneName()} data-testid="band-zone">{offsetText(cursor)}</span>
    <button onclick={() => commit(undefined)} aria-pressed={at === undefined}>{t('common.now')}</button>
  </div>
  {#if skipped}<p class="note warn" role="alert" data-testid="band-gap">{t('action.reset.gap')}</p>{/if}
  <div
    class="track"
    bind:this={el}
    role="slider"
    tabindex="0"
    aria-valuemin={from}
    aria-valuemax={to}
    aria-valuenow={shown}
    aria-label={t('band.drag')}
    onpointerdown={down}
    onpointermove={move}
    onpointerup={up}
    onpointercancel={() => (drag = null)}
    onkeydown={(e) => {
      if (e.key === 'ArrowLeft') step(-arrow);
      if (e.key === 'ArrowRight') step(arrow);
    }}
  >
    <HealthBand {buckets} height={14} />
    <div class="cursor" class:gliding={playing} style:left={`${pos}%`}></div>
  </div>
  <div class="ticks">
    {#each ticks as tick (tick.at)}
      <span style:left={`${((tick.at - from) / (to - from)) * 100}%`}>{tick.label}</span>
    {/each}
  </div>
  {#if cluster}<TimeRail {cluster} {from} {to} />{/if}
  <div class="below">
    <HealthLegend />
    <Info text={t('band.help')} />
  </div>
  </div>
  {/if}
</div>

<style>
  .zone {
    font-size: 0.8rem;
    white-space: nowrap;
  }
  .note {
    margin: 0.2rem 0 0;
    text-align: right;
    font-size: 0.78rem;
    color: var(--muted);
  }
  .note.warn {
    color: var(--warn-ink);
  }
  .timeband {
    position: relative;
    padding: 0.5rem 0.9rem 0.35rem;
    margin-bottom: 0.7rem;
    background: var(--panel);
  }
  /* A screen the date does not apply to: the band stays in its place, greyed,
     and says why over it. */
  .off .body {
    opacity: 0.35;
    filter: grayscale(1);
  }
  .why {
    position: absolute;
    inset: 0;
    z-index: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    margin: 0;
    font-size: 0.86rem;
    font-weight: 500;
    color: var(--muted);
  }
  .why span {
    padding: 0.2rem 0.8rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    background: var(--panel);
  }
  /* Folded (frame): a pill and the micro-frieze fill the foot; unfolded, the band opens above it. */
  .timeband.foldable {
    margin: 0;
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
  }
  .pillrow {
    display: flex;
    align-items: center;
    gap: var(--s3);
    min-height: 48px;
  }
  .pill {
    flex: none;
    padding: var(--s1) var(--s3);
    border-radius: 999px;
    font-size: var(--t2);
    font-weight: 600;
    white-space: nowrap;
  }
  .pilloff {
    font-size: var(--t2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .mini {
    flex: 1;
    min-width: 0;
  }
  .deck {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 100%;
    padding: var(--s2) var(--s4) var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r2) var(--r2) 0 0;
    background: var(--panel);
    box-shadow: var(--shadow);
  }
  .below {
    display: flex;
    align-items: center;
    margin-top: 0.15rem;
  }
  .controls {
    margin-bottom: 0.4rem;
    gap: 0.35rem;
  }
  .controls button,
  .controls input {
    padding-block: 0.16rem;
    font-size: 0.86rem;
  }
  .win {
    margin-left: 0.3rem;
    padding: 0.1rem;
  }
  .win > button {
    padding: 0.06rem 0.45rem;
    font-size: 0.8rem;
    font-variant-numeric: tabular-nums;
  }
  .player {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    margin-left: 0.5rem;
  }
  .play {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    font-weight: 500;
  }
  .stop {
    display: inline-flex;
    padding-inline: 0.35rem;
  }
  .frame {
    font-size: 0.8rem;
    min-width: 3.2em;
    font-variant-numeric: tabular-nums;
  }
  .track {
    position: relative;
    cursor: ew-resize;
    touch-action: none;
    user-select: none;
  }
  .cursor {
    position: absolute;
    top: -3px;
    bottom: -3px;
    width: 2px;
    margin-left: -1px;
    background: var(--text);
    box-shadow: 0 0 0 1px var(--surface);
    pointer-events: none;
  }
  .cursor.gliding {
    transition: left 500ms linear;
  }
  .cursor::before {
    content: '';
    position: absolute;
    top: -7px;
    left: -5px;
    width: 12px;
    height: 12px;
    border-radius: 50%;
    background: var(--text);
    border: 2px solid var(--surface);
    box-shadow: var(--shadow);
  }
  .ticks {
    position: relative;
    height: 1rem;
    font-size: 0.72rem;
    color: var(--muted);
  }
  .ticks span {
    position: absolute;
    transform: translateX(-50%);
    top: 0.12rem;
  }
</style>
