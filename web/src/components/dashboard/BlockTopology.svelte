<script lang="ts">
  // The body of a block of the form topology: the brokers by rack, a frame per rack and in it a tile per broker, drawn in SVG at the measured size
  // of the body (the layout is dashboardTopology.ts). A tile is a case (id, tank, figure, curve), a tank (the tile is the tank) or a dot, by the room it has.
  // The fill is the share of the broker (disk: its part used), tinted by its level for the disk and the brokers out of the ISR, neutral otherwise.
  // A stopped broker is hatched in red, a broker without a measure has a hatched track. Each tile leads to the page of the broker.
  import type { DashboardBlock, DashboardBlockData, DashboardObject } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit, VALUE_UNITS } from '../../lib/dashboardChart';
  import { compactNumber } from '../../lib/dashboardFit';
  import { blockMax, curveTop, layoutTopology, tileOrigin } from '../../lib/dashboardTopology';
  import { objectPath } from '../../lib/dashboardPage';
  import { measureWord, nearest } from '../../lib/dashboardRead';
  import { locale, timeOfDay, pct as percent } from '../../lib/format';
  import { fitMiddle } from '../../lib/fitText';
  import { t } from '../../lib/i18n';
  import { rackPaint } from '../../lib/groupDraw';
  import { hideTip, showTip } from '../../lib/tip';
  import { reading, span, type Options } from '../../lib/readout';
  import { onHide } from './onHide';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `tp${Math.random().toString(36).slice(2, 8)}`;
  let w = $state(0);
  let h = $state(0);
  let face = $state('sans-serif');
  let sans = $state('sans-serif');
  $effect(() => {
    const cs = getComputedStyle(document.documentElement);
    face = cs.getPropertyValue('--font').trim() || 'sans-serif';
    sans = cs.getPropertyValue('--font').trim() || 'sans-serif';
  });

  // The width of a text in a font, by the canvas (the same measure as fitMiddle).
  let ctx: CanvasRenderingContext2D | null | undefined;
  function width(text: string, font: string): number {
    ctx ??= typeof document === 'undefined' ? null : document.createElement('canvas').getContext('2d');
    if (!ctx) return text.length * 7;
    ctx.font = font;
    return ctx.measureText(text).width;
  }

  const disk = $derived(block.measure === 'broker_disk');
  const tinted = $derived(disk || block.measure === 'broker_out_of_isr');
  const unit = $derived(chartUnit(data.unit));
  const plain = $derived(!VALUE_UNITS.includes(unit));
  const brief = (v: number) => (plain ? compactNumber(v, locale()) : figure(v, unit));
  const cluster = $derived(block.clusters[0] ?? '');

  const racks = $derived(data.racks ?? []);
  const rackNames = $derived(racks.map((r) => r.name).filter(Boolean).sort());
  const strongest = $derived(blockMax(data.objects));
  // Amber says the measure shown: twice the median of the brokers drawn, or more.
  const shown = (o: DashboardObject) => (o.lost ? undefined : disk ? o.share : o.value);
  const median = $derived.by(() => {
    const v = data.objects.map(shown).filter((x): x is number => x !== undefined).sort((a, b) => a - b);
    return v.length ? (v[(v.length - 1) >> 1] + v[v.length >> 1]) / 2 : 0;
  });
  const double = (o: DashboardObject) => median > 0 && (shown(o) ?? 0) >= 2 * median;
  const warned = (o: DashboardObject) => !o.lost && o.level === 'warn';
  // What the amber rings of this block mean: the server's warning, twice the neighbours, or both.
  const ring = $derived(data.objects.some(warned) ? (data.objects.some(double) ? 'dashboard.topology.ring.both' : 'dashboard.topology.ring.warn') : data.objects.some(double) ? 'dashboard.topology.ring' : undefined);
  const LEGEND = 18;
  const byRack = $derived(racks.map((r) => data.objects.filter((o) => (o.group ?? '') === r.name)));
  const frames = $derived(layoutTopology(w, ring ? h - LEGEND : h, byRack.map((l) => l.length)));

  const pct = (share: number) => percent(share * 100);
  const rackName = (name: string) => name || t('dashboard.topology.noRack');
  function rackValue(v: number | null | undefined): string {
    if (v === null || v === undefined) return '';
    return disk ? `${pct(v)} ${t('dashboard.topology.average')}` : `${brief(v)} ${t(data.worst ? 'dashboard.topology.worst' : 'dashboard.topology.total')}`;
  }
  // The figure of a tile, short; empty for a stopped broker and for one without a measure.
  function shortValue(o: DashboardObject): string {
    if (o.lost) return '';
    if (disk) return o.share === undefined ? '' : pct(o.share);
    return o.value === undefined ? '' : brief(o.value);
  }
  // What a tile says when it has no figure: stopped, no measure (unknown for the disk).
  const absence = (o: DashboardObject) => (o.lost ? t('dashboard.topology.stopped') : disk ? t('dashboard.topology.unknown') : t('dashboard.topology.noMeasure'));
  const word = $derived(measureWord(t(`dashboard.measure.${block.measure}` as never)));
  const named = (value: string) => t('dashboard.read.value', { word, value });
  // What a tile says of its measure: the measure and its value (the part used and the size for the disk), or the absence as it is.
  function exact(o: DashboardObject): string {
    if (o.lost) return t('dashboard.topology.stopped');
    if (disk) return o.share === undefined ? absence(o) : named(`${pct(o.share)}${o.value === undefined ? '' : ` · ${figure(o.value, 'bytes')}`}`);
    return o.value === undefined ? absence(o) : named(figure(o.value, unit));
  }
  // The whole text of a tile.
  const CAUSES = ['uneven', 'disk_full', 'disk_saturation', 'replicas_out_of_isr', 'under_min_isr', 'partitions_offline'];
  // Why a broker is ringed: the cause of its level, when the server gives one this block can say.
  const why = (o: DashboardObject) =>
    o.lost || (o.level !== 'warn' && o.level !== 'bad') ? '' : ` · ${t(`dashboard.topology.cause.${CAUSES.includes(o.level_cause ?? '') ? o.level_cause : 'other'}` as never)}`;
  const say = (o: DashboardObject, rack: string) => `broker ${o.name} · rack ${rack} · ${exact(o)}${double(o) ? ` · ${t('dashboard.topology.double')}` : ''}${why(o)}`;
  // The point read under the pointer: the tile (rack, place) and the index of the point, one at a time.
  let read = $state<{ key: string; k: number } | undefined>();
  // A case with a curve says the point under the pointer in the white bubble; the others keep the sentence of the tile.
  type Room = { x: number; w: number } | undefined;
  const curved = (o: DashboardObject, room: Room) => !!room && !o.lost && (o.points?.length ?? 0) > 1;
  function move(e: Event, o: DashboardObject, rack: string, room: Room) {
    if (curved(o, room)) hideTip(e.currentTarget as Element);
    else showTip(e.currentTarget as Element, say(o, rack));
  }
  function readingOf(key: string, o: DashboardObject, rack: string, room: Room): Options {
    const n = curved(o, room) ? Math.round(room!.w) : 0;
    return {
      n,
      x0: room?.x,
      x1: room && room.x + room.w,
      read: (i) => {
        const pt = nearest(o.points ?? [], (i + 0.5) / n);
        read = pt ? { key, k: pt.i } : undefined;
        if (!pt) return null;
        // The disk says the part used at that instant too, when the capacity of the broker is known.
        const cap = disk ? curveTop(o, true, 0) : 0;
        const value = disk ? `${cap > 0 ? `${pct(pt.v / cap)} · ` : ''}${figure(pt.v, 'bytes')}` : figure(pt.v, unit);
        return { when: span(pt.t * 1000, 0), lines: [{ colour: 'var(--series-1)', name: `broker ${o.name} · rack ${rack}`, value }], more: why(o).slice(3) || undefined };
      },
    };
  }
  const unread = (key: string) => () => void (read?.key === key && (read = undefined));
  const leave = (e: Event) => hideTip(e.currentTarget as Element);
  // The room of the curve of a case (the same as its drawing), when there is a curve.
  const caseRoom = (curved: boolean, p: { x: number; y: number }, tw: number, th: number) => (curved ? { x: p.x + 8, w: tw - 8 - 14 - 16, y: p.y + 28, h: th - 28 - 26 } : undefined);
  // The sizes of the charter a centred figure may take, the greatest first.
  const SIZES = [24, 18, 15, 12];

  type Tone = 'ok' | 'warn' | 'bad' | 'muted' | 'series';
  const toneOf = (o: DashboardObject): Tone => (!tinted ? 'series' : o.level === 'ok' ? 'ok' : o.level === 'warn' ? 'warn' : o.level === 'bad' ? 'bad' : 'muted');
  const tones: Tone[] = ['ok', 'warn', 'bad', 'muted', 'series'];
  const colorOf = (tone: Tone) => (tone === 'series' ? 'var(--series-1)' : `var(--${tone})`);
  const edge = (o: DashboardObject) => (o.lost || o.level === 'bad' ? 'var(--bad)' : double(o) || warned(o) ? 'var(--warn)' : 'var(--border)');
  const edgeW = (o: DashboardObject) => (o.lost || o.level === 'bad' || double(o) || warned(o) ? 1.5 : 1);

  // The curve of a broker in a box: the area under a line; `at` gives the place of a point on it.
  function curve(o: DashboardObject, x: number, y: number, cw: number, ch: number) {
    const p = o.points ?? [];
    if (p.length < 2 || cw < 10 || ch < 8) return undefined;
    // From 0 to the top of the scale (the capacity of the broker for the disk, the strongest point of the block otherwise): never a zoom on the range of the curve.
    const top = curveTop(o, disk, strongest);
    const t0 = p[0].t;
    const span = p[p.length - 1].t - t0 || 1;
    const xs = (q: { t: number }) => x + ((q.t - t0) / span) * cw;
    const ys = (q: { v: number }) => y + ch - (top > 0 ? Math.min(Math.max(q.v / top, 0), 1) : 0) * ch;
    const pts = p.map((q) => `${xs(q).toFixed(1)},${ys(q).toFixed(1)}`);
    const line = `M${pts.join('L')}`;
    return { line, area: `${line}L${(x + cw).toFixed(1)},${y + ch}L${x},${y + ch}Z`, at: (q: { t: number; v: number }): [number, number] => [xs(q), ys(q)] };
  }
</script>

{#snippet fill(x: number, y: number, fw: number, fh: number, share: number, tone: Tone, cid: string, r: number)}
  <!-- A tank filled from the bottom to the share, in a gradient, with a light edge at the top of the level. -->
  {@const lh = Math.max(0, Math.min(1, share)) * fh}
  <clipPath id={cid}><rect {x} {y} width={fw} height={fh} rx={r} /></clipPath>
  {#if lh > 0}
    <g clip-path="url(#{cid})">
      <rect {x} y={y + fh - lh} width={fw} height={lh} fill="url(#{uid}-f-{tone})" />
      <line x1={x} x2={x + fw} y1={y + fh - lh + 0.75} y2={y + fh - lh + 0.75} stroke="white" stroke-opacity="0.7" stroke-width="1.5" />
    </g>
  {/if}
{/snippet}

<div class="fill" bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-topology" data-block-form={block.form}>
  {#if data.objects.length === 0 || !racks.length}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.topology.empty')}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.form.topology')}>
      <defs>
        <linearGradient id="{uid}-case" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: var(--surface)" />
          <stop offset="1" style="stop-color: color-mix(in srgb, var(--muted) 9%, var(--surface))" />
        </linearGradient>
        <linearGradient id="{uid}-track" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: color-mix(in srgb, var(--muted) 8%, var(--surface))" />
          <stop offset="1" style="stop-color: color-mix(in srgb, var(--muted) 20%, var(--surface))" />
        </linearGradient>
        {#each tones as tone}
          <linearGradient id="{uid}-f-{tone}" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" style="stop-color: color-mix(in srgb, {colorOf(tone)} 55%, white)" />
            <stop offset="1" style="stop-color: {colorOf(tone)}" />
          </linearGradient>
          <linearGradient id="{uid}-a-{tone}" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" style="stop-color: {colorOf(tone)}; stop-opacity: 0.45" />
            <stop offset="1" style="stop-color: {colorOf(tone)}; stop-opacity: 0.03" />
          </linearGradient>
        {/each}
        <pattern id="{uid}-hatch-bad" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <line x1="0" y1="0" x2="0" y2="6" style="stroke: var(--bad)" stroke-width="2" stroke-opacity="0.55" />
        </pattern>
        <pattern id="{uid}-hatch-mute" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <line x1="0" y1="0" x2="0" y2="6" style="stroke: var(--muted)" stroke-width="2" stroke-opacity="0.4" />
        </pattern>
      </defs>

      {#each racks as r, k (k)}
        {@const f = frames[k]}
        {#if f}
          {@const name = rackName(r.name)}
          {@const rv = f.w >= 150 ? rackValue(r.value) : ''}
          {@const valW = rv ? width(rv, `12px ${sans}`) : 0}
          {@const nameAvail = f.w - 2 * f.margin - (rv ? valW + 8 : 0)}
          {@const foot = f.footer ? [r.machines.join(', '), t(r.brokers === 1 ? 'dashboard.topology.brokers.one' : 'dashboard.topology.brokers', { n: r.brokers })].filter(Boolean).join(' · ') : ''}
          <g data-testid="topology-rack" data-rack={r.name}>
            <rect x={f.x + 0.5} y="0.5" width={Math.max(0, f.w - 1)} height={Math.max(0, f.h - 1)} rx="8" style="fill: color-mix(in srgb, {rackPaint(r.name, rackNames)} 7%, var(--surface)); stroke: color-mix(in srgb, {rackPaint(r.name, rackNames)} 35%, var(--surface))" />
            {#if nameAvail > 0}<text class="rname" x={f.x + f.margin} y="18" style="fill: color-mix(in srgb, {rackPaint(r.name, rackNames)} 75%, var(--text))">{fitMiddle(name, nameAvail, `600 13px ${face}`)}</text>{/if}
            {#if rv}<text class="rval" x={f.x + f.w - f.margin} y="18" text-anchor="end">{rv}</text>{/if}
            {#if foot && f.w - 2 * f.margin > 0}<text class="rfoot" x={f.x + f.margin} y={f.h - 6}>{fitMiddle(foot, f.w - 2 * f.margin, `12px ${sans}`)}</text>{/if}

            {#each byRack[k] as o, i (o.name)}
              {@const p = tileOrigin(f, i)}
              {@const tw = f.tiles.tileW}
              {@const th = f.tiles.tileH}
              {@const d = f.tiles.detail}
              {@const tone = toneOf(o)}
              {@const cid = `${uid}-c${k}-${i}`}
              {@const val = shortValue(o)}
              {@const sub = val || absence(o)}
              {@const key = `${k}-${i}`}
              {@const rk = rackName(r.name)}
              {#if tw > 0 && th > 0}
              <a href={objectPath(cluster, 'broker', o.name)} data-testid="topology-broker" data-detail={d} data-broker={o.name} aria-label={say(o, rk)} onpointerenter={(e) => move(e, o, rk, caseRoom(d === 'case' && f.tiles.curve, p, tw, th))} onpointerleave={leave} onfocus={(e) => showTip(e.currentTarget, say(o, rk))} onblur={leave} use:reading={readingOf(key, o, rk, caseRoom(d === 'case' && f.tiles.curve, p, tw, th))} use:onHide={unread(key)}>
                {#if d === 'case'}
                  {@const tx = p.x + tw - 8 - 14}
                  {@const ty = p.y + 8}
                  {@const tH = Math.max(0, th - 16)}
                  {@const cv = f.tiles.curve ? curve(o, p.x + 8, p.y + 28, tx - p.x - 16, th - 28 - 26) : undefined}
                  <rect class="box" x={p.x + 0.5} y={p.y + 0.5} width={Math.max(0, tw - 1)} height={Math.max(0, th - 1)} rx="6" fill="url(#{uid}-case)" style="stroke: {edge(o)}" stroke-width={edgeW(o)} stroke-dasharray={o.lost ? '4 3' : undefined} />
                  <rect x={tx} y={ty} width="14" height={tH} rx="3" fill="url(#{uid}-track)" style="stroke: var(--border)" />
                  {#if o.lost}
                    <rect x={p.x + 1} y={p.y + 1} width={Math.max(0, tw - 2)} height={Math.max(0, th - 2)} rx="5" fill="url(#{uid}-hatch-bad)" />
                  {:else if o.share === undefined}
                    <rect x={tx} y={ty} width="14" height={tH} rx="3" fill="url(#{uid}-hatch-mute)" />
                  {:else}
                    {@render fill(tx, ty, 14, tH, o.share, tone, cid, 3)}
                  {/if}
                  {#if tx - p.x - 14 > 0}<text class="id" x={p.x + 8} y={p.y + 20}>{fitMiddle(o.name, tx - p.x - 14, `600 15px ${face}`)}</text>{/if}
                  {#if cv}
                    {@const rp = read?.key === key ? o.points?.[read.k] : undefined}
                    {@const rxy = rp ? cv.at(rp) : undefined}
                    <path d={cv.area} fill="url(#{uid}-a-{tone})" />
                    <path d={cv.line} fill="none" style="stroke: {colorOf(tone)}" stroke-width="1.5" stroke-linejoin="round" />
                    {#if rxy}
                      <line class="rl" x1={rxy[0]} x2={rxy[0]} y1={p.y + 28} y2={p.y + th - 26} />
                      <circle class="rd" cx={rxy[0]} cy={rxy[1]} r="2.5" style="fill: {colorOf(tone)}" />
                    {/if}
                  {/if}
                  {#if tx - p.x - 12 > 0}<text class="fig" class:abs={!val} x={p.x + 8} y={p.y + th - 9}>{fitMiddle(sub, tx - p.x - 9, `12px ${sans}`)}</text>{/if}
                {:else}
                  {@const r2 = d === 'tank' ? 5 : 3}
                  <rect class="box" x={p.x + 0.5} y={p.y + 0.5} width={Math.max(0, tw - 1)} height={Math.max(0, th - 1)} rx={r2} fill="url(#{uid}-track)" style="stroke: {edge(o)}" stroke-width={edgeW(o)} stroke-dasharray={o.lost ? '4 3' : undefined} />
                  {#if o.lost}
                    <rect x={p.x + 1} y={p.y + 1} width={Math.max(0, tw - 2)} height={Math.max(0, th - 2)} rx={r2} fill="url(#{uid}-hatch-bad)" />
                  {:else if o.share === undefined}
                    <rect x={p.x + 1} y={p.y + 1} width={Math.max(0, tw - 2)} height={Math.max(0, th - 2)} rx={r2} fill="url(#{uid}-hatch-mute)" />
                  {:else}
                    {@render fill(p.x + 1, p.y + 1, Math.max(0, tw - 2), Math.max(0, th - 2), o.share, tone, cid, r2)}
                  {/if}
                  {#if d === 'tank'}
                    {@const idW = width(o.name, `600 12px ${face}`)}
                    {@const cand = val || absence(o)}
                    {@const zh = th - 24}
                    {@const size = zh >= 12 ? (SIZES.find((z) => z <= zh && width(cand, `600 ${z}px ${sans}`) <= tw - 12) ?? 12) : 0}
                    {@const label = size ? '' : idW + 6 + width(cand, `600 12px ${sans}`) <= tw - 12 ? cand : ''}
                    {@const idAvail = tw - 12 - (label ? width(label, `600 12px ${sans}`) + 6 : 0)}
                    {#if idAvail > 0}<text class="halo id" x={p.x + 6} y={p.y + 15}>{fitMiddle(o.name, idAvail, `600 12px ${face}`)}</text>{/if}
                    {#if size}<text class="halo fig mid v{size}" class:abs={!val} data-testid="topology-tank-value" x={p.x + tw / 2} y={p.y + 20 + zh / 2} text-anchor="middle" dominant-baseline="central">{fitMiddle(cand, tw - 12, `600 ${size}px ${sans}`)}</text>{/if}
                    {#if label}<text class="halo fig" class:abs={!val} x={p.x + tw - 6} y={p.y + 15} text-anchor="end">{label}</text>{/if}
                  {:else if tw >= 14}
                    <text class="halo id" x={p.x + tw / 2} y={p.y + th / 2 + 3.5} text-anchor="middle">{fitMiddle(o.name, tw - 4, `600 12px ${face}`)}</text>
                  {/if}
                {/if}
              </a>
              {/if}
            {/each}
          </g>
        {/if}
      {/each}
      {#if ring}<text class="rfoot" data-testid="topology-legend" x="0" y={h - 4}>{t(ring)}</text>{/if}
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
  }
  .rname {
    font-size: var(--t2);
    font-weight: 600;
  }
  .rval,
  .rfoot {
    font-size: var(--t1);
    fill: var(--muted);
  }
  .rfoot {
    font-size: var(--t1);
  }
  .id {
    font-size: var(--t3);
    font-weight: 600;
  }
  .fig {
    font-size: var(--t1);
  }
  .abs {
    fill: var(--muted);
  }
  .halo {
    stroke: var(--surface);
    stroke-width: 3px;
    stroke-linejoin: round;
    paint-order: stroke;
  }
  .halo.id {
    font-size: var(--t1);
  }
  .halo.fig {
    font-size: var(--t1);
    font-weight: 600;
  }
  .halo.fig.mid {
    opacity: 0.75;
  }
  .halo.fig.v24 {
    font-size: var(--t5);
  }
  .halo.fig.v18 {
    font-size: var(--t4);
  }
  .halo.fig.v15 {
    font-size: var(--t3);
  }
  .halo.fig.v12 {
    font-size: var(--t1);
  }
  .rl {
    stroke: var(--muted);
    stroke-opacity: 0.5;
    pointer-events: none;
  }
  .rd {
    stroke: var(--surface);
    stroke-width: 1;
    pointer-events: none;
  }
  a {
    cursor: pointer;
  }
  a:focus-visible {
    outline: none;
  }
  a:focus-visible .box {
    stroke: var(--accent);
    stroke-width: 2.5;
  }
</style>
