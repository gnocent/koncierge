<script module lang="ts">
  import Loupe from '../../components/group/draw/Loupe.svelte';
  import { useZoom, zoomWords } from '../../lib/zoomContext';
  import { tip } from '../../lib/tip';
  import type { Tint } from '../../lib/groupDraw';
  import type { ClimbFacts, Lane, Paint } from './facts';

  export const PAINTS: Record<Paint, { tint: Tint; opacity: number }> = { done: { tint: 'ok', opacity: 1 }, mid: { tint: 'ok', opacity: 0.45 }, old: { tint: 'rackn', opacity: 1 }, odd: { tint: 'warn', opacity: 1 } };

  const TOP = 38;
  const HEAD = 24;
  const GAP = 4;
  const FOOT = 28;
  const ROW = 19;

  // A window too short for the lines at ease: the machines and the lines stand closer, so what is under them stays in sight.
  const CLOSE = { top: 32, head: 22, pad: 0, gap: 2, row: 16, foot: 20 };
  const EASE = { top: TOP, head: HEAD, pad: 4, gap: GAP, row: ROW, foot: FOOT };
  const needs = (f: ClimbFacts, s: typeof EASE) => s.top + f.machines.length * (s.head + s.pad + s.gap) + f.total * s.row + s.foot;
  const style = (f: ClimbFacts, h: number) => (h < needs(f, EASE) ? CLOSE : EASE);

  /** How far above the foot of the machines' room the block drawn under them stands: less when the lines stand close. */
  export const climbUnder = (f: ClimbFacts, h: number) => (style(f, h) === CLOSE ? 16 : 24);

  /** The least height of the drawing. */
  export const climbHeight = (f: ClimbFacts) => needs(f, CLOSE);

  /** Where each machine and each line of a broker stand in a drawing `h` high. */
  export function climbLayout(f: ClimbFacts, h: number) {
    const rows = Math.max(1, f.total);
    const s = style(f, h);
    const rh = Math.min(36, Math.max(s.row, (h - s.foot - s.top - f.machines.length * (s.head + s.pad + s.gap)) / rows));
    let y = s.top;
    return f.machines.map((m) => {
      const at = { ...m, y, h: s.head + s.pad + m.lanes.length * rh, rows: m.lanes.map((l: Lane, k: number) => ({ lane: l, c: y + s.head + k * rh + rh / 2, rh })) };
      y += at.h + s.gap;
      return at;
    });
  }
</script>

<script lang="ts">
  // The climb in time: one line a broker, the version it left, its stop, the one it runs; dotted, what is still to come.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../components/group/draw/Zone.svelte';
  import { fitMiddle } from '../../lib/fitText';
  import { shortDate, timeOfDay } from '../../lib/format';
  import { rackTint, TINTS, tint as paint } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';
  import { halted, lanePaint, ticks } from './facts';

  let {
    facts,
    now,
    x1,
    h,
    leader,
    openId,
    onpick,
    legendY,
    past = false,
  }: { facts: ClimbFacts; now: number; /** The view is at a past date: `now` is that date. */ past?: boolean; x1: number; h: number; leader: number | undefined; openId: number | null; onpick: (id: number) => void; /** Where the legend stands when something is drawn between the machines and it. */ legendY?: number } = $props();
  const zoom = useZoom();

  const x0 = 128;
  const px = $derived(x1 - 14);
  const X = (at: number) => x0 + ((Math.min(facts.b, Math.max(facts.a, at)) - facts.a) / (facts.b - facts.a)) * (px - x0);
  const nowX = $derived(X(now));
  const machines = $derived(climbLayout(facts, h));
  const bottom = $derived(machines.length ? machines.at(-1)!.y + machines.at(-1)!.h : TOP);
  const names = $derived([...new Set(facts.machines.map((m) => m.rack))]);
  const orders = $derived(Math.max(1, ...facts.machines.flatMap((m) => m.lanes.map((l) => l.order ?? 0))));
  // Another day than today writes its date too: wider, so fewer.
  const wide = $derived(timeOfDay(facts.a).length > 5 ? 0.65 : 1);
  const marks = $derived(ticks(facts.a, facts.b, (px - x0) * wide).filter((m) => Math.abs(X(m.t) - nowX) > 70 && X(m.t) < px - 16));

  // Where a stop still to come stands: at its expected hour, else at its rank alone.
  const slot = (l: Lane) => (l.plan !== undefined ? Math.max(X(l.plan), nowX + 12) : nowX + 14 + ((l.order! - 1) / orders) * (px - nowX - 24));
  const stopSaid = (s: { from: number; to: number }) => (s.to ? t('versionsScreen.climb.stopped', { from: timeOfDay(s.from), to: timeOfDay(s.to) }) : t('versionsScreen.climb.stoppedSince', { from: timeOfDay(s.from) }));
  const key = (e: KeyboardEvent, id: number) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    onpick(id);
  };
</script>

{#each marks as m (m.t)}
  <path class="grid" d={`M${X(m.t)} ${TOP}V${bottom}`} />
  <text class="m" x={X(m.t)} y="24" text-anchor="middle">{m.day ? shortDate(m.t) : timeOfDay(m.t)}</text>
{/each}

{#each machines as m (m.rack + m.name)}
  <Zone x={14} y={m.y} w={x1 - 14} h={m.h} tint={rackTint(m.rack, names)} icon="machine" title={m.name} right={px - nowX > 90 ? fitMiddle(m.rack, px - nowX - 14, '13px sans-serif') : undefined} />
  {#each m.rows as { lane, c, rh } (lane.id)}
    {@const bh = Math.min(16, rh - 6)}
    {@const off = halted(lane)}
    <g class="lane" role="button" tabindex="0" aria-pressed={openId === lane.id} use:tip={zoomWords(zoom, lane.id)} onclick={() => onpick(lane.id)} onkeydown={(e) => key(e, lane.id)} data-testid={`versions-broker-${lane.id}`}>
      <rect class="hit" class:on={openId === lane.id} class:next={lane.next} class:wait={lane.next && facts.wait} x="19" y={c - rh / 2 + 1} width={x1 - 25} height={rh - 2} rx="7" />
      {#if zoom(lane.id)}<Loupe x={x1 - 32} y={c - rh / 2 + 12} />{/if}
      <DrawPicto name={lane.id === leader ? 'crown' : 'broker'} x={25} y={c - 8} />
      <text class="b" x="46" y={c + 4.5}>{t('versionsScreen.broker', { id: lane.id })}</text>
      {#if lane.state === 'unread'}
        <rect class="unread" x={x0} y={c - bh / 2} width={nowX - x0} height={bh} rx="4" />
        <text class="m halo" x={(x0 + nowX) / 2} y={c + 4.5} text-anchor="middle">{t('versionsScreen.climb.sign.unread')}</text>
      {/if}
      {#each lane.spans as s, i (i)}
        {@const v = s.patch ?? s.line}
        {@const from = X(s.from)}
        {@const to = s.to ? X(s.to) : nowX}
        {#if v && to > from}
          {@const look = PAINTS[lanePaint(lane, v, facts)]}
          <rect x={from} y={c - bh / 2} width={to - from} height={bh} rx="4" fill={paint(look.tint, 'chip')} stroke={TINTS[look.tint]} opacity={look.opacity}><title>{t('versionsScreen.climb.span', { id: lane.id, v })}</title></rect>
        {/if}
      {/each}
      {#each lane.stops as s, i (i)}
        {#if !s.to || s.to > facts.a}
          {@const from = X(s.from)}
          <rect class="stop" x={from} y={c - bh / 2} width={Math.max(6, (s.to ? X(s.to) : nowX) - from)} height={bh}><title>{stopSaid(s)}</title></rect>
        {/if}
      {/each}
      {#if off}<text class="m halo" x={nowX - 6} y={c + 4.5} text-anchor="end" data-testid={`versions-halted-${lane.id}`}>{t('versionsScreen.down')}</text>{/if}
      {#if lane.order !== undefined}
        {@const at = slot(lane)}
        <path class="wire" d={`M${nowX} ${c}H${at}`} />
        <rect class="ahead" x={at - 9} y={c - bh / 2} width={Math.max(18, px - at + 9)} height={bh} rx="4" />
        <circle class="rank" class:next={lane.next} class:wait={lane.next && facts.wait} cx={at} cy={c} r="9.5" />
        <text class="b" class:inverse={lane.next} x={at} y={c + 4.5} text-anchor="middle">{lane.order}</text>
      {/if}
    </g>
  {/each}
{/each}

<path class="now" d={`M${nowX} 30V${bottom}`} />
<text class="b" x={nowX} y="24" text-anchor="middle">{past ? timeOfDay(now) : t('versionsScreen.climb.now')}</text>

<g transform={`translate(14 ${legendY ?? bottom + 10})`}>
  <rect x="0" y="0" width="23" height="11" rx="3" fill={paint('rackn', 'chip')} stroke={TINTS.rackn} />
  <text x="30" y="10">{facts.from ?? ''}</text>
  <rect x="80" y="0" width="23" height="11" rx="3" fill={paint('ok', 'chip')} stroke={TINTS.ok} />
  <text x="110" y="10">{facts.to}</text>
  <rect class="stop" x="170" y="0" width="23" height="11" rx="3" />
  <text x="200" y="10">{t('versionsScreen.climb.sign.stop')}</text>
  {#if facts.machines.some((m) => m.lanes.some((l) => l.order !== undefined))}
    <circle class="rank" cx="266" cy="6" r="6.5" />
    <text x="280" y="10">{t('versionsScreen.climb.sign.order')}</text>
    {#if facts.end && facts.every}
      <rect class="ahead" x="400" y="0" width="23" height="11" rx="3" />
      <text x="430" y="10">{t('versionsScreen.climb.sign.planned')}</text>
    {/if}
  {/if}
  {#if leader !== undefined}
    <DrawPicto name="crown" x={facts.end && facts.every ? 560 : 400} y={-3} />
    <text x={facts.end && facts.every ? 582 : 422} y="10">{t('versionsScreen.climb.sign.leader')}</text>
  {/if}
</g>

<style>
  .lane {
    cursor: pointer;
  }
  .hit {
    fill: transparent;
  }
  .hit.next {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .hit.wait {
    stroke: var(--warn);
  }
  .hit.on,
  .lane:focus-visible .hit {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .grid {
    stroke: var(--border);
  }
  .now {
    stroke: var(--text);
    stroke-width: 1.3;
  }
  .unread {
    fill: url(#gd-missing);
    stroke: var(--border-strong);
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3;
  }
  .stop {
    fill: url(#gd-stripe-bad);
    stroke: var(--bad);
  }
  .wire {
    stroke: var(--rack-n);
    stroke-width: 1.4;
    stroke-dasharray: 3 3;
    fill: none;
  }
  .ahead {
    fill: var(--surface);
    stroke: var(--ok);
    stroke-width: 1.2;
    stroke-dasharray: 3 3;
  }
  .rank {
    fill: var(--surface);
    stroke: var(--ok);
    stroke-width: 1.2;
  }
  .rank.next {
    fill: var(--accent);
    stroke: var(--accent);
  }
  .rank.wait {
    fill: var(--warn);
    stroke: var(--warn);
  }
  .inverse {
    fill: var(--surface) !important;
  }
</style>
