<script lang="ts">
  // The replay shown, in one drawing: what is read on the left, partition after partition, the replay in the middle with what it has done,
  // what is written on the right. Past 14 partitions the server gives three rows, and the one being read may come without its number.
  import DrawBox from '../group/draw/DrawBox.svelte';
  import DrawChip from '../group/draw/DrawChip.svelte';
  import DrawFlow from '../group/draw/DrawFlow.svelte';
  import DrawObject from '../group/draw/DrawObject.svelte';
  import DrawPick from '../group/draw/DrawPick.svelte';
  import DrawPicto from '../group/draw/DrawPicto.svelte';
  import Zone from '../group/draw/Zone.svelte';
  import type { ReplayDetail, ReplayJob } from '../../lib/api/actions';
  import { replayTarget } from '../../lib/actions';
  import { count, DASH, kilo, when } from '../../lib/groupSay';
  import { tint } from '../../lib/groupDraw';
  import { t, tn, type Key } from '../../lib/i18n';
  import { keptOf, share, stopOf } from '../../pages/replays/top';
  import { bar, rows, thickness, type Row } from '../../pages/replays/flow';

  let {
    job,
    detail,
    now,
    picked = null,
    onpick,
  }: {
    job: ReplayJob;
    /** The items are those of the first page, or none: from another one, the partition being read cannot be told. */
    detail: Pick<ReplayDetail, 'items' | 'progress' | 'target_partitions'>;
    /** When it was read (ms). */
    now: number;
    /** The topic whose detail is in the column. */
    picked?: 'source' | 'target' | null;
    onpick: (side: 'source' | 'target') => void;
  } = $props();

  const lines = $derived(rows(detail));
  const stop = $derived(stopOf(job));
  const bad = $derived(stop?.why === 'error' || stop?.why === 'disk');
  // Written where it was read, partition by partition: the right side mirrors the left one.
  const mirrored = $derived(!job.target_cluster && job.spec.keep_partitions);
  const targets = $derived(mirrored ? undefined : detail.target_partitions);
  const at = (ms: number) => when(ms / 1000, now / 1000);

  const nameOf = (r: Row) => {
    if (r.kind === 'partition' || (r.kind === 'current' && r.partition !== undefined)) return `p${r.partition}`;
    return tn(`rps.draw.${r.kind as 'before' | 'current' | 'after'}`, r.partitions);
  };
  const written = (r: Row) => {
    if (r.lost) return `✗ −${kilo(r.lost)}`;
    if (r.state === 'done') return `✓ ${kilo(r.done)}`;
    if (r.state === 'wait') return t('rps.draw.wait');
    return bad ? t('rps.draw.refused') : kilo(r.done);
  };
  const cards = $derived.by(() => {
    const list: { a: string; b: string; icon: 'gauge' | 'stopwatch' | 'filter' | 'lock' | 'hourglass'; level?: 'bad' | 'warn'; tip?: string }[] = [];
    const kept = keptOf(job, now);
    const keptTip = kept && t(`rps.kept.${kept}` as Key, { time: (job.kept_until ?? 0) > 0 ? at(job.kept_until!) : '' });
    if (stop) list.push({ a: t('rps.draw.paused'), b: t('rps.draw.since', { time: at(job.updated) }), icon: 'hourglass', level: bad ? 'bad' : stop.why === 'limit' || kept === 'over' ? 'warn' : undefined, tip: keptTip ?? undefined });
    else if (job.state === 'running') {
      const rate = job.rate_now === undefined ? DASH : t('rps.fig.perSecond', { v: kilo(job.rate_now) });
      const b = job.spec.rate ? t('rps.draw.capped', { v: kilo(job.spec.rate) }) : t('rps.fig.noCap');
      list.push({ a: rate, b, icon: 'gauge', tip: job.rate_now === undefined ? t('rps.unknown.rate') : undefined });
    }
    if (job.filtered) list.push({ a: t('rps.draw.filtered'), b: [job.spec.key, job.spec.value].filter(Boolean).join(' · ') || t('rps.draw.hidden'), icon: 'filter' });
    if (stop?.why === 'error') list.push({ a: t('rps.draw.failed'), b: t('rps.draw.failed.why'), icon: 'lock', level: 'bad' });
    if (stop?.why === 'disk') list.push({ a: t('rps.draw.disk'), b: t('rps.draw.disk.why'), icon: 'lock', level: 'bad' });
    if (stop?.why === 'limit') list.push({ a: kilo(Number(stop.said)), b: t('rps.draw.limit.why'), icon: 'hourglass', level: 'warn', tip: tn('rps.draw.limit', Number(stop.said)) });
    if (job.state === 'running') {
      const unknown = job.ends_at === undefined;
      list.push({ a: unknown ? DASH : at(job.ends_at!), b: t('rps.draw.end'), icon: 'stopwatch', tip: unknown ? t('rps.unknown.end') : undefined });
    }
    return list;
  });

  const link = (x1: number, y1: number, x2: number, y2: number) => `M${x1} ${y1}C${(x1 + x2) / 2} ${y1} ${(x1 + x2) / 2} ${y2} ${x2} ${y2}`;
  const colour = { read: 'var(--series-2)', produced: 'var(--series-1)' };
</script>

<DrawBox label={t('rps.draw.label', { source: job.source, target: replayTarget(job.target, job.target_cluster) })} minW={860} minH={360}>
  {#snippet children(w, h)}
    {@const lw = Math.min(400, Math.max(280, w * 0.3))}
    {@const bw = Math.min(250, Math.max(180, w * 0.17))}
    {@const lx = 14}
    {@const rx = w - 14 - lw}
    {@const bx = (w - bw) / 2}
    {@const y0 = 38}
    {@const zh = h - y0 - 8}
    {@const head = 62}
    {@const n = lines.length}
    {@const rh = Math.min(n < 5 ? 150 : 60, (zh - head - 8) / Math.max(1, n))}
    {@const cw = lines.some((r) => r.kind !== 'partition' && r.partition === undefined) ? 92 : 40}
    {@const th = thickness(n, rh)}
    {@const mid = y0 + zh / 2}
    {@const bh = Math.min(n < 5 ? 30 : 16, rh - 8)}
    {@const bx0 = lx + 24 + cw}
    {@const bl = lw - cw - 24 - 84}
    {@const tall = Math.min(zh, 128 + cards.length * 56)}
    {@const by0 = mid - tall / 2}
    {@const total = job.left_messages === undefined ? job.messages : job.done_messages + job.left_messages}
    <text class="m" x={lx} y="24">{t('rps.draw.read')}</text>
    <text class="m" x={bx} y="24">{t('rps.draw.replay')}</text>
    <text class="m" x={w - 14} y="24" text-anchor="end">{t('rps.draw.written')}</text>
    <Zone x={lx} y={y0} w={lw} h={zh} tint="read" />
    <Zone x={rx} y={y0} w={lw} h={zh} tint="produced" edge="right" level={bad ? 'bad' : undefined} />
    <DrawPick label={t('rps.side.source')} pressed={picked === 'source'} onpick={() => onpick('source')} data-testid="replay-draw-source">
      <DrawObject x={lx + 6} y={y0 + 8} w={lw - 16} h={46} icon="messages" title={job.source} sub={tn('rps.draw.partitions', job.partitions)} on={picked === 'source'} />
    </DrawPick>
    <DrawPick label={t('rps.side.target')} pressed={picked === 'target'} onpick={() => onpick('target')} data-testid="replay-draw-target">
      <DrawObject
        x={rx + 10}
        y={y0 + 8}
        w={lw - 16}
        h={46}
        icon={job.target_cluster ? 'cluster' : 'messages'}
        title={job.target}
        sub={job.target_cluster ? t('rps.draw.on', { cluster: job.target_cluster }) : t(job.spec.keep_partitions ? 'rps.draw.same' : 'rps.draw.byKey')}
        on={picked === 'target'}
      />
    </DrawPick>

    {#each lines as r, k (r.partition ?? r.kind)}
      {@const y = y0 + head + (k + 0.5) * rh}
      {@const yb = mid + (((k + 0.5) / n) - 0.5) * Math.min(120, tall - 16)}
      {@const b = bar(r, lines)}
      {@const wait = r.state === 'wait'}
      {@const lost = r.lost ? Math.max(8, b.lost * bl) : 0}
      <g data-testid="replay-draw-row" data-partition={r.partition} data-state={r.state}>
        {#if r.state === 'now'}<rect class="on" class:warn={!!stop} class:bad x={lx + 8} y={y - rh / 2 + 1} width={lw - 14} height={rh - 2} rx="8" />{/if}
        <DrawChip x={lx + 14} {y} w={cw} h={Math.min(20, rh - 4)} tint="read" text={nameOf(r)} ghost={wait} />
        <rect class="track" class:wait x={bx0} y={y - bh / 2} width={b.width * bl} height={bh} rx="4" />
        {#if r.lost}<rect x={bx0} y={y - bh / 2} width={lost} height={bh} rx="3" fill="url(#gd-stripe-bad)" stroke="var(--bad)" />{/if}
        {#if r.done}<rect x={bx0 + lost} y={y - bh / 2} width={Math.max(3, b.done * bl)} height={bh} rx="4" fill={tint('read', 'chip')} stroke={colour.read} />{/if}
        <text class={r.state === 'now' ? 'b' : 'm'} x={lx + lw - 12} y={y + 4.5} text-anchor="end">{r.state === 'now' && r.messages ? `${Math.floor((100 * r.done) / r.messages)} %` : kilo(r.messages)}</text>

        {#if wait}
          <path class="soon" d={link(lx + lw, y, bx, yb)} stroke={colour.read} />
        {:else}
          <DrawFlow points={[{ x: lx + lw, y, w: th }, { x: bx, y: yb, w: th }]} tint="read" strong={r.state === 'now'} />
        {/if}

        {#if mirrored}
          {#if wait}
            <path class="soon" d={link(bx + bw, yb, rx, y)} stroke={colour.produced} />
          {:else if bad && r.state === 'now'}
            <path class="cut" d={link(bx + bw, yb, rx - 6, y)} />
          {:else}
            <DrawFlow points={[{ x: bx + bw, y: yb, w: th }, { x: rx, y, w: th }]} tint="produced" strong={r.state === 'now'} />
          {/if}
          <DrawChip x={rx + 14} {y} w={cw} h={Math.min(20, rh - 4)} tint="produced" text={nameOf(r)} ghost={wait} />
          {#if r.done}<rect x={rx + 24 + cw} y={y - bh / 2} width={Math.max(3, (b.done * bl * (lw - cw - 130)) / Math.max(1, bl))} height={bh} rx="4" fill={tint('produced', 'chip')} stroke={colour.produced} />{/if}
          <text class={r.lost || (bad && r.state === 'now') ? 'b no' : r.state === 'now' ? 'b' : 'm'} x={rx + lw - 14} y={y + 4.5} text-anchor="end">{written(r)}</text>
        {/if}
      </g>
    {/each}

    {#if !mirrored}
      {#if targets !== undefined && targets <= 14}
        {@const tr = (zh - head - 8) / targets}
        {#each { length: targets } as _, k (k)}
          {@const y = y0 + head + (k + 0.5) * tr}
          <DrawFlow points={[{ x: bx + bw, y: mid + ((k + 0.5) / targets - 0.5) * Math.min(100, tall - 16), w: Math.min(9, tr - 4) }, { x: rx, y, w: Math.min(9, tr - 4) }]} tint="produced" strong />
          <DrawChip x={rx + 14} {y} w={48} h={Math.min(20, tr - 2)} tint="produced" text={`p${k}`} />
        {/each}
      {:else}
        <DrawFlow points={[{ x: bx + bw, y: mid, w: 22 }, { x: rx, y: mid, w: 22 }]} tint="produced" strong />
        <DrawObject x={rx + 14} y={mid - 24} w={lw - 28} h={48} icon="messages" title={targets === undefined ? DASH : tn('rps.draw.partitions', targets)} sub={targets === undefined ? t('rps.draw.unread') : t('rps.draw.byKey')} />
      {/if}
    {/if}

    <rect class="body" x={bx} y={by0} width={bw} height={tall} rx="12" />
    <DrawPicto name="replay" x={bx + bw / 2 - 18} y={by0 + 12} size={36} />
    <text class="figure" x={bx + bw / 2} y={by0 + 82} text-anchor="middle">{share(job)} %</text>
    <text class="m" x={bx + bw / 2} y={by0 + 104} text-anchor="middle">
      <title>{t('rps.draw.of', { done: count(job.done_messages), total: count(total) })}</title>
      {t('rps.draw.of', { done: kilo(job.done_messages), total: kilo(total) })}
    </text>
    {#each cards as c, k (c.icon + c.b)}
      {@const y = by0 + 118 + k * 56}
      <rect class="card {c.level ?? ''}" x={bx + 10} {y} width={bw - 20} height="48" rx="9">
        {#if c.tip}<title>{c.tip}</title>{/if}
      </rect>
      <DrawPicto name={c.icon} x={bx + 18} y={y + 13} size={22} />
      <text class="b" x={bx + 48} y={y + 20}>{c.a}</text>
      <text class="m" x={bx + 48} y={y + 38}>{c.b}</text>
    {/each}
  {/snippet}
</DrawBox>

<style>
  .on {
    fill: var(--surface);
    stroke: var(--accent);
    stroke-width: 2;
  }
  .on.warn {
    stroke: var(--warn);
  }
  .on.bad {
    stroke: var(--bad);
  }
  .track {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .track.wait {
    stroke-dasharray: 3 3;
  }
  .soon {
    fill: none;
    stroke-opacity: 0.45;
    stroke-dasharray: 3 4;
  }
  .cut {
    fill: none;
    stroke: var(--bad);
    stroke-width: 2;
    stroke-dasharray: 5 4;
  }
  .no {
    fill: var(--bad);
  }
  .body {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .card {
    fill: var(--surface);
    stroke: var(--border);
  }
  .card.warn {
    stroke: var(--warn);
    stroke-width: 2;
  }
  .card.bad {
    stroke: var(--bad);
    stroke-width: 2;
  }
  .figure {
    font-size: var(--t4);
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }
</style>
