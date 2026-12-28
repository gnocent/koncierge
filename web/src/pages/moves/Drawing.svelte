<script lang="ts">
  // Who gives, through what, to whom: the givers on the left by rack, the job and what holds it in the middle, the receivers on the right.
  // One ribbon per pair of brokers, as thick as what it carries, dense up to what is copied. What is not measured is a dash and no
  // dense part, never 0 %. Presentation only: the model and the words of the job are given.
  import type { Next } from '../../lib/again.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawFlow from '../../components/group/draw/DrawFlow.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../components/group/draw/Zone.svelte';
  import { jobTitle } from '../../lib/actions';
  import type { MoveGiver, MoveJob, MoveProgress } from '../../lib/api/actions';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { bytes, num, timeOfDay } from '../../lib/format';
  import { rackTint, TINTS } from '../../lib/groupDraw';
  import { t, tn } from '../../lib/i18n';
  import { busyOf, cancelledAt, chipsOf, NEW_COPY, plannedOf, queueScale, type Model, type Pair, type Receiver } from './model';
  import Queue from './Queue.svelte';

  let {
    job,
    model,
    progress,
    silent,
    picked,
    nextOf,
    onpick,
    head: from,
  }: { head?: { title: string; sub: string }; job: MoveJob; model: Model; progress?: MoveProgress; silent?: number; picked: number | null; /** What a second click on this broker does, for its magnifier. */ nextOf?: (id: number, name: string) => Next | undefined; onpick: (id: number) => void } = $props();

  const TOP = 24;
  const HEAD = 28;
  const GAP = 4;
  // Where the line of the partitions of a receiver starts and ends, from the edges of its side.
  const QUEUE = { from: 130, to: 110 };
  const GIVER = 46;
  // The line of a broker that receives, from the least to the most, as the height allows.
  const STEP = [30, 66] as const;
  const BETWEEN = 10;

  const over = $derived(job.state === 'done' || job.state === 'cancelled');
  const paused = $derived(job.state === 'paused');
  const cancelling = $derived(job.state === 'cancelling');
  const stopped = $derived(paused || cancelling || silent !== undefined);
  // Some partitions have no row: what is summed from them is not the whole.
  const cut = $derived(model.drawn < model.partitions);
  const known = $derived(model.total !== null);
  // Replicas that leave no broker are a giver of their own, at the head.
  const fresh = $derived(model.pairs.filter((p) => p.from === NEW_COPY));

  const groups = $derived(model.racks.map((rack) => ({ rack, give: model.givers.filter((g) => g.rack === rack), take: model.receivers.filter((r) => r.rack === rack) })));
  const lines = $derived(groups.reduce((n, z) => n + Math.max(z.give.length, z.take.length), 0));
  // What is around the lines of the brokers.
  const around = $derived(TOP + groups.length * (HEAD + BETWEEN) + (fresh.length ? GIVER + GAP : 0));
  const least = $derived(Math.max(360, around + lines * STEP[0]));
  const roomy = $derived(Math.max(540, around + lines * STEP[1]));

  /** The boxes of a drawing that high, and the middle of each, where its ribbons start and end. */
  function layout(h: number) {
    const step = Math.max(STEP[0], Math.min(STEP[1], Math.floor((h - around) / Math.max(1, lines))));
    // Two lines of text still hold in a box of a low step.
    const gap = step < 34 ? 2 : GAP;
    const taker = step - gap;
    const giver = Math.min(GIVER, taker);
    const give = new Map<number, number>();
    const take = new Map<number, number>();
    if (fresh.length) give.set(NEW_COPY, TOP + giver / 2);
    let y = TOP + (fresh.length ? giver + GAP + 4 : 0);
    const racks = groups.map((z) => {
      const high = HEAD + Math.max(z.give.length * (giver + gap), z.take.length * step);
      z.give.forEach((g, i) => give.set(g.broker, y + HEAD + i * (giver + gap) + giver / 2));
      z.take.forEach((r, i) => take.set(r.broker, y + HEAD + i * step + taker / 2));
      const at = { ...z, y, h: high };
      y += high + BETWEEN;
      return at;
    });
    return { racks, places: { give, take }, giver, taker };
  }

  function columns(w: number) {
    const b = Math.round(Math.min(230, Math.max(170, w * 0.19)));
    const l = b + 40;
    const r = l + Math.round(Math.min(240, Math.max(180, w * 0.19)));
    return { a: 2, b, l, r, c: r + 50, d: w - 2 };
  }

  /** The ribbons, side by side in the job in the order of the receivers, so that they cross as little as they can. */
  function ribbons(x: ReturnType<typeof columns>, h: number, places: ReturnType<typeof layout>['places']) {
    const [y0, y1] = [TOP + 118, h - 66];
    // Without the sizes the partitions give the widths.
    const size = (p: Pair) => (known ? p.total : p.partitions);
    const list = model.pairs
      .filter((p) => places.give.has(p.from) && places.take.has(p.to))
      .sort((a, b) => places.take.get(a.to)! - places.take.get(b.to)! || places.give.get(a.from)! - places.give.get(b.from)!);
    const whole = (side: 'from' | 'to') => {
      const by = new Map<number, number>();
      for (const p of list) by.set(p[side], (by.get(p[side]) ?? 0) + size(p));
      return by;
    };
    const [from, to] = [whole('from'), whole('to')];
    const all = list.reduce((n, p) => n + size(p), 0);
    const thick = Math.min(34 / Math.max(...from.values()), 40 / Math.max(...to.values()), (y1 - y0 - 6 * list.length) / all) || 0;
    const width = (v: number) => Math.max(1.2, v * thick);
    const gap = list.length > 1 ? Math.max(0, y1 - y0 - list.reduce((n, p) => n + width(size(p)), 0)) / (list.length - 1) : 0;
    const seat = new Map<string, number>();
    const take = (key: string, centre: number, total: number, v: number) => {
      const s = seat.get(key) ?? centre - total / 2;
      seat.set(key, s + v);
      return s + v / 2;
    };
    let at = list.length > 1 ? y0 : (y0 + y1) / 2;
    return list.map((p) => {
      const v = width(size(p));
      const ya = take(`a${p.from}`, places.give.get(p.from)!, width(from.get(p.from)!), v);
      const yb = take(`b${p.to}`, places.take.get(p.to)!, width(to.get(p.to)!), v);
      const c = at + v / 2;
      at += v + gap;
      const part = known && p.total && p.copied !== null ? p.copied / p.total : null;
      const done = v * (part ?? 0);
      const thread = (off: number, w: number) => [
        { x: x.b - 6, y: ya + off, w },
        { x: x.l, y: c + off, w },
        { x: x.r, y: c + off, w },
        { x: x.c + 8, y: yb + off, w },
      ];
      const rack = model.givers.find((g) => g.broker === p.from)?.rack ?? model.receivers.find((r) => r.broker === p.to)?.rack;
      return { p, part, tint: rackTint(rack, model.racks), rest: v - done > 0.4 ? thread(done / 2, v - done) : null, copied: done > 0 ? thread(-(v - done) / 2, done) : null };
    });
  }

  const name = (id: number) => (id === NEW_COPY ? t('movesp.draw.newCopy') : t('movesp.draw.broker', { id }));
  const sizeOf = (v: number | null) => (v === null ? '—' : bytes(v));
  const said = (p: Pair, part: number | null) =>
    t(p.atLeast ? 'movesp.draw.ribbonAtLeast' : 'movesp.draw.ribbon', { from: name(p.from), to: name(p.to), n: num(p.partitions), left: sizeOf(known && p.copied !== null ? p.total - p.copied : null), part: part === null ? '—' : `${Math.round(100 * part)} %` });

  /** What a giver still has to send; once the job is over, what it gave. */
  function givenBy(id: number) {
    const mine = model.pairs.filter((p) => p.from === id);
    return known && !cut && mine.every((p) => p.copied !== null) ? mine.reduce((n, p) => n + (over ? p.copied! : p.total - p.copied!), 0) : null;
  }

  const box = $derived.by<{ title: string; sub: string; level?: 'warn' | 'bad'; icon: 'gauge' | 'hourglass' | 'caution' }>(() => {
    if (silent !== undefined) return { icon: 'hourglass', level: 'warn', title: t('movesp.pill.silent'), sub: t('movesp.draw.since', { time: timeOfDay(silent) }) };
    if (paused) return { icon: 'caution', level: 'bad', title: t('movesp.draw.paused'), sub: '' };
    if (cancelling) return { icon: 'hourglass', title: t('movesp.pill.cancelling'), sub: '' };
    const rate = job.rate ? `${bytes(job.rate)}/s` : t('movesp.draw.noThrottle');
    const capped = !over && model.busy.some((r) => r.pace === 'capped');
    return { icon: 'gauge', level: capped ? 'warn' : undefined, title: rate, sub: t(capped ? 'movesp.draw.capped' : 'movesp.draw.throttle') };
  });
  const title = $derived(from?.title ?? jobTitle(job.kind, job.target, job.request));
  const planned = $derived(plannedOf(model, job));
  const share = $derived(planned && model.copied !== null ? `${Math.round(100 * (model.copied / planned))} %` : '—');
  const words = $derived(!known ? t(progress || over ? 'movesp.why.sizes' : 'movesp.why.noProgress') : model.copied === null ? t('movesp.draw.noCopy') : t('movesp.draw.copiedOf', { copied: bytes(model.copied), total: bytes(planned!) }));

  /** The words in two lines when one does not hold them. */
  function wrap(text: string, avail: number, font: string): string[] {
    const words = text.split(' ');
    if (words.length < 2 || textWidth(text, font) <= avail) return [fitMiddle(text, avail, font)];
    let n = words.length - 1;
    while (n > 1 && textWidth(words.slice(0, n).join(' '), font) > avail) n--;
    return [words.slice(0, n), words.slice(n)].map((l) => fitMiddle(l.join(' '), avail, font));
  }

  /** The lines of the receivers to one scale, when there is room for them. */
  function queues(width: number) {
    if (width < 60) return null;
    const lines = new Map(model.receivers.map((r) => [r.broker, chipsOf(r.queue, known, width)]));
    return { lines, k: queueScale([...lines.values()], width) };
  }

  function line2(r: Receiver): { text: string; cls: string } {
    if (r.lost) return { text: t('movesp.draw.lost'), cls: 'bad' };
    if (cancelledAt(job, r)) return { text: t('movesp.draw.cancelled'), cls: 'm' };
    if (!busyOf(r)) return { text: t(r.failed ? 'movesp.draw.ended' : 'movesp.draw.finished'), cls: 'm' };
    if (stopped) return { text: r.moving ? t('movesp.draw.moving', { n: num(r.moving) }) : t('movesp.draw.waits'), cls: 'm' };
    if (r.state === 'waiting') return { text: t('movesp.draw.waits'), cls: 'm' };
    if (r.rate === undefined) return { text: t('movesp.draw.noRate'), cls: 'm' };
    return { text: `${bytes(r.rate)}/s`, cls: r.pace === 'capped' || r.pace === 'slow' ? 'warn' : 'm' };
  }
  const disk = (g: MoveGiver) => (g.disk && g.disk.total > 0 ? { held: g.disk.used / g.disk.total, after: g.disk.after / g.disk.total } : null);
</script>

<div class="flow" style:--roomy="{roomy}px" data-testid="move-flow" data-frozen={silent !== undefined ? 'true' : 'false'}>
  <DrawDefs />
  {#if silent !== undefined}
    <p class="muted note" data-testid="move-flow-silent">{t('phys.moves.flow.silent', { time: timeOfDay(silent) })}</p>
  {/if}
  <DrawBox label={t('phys.moves.flow.title')} minH={least}>
    {#snippet children(W: number, H: number)}
      {@const x = columns(W)}
      {@const bw = x.r - x.l - 20}
      {@const { racks, places, giver, taker } = layout(H)}
      {@const qx = x.c + QUEUE.from}
      {@const qw = x.d - QUEUE.to - qx}
      {@const q = queues(qw)}
      {@const head = wrap(title, x.r - x.l - 54, '600 15px sans-serif')}
      {@const sub = wrap(box.sub, bw - 46, '400 12px sans-serif')}
      <text class="m" x={x.a + 8} y="14">{t('movesp.draw.give')}</text>
      <text class="m" x={x.b - 10} y="14" text-anchor="end">{t(over ? 'movesp.draw.given' : 'movesp.draw.left')}</text>
      <text class="m" x={x.l} y="14">{t('movesp.draw.job')}</text>
      <text class="m" x={x.c} y="14">{t('movesp.draw.take')}</text>
      {#if q && textWidth(t('movesp.queue.head'), '400 13px sans-serif') <= qw}<text class="m" x={qx} y="14">{t('movesp.queue.head')}</text>{/if}
      <text class="m" x={x.d - 12} y="14" text-anchor="end">{t(over ? 'movesp.draw.got' : stopped ? 'movesp.draw.left' : 'movesp.draw.endAt')}</text>
      {#each racks as z (z.rack)}
        <Zone x={x.a} y={z.y} w={x.b - x.a} h={z.h} tint={rackTint(z.rack, model.racks)} icon="rack" title={z.rack} />
        <Zone x={x.c} y={z.y} w={x.d - x.c} h={z.h} tint={rackTint(z.rack, model.racks)} icon="rack" title={z.rack} edge="right" />
      {/each}
      <rect class="job" x={x.l} y={TOP} width={x.r - x.l} height={H - TOP} rx="10" />
      {#each ribbons(x, H, places) as r (`${r.p.from}-${r.p.to}`)}
        <g data-testid="move-flow-ribbon-{r.p.from}-{r.p.to}" data-part={r.part === null ? undefined : r.part.toFixed(2)} data-left={known && r.p.copied !== null ? r.p.total - r.p.copied : undefined} aria-label={said(r.p, r.part)}>
          {#if r.rest}<DrawFlow points={r.rest} tint={r.tint} bubble={said(r.p, r.part)} />{/if}
          {#if r.copied}<DrawFlow points={r.copied} tint={r.tint} strong bubble={said(r.p, r.part)} />{/if}
        </g>
      {/each}

      <DrawPicto name={from ? 'caution' : 'reassign'} x={x.l + 12} y={TOP + 14} size={24} />
      {#each head as line, i (i)}
        <text class="b" x={x.l + 44} y={TOP + (head.length > 1 ? 18 + 16 * i : 22)} font-size="15">{line}<title>{title}</title></text>
      {/each}
      <text class="m" x={x.l + 44} y={TOP + (head.length > 1 ? 49 : 41)}>{from ? from.sub : t('movesp.launched', { time: timeOfDay(job.created) })}</text>
      <rect class={['held', box.level]} x={x.l + 10} y={TOP + 54} width={bw} height="48" rx="9" />
      <DrawPicto name={box.icon} x={x.l + 18} y={TOP + 66} size={24} />
      <text class="b" x={x.l + 50} y={TOP + (sub.length > 1 ? 71 : 74)} font-size="15">{box.title}</text>
      {#each sub as line, i (i)}
        <text class={box.level ?? 'm'} x={x.l + 50} y={TOP + (sub.length > 1 ? 85 + 13 * i : 92)} font-size="12">{line}</text>
      {/each}
      <text class="b halo" x={(x.l + x.r) / 2} y={H - 30} text-anchor="middle" font-size="24">{share}</text>
      <text class="halo" x={(x.l + x.r) / 2} y={H - 11} text-anchor="middle" font-size="12">{words}</text>

      {#if fresh.length}
        <g data-testid="move-flow-node-new">
          <rect class="node" x={x.a + 10} y={TOP} width={x.b - x.a - 18} height={giver} rx="9" />
          {#if giver >= 40}
            <text class="b" x={x.a + 20} y={TOP + 19} font-size="15">{name(NEW_COPY)}</text>
            <text class="m" x={x.a + 20} y={TOP + 37} font-size="12">{sizeOf(givenBy(NEW_COPY))}</text>
          {:else}
            <text class="b" x={x.a + 20} y={TOP + giver / 2 + 5}>{name(NEW_COPY)}</text>
            <text class="m" x={x.b - 18} y={TOP + giver / 2 + 5} font-size="12" text-anchor="end">{sizeOf(givenBy(NEW_COPY))}</text>
          {/if}
        </g>
      {/if}
      {#each racks as z (z.rack)}
        {#each z.give as g (g.broker)}
          {@const y = places.give.get(g.broker)! - giver / 2}
          {@const left = givenBy(g.broker)}
          {@const d = disk(g)}
          {@const w = x.b - x.a - 18}
          {@const low = giver < 40}
          {@const base = y + (low ? giver / 2 + 2 : 21)}
          {@const gy = low ? y + giver - 6 : y + 32}
          {@const next = nextOf?.(g.broker, name(g.broker))}
          <DrawPick label={name(g.broker)} pressed={picked === g.broker} zoom={next && { x: x.a + 10 + w, y: y + 2, ...next }} onpick={() => onpick(g.broker)} data-testid="move-flow-node-{g.broker}">
            <rect class={['node', picked === g.broker && 'picked']} x={x.a + 10} {y} width={w} height={giver} rx="9" />
            <DrawPicto name="broker" x={x.a + 18} y={base - 13} />
            <text class="b" x={x.a + 40} y={base} font-size={low || w < 170 ? 13 : 15}>{name(g.broker)}</text>
            <text class={left === 0 && !over ? 'ok' : 'm'} x={x.a + w + 4} y={base} text-anchor="end" font-size="12">{left === 0 && !over ? '✓' : sizeOf(left)}</text>
            {#if d}
              <rect class="track" x={x.a + 20} y={gy} width={w - 20} height={low ? 3 : 6} rx={low ? 1.5 : 3} />
              <rect x={x.a + 20} y={gy} width={(w - 20) * Math.min(1, d.held)} height={low ? 3 : 6} rx={low ? 1.5 : 3} fill={TINTS.plain} />
              <path class="mark" d="M{x.a + 20 + (w - 20) * Math.min(1, Math.max(0, d.after))} {gy - (low ? 2 : 3)}v{low ? 7 : 12}" />
            {/if}
          </DrawPick>
        {/each}
        {#each z.take as r (r.broker)}
          {@const y = places.take.get(r.broker)! - taker / 2}
          {@const l2 = line2(r)}
          {@const right = x.d - 14}
          {@const low = taker < 40}
          {@const one = y + taker / 2 + (low ? -2 : -4)}
          {@const two = y + taker / 2 + (low ? 11 : 13)}
          {@const ended = over || !busyOf(r)}
          {@const rest = sizeOf(known && !r.blind ? r.left : null)}
          {@const next = nextOf?.(r.broker, name(r.broker))}
          <DrawPick label={name(r.broker)} pressed={picked === r.broker} zoom={next && { x: x.d - 10, y: y + 2, ...next }} onpick={() => onpick(r.broker)} data-testid="move-flow-node-{r.broker}-to">
            <rect class={['node', r.lost && 'gone', picked === r.broker && 'picked']} x={x.c + 8} {y} width={x.d - x.c - 18} height={taker} rx="9" />
            <DrawPicto name="broker" x={x.c + 14} y={y + taker / 2 - 9} size={18} />
            <text class="b" x={x.c + 36} y={one} font-size={low ? 13 : 15}>{name(r.broker)}</text>
            <text class={l2.cls} x={x.c + 36} y={two} font-size="12">{l2.text}</text>
            {#if q}<Queue queue={r.queue} chips={q.lines.get(r.broker)!} k={q.k} x={qx} y={y} w={qw} h={taker} tint={rackTint(r.rack, model.racks)} {paused} />{/if}
            {#if ended}
              {#if !r.failed && !cancelledAt(job, r)}<text class="ok b" x={right} y={one} text-anchor="end">✓</text>{/if}
              <text class="m" x={right} y={two} text-anchor="end" font-size="12">{sizeOf(known && !r.blind ? r.copied_bytes : null)}</text>
            {:else if stopped}
              <text class="b" x={right} y={y + taker / 2 + 5} text-anchor="end" font-size={low ? 13 : 15}>{rest}</text>
            {:else}
              <text class={['b', r.broker === model.last?.broker && r.pace === 'capped' && 'warn']} x={right} y={one} text-anchor="end" font-size={low ? 13 : 15}>{r.end_ms ? timeOfDay(r.end_ms) : '—'}</text>
              <text class="m" x={right} y={two} text-anchor="end" font-size="12">{t('movesp.draw.remains', { size: rest })}</text>
            {/if}
          </DrawPick>
        {/each}
      {/each}
    {/snippet}
  </DrawBox>
  <p class="legend muted" data-testid="move-flow-legend">
    <span><i class="chip done"></i>{t('movesp.draw.sign.done')}</span>
    <span><i class="chip moving"></i>{t('movesp.draw.sign.moving')}</span>
    <span><i class="chip pending"></i>{t('movesp.draw.sign.pending')}</span>
    {#if model.counts.failed}<span><i class="chip failed"></i>{t('movesp.draw.sign.failed')}</span>{/if}
    <span><i class="chip ribbon"></i>{t(over ? 'movesp.draw.sign.ribbonOver' : 'movesp.draw.sign.ribbon')}</span>
    <span>{t(known ? 'movesp.draw.sign.width' : 'movesp.draw.sign.widthParts')}</span>
    <span><i class="chip disk"></i>{t('movesp.draw.sign.disk')}</span>
    {#if cut}<span data-testid="move-flow-cut">{tn('movesp.draw.cut', model.drawn, { total: num(model.partitions) })}</span>{/if}
    {#if model.dropped > 0}<span>{t('phys.moves.flow.dropped', { n: num(model.dropped) })}</span>{/if}
  </p>
</div>

<style>
  .flow {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }
  /* The page scrolls: nothing bounds the drawing, it takes the height at which every broker is read. */
  @media (max-width: 1100px), (max-height: 699px) {
    .flow {
      --draw-min: var(--roomy);
    }
  }
  .note {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  rect.job {
    fill: color-mix(in srgb, var(--accent) 5%, var(--surface));
    stroke: var(--border-strong);
  }
  rect.node,
  rect.held {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  rect.node.picked {
    stroke: var(--accent);
    stroke-width: 2;
  }
  rect.held.warn {
    stroke: var(--warn);
    stroke-width: 2;
  }
  rect.held.bad,
  rect.node.gone {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .track {
    fill: color-mix(in srgb, var(--muted) 14%, var(--surface));
  }
  .mark {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
    stroke-linejoin: round;
  }
  .flow :global(text.ok) {
    fill: var(--ok-ink);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  .legend span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .chip {
    display: inline-block;
    width: 22px;
    height: 10px;
    border: 1px solid var(--rack-n);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--rack-n) 32%, var(--surface));
  }
  .chip.moving {
    background: linear-gradient(90deg, color-mix(in srgb, var(--rack-n) 32%, var(--surface)) 50%, var(--surface) 50%);
  }
  .chip.pending {
    border-style: dashed;
    background: var(--surface);
  }
  .chip.failed {
    border: 2px solid var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .chip.ribbon {
    border: 0;
    border-radius: 0;
    background: linear-gradient(color-mix(in srgb, var(--rack-n) 80%, var(--surface)) 50%, color-mix(in srgb, var(--rack-n) 28%, var(--surface)) 50%);
  }
  .chip.disk {
    height: 5px;
    border: 0;
    background: var(--disk);
  }
</style>
