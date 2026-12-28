<script module lang="ts">
  import Loupe from '../../components/group/draw/Loupe.svelte';
  import { useZoom, zoomWords } from '../../lib/zoomContext';
  import { tip } from '../../lib/tip';
  import { crowdFacts, type ClimbFacts } from './facts';

  const TOP = 38;
  const PAD = 2;
  const GAP = 6;
  const FOOT = 28;
  const ROW = 14;
  const LANE = 18;

  const lanesOf = (f: ClimbFacts, open: string | null) => f.machines.find((m) => m.name === open)?.lanes.length ?? 0;
  export const crowdHeight = (f: ClimbFacts, open: string | null) => TOP + f.machines.length * ROW + lanesOf(f, open) * LANE + new Set(f.machines.map((m) => m.rack)).size * (2 * PAD + GAP) + FOOT;

  /** Where each rack, machine and unfolded broker stand in a drawing `h` high; `next`: the line of the machine to stop. */
  export function crowdLayout(f: ClimbFacts, h: number, open: string | null) {
    const { racks, versions } = crowdFacts(f);
    const free = h - FOOT - TOP - lanesOf(f, open) * LANE - racks.length * (2 * PAD + GAP);
    const rh = Math.min(26, Math.max(ROW, free / Math.max(1, f.machines.length)));
    let y = TOP;
    let next: number | undefined;
    const out = racks.map((r) => {
      const top = y;
      y += PAD;
      const machines = r.machines.map((m) => {
        const c = y + rh / 2;
        const isNext = m.lanes.some((l) => l.next);
        if (isNext) next ??= c;
        y += rh;
        const lanes = m.name === open ? m.lanes.map((lane, i) => ({ lane, c: y + i * LANE + LANE / 2 })) : [];
        y += lanes.length * LANE;
        return { ...m, c, next: isNext, unfolded: lanes };
      });
      y += PAD;
      const at = { name: r.name, y: top, h: y - top, machines };
      y += GAP;
      return at;
    });
    return { racks: out, versions, rh, next, foot: y - GAP };
  }
</script>

<script lang="ts">
  // A crowd of brokers in time: a line a machine, a thread a broker, then a square a broker for the version it runs. A click on a
  // machine unfolds its brokers.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { fitMiddle } from '../../lib/fitText';
  import { num, shortDate, timeOfDay } from '../../lib/format';
  import { rackTint, TINTS, tint as paint } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';
  import { PAINTS } from './Climb.svelte';
  import { halted, laneVersion, lanePaint, ticks, type Lane } from './facts';

  let {
    facts,
    now,
    x1,
    h,
    legendY,
    open,
    openId,
    onopen,
    onpick,
    past = false,
  }: { facts: ClimbFacts; now: number; /** The view is at a past date: `now` is that date. */ past?: boolean; x1: number; h: number; legendY: number; open: string | null; openId: number | null; onopen: (machine: string | null) => void; onpick: (id: number) => void } = $props();
  const zoom = useZoom();

  const x0 = 224;
  const layout = $derived(crowdLayout(facts, h, open));
  const names = $derived(layout.racks.map((r) => r.name));
  const px = $derived(x1 - 14);
  const X = (at: number) => x0 + ((Math.min(facts.b, Math.max(facts.a, at)) - facts.a) / (facts.b - facts.a)) * (px - x0);
  const nowX = $derived(X(now));
  const perMachine = $derived(Math.max(1, ...facts.machines.map((m) => m.lanes.length)));
  const sq = $derived(Math.max(4, Math.min(11, (px - nowX - 34) / perMachine - 3)));
  const aheadX = $derived(nowX + 10 + perMachine * (sq + 3) + 6);
  const marks = $derived(ticks(facts.a, facts.b, px - x0).filter((m) => Math.abs(X(m.t) - nowX) > 70 && X(m.t) < px - 16));
  const lx = $derived(Math.min(7, layout.versions.length) * 92 + 16);
  const press = (e: KeyboardEvent, act: () => void) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    act();
  };
</script>

{#snippet thread(l: Lane, y: number, bh: number)}
  {#if l.state === 'unread'}
    <rect class="unread" x={x0} {y} width={nowX - x0} height={bh} />
  {/if}
  {#each l.spans as s, i (i)}
    {@const v = s.patch ?? s.line}
    {@const from = X(s.from)}
    {@const to = s.to ? X(s.to) : nowX}
    {#if v && to > from}
      <rect x={from} {y} width={to - from} height={bh} fill={paint(PAINTS[lanePaint(l, v, facts)].tint, 'chip')} stroke={TINTS[PAINTS[lanePaint(l, v, facts)].tint]} stroke-width="0.6" opacity={PAINTS[lanePaint(l, v, facts)].opacity} />
    {/if}
  {/each}
  {#each l.stops as s, i (i)}
    {#if !s.to || s.to > facts.a}
      {@const from = X(s.from)}
      <rect class="stop" x={from} {y} width={Math.max(3, (s.to ? X(s.to) : nowX) - from)} height={bh} />
    {/if}
  {/each}
{/snippet}

{#each marks as m (m.t)}
  <path class="grid" d={`M${X(m.t)} ${TOP}V${layout.foot}`} />
  <text class="m" x={X(m.t)} y="24" text-anchor="middle">{m.day ? shortDate(m.t) : timeOfDay(m.t)}</text>
{/each}

{#each layout.racks as r (r.name)}
  {@const tone = rackTint(r.name, names)}
  <rect x="14" y={r.y} width={x1 - 14} height={r.h} rx="10" fill={paint(tone, 'bed')} opacity="0.4" />
  <rect x="14" y={r.y} width="5" height={r.h} rx="2" fill={TINTS[tone]} />
  <DrawPicto name="rack" x={46} y={r.y + r.h / 2 - 18} size={24} />
  <text x={58} y={r.y + r.h / 2 + 22} text-anchor="middle">{fitMiddle(r.name, 74, '13px sans-serif')}</text>
  {#each r.machines as m (m.name)}
    {@const bh = Math.max(1, (layout.rh - 5) / m.lanes.length)}
    <g
      class="row"
      role="button"
      tabindex="0"
      aria-expanded={open === m.name}
      onclick={() => onopen(open === m.name ? null : m.name)}
      onkeydown={(e) => press(e, () => onopen(open === m.name ? null : m.name))}
      data-testid={`versions-machine-${m.name}`}
    >
      <rect class="hit" class:next={m.next} class:wait={m.next && facts.wait} x="100" y={m.c - layout.rh / 2 + 1} width={x1 - 106} height={layout.rh - 2} rx="6" />
      <text class="b" class:odd={m.odd} x="108" y={m.c + 4.5}>{fitMiddle(m.name, x0 - 116, '600 13px sans-serif')}<title>{m.name}</title></text>
      {#each m.lanes as l, i (l.id)}
        {@render thread(l, m.c - (bh * m.lanes.length) / 2 + i * bh, Math.max(1, bh - 0.6))}
      {/each}
      {#each m.lanes as l, i (l.id)}
        {@const p = m.paints[i]!}
        <rect
          class={p === 'unread' ? 'unread' : ''}
          x={nowX + 10 + i * (sq + 3)}
          y={m.c - sq / 2}
          width={sq}
          height={sq}
          rx="2"
          fill={p === 'unread' ? undefined : TINTS[PAINTS[p].tint]}
          opacity={p === 'unread' ? 1 : PAINTS[p].opacity}><title>{halted(l) ? t('versionsScreen.down') : p === 'unread' ? t('versionsScreen.climb.sign.unread') : t('versionsScreen.climb.span', { id: l.id, v: laneVersion(l) })}</title></rect
        >
      {/each}
      {#if m.left && px - aheadX > 12}
        <rect class="ahead" x={aheadX} y={m.c - (layout.rh - 6) / 2} width={Math.min(52, px - aheadX)} height={layout.rh - 6} rx="4" />
      {/if}
    </g>
    {#each m.unfolded as { lane, c } (lane.id)}
      <g class="row" role="button" tabindex="0" aria-pressed={openId === lane.id} use:tip={zoomWords(zoom, lane.id)} onclick={() => onpick(lane.id)} onkeydown={(e) => press(e, () => onpick(lane.id))} data-testid={`versions-broker-${lane.id}`}>
        <rect class="hit" class:on={openId === lane.id} x="100" y={c - LANE / 2 + 1} width={x1 - 106} height={LANE - 2} rx="6" />
        {#if zoom(lane.id)}<Loupe x={x1 - 32} y={c - LANE / 2 + 12} />{/if}
        <DrawPicto name="broker" x={114} y={c - 8} />
        <text x="134" y={c + 4.5}>{t('versionsScreen.broker', { id: lane.id })}</text>
        {@render thread(lane, c - 5, 10)}
      </g>
    {/each}
  {/each}
{/each}

<path class="now" d={`M${nowX} 30V${layout.foot}`} />
<text class="b" x={nowX} y="24" text-anchor="middle">{past ? timeOfDay(now) : t('versionsScreen.climb.now')}</text>

<g transform={`translate(14 ${legendY})`}>
  {#each layout.versions.slice(0, 7) as v, i (v.v)}
    <rect x={i * 92} y="0" width="11" height="11" rx="2" fill={TINTS[PAINTS[v.paint].tint]} opacity={PAINTS[v.paint].opacity} />
    <text x={i * 92 + 16} y="10">{v.v} · {num(v.n)}</text>
  {/each}
  <rect class="stop" x={lx} y="0" width="23" height="11" rx="3" />
  <text x={lx + 30} y="10">{t('versionsScreen.climb.sign.stop')}</text>
  <rect class="ahead" x={lx + 90} y="0" width="23" height="11" rx="3" />
  <text x={lx + 120} y="10">{t('versionsScreen.climb.sign.planned')}</text>
</g>

<style>
  .row {
    cursor: pointer;
  }
  .hit {
    fill: transparent;
  }
  .hit.next,
  .hit.on,
  .row:focus-visible .hit {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .hit.wait {
    stroke: var(--warn);
  }
  .odd {
    fill: var(--warn-ink) !important;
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
  .stop {
    fill: url(#gd-stripe-bad);
    stroke: var(--bad);
  }
  .ahead {
    fill: var(--surface);
    stroke: var(--ok);
    stroke-width: 1.2;
    stroke-dasharray: 3 3;
  }
</style>
