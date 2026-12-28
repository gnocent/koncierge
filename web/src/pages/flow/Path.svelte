<script lang="ts">
  import { room } from '../../lib/room';
  // The drawing of the axis Bout en bout: producers, topics, brokers in their rack, consumers, consumer groups and their lag, one ribbon per
  // chain. The places are those of `path.ts`; a click chooses, a second click on the same thing shows it alone (`onagain`).
  import type { Next } from '../../lib/again.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import type { Flow } from '../../lib/api/flow';
  import type { Zoom } from './address';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { dashSeconds, MAX_ANIMATED } from '../../lib/flow';
  import { weighed } from '../../lib/volume';
  import type { Weight } from '../../lib/weight';
  import { count, DASH, kilo, per, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { prefs } from '../../lib/prefs.svelte';
  import { tip } from '../../lib/tip';
  import { floorRate } from './issues';
  import { LEAST_WIDTH, numbers, pathFrame, pathModel, TAG_H, type GBox, type MBox, type PathFrame, type Pick, type PTopic, type Rib } from './path';

  let {
    flow,
    fine = null,
    chosen = null,
    zoomed = null,
    at = null,
    next,
    onpick,
    onagain,
    animated = true,
    palette,
    mute = false,
    numbered = $bindable(false),
  }: {
    flow: Flow;
    /** The same flow reduced to the chain chosen: its ribbons are the exact ones. */
    fine?: Flow | null;
    chosen?: Pick | null;
    /** Ribbons end at brokers and consumers, not at racks and consumer groups. */
    zoomed?: Zoom | null;
    /** A date in the past: the figures are those of that moment. */
    at?: number | null;
    /** What a second click on the thing does, none when it leads nowhere. */
    next: (lu: Pick, name: string) => Next | undefined;
    onpick: (lu: Pick) => void;
    /** A second click on what is chosen. */
    onagain: (lu: Pick) => void;
    animated?: boolean;
    /** The colours of the whole view, so that a topic shown alone keeps its own. */
    palette?: ReadonlyMap<string, string>;
    /** A cluster that no longer answers: no figure is told, none is « up to date ». */
    mute?: boolean;
    /** The numbers of the partitions are drawn. */
    numbered?: boolean;
  } = $props();

  /** Under this height the five columns no longer read. */
  const LEAST = 480;
  let box = $state(0);
  let high = $state(0);
  let hover = $state<Pick | null>(null);
  /** How far the frame has scrolled: the heads of the columns follow it. */
  let top = $state(0);
  const width = $derived(Math.max(box, LEAST_WIDTH));
  const height = $derived(Math.max(high, LEAST));
  const model = $derived(pathModel(flow, palette));
  // The pointer on what is chosen leaves its exact path in place (a tap leaves the pointer there); another object is previewed.
  const probe = $derived(hover && !(chosen && hover.kind === chosen.kind && hover.name === chosen.name) ? hover : null);
  const f: PathFrame = $derived(pathFrame(model, width, height, { zoomed: !!zoomed, chosen: probe ?? chosen, fine: probe ? null : fine }));
  const x = $derived(f.x);
  $effect(() => {
    numbered = f.tags.length > 0;
  });
  const moving = $derived(animated && !prefs.reducedMotion);
  const lit = $derived(!!(probe ?? chosen));

  const msgs = (v: number, partial = false, approx = false) => {
    // An estimate (a share group has no commit) is one, not a floor.
    const said = mute ? null : floorRate(v, partial && !approx, per);
    return said === null ? DASH : `${approx || (!partial && model.even) ? '≈ ' : ''}${said} msg/s`;
  };
  const rackName = (r: string) => r || t('flowp.broker.noRack');
  const groupName = (g: GBox) => (g.group.kind === 'others' ? tn('flowp.line.restGroups', g.group.count) : g.group.name);
  const fit = (s: string, wide: number, weight = 600, px = 13) => fitMiddle(s, Math.max(20, wide), `${weight} ${px}px sans-serif`);
  const same = (a: Pick | null, b: Pick) => !!a && a.kind === b.kind && a.name === b.name;
  const is = (b: Pick) => same(chosen, b);
  const pick = (b: Pick) => () => (is(b) ? onagain(b) : onpick(b));
  const lens = (b: Pick, name: string, px: number, py: number) => {
    const n = is(b) ? next(b, name) : undefined;
    return n && { x: px, y: py, ...n };
  };
  const over = (b: Pick | null) => () => (hover = b);

  const colorOf = (id: string) => model.topics.findIndex((q) => q.id === id);
  const topicLu = (q: PTopic): Pick => ({ kind: q.kind === 'family' ? 'family' : 'topic', name: q.name });
  const groupLu = (g: GBox): Pick => ({ kind: g.group.kind === 'group_family' ? 'group_family' : 'group', name: g.group.name });
  const memberLu = (m: MBox): Pick => ({ kind: 'member', name: m.member.id.slice(2) });
  const nameOf = (id: string) => model.topics.find((q) => q.id === id)?.name ?? model.groups.find((g) => g.id === id)?.name ?? model.members.get(id)?.name ?? (id.startsWith('b:') ? t('flowp.broker.name', { n: id.slice(2) }) : id.startsWith('r:') ? id.slice(2) : id);
  const late = (g: GBox) => {
    if (mute) return { words: DASH, cls: 'unknown' };
    if (g.group.stopped) return { words: t('flowp.line.stopped'), cls: 'bad' };
    if (g.group.state === 'unknown') return { words: t('flowp.line.unmeasured'), cls: 'unknown' };
    if (g.group.state === 'ok') return { words: t('flowp.line.upToDate'), cls: 'ok' };
    return { words: g.group.late === null ? t('flowp.line.unmeasured') : span(g.group.late), cls: g.group.state };
  };
  const produced = (q: PTopic) => {
    const p = q.producers;
    if (mute) return DASH;
    if (p.writers.length) return p.writers.length > 1 || p.writerCount > 1 ? `${p.writers[0]} ${t('flowp.path.writers', { n: Math.max(p.writerCount, p.writers.length) - 1 })}` : p.writers[0];
    if (p.count === null) return t('flowp.path.uncounted');
    return p.count === 0 ? t('flowp.path.noProducer') : tn('flowp.line.producers', p.count, { n: count(p.count) });
  };
  const topicName = (q: PTopic) => (q.kind === 'others' ? tn('flowp.line.restTopics', q.count) : q.name);
  const ribbon = (r: Rib) => {
    const m = (r.x0 + r.x1) / 2;
    const e = (v: number) => v.toFixed(2);
    return `M${r.x0} ${e(r.a)}C${m} ${e(r.a)} ${m} ${e(r.z)} ${r.x1} ${e(r.z)}L${r.x1} ${e(r.z + r.zh)}C${m} ${e(r.z + r.zh)} ${m} ${e(r.a + r.ah)} ${r.x0} ${e(r.a + r.ah)}Z`;
  };
  const thread = (r: Rib) => {
    const m = (r.x0 + r.x1) / 2;
    const a = r.a + r.ah / 2;
    const z = r.z + r.zh / 2;
    return `M${r.x0} ${a}C${m} ${a} ${m} ${z} ${r.x1} ${z}`;
  };
  const partsSaid = (l: readonly number[]) => tn('flowp.path.parts', new Set(l).size, { list: numbers(l).replaceAll(' ', ', ') });
  const parts = (r: Rib) => (r.parts.length ? `\n${partsSaid(r.parts)}` : '');
  const paint = (r: Rib) => `url(#pa-${colorOf(r.topic)}${r.stage === 'in' ? 'a' : 'b'})`;
  const waves = $derived(moving ? [...(f.front ?? f.ribbons)].filter((r) => (r.stage === 'in' ? r.ah : r.zh) > 5 && !(r.off && !f.front)).sort((a, b) => b.rate - a.rate).slice(0, MAX_ANIMATED) : []);
  /** A rate in a bubble, its bytes after it. */
  const sized = (words: string, w: Weight, floor = false) => (mute ? words : weighed(words, w, floor));
  const tipOf = (r: Rib) => `${t('flowp.path.ribbon', { from: nameOf(r.from), to: r.lost ? tn('flowp.line.noReaderTopics', f.lost?.n ?? 0) : nameOf(r.to) })}\n${sized(msgs(r.rate), r.weight)}${parts(r)}`;
  const gap = (g: GBox) => g.h < 36;
  /** A producers node that serves several topics (a family alone) is one bar along them, named once. */
  const commons = $derived.by(() => {
    const m = new Map<string, { y0: number; y1: number; q: PTopic }>();
    for (const b of f.topics) {
      const id = b.topic.producers.shared;
      if (!id) continue;
      const e = m.get(id);
      if (e) e.y1 = Math.max(e.y1, b.y + b.h);
      else m.set(id, { y0: b.y, y1: b.y + b.h, q: b.topic });
    }
    return [...m.values()];
  });
  const unreadOf = (g: GBox) => (mute ? '' : g.group.lag ? tn('flowp.line.unread', g.group.lag, { n: kilo(g.group.lag) }) : '');
</script>

<div class="path" onscroll={(e) => (top = e.currentTarget.scrollTop)} {@attach room((w, h) => { box = w; high = h; })} data-testid="flow-path" data-at={at ?? undefined}>
  <svg width={f.w} height={f.h} viewBox="0 0 {f.w} {f.h}" font-size="13" role="group" aria-label={t('flowp.head.producers')} onmouseleave={over(null)}>
    <defs>
      {#each model.topics as q, i (q.id)}
        <linearGradient id="pa-{i}a" x1="0" x2="1"><stop offset="0" style:stop-color="var({q.color})" stop-opacity=".62" /><stop offset="1" style:stop-color="var({q.color})" stop-opacity=".34" /></linearGradient>
        <linearGradient id="pa-{i}b" x1="0" x2="1"><stop offset="0" style:stop-color="var({q.color})" stop-opacity=".34" /><stop offset="1" style:stop-color="var({q.color})" stop-opacity=".68" /></linearGradient>
        <linearGradient id="pa-{i}p" x1="0" x2="1"><stop offset="0" style:stop-color="var({q.color})" stop-opacity=".16" /><stop offset="1" style:stop-color="var({q.color})" stop-opacity=".62" /></linearGradient>
      {/each}
    </defs>


    {#each f.ribbons as r (r.key)}
      <path class="rib" class:off={r.off || !!f.front} class:lost={r.lost} d={ribbon(r)} fill={paint(r)} stroke={Math.max(r.ah, r.zh) < 1.6 ? `var(${model.topics[colorOf(r.topic)]?.color})` : 'none'} stroke-opacity=".35" stroke-width=".6" use:tip={tipOf(r)} />
    {/each}
    {#each f.front ?? [] as r (r.key)}
      <path class="rib front" d={ribbon(r)} fill={paint(r)} use:tip={tipOf(r)} />
    {/each}
    {#each waves as r (r.key)}
      <path class="wave" d={thread(r)} style:animation-duration="{dashSeconds(r.rate)}s" />
    {/each}

    {#each commons as c (c.q.id)}
      <g class="n" data-anchor="ecrit" data-objet={c.q.name}>
        <text class="prod" x={x.p1 - 8} y={(c.y0 + c.y1) / 2 + 4} text-anchor="end">{fit(produced(c.q), x.p1 - 12, 400, 12)}</text>
        <rect x={x.p1 - 3} y={c.y0} width="6" height={c.y1 - c.y0} rx="2" style:fill="var({c.q.color})" opacity=".85" />
      </g>
    {/each}
    {#each f.topics as b (b.id)}
      {@const q = b.topic}
      {@const lu = topicLu(q)}
      {@const cy = b.y + b.h / 2}
      {@const two = b.h >= 36}
      {@const val = q.unread && two ? t('flowp.path.noReaderTag', { v: msgs(q.written, q.partial) }) : msgs(q.written, q.partial)}
      <g class="n" class:off={b.off} data-anchor="ecrit" data-objet={q.name}>
        {#if !q.producers.shared}
          <text class="prod" x={x.p1 - 8} y={cy + 4} text-anchor="end">{fit(produced(q), x.p1 - 12, 400, 12)}</text>
          <rect x={x.p1 - 3} y={cy - Math.max(8, b.bar) / 2} width="6" height={Math.max(8, b.bar)} rx="2" style:fill="var({q.color})" opacity=".85" />
        {/if}
        <path class="rib" d="M{x.p1 + 3} {cy - b.bar / 2}L{x.t0} {cy - b.bar / 2}L{x.t0} {cy + b.bar / 2}L{x.p1 + 3} {cy + b.bar / 2}Z" fill="url(#pa-{colorOf(q.id)}p)" />
      </g>
      {#snippet words()}
        <g class:off={b.off} use:tip={`${topicName(q)}\n${t('flowp.tip.produced', { v: sized(msgs(q.written, q.partial), q.weight, q.partial) })}`}>
          <rect class="box" class:on={is(lu)} x={x.t0} y={b.y} width={x.t1 - x.t0} height={b.h} rx="6" />
          <rect x={x.t0} y={b.y} width="5" height={b.h} rx="2.5" style:fill="var({q.color})" />
          {#if two}
            <text class="b" x={x.t0 + 14} y={cy - 3}>{fit(topicName(q), x.t1 - x.t0 - 24)}</text>
            <text class="m" x={x.t0 + 14} y={cy + 14}>{val}</text>
          {:else}
            {@const vw = textWidth(val, '400 12px sans-serif')}
            <text class="b" x={x.t0 + 14} y={cy + 4.5}>{fit(topicName(q), x.t1 - x.t0 - 30 - vw)}</text>
            <text class="m" x={x.t1 - 8} y={cy + 4.5} text-anchor="end">{val}</text>
          {/if}
        </g>
      {/snippet}
      {#if q.kind === 'others'}
        {@render words()}
      {:else}
        <DrawPick label={q.name} pressed={is(lu)} zoom={lens(lu, q.name, x.t1 - 6, b.y + 2)} onpick={pick(lu)} data-testid="flow-path-topic" data-anchor="ecrit" data-objet={q.name}>
          <g onmouseenter={over(lu)} role="presentation">{@render words()}</g>
        </DrawPick>
      {/if}
    {/each}

    {#each f.racks as r (r.id)}
      {@const lu = { kind: 'rack', name: r.rack } as Pick}
      {#snippet rackFrame()}
        <g onmouseenter={r.rack ? over(lu) : undefined} role="presentation">
          <rect class="frame" class:on={is(lu)} x={x.b0} y={r.y} width={x.b1 - x.b0} height={r.h} rx="8" />
          <text class="rk" x={x.b0 + 10} y={r.y + 15.5}>{rackName(r.rack)}</text>
        </g>
      {/snippet}
      {#if !f.whole}
        {#if r.rack}
          <DrawPick label={t('flowp.path.rackName', { name: r.rack })} pressed={is(lu)} zoom={lens(lu, r.rack, x.b1 - 12, r.y + 12)} onpick={pick(lu)} data-testid="flow-path-rack" data-anchor="brokers" data-objet={r.rack}>{@render rackFrame()}</DrawPick>
        {:else}
          {@render rackFrame()}
        {/if}
      {/if}
    {/each}
    {#each f.brokers as b (b.id)}
      {@const p = b.place}
      {@const lu = (b.whole ? { kind: 'rack', name: p.rack } : { kind: 'broker', name: String(p.n) }) as Pick}
      {@const label = b.whole ? t('flowp.path.rackName', { name: rackName(p.rack) }) : t('flowp.broker.name', { n: p.n })}
      {@const idle = !b.whole && !p.partial && !p.rate && !p.read}
      {@const unnamed = b.whole && !p.rack}
      {#snippet brokerBox()}
        <g class:off={b.off} onmouseenter={unnamed ? undefined : over(lu)} role="presentation" use:tip={`${label}\n${t('flowp.tip.produced', { v: sized(msgs(p.rate, p.partial), p.weight, p.partial) })}\n${t('flowp.tip.read', { v: sized(msgs(p.read, p.partial), p.readWeight, p.partial) })}`}>
          <rect class="box" class:on={is(lu)} x={x.b0 + (b.whole ? 0 : 5)} y={b.y} width={x.b1 - x.b0 - (b.whole ? 0 : 10)} height={b.h} rx={b.whole ? 8 : 4} />
          {#if b.whole}
            <text class="b" x={x.b0 + 12} y={b.y + b.h / 2 - 3}>{rackName(p.rack)}</text>
            <text class="m" x={x.b0 + 12} y={b.y + b.h / 2 + 14}>{msgs(p.rate, p.partial)}</text>
          {:else}
            <text class="b pt" class:down={p.down} x={x.b0 + 13} y={b.y + b.h / 2 + 4}>{t('flowp.broker.name', { n: p.n })}</text>
            <text class="m pt" x={x.b1 - 12} y={b.y + b.h / 2 + 4} text-anchor="end">{mute ? DASH : idle ? t('flowp.path.empty') : (floorRate(p.rate, p.partial, per) ?? DASH)}</text>
          {/if}
        </g>
      {/snippet}
      {#if unnamed}{@render brokerBox()}{:else}
        <DrawPick {label} pressed={is(lu)} zoom={lens(lu, b.whole ? p.rack : label, x.b1 - 10, b.y + 2)} onpick={pick(lu)} data-testid={b.whole ? 'flow-path-rack' : 'flow-path-broker'} data-anchor="brokers" data-objet={b.whole ? p.rack : String(p.n)}>{@render brokerBox()}</DrawPick>
      {/if}
    {/each}

    {#each f.members as m (m.id)}
      {#if !m.folded}
        {@const lu = memberLu(m)}
        <DrawPick data-anchor="lecteurs" data-objet={model.groups.find((g) => g.id === m.member.group)?.name} label={m.member.name} pressed={is(lu)} zoom={lens(lu, m.member.name, x.m1 - 1, m.y + 1)} onpick={pick(lu)} data-testid="flow-path-consumer">
          <g class:off={m.off} onmouseenter={over(lu)} role="presentation" use:tip={`${m.member.name}${m.member.host ? `\n${m.member.host}` : ''}\n${t('flowp.tip.read', { v: sized(msgs(m.member.read), m.member.weight) })}`}>
            <rect class="hit" x={x.m0 - 2} y={m.y - 1} width={x.g0 - x.m0} height={m.h + 2} />
            <rect class="cell {m.member.state}" class:on={is(lu)} x={x.m0} y={m.y} width={x.m1 - x.m0} height={m.h} rx="3" />
          </g>
        </DrawPick>
      {/if}
    {/each}

    {#each f.groups as g (g.id)}
      {@const lu = groupLu(g)}
      {@const l = late(g)}
      {@const gw = x.g1 - x.g0}
      {@const lw = textWidth(l.words, '600 13px sans-serif')}
      {@const short = g.group.stopped ? unreadOf(g) : msgs(g.group.read, g.group.partial, g.group.approx)}
      {@const unread = unreadOf(g)}
      <!-- On one line: the name keeps 110 px at least, the rate leaves first (the bubble says it). -->
      {@const wide = gw - 40 - lw}
      {@const rw = gap(g) ? textWidth(short, '400 12px sans-serif') + 10 : 0}
      {@const rated = gap(g) && (wide - rw >= 110 || textWidth(groupName(g), '600 13px sans-serif') <= wide - rw)}
      {@const says = (v: string) => (g.group.stopped ? unread || t('flowp.path.readsNothing') : t('flowp.line.reads', { v }) + (g.group.lag && l.cls !== 'ok' ? `, ${unread}` : ''))}
      {@const reads = msgs(g.group.read, g.group.partial, g.group.approx)}
      {@const said = says(reads)}
      {#if g.folded}
        <g class="n" class:off={g.off}>
          <rect class="cell {g.group.state}" x={x.m0} y={g.y} width={x.m1 - x.m0} height={g.h} rx="4" />
          <text class="nb" x={(x.m0 + x.m1) / 2} y={g.y + g.h / 2 + 4} text-anchor="middle" use:tip={tn('flowp.path.consumerCount', g.group.memberCount)}>{g.group.memberCount}</text>
        </g>
      {:else if g.group.stopped || !g.group.members.length}
        <rect class="none" x={x.m0} y={g.y + g.h / 2 - 7} width={x.m1 - x.m0} height="14" rx="3" />
      {/if}
      {@const rest = g.group.kind === 'others'}
      {#snippet groupBox()}
        <g class:off={g.off} onmouseenter={rest ? undefined : over(lu)} role="presentation" use:tip={`${groupName(g)}\n${says(sized(reads, g.group.weight, g.group.partial && !g.group.approx))}\n${l.cls === 'ok' ? l.words : t('flowp.path.lateBy', { w: l.words })}`}>
          <rect class="box" class:on={is(lu)} x={x.g0} y={g.y} width={gw} height={g.h} rx="6" />
          <rect class="end {l.cls}" x={x.g1 - 5} y={g.y} width="5" height={g.h} rx="2.5" />
          <text class="b" x={x.g0 + 12} y={g.y + g.h / 2 - (gap(g) ? -4.5 : 2.5)}>{fit(groupName(g), wide - (rated ? rw : 0))}</text>
          {#if rated}
            <text class="m" x={x.g1 - 24 - lw} y={g.y + g.h / 2 + 4.5} text-anchor="end">{short}</text>
          {:else if !gap(g)}
            <text class="m" x={x.g0 + 12} y={g.y + g.h / 2 + 12.5}>{fit(said, wide, 400, 12)}</text>
          {/if}
          <text class="ret {l.cls}" x={x.g1 - 14} y={g.y + g.h / 2 + 4.5} text-anchor="end">{l.words}</text>
        </g>
      {/snippet}
      {#if rest}{@render groupBox()}{:else}
        <DrawPick label={g.group.name} pressed={is(lu)} zoom={lens(lu, g.group.name, x.g1 - 8, g.y + 2)} onpick={pick(lu)} data-testid="flow-path-group" data-anchor="lecteurs" data-objet={g.group.name}>{@render groupBox()}</DrawPick>
      {/if}
    {/each}
    {#each f.tags as g (g.key)}
      <!-- « ribbon »: it lies on them, a click on it is not one in the empty. -->
      <g class="tag ribbon" data-testid="flow-path-parts" data-of={g.key} use:tip={`${nameOf(g.topic)}\n${partsSaid(g.parts)}`}>
        <rect x={g.x} y={g.y} width={g.w} height={TAG_H} rx="4" style:stroke="var({g.color})" />
        <text x={g.x + g.w / 2} y={g.y + 12.2} text-anchor="middle">{g.said}</text>
      </g>
    {/each}
    {#if f.lost}
      {@const said = tn('flowp.line.noReaderTopics', f.lost.n)}
      {@const rate = msgs(f.lost.rate, f.lost.partial)}
      {@const fits = textWidth(said, '13px sans-serif') + textWidth(rate, '13px sans-serif') + 34 <= x.g1 - x.g0}
      <g class="lost-box" data-anchor="orphelins" class:off={lit && !f.ribbons.some((r) => r.lost && !r.off)}>
        <rect x={x.g0} y={f.lost.y} width={x.g1 - x.g0} height={f.lost.h} rx="6" />
        <text class="m" x={x.g0 + 12} y={f.lost.y + f.lost.h / 2 + 4}>{fits ? said : tn('flowp.path.noReaderShort', f.lost.n)}</text>
        <text class="m" x={x.g1 - 14} y={f.lost.y + f.lost.h / 2 + 4} text-anchor="end">{rate}</text>
      </g>
    {/if}
    <g transform="translate(0 {top})">
      <rect x="0" y="0" width={f.w} height="28" fill="var(--surface)" />
      <text class="m" x={x.p0} y="20">{t('flowp.head.producers')}</text>
      <text class="m" x={x.t0} y="20">{model.topics.some((q) => q.kind === 'family') ? t('flowp.head.topicsByFamily') : t('flowp.head.topics')}</text>
      <text class="m" x={x.b0} y="20">{f.whole ? t('flowp.path.brokersByRack') : t('flowp.path.brokers')}</text>
      <text class="m mid" x={(x.m0 + x.m1) / 2 + 12} y="20" text-anchor="middle">{t('flowp.path.consumers')}</text>
      <text class="m" x={x.g0 + 50} y="20">{t('flowp.head.groups')}</text>
      <text class="m" x={x.g1} y="20" text-anchor="end">{t('flowp.path.lag')}</text>
    </g>
  </svg>
</div>

<style>
  /* Under 1000 px the drawing keeps its width and scrolls in its frame. */
  .path {
    position: relative;
    flex: 1;
    width: 100%;
    min-height: 480px;
    overflow: auto;
  }
  svg {
    position: absolute;
    top: 0;
    left: 0;
    display: block;
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .frame {
    fill: color-mix(in srgb, var(--muted) 6%, var(--surface));
    stroke: var(--border-strong);
  }
  .frame.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .hit {
    fill: transparent;
  }
  /* The numbers of the partitions lie on the ribbons, which stay under the pointer. */
  .tag rect {
    fill: var(--surface);
  }
  .tag text {
    font-size: var(--t1);
    font-weight: 600;
    fill: var(--text);
  }
  .m {
    fill: var(--muted);
  }
  .b {
    fill: var(--text);
    font-weight: 600;
  }
  .rk {
    fill: var(--muted);
    font-size: var(--t1);
    font-weight: 600;
  }
  .prod {
    fill: var(--text);
    font-size: var(--t1);
  }
  .pt {
    font-size: var(--t1);
    font-weight: 500;
  }
  .n .m,
  g > .m {
    font-size: var(--t1);
  }
  .ret:not(.ok) {
    font-weight: 600;
  }
  .down {
    fill: var(--bad);
  }
  .nb {
    fill: #fff;
  }
  .cell {
    fill: var(--series-2);
  }
  .cell.warn {
    fill: var(--warn);
  }
  .cell.bad {
    fill: var(--bad);
  }
  .cell.idle {
    fill: none;
    stroke: var(--disk);
    stroke-dasharray: 3 3;
  }
  .cell.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .none {
    fill: none;
    stroke: var(--disk);
    stroke-dasharray: 3 3;
  }
  .end.ok {
    fill: var(--series-2);
  }
  .end.warn {
    fill: var(--warn);
  }
  .end.bad {
    fill: var(--bad);
  }
  .cell.unknown {
    fill: var(--disk);
  }
  .end.unknown {
    fill: var(--disk);
  }
  .ret.unknown {
    fill: var(--muted);
  }
  .ret.ok {
    fill: var(--muted);
  }
  .ret.warn {
    fill: var(--warn);
  }
  .ret.bad {
    fill: var(--bad);
  }
  .lost-box rect {
    fill: none;
    stroke: var(--disk);
    stroke-dasharray: 4 3;
  }
  .rib.lost {
    opacity: 0.7;
  }
  .off,
  .rib.off {
    opacity: 0.12;
  }
  .rib.front {
    opacity: 1;
  }
  .wave {
    fill: none;
    stroke: var(--surface);
    stroke-dasharray: 2 14;
    stroke-linecap: round;
    stroke-width: 1.5;
    opacity: 0.4;
    pointer-events: none;
    animation: run 1s linear infinite;
  }
  @keyframes run {
    to {
      stroke-dashoffset: -16;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .wave {
      animation: none;
    }
  }
</style>
