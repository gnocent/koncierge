<script lang="ts">
  import { room } from '../../../lib/room';
  // The way of the messages: their partitions by rack, then who reads them and what waits before. Said in the conditional or the future
  // until the server has answered; « read » only for a consumer group told to have read.
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../../components/group/draw/Zone.svelte';
  import { fitMiddle } from '../../../lib/fitText';
  import { duration, num } from '../../../lib/format';
  import { rackTint, tint } from '../../../lib/groupDraw';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { wayOf, type Box, type WayGroup, type WayInput } from './frame';

  let {
    partitions,
    from,
    stop = [],
    unsure = [],
    groups,
    missing = false,
    capped = 0,
    phase = 'draft',
    would = false,
  }: {
    partitions: WayInput['partitions'];
    from: WayInput['from'];
    stop?: number[];
    unsure?: number[];
    /** Null: who reads is not known, which is not the same as nobody. */
    groups: (WayGroup & { read?: boolean })[] | null;
    /** Some consumer groups did not answer. */
    missing?: boolean;
    /** Only this many partitions were asked for their readers; 0: all were. */
    capped?: number;
    /** `draft`: nothing checked, or something refused; `ready`: the server has checked, nothing is written; `written`: it has answered. */
    phase?: 'draft' | 'ready' | 'written';
    /** A message is refused and nothing leaves before it is corrected. */
    would?: boolean;
  } = $props();

  let width = $state(0);
  let height = $state(0);
  const way = $derived(wayOf({ width: width || 960, height: Math.max(360, height || 560), partitions, from, stop, unsure, groups: groups ?? [], would }));
  const racks = $derived(way.zones.map((z) => z.rack).filter((r): r is string => r !== null));
  const many = $derived(from.length);
  const zoneTitle = (rack: string | null) => (rack === null ? t('mprod.way.noRack') : t('mprod.way.rack', { rack }));

  const STRONG = '600 15px sans-serif';
  const SMALL = '13px sans-serif';

  /** When it is read, and whether that is long or not told. */
  function when(b: Box): { text: string; tone: 'soon' | 'late' | 'mute' } {
    const g = b.group as WayGroup & { read?: boolean };
    if (!b.wait) return { text: t('mprod.way.readsTopic'), tone: 'mute' };
    if (phase === 'written' && g.read) return { text: tn('mprod.way.done', many), tone: 'soon' };
    if (phase === 'written' && g.read === false) return { text: b.wait.kind === 'in' ? t('mprod.way.notYetIn', { d: duration(b.wait.seconds * 1000) }) : t('mprod.way.notYet'), tone: 'late' };
    const mood = phase === 'draft' ? 'would' : 'will';
    if (b.wait.kind === 'unknown') return { text: t('mprod.way.unknown'), tone: 'late' };
    if (b.wait.kind === 'now') return { text: tn(`mprod.way.${mood}Now`, many), tone: 'soon' };
    return { text: tn(`mprod.way.${mood}In`, many, { d: duration(b.wait.seconds * 1000) }), tone: 'late' };
  }
  const queue = (b: Box) => (b.wait?.ahead === null ? t('mprod.way.notMeasured') : b.wait?.ahead ? tn('mprod.way.ahead', b.wait.ahead, { n: num(b.wait.ahead) }) : t('mprod.way.nothingAhead'));
  const hosts = (g: WayGroup) => new Set(g.members.map((m) => m.host)).size;
</script>

<div class="way" data-testid="produce-way" {@attach room((w, h) => { width = w; height = h; })}>
  <DrawDefs />
  <svg width={way.width} height={way.height} role="img" aria-label={t('mprod.way.label')}>
    {#each way.zones as z (z.rack)}
      <Zone x={z.x} y={z.y} w={z.w} h={z.h} tint={rackTint(z.rack, racks)} icon="rack" title={way.grid && z.rack !== null ? z.rack : zoneTitle(z.rack)} right={way.grid ? t('mprod.way.aimed', { n: num(z.cells.filter((c) => c.hits).length), total: num(z.cells.length) }) : undefined} />
      {#each z.cells as c (c.id)}
        <g use:tip={way.grid ? `p${c.id}${c.broker === null ? '' : `, ${t('mprod.way.broker', { n: c.broker })}`}${c.hits ? `, ${tn('mprod.way.hits', c.hits)}` : ''}` : ''} data-testid={`produce-partition-${c.id}`} data-hits={c.hits}>
          <rect class="cell" class:hit={c.hits > 0} x={c.x} y={c.y} width={c.w} height={c.h} rx={way.grid ? 2 : 5} style:fill={c.hits ? tint('produced', 'chip') : undefined} />
          {#if !way.grid}
            <text class={c.hits ? 'b' : 'm'} x={c.x + c.w / 2} y={c.y + c.h / 2 + 4.5} text-anchor="middle">p{c.id}</text>
            <text class={c.hits ? 'b' : 'm'} x={c.x + c.w + 9} y={c.y + c.h / 2 + 4.5}>{c.broker === null ? t('mprod.way.noLeader') : t('mprod.way.broker', { n: c.broker })}</text>
          {/if}
        </g>
      {/each}
    {/each}

    {#each way.ribbons as r, i (i)}
      <path class="ribbon" class:pale={phase !== 'written' && r.to === 'group'} class:doubt={r.unsure} d={r.d} style:fill={tint(r.to === 'partition' ? 'produced' : 'read', 'flow')} />
    {/each}
    {#each way.stops as s, i (i)}
      <g class="stop" data-testid="produce-stop">
        <path d={s.d} />
        <circle cx={s.x} cy={s.y} r="9" />
        <path class="cross" d={`M${s.x - 3.5} ${s.y - 3.5}l7 7m0-7l-7 7`} />
      </g>
    {/each}

    {#each way.boxes as b (b.group.name)}
      {@const said = when(b)}
      {@const qx = b.x + 16}
      {@const qw = b.w - 34}
      {@const late = b.wait?.kind === 'in'}
      {@const fill = late ? qw * 0.82 : 0}
      <g data-testid={`produce-reader-${b.group.name}`}>
        <rect class="box" x={b.x} y={b.y} width={b.w} height={b.h} rx="10" />
        <rect class="edge" x={b.x} y={b.y} width="4" height={b.h} rx="2" />
        <DrawPicto name="people" size={26} x={b.x + 15} y={b.y + 14} />
        <text class="b name" x={b.x + 51} y={b.y + 26} use:tip={b.group.name}>{fitMiddle(b.group.name, b.w - 60, STRONG)}</text>
        <text class={said.tone} x={b.x + 51} y={b.y + 45}>{said.text}</text>
        {#if b.h >= 100}
          {#if b.wait}
            <rect class="queue" x={qx} y={b.y + 56} width={qw} height="20" rx="6" style:fill={b.wait.ahead === null ? 'url(#gd-missing)' : undefined} />
            {#if late}<rect class="before" x={qx} y={b.y + 56} width={fill} height="20" rx="6" style:fill={tint('read', 'bed')} />{/if}
            <rect class="next" x={qx + (b.wait.ahead === null ? qw - 16 : fill + 3)} y={b.y + 54} width="13" height="24" rx="4" style:fill={tint('produced', 'chip')} />
            <text class="m" x={qx} y={b.y + 94}>{queue(b)}</text>
          {:else}
            <text class="m" x={qx} y={b.y + 80}>{t('mprod.way.members', { n: num(b.group.members.length), hosts: num(hosts(b.group)) })}</text>
          {/if}
        {/if}
        {#if b.wait && b.h >= 150 && b.group.members.length}
          <line x1={qx} x2={qx + qw} y1={b.y + 108} y2={b.y + 108} class="rule" />
          {#if b.group.members.length > 2 || b.h < 168}
            <text class="m" x={qx} y={b.y + 130}>{t('mprod.way.members', { n: num(b.group.members.length), hosts: num(hosts(b.group)) })}</text>
          {:else}
            {#each b.group.members as m, k (m.member)}
              <DrawPicto name="machine" x={qx} y={b.y + 117 + k * 24} />
              <text x={qx + 23} y={b.y + 129.5 + k * 24}><tspan class="b">{fitMiddle(m.host, qw - 190, STRONG)}</tspan><tspan class="m" dx="9">{t('mprod.way.member', { m: m.member })}</tspan></text>
              {#if m.rack}<text class="m" x={qx + qw} y={b.y + 129.5 + k * 24} text-anchor="end">{zoneTitle(m.rack)}</text>{/if}
            {/each}
          {/if}
        {/if}
      </g>
    {/each}

    {#if way.others}
      {@const o = way.others}
      <g data-testid="produce-readers-others">
        <rect class="box" x={o.x} y={o.y} width={o.w} height={o.h} rx="10" />
        <rect class="edge" x={o.x} y={o.y} width="4" height={o.h} rx="2" />
        <DrawPicto name="people" size={26} x={o.x + 15} y={o.y + 12} />
        <text class="b name" x={o.x + 51} y={o.y + 24}>{tn('mprod.way.others', o.total, { n: num(o.total) })}</text>
        <text class={o.waiting ? 'late' : 'soon'} x={o.x + 51} y={o.y + 43}>{!way.hit ? t('mprod.way.readsTopic') : o.waiting ? tn('mprod.way.waiting', o.waiting, { n: num(o.waiting) }) : tn(`mprod.way.${phase === 'draft' ? 'would' : 'will'}Now`, 2)}</text>
        {#each o.names as n (n.name)}
          <rect class="chip" x={n.x} y={n.y} width="10" height="10" rx="3" style:fill={tint('read', 'chip')} />
          <text x={n.x + 15} y={n.y + 9.5} use:tip={n.name}>{fitMiddle(n.name, n.w - 20, SMALL)}</text>
        {/each}
        {#if o.more}<text class="b" x={o.x + 16} y={o.y + o.h - 12}>{tn('mprod.way.more', o.more, { n: num(o.more) })}</text>{/if}
      </g>
    {/if}

    {#if !groups || !groups.length}
      <text class="m" x={way.zones[0] ? way.zones[0].x + way.zones[0].w + 24 : 0} y={way.height / 2} data-testid="produce-readers-none">{missing ? t('mprod.way.silent') : capped ? tn('mprod.way.firstOnly', capped, { n: num(capped) }) : groups ? t('mprod.way.noReader') : t('mprod.way.notTold')}</text>
    {/if}
  </svg>
</div>

<style>
  .way {
    min-width: 0;
    min-height: 0;
    height: 100%;
    overflow-x: auto;
    overflow-y: hidden;
  }
  svg {
    display: block;
    font-size: var(--t2);
  }
  /* Global: the zones write their own text. */
  svg :global(text) {
    fill: var(--text);
  }
  svg :global(.b) {
    font-weight: 600;
  }
  .name {
    font-size: var(--t3);
  }
  svg :global(text.m),
  svg :global(tspan.m) {
    fill: var(--muted);
  }
  svg text.soon {
    fill: color-mix(in srgb, var(--series-2) 45%, var(--text));
  }
  svg text.late {
    fill: var(--warn-ink);
  }
  svg text.mute {
    fill: var(--muted);
  }
  .cell {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .cell.hit {
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .ribbon {
    opacity: 0.7;
  }
  .ribbon.pale {
    opacity: 0.35;
  }
  .ribbon.doubt {
    stroke: var(--warn);
    stroke-dasharray: 5 4;
  }
  .stop path {
    fill: none;
    stroke: var(--bad);
    stroke-width: 2.4;
    stroke-dasharray: 5 5;
  }
  .stop circle {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 1.4;
  }
  .stop .cross {
    stroke-dasharray: none;
    stroke-width: 2;
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .edge {
    fill: var(--series-2);
    opacity: 0.75;
  }
  .queue {
    fill: var(--surface-2, color-mix(in srgb, var(--border) 60%, var(--surface)));
  }
  .before {
    stroke: var(--series-2);
  }
  .next {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .rule {
    stroke: var(--border);
  }
</style>
