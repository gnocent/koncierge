<script lang="ts">
  // One receiving broker of a crowd, opened: the machines that give to it, and what it has got, gets and waits for. A figure that is not
  // read is a dash. Presentation only.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawFlow from '../../components/group/draw/DrawFlow.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../components/group/draw/Zone.svelte';
  import type { MoveJob } from '../../lib/api/actions';
  import { fitMiddle } from '../../lib/fitText';
  import { bytes, num, timeOfDay } from '../../lib/format';
  import { rackTint, TINTS } from '../../lib/groupDraw';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import type { Lu } from './address';
  import { busyOf, NEW_COPY, squarePer, type Model, type Part, type Receiver } from './model';
  import Search from './Search.svelte';
  import { sourcesInto } from './zoomModel';

  let {
    job,
    model,
    receiver,
    silent,
    onfind,
    onclose,
  }: { job: MoveJob; model: Model; receiver: Receiver; silent?: number; onfind: (lu: Lu) => void; onclose: () => void } = $props();

  const TOP = 34;
  const CARD = 52;
  const ROW = 24;
  const CELL = 12;

  const r = $derived(receiver);
  const known = $derived(model.total !== null);
  const tint = $derived(rackTint(r.rack, model.racks));
  const sources = $derived(sourcesInto(model, r.broker));
  const stopped = $derived(job.state === 'paused' || job.state === 'cancelling' || job.state === 'done' || job.state === 'cancelled' || silent !== undefined);
  const size = (v: number | null) => (v === null ? '—' : bytes(v));
  const weigh = (l: Part[]) => (known ? l.reduce((n, p) => n + p.bytes, 0) : null);
  const giverOf = $derived(new Map(model.givers.map((g) => [g.broker, g.broker])));
  const share = $derived(known && !r.blind && r.total_bytes ? r.copied_bytes / r.total_bytes : null);
  const pace = $derived(
    !job.rate
      ? t('movesp.draw.noThrottle')
      : r.pace === 'slow'
        ? t('movesp.zoom.far', { rate: `${bytes(job.rate)}/s` })
        : r.pace === 'capped'
          ? t('movesp.draw.capped')
          : t('movesp.draw.throttle'),
  );
  /** The boxes of the broker, in the order of its copy; the failed only when there are some. */
  const waiting = $derived(
    (['done', 'failed', 'pending'] as const).map((state) => ({ state, n: r[state], parts: r.queue[state] })).filter((b) => b.n > 0),
  );
  const moving = $derived(r.queue.moving);

  const rowsMin = $derived(Math.min(moving.length, 10));
  const least = $derived(Math.max(420, TOP + 40 + sources.length * (CARD + 8), TOP + 40 + 28 + rowsMin * ROW + 40 + waiting.length * 66));

  function layout(W: number, H: number) {
    const left = Math.round(Math.max(190, W * 0.19));
    const jl = Math.round(W * 0.27);
    const jr = Math.round(W * 0.475);
    const rl = Math.round(W * 0.515);
    const room = H - TOP - 26;
    const boxH = 58;
    const moved = r.moving ? Math.max(62, room - 30 - waiting.length * (boxH + 8) - 6) : 0;
    const rows = Math.max(0, Math.floor((moved - 34) / ROW));
    const shown = moving.length > rows ? moving.slice(0, Math.max(0, rows - 1)) : moving;
    let y = TOP + 30;
    const boxes: { state: 'done' | 'moving' | 'failed' | 'pending'; y: number; h: number; n: number; parts: Part[] }[] = [];
    for (const state of ['done', 'moving', 'failed', 'pending'] as const) {
      const w = waiting.find((b) => b.state === state);
      const h = state === 'moving' ? moved : w ? boxH : 0;
      if (!h) continue;
      boxes.push({ state, y, h, n: r[state], parts: r.queue[state] });
      y += h + 8;
    }
    const cells = Math.max(1, Math.floor((W - rl - 40) / CELL)) * 2;
    const per = squarePer(waiting.map((b) => b.parts), cells);
    const racks = [...new Set(sources.map((s) => s.rack))];
    const step = Math.min(CARD + 24, (room - racks.length * 34) / Math.max(1, sources.length));
    let top = TOP;
    const zones: { rack: string; y: number; h: number }[] = [];
    const cards: { s: (typeof sources)[number]; y: number; h: number }[] = [];
    for (const rack of racks) {
      const mine = sources.filter((s) => s.rack === rack);
      zones.push({ rack, y: top, h: 30 + mine.length * step });
      mine.forEach((s, i) => cards.push({ s, y: top + 30 + i * step, h: Math.min(CARD, step - 6) }));
      top += 34 + mine.length * step;
    }
    return { left, jl, jr, rl, boxes, shown, per, cells, cards, zones };
  }

  function ribbons(at: ReturnType<typeof layout>, H: number) {
    const weight = (s: (typeof sources)[number]) => (known ? s.total : s.partitions);
    const all = sources.reduce((n, s) => n + weight(s), 0);
    const room = (H - TOP) * 0.5;
    const gap = sources.length > 1 ? (room * 0.3) / (sources.length - 1) : 0;
    const thick = all ? (room * 0.7) / all : 0;
    let y = TOP + 130;
    const target = at.boxes.find((b) => b.state === 'moving') ?? at.boxes.at(-1)!;
    let end = target.y + 12;
    const inner = Math.max(1, target.h - 24);
    return at.cards.map(({ s, y: cy, h }) => {
      const w = Math.max(1, weight(s) * thick);
      const tall = all ? (weight(s) / all) * inner : 0;
      const [c, to] = [y + w / 2, end + tall / 2];
      y += w + gap;
      end += tall;
      const part = known && s.left !== null && s.total ? Math.min(1, Math.max(0, 1 - s.left / s.total)) : 0;
      const thread = (off: number, width: number) => [
        { x: at.left + 10, y: cy + h / 2 + off * 0.5, w: Math.min(width, h) },
        { x: at.jl + 8, y: c + off, w: width },
        { x: at.jr - 8, y: c + off, w: width },
        { x: at.rl + 6, y: to + off, w: width },
      ];
      return { key: s.host, part, rest: thread((w * part) / 2, w * (1 - part)), done: thread(-(w * (1 - part)) / 2, w * part) };
    });
  }

  function squares(n: number, per: number, cells: number, x: number, y: number) {
    const cols = cells / 2;
    let d = '';
    for (let i = 0; i < Math.min(cells, Math.ceil(n / per)); i++) d += `M${x + (i % cols) * CELL} ${y + Math.floor(i / cols) * CELL}h10v10h-10z`;
    return d;
  }
</script>

<div class="zoom" style:--roomy="{least}px" data-testid="move-zoom" data-broker={r.broker}>
  <DrawDefs />
  <DrawBox label={t('movesp.zoom.to', { id: r.broker })} minH={least}>
    {#snippet children(W: number, H: number)}
      {@const at = layout(W, H)}
      {@const bw = at.jr - at.jl - 20}
      {@const rw = W - at.rl - 2}
      {@const mid = (at.jl + at.jr) / 2}
      <text class="m" x="10" y="14">{tn('movesp.crowd.give', sources.length)}</text>
      <foreignObject x={at.jl} y="0" width={at.jr - at.jl} height="30"><Search {model} opened={r.broker} {onfind} {onclose} /></foreignObject>
      <text class="m" x={at.rl + 4} y="14">{t('movesp.zoom.receives')}</text>
      <rect class="job" x={at.jl} y={TOP} width={at.jr - at.jl} height={H - TOP - 22} rx="10" />
      {#each ribbons(at, H - 40) as f (f.key)}
        {#if f.part < 1}<DrawFlow points={f.rest} {tint} />{/if}
        {#if f.part > 0}<DrawFlow points={f.done} {tint} strong />{/if}
      {/each}

      <DrawPicto name="reassign" x={at.jl + 12} y={TOP + 12} size={24} />
      <text class="b" x={at.jl + 42} y={TOP + 22} font-size="13">{fitMiddle(t('movesp.zoom.to', { id: r.broker }), bw - 30, '600 13px sans-serif')}</text>
      <text class="m" x={at.jl + 42} y={TOP + 39} font-size="12">{busyOf(r) && !stopped && r.end_ms ? t('movesp.zoom.end', { time: timeOfDay(r.end_ms) }) : `${t('movesp.broker.end')} —`}</text>
      <rect class={['held', r.pace === 'slow' && !stopped && 'warn']} x={at.jl + 10} y={TOP + 50} width={bw} height="48" rx="9" />
      <DrawPicto name="gauge" x={at.jl + 18} y={TOP + 62} size={24} />
      <text class="b" x={at.jl + 50} y={TOP + 70} font-size="15">{stopped || r.rate === undefined ? '—' : `${bytes(r.rate)}/s`}</text>
      <text class={r.pace === 'slow' && !stopped ? 'warn' : 'm'} x={at.jl + 46} y={TOP + 88} font-size="12">{fitMiddle(pace, bw - 40, '400 12px sans-serif')}<title>{pace}</title></text>
      <text class="b halo" x={mid} y={H - 62} text-anchor="middle" font-size="24">{share === null ? '—' : `${Math.round(100 * share)} %`}</text>
      <text class="halo" x={mid} y={H - 42} text-anchor="middle" font-size="12">{share === null ? t('movesp.draw.noCopy') : t('movesp.draw.copiedOf', { copied: bytes(r.copied_bytes), total: bytes(r.total_bytes) })}</text>

      {#each at.zones as z (z.rack)}<Zone x={2} y={z.y} w={at.left + 12} h={z.h} tint={rackTint(z.rack, model.racks)} icon="rack" title={z.rack} />{/each}
      {#each at.cards as { s, y, h } (s.host)}
        <g use:tip={`${s.host}${s.rack ? ` · ${s.rack}` : ''}`} data-testid="move-zoom-source-{s.host}">
          <rect class="node" x="10" {y} width={at.left} height={h} rx="8" />
          <DrawPicto name="machine" x={18} y={y + h / 2 - 12} size={24} />
          <text class="b" x="48" y={y + h / 2 - 3} font-size="13">{fitMiddle(s.host || '—', at.left - 112, '600 13px sans-serif')}</text>
          <text class="m" x="48" y={y + h / 2 + 14} font-size="12">{tn('movesp.zoom.partitions', s.partitions, { n: `${s.atLeast ? '≥ ' : ''}${num(s.partitions)}` })}</text>
          <text class="b" x={at.left + 2} y={y + h / 2 - 3} text-anchor="end" font-size="12">{size(known ? s.left : null)}</text>
          <text class="m" x={at.left + 2} y={y + h / 2 + 14} text-anchor="end" font-size="12">{t('movesp.draw.left')}</text>
        </g>
      {/each}

      <Zone x={at.rl} y={TOP} w={rw} h={H - TOP - 22} {tint} icon="broker" title={t('movesp.draw.broker', { id: r.broker })} right={stopped || r.rate === undefined ? r.host : `${r.host}, ${bytes(r.rate)}/s`} edge="right" />
      {#each at.boxes as b (b.state)}
        {@const x = at.rl + 10}
        {@const w = rw - 22}
        <rect class={['node', b.state === 'moving' && 'on']} style:--tint={TINTS[tint]} {x} y={b.y} width={w} height={b.h} rx="8" data-testid="move-zoom-{b.state}" />
        <text class={['b', b.state === 'failed' && 'bad']} x={x + 12} y={b.y + 18} font-size="13">{tn(`movesp.zoom.${b.state}`, b.n, { n: num(b.n) })}</text>
        {#if b.state === 'moving'}
          <text class="m" x={x + w - 12} y={b.y + 18} text-anchor="end" font-size="12">{t('movesp.zoom.copied')}</text>
          {@const bar = Math.round(w * 0.24)}
          {@const bx = x + w - 62 - bar}
          {#each at.shown as p, i (`${p.topic}/${p.partition}`)}
            {@const y = b.y + 40 + i * ROW}
            {@const done = p.copied === null || !p.bytes ? null : p.copied / p.bytes}
            {@const name = `${p.topic} p${p.partition}`}
            <text x={x + 12} {y} font-size="12">{fitMiddle(name, bx - x - 100, '400 12px sans-serif')}<title>{name}</title></text>
            <text class="m" x={bx - 10} {y} text-anchor="end" font-size="12">{p.from === NEW_COPY || !giverOf.has(p.from) ? '—' : t('movesp.draw.broker', { id: p.from })}</text>
            <rect class="track" x={bx} y={y - 9} width={bar} height="9" rx="3" style:stroke={TINTS[tint]} />
            {#if done !== null}<rect x={bx} y={y - 9} width={bar * done} height="9" rx="3" fill={TINTS[tint]} />{/if}
            <text class="b" x={x + w - 12} {y} text-anchor="end" font-size="12">{done === null ? '—' : `${Math.round(100 * done)} %`}</text>
          {/each}
          {#if r.moving > at.shown.length}
            <text class="m" x={x + 12} y={b.y + 40 + at.shown.length * ROW} font-size="12">{tn('movesp.zoom.more', r.moving - at.shown.length, { n: num(r.moving - at.shown.length) })}</text>
          {/if}
        {:else}
          <text class="m" x={x + w - 12} y={b.y + 18} text-anchor="end" font-size="12">{b.parts.length < b.n ? '—' : size(weigh(b.parts))}</text>
          <path d={squares(b.n, at.per, at.cells, x + 12, b.y + 28)} style:fill={b.state === 'failed' ? TINTS.bad : `color-mix(in srgb, ${TINTS[tint]} ${b.state === 'done' ? 62 : 20}%, var(--surface))`} />
        {/if}
      {/each}
      {#each ['done', 'pending'] as const as state, i (state)}
        <rect x={10 + i * 90} y={H - 14} width="10" height="10" rx="2" fill={`color-mix(in srgb, ${TINTS[tint]} ${state === 'done' ? 62 : 20}%, var(--surface))`} />
        <text class="m" x={26 + i * 90} y={H - 4} font-size="12">{t(`movesp.zoom.key.${state}`)}</text>
      {/each}
      <text class="m" x="200" y={H - 4} font-size="12">{t('movesp.zoom.legend')}{at.per > 1 ? ` · ${tn('movesp.crowd.square', at.per)}` : ''}</text>
    {/snippet}
  </DrawBox>
</div>

<style>
  .zoom {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }
  @media (max-width: 1100px), (max-height: 699px) {
    .zoom {
      --draw-min: var(--roomy);
    }
  }
  rect.job,
  rect.node {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  rect.job {
    fill: color-mix(in srgb, var(--accent) 5%, var(--surface));
  }
  rect.node.on {
    stroke: var(--tint);
    stroke-width: 2;
  }
  rect.held {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  rect.held.warn {
    stroke: var(--warn);
    stroke-width: 2;
  }
  rect.track {
    fill: var(--surface);
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
    stroke-linejoin: round;
  }
</style>
