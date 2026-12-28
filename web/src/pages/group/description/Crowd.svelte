<script lang="ts">
  // The drawing of the Description tab for a large consumer group: `crowd.ts` gives the numbers, this puts them on the page with their
  // words, finds what is under the pointer, walks the named objects with the arrows, and holds the switches of the foot.
  import { zoomable } from '../zoom.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import { nothingProduced, readable } from '../activity/facts';
  import { lateTone } from '../../../lib/groupHolder';
  import Reader from './Reader.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import type { GroupDetail } from '../../../lib/api';
  import { writeChoice, type Chosen } from '../../../lib/groupChoice';
  import { memberName } from '../../../lib/groupFilter';
  import type { Snippet } from 'svelte';
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, DASH, kilo, per, span, when } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { session } from '../../../lib/session.svelte';
  import { brokerHref, leaderView, topologyHref } from '../../../lib/topology';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import Core from './Core.svelte';
  import Zones from './Zones.svelte';
  import { columnsOf, crowd, under, type CrowdWords, type Show, type Under } from './crowd';
  import { paint } from './paint';
  import type { DescriptionPlan } from './plan';

  const zoomAt = zoomable();
  let { model, filter, group, chosen, picked, base, keep, onpick }: { model: GroupModel; filter: Snippet; group: GroupDetail; chosen: Chosen | null; picked: Chosen | null; base: string; keep: (path: string, extra?: Record<string, string | undefined>) => string; onpick: (c: Chosen) => void } = $props();

  const SHOWS = ['late', 'ok', 'crosses', 'idle'] as const;
  const show = $derived(SHOWS.find((s) => s === router.query.get('show')) ?? null);
  const rate = (v: number | null) => (v === null ? DASH : per(v));

  const words: CrowdWords = {
    reads: (m) => (m.late ? t('gdescription.machine.unread', { n: kilo(m.lag) }) : !m.partitions ? t('gdescription.crowd.nothing') : t('gdescription.reads', { v: rate(m.read) })),
    nothing: t('gdescription.crowd.none'),
    member: (m) => t('gdescription.seat.of', { read: rate(m.read), produced: rate(m.produced) }),
    count: (m) => (m.late ? t('gdescription.crowd.lateOf', { n: count(m.late), total: count(m.partitions) }) : tn('gdescription.top.partitions', m.partitions, { count: count(m.partitions) })),
    age: (s) => (s ? span(s) : DASH),
    num: (n) => count(n),
    otherFamilies: (n) => tn('gdescription.crowd.families', n, { count: count(n) }),
    otherTopics: (n) => tn('gdescription.crowd.topics', n, { count: count(n) }),
    otherMembers: (n) => tn('gdescription.top.members', n),
    noRack: t('gdescription.rackUnknown'),
    rack: (r) => t('gdescription.rack', { rack: r }),
    topics: t('gdescription.crowd.head.topics'),
    late: t('gdescription.crowd.head.late'),
    oldest: t('gdescription.crowd.head.age'),
  };

  const coordinator = $derived(group.roles?.coordinator);
  let wide = $state(0);
  let tall = $state(0);
  const leader = $derived(leaderView(group.roles));
  /** The lines that `Core` writes under what the group reads: the way of the messages starts below them. */
  const said = $derived(leader.kind !== 'unknown' || !model.members.length ? 0 : leader.reason === 'no_stream' && session.info?.super ? 2 : 1);
  const plan = $derived(crowd({ model, w: Math.max(900, wide), h: tall, chosen, show, coordinator: !!coordinator, words, said }));
  type Plan = typeof plan;
  const columns = $derived(columnsOf(Math.max(900, wide)));
  const lost = $derived(!model.members.length && !!group.coord_lost);
  /** What `Core` reads of the plan of the ordinary drawing. */
  const coreOf = (p: Plan) => ({ core: p.core, coordinator: p.coordinator && coordinator ? { ...p.coordinator, broker: coordinator } : null, nobody: p.nobody, reader: p.reader, idle: nothingProduced(model.rows), lost }) as unknown as DescriptionPlan;

  const colour = (rack: string | null) => paint(rack, model.racks);
  const rackAt = (i: string) => (i === 'n' ? 'var(--rack-n)' : `var(--rack-${Number(i) + 1})`);
  const AGES = ['var(--hm-a19)', 'var(--hm-a26)', 'var(--hm-a33)', 'var(--hm-a39)'];
  const fill = (key: string) => {
    const k = key.split('-')[0];
    if (k[0] === 'u') return 'color-mix(in srgb, var(--muted) 30%, var(--surface))';
    return k[0] === 'a' ? AGES[Number(k[1])] : `color-mix(in srgb, ${rackAt(k[1])} 34%, var(--surface))`;
  };

  let hover = $state.raw<{ o: Under; x: number; y: number } | null>(null);
  let stop = $state(0);
  let focused = $state(false);
  function at(p: Plan, e: MouseEvent) {
    // The zone starts under the heads of the drawing.
    const r = (e.currentTarget as SVGElement).getBoundingClientRect();
    const x = e.clientX - r.left, y = e.clientY - r.top + p.top;
    const o = under(p, x, y);
    return o ? { o, x, y } : null;
  }
  function keys(p: Plan, e: KeyboardEvent) {
    const step = e.key === 'ArrowDown' || e.key === 'ArrowRight' ? 1 : e.key === 'ArrowUp' || e.key === 'ArrowLeft' ? -1 : 0;
    if (step && p.stops.length) {
      e.preventDefault();
      stop = (stop + step + p.stops.length) % p.stops.length;
    } else if ((e.key === 'Enter' || e.key === ' ') && p.stops[stop]) {
      e.preventDefault();
      onpick(p.stops[stop].chosen);
    }
  }

  /** The words of what is under the pointer. */
  function bubble(o: Under): string[] {
    if (o.row) {
      const r = o.row;
      return [`${r.topic} · p${r.partition}`, [r.leader === null ? '' : t('gdescription.crowd.broker', { id: r.leader }), r.rack ?? t('gdescription.rackUnknown')].filter(Boolean).join(' · '), r.host ?? t('gdescription.chip.nobody'), r.late ? span(r.behind) : ''];
    }
    if (o.kind === 'host') {
      const m = model.machines.find((x) => x.host === o.key);
      return m ? [m.host, words.reads(m), tn('gdescription.top.partitions', m.partitions, { count: count(m.partitions) })] : [];
    }
    if (o.kind === 'member') {
      const m = model.members.find((x) => x.id === o.key);
      return m ? [memberName(m.client, m.id), words.member(m), words.count(m)] : [];
    }
    const of = model.topics.filter((x) => (o.kind === 'family' ? x.family === o.key : x.name === o.key));
    const n = of.reduce((a, x) => a + x.partitions, 0);
    return [o.key, tn('gdescription.top.partitions', n, { count: count(n) })];
  }
  const chosenBox = (p: Plan) => (picked && (picked.kind === 'family' || picked.kind === 'topic') ? p.rows.find((r) => r.kind === picked.kind && r.key === picked.key) : undefined);

  // ── the foot: what the signs mean; each of the first four also sets the rest aside
  const late = $derived(model.past ? model.total.late : model.rows.filter((r) => r.late).length);
  const undated = $derived(model.past ? 0 : model.total.undated);
  const cross = $derived(model.rows.some((r) => !r.rack || !r.hostRack) ? null : model.rows.filter((r) => r.member && r.rack !== r.hostRack).length);
  const idle = $derived(model.members.filter((m) => !m.partitions).length);
  const switches = $derived([
    { id: 'late' as Show, text: t('gdescription.crowd.late'), n: count(late), off: !late || !!model.past },
    { id: 'ok' as Show, text: t('gdescription.crowd.ok'), n: model.past ? DASH : count(model.rows.length - late - undated), off: !!model.past },
    { id: 'crosses' as Show, text: t('gdescription.crowd.crosses'), n: cross === null ? DASH : count(cross), off: !cross },
    ...(idle ? [{ id: 'idle' as Show, text: t('gdescription.crowd.idle'), n: count(idle), off: false }] : []),
  ]);
  const toggle = (id: Show) => router.set({ show: show === id ? null : id }, false);
</script>

<div class="crowd">
  <div class="drawing" bind:clientWidth={wide} bind:clientHeight={tall}>
    <!-- The one field stands over the consumer group, on the line of the heads: what it keeps, it keeps on both sides. -->
    <div class="over" style:width="{columns.g1}px" style:--field="{columns.g1 - columns.g0}px">{@render filter()}</div>
    <DrawBox label={t('gdescription.label')} minH={420}>
      {#snippet children()}
        {@const p = plan}
        {@const ring = focused ? p.stops[Math.min(stop, p.stops.length - 1)] : undefined}
        {@const sel = chosenBox(p)}
        {@const glass = picked && zoomAt(picked, 0, 0) ? p.stops.find((s) => s.chosen.kind === picked.kind && s.chosen.key === picked.key) : undefined}
        <defs>
          <linearGradient id="gpc-fan" x1="0" x2="1"><stop offset="0" class="grey" stop-opacity="0.12" /><stop offset="1" class="grey" stop-opacity="0.34" /></linearGradient>
          <linearGradient id="gpc-fan2" x1="0" x2="1"><stop offset="0" class="grey" stop-opacity="0.34" /><stop offset="1" class="grey" stop-opacity="0.14" /></linearGradient>
          {#each ['0', '1', '2', 'n'] as i (i)}
            <linearGradient id="gpc-x{i}" x1="0" x2="1"><stop offset="0" style:stop-color={rackAt(i)} stop-opacity="0.95" /><stop offset="1" style:stop-color={rackAt(i)} stop-opacity="0.6" /></linearGradient>
          {/each}
          {#each AGES as c, i (i)}
            <linearGradient id="gpc-a{i}" gradientUnits="userSpaceOnUse" x1={p.x.l1} x2={p.x.r0} y1="0" y2="0"><stop offset="0" style:stop-color={c} stop-opacity="0.95" /><stop offset="0.5" style:stop-color={c} stop-opacity="0.5" /><stop offset="1" style:stop-color={c} stop-opacity="0.95" /></linearGradient>
          {/each}
        </defs>
        {#each p.rects as r, i (i)}
          {#if r.kind === 'lane' || r.kind === 'band'}
            <rect x={r.x0} y={r.y0} width={r.x1 - r.x0} height={r.y1 - r.y0} rx={r.rx} style:fill={colour(r.rack ?? null)} opacity="0.08" />
          {:else if r.kind === 'edge'}
            <rect x={r.x0} y={r.y0} width={r.x1 - r.x0} height={r.y1 - r.y0} rx={r.rx} style:fill={colour(r.rack ?? null)} opacity="0.75" />
          {:else if r.kind === 'rule'}
            <path class="rule" d={`M${r.x0} ${r.y0}H${r.x1}`} />
          {:else}
            <rect class={r.kind} class:late={r.late} class:warn={r.warn} class:on={r.on} class:dim={r.dim} x={r.x0} y={r.y0} width={r.x1 - r.x0} height={r.y1 - r.y0} rx={r.rx} data-testid={r.kind === 'machine' ? 'group-sankey-machine' : undefined} />
          {/if}
        {/each}
        {#if p.nobody}
          <rect class="nobody" class:unknown={lost} x={p.nobody.x0} y={p.nobody.y0} width={p.nobody.x1 - p.nobody.x0} height={p.nobody.y1 - p.nobody.y0} rx="12" />
          {@const cx = (p.nobody.x0 + p.nobody.x1) / 2}
          {@const cy = (p.nobody.y0 + p.nobody.y1) / 2}
          <Pic name="people" x={cx - 22} y={cy - 64} size={44} />
          <text class={lost ? 'm' : 'b bad'} x={cx} y={cy + 10} font-size="18" text-anchor="middle">{t(lost ? 'gdescription.top.unknown' : 'gdescription.nobody')}</text>
          {@const advanced = model.rows.reduce((a, r) => Math.max(a, r.lastAdvance ?? 0), 0)}
          {#if advanced && !lost}<text class="m" x={cx} y={cy + 34} text-anchor="middle">{t('gdescription.nobody.last', { d: span(model.now - advanced) })}</text>{/if}
          {#if lost}<text class="m" x={cx} y={cy + 34} text-anchor="middle">{t('gdescription.top.coordLost')}</text>{/if}
          {@const left = readable(model.total)}
          {#if left}<text class="m" x={cx} y={cy + 54} text-anchor="middle">{tn('gdescription.nobody.readable', left, { n: count(left) })}</text>{/if}
        {/if}
        {#if p.reader}
          <Reader box={p.reader} {model} part="back" {onpick} />
          <Reader box={p.reader} {model} part="front" {onpick} />
        {/if}
        <Core p={coreOf(p)} {model} {group} part="back" chosen={picked === null && !model.members.length} brokerLink={(id) => brokerHref(keep, base, id)} topology={(id) => topologyHref(keep, base, { side: 'brokers', pick: String(id) })} />
        {#each p.ribbons as r, i (i)}
          <path class:edged={r.edged} d={r.d} fill="url(#gpc-{r.paint})" opacity={r.op} />
        {/each}
        {#if p.nobody && !lost}<path class="cut" d={`M${(p.x.g0 + p.x.g1) / 2 + 2} ${p.core.waist[0] - 6}V${p.core.waist[1] + 6}`} />{/if}
        {#each Object.entries(p.paths) as [key, d] (key)}
          <path {d} style:fill={fill(key)} opacity={key.endsWith('-d') ? 0.18 : 1} />
        {/each}
        {#each p.chips as c, i (i)}
          <rect x={c.x} y={c.y} width={c.w} height={c.h} rx="5" style:fill={fill(c.paint)} style:stroke={c.paint.startsWith('a') ? fill(c.paint) : rackAt(c.paint[1])} opacity={c.paint.endsWith('-d') ? 0.18 : 1} />
          <text class="b" class:onAge={c.paint.startsWith('a')} x={c.x + c.w / 2} y={c.y + c.h / 2 + 4.2} font-size="12" text-anchor="middle">{c.label}</text>
        {/each}
        {#each p.pics as q, i (i)}
          {#if q.name === 'crown'}<circle class="paper" cx={q.x + q.size / 2 + 3} cy={q.y + q.size / 2} r="9" />{/if}
          <Pic name={q.name} x={q.x} y={q.y} size={q.size} />
        {/each}
        {#each p.labels as l, i (i)}
          <text class={l.cls} x={l.x} y={l.y} font-size={l.size} text-anchor={l.end ? 'end' : 'start'}>{l.text}</text>
        {/each}
        {#if p.lateAt}<text class="b {lateTone(model.total) ?? 'bad'}" x={p.lateAt.x} y={p.lateAt.y}>{t('gdescription.crowd.lateCount', { n: count(late) })}</text>{/if}
        <text class="b" x={p.x.l0} y="22" data-testid="group-sankey-topic">{tn('gdescription.crowd.head.count', model.topics.length, { count: count(model.topics.length) })}<tspan class="m">{p.rows.length === 1 ? ` · ${model.topics[0]?.name ?? ''}` : p.by === 'family' ? t('gdescription.crowd.head.family') : ''}</tspan></text>
        {#if !p.nobody && !p.reader}<text class="b" x={p.x.r0} y="22">{tn('gdescription.top.machines', model.machines.length)}<tspan class="m">, {tn('gdescription.top.members', model.members.length)}</tspan></text>{/if}
        {#if sel}<rect class="ring" x={sel.x0 - 4} y={sel.y0} width={sel.x1 - sel.x0 + 8} height={sel.y1 - sel.y0} rx="6" />{/if}
        <!-- One zone takes the pointer and the keyboard: the object is found by its coordinates. -->
        <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
        <rect class="zone" x="0" y={p.top} width={p.w} height={Math.max(0, p.h - p.top)} tabindex="0" role="application" aria-label={ring ? bubble(ring.chosen).filter(Boolean).join(', ') : t('gdescription.label')} data-testid="group-crowd-zone"
          onpointermove={(e) => (hover = at(p, e))}
          onpointerleave={() => (hover = null)}
          onclick={(e) => {
            const found = at(p, e);
            // A thing taken is not a click in the empty of the drawing.
            if (found) e.stopPropagation(), onpick({ kind: found.o.kind, key: found.o.key });
          }}
          onfocus={(e) => (focused = e.currentTarget.matches(':focus-visible'))}
          onblur={() => (focused = false)}
          onkeydown={(e) => ((focused = true), keys(p, e))} />
        {#if ring}<rect class="ring" x={ring.x0} y={ring.y0} width={ring.x1 - ring.x0} height={ring.y1 - ring.y0} rx="6" />{/if}
        {#if glass}
          <g role="presentation" onclick={(e) => (e.stopPropagation(), onpick(glass.chosen))}><Loupe x={glass.x1 - 2} y={glass.y0 + 2} /></g>
        {/if}
        <Zones x={[14, p.x.l1, p.x.r0, p.x.r1]} top={p.top} foot={p.h - 8} />
        <!-- The coordinator and its links stay over the zone. -->
        <Core p={coreOf(p)} {model} {group} part="front" chosen={picked === null && !model.members.length} brokerLink={(id) => brokerHref(keep, base, id)} topology={(id) => topologyHref(keep, base, { side: 'brokers', pick: String(id) })} />
        {#if hover}
          {@const said = bubble(hover.o).filter(Boolean)}
          {@const bw = Math.min(p.w - 8, Math.max(...said.map((s) => s.length), 1) * 7.4 + 16)}
          {@const bx = Math.max(4, Math.min(p.w - bw - 4, hover.x + 12))}
          {@const by = Math.max(4, Math.min(p.h - said.length * 17 - 14, hover.y + 14))}
          <g class="bubble" data-testid="group-crowd-bubble">
            <rect x={bx} y={by} width={bw} height={said.length * 17 + 10} rx="6" />
            {#each said as s, i (i)}<text class={i ? 'm' : 'b'} x={bx + 8} y={by + 18 + i * 17}>{s}</text>{/each}
          </g>
        {/if}
      {/snippet}
    </DrawBox>
  </div>
  <div class="foot" data-testid="group-crowd-foot">
    {#each switches as s (s.id)}
      <button type="button" class="chip" aria-pressed={show === s.id} disabled={s.off && show !== s.id} onclick={() => toggle(s.id)} data-testid={`group-crowd-show-${s.id}`}>
        <svg width="14" height="12" aria-hidden="true">
          {#if s.id === 'late'}<rect width="12" height="12" rx="2.5" style:fill={AGES[2]} />
          {:else if s.id === 'ok'}{#each [0, 1, 2] as i (i)}<rect x={i * 5} width="4" height="12" rx="1.5" style:fill={fill(`r${i}`)} />{/each}
          {:else if s.id === 'crosses'}<path d="M0 1c6 0 7 3 14 3v7c-7 0-8-3-14-3z" style:fill={rackAt('0')} />
          {:else}<rect x="0.5" y="0.5" width="13" height="11" rx="3" fill="none" style:stroke="var(--border-strong)" stroke-dasharray="2 2" />{/if}
        </svg>
        {s.text} <b>{s.n}</b>
      </button>
    {/each}
    <span class="keys">
      {#if undated}<span data-testid="group-crowd-undated"><svg width="12" height="12" aria-hidden="true"><rect x="0.5" y="0.5" width="11" height="11" rx="2.5" style:fill={fill('un')} /></svg>{tn('gdescription.top.undated', undated)}</span>{/if}
      <span><svg width="12" height="12" aria-hidden="true"><rect x="0.5" y="0.5" width="11" height="11" rx="2.5" style:fill={fill('r0')} style:stroke={rackAt('0')} /></svg>{tn('gdescription.crowd.square', plan.u.of, { count: count(plan.u.of) })}</span>
      {#if !model.past && late}<span><svg width="64" height="12" aria-hidden="true">{#each AGES as c, i (i)}<rect x={i * 16} width="16" height="12" style:fill={c} />{/each}</svg>{t('gdescription.crowd.ages')}</span>{/if}
      {#if model.members.some((m) => m.leads)}<span><svg width="16" height="16" aria-hidden="true"><Pic name="crown" x={0} y={0} size={16} /></svg>{t('gdescription.sign.leaderShort')}</span>{/if}
    </span>
  </div>
</div>

<style>
  .edged {
    stroke: var(--surface);
    stroke-width: 0.7;
    stroke-opacity: 0.55;
  }
  .crowd {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    height: 100%;
  }
  .drawing {
    position: relative;
    display: flex;
    flex: 1 1 0;
    flex-direction: column;
    min-height: 420px;
  }
  .foot,
  .keys,
  .keys > span,
  .chip {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .over {
    position: absolute;
    z-index: 1;
    top: 3px;
    left: 0;
    display: flex;
    justify-content: flex-end;
    pointer-events: none;
  }
  .over > :global(*) {
    pointer-events: auto;
  }
  /* The field is as wide as the consumer group; what is said of the reading stands at its left. */
  .over :global(.field) {
    flex: 0 0 var(--field);
    width: var(--field);
  }
  .foot {
    width: calc(100% - 28px);
    margin: 0 auto var(--s2);
    flex-wrap: wrap;
    font-size: var(--t2);
  }
  .keys {
    gap: var(--s3);
    margin-left: auto;
    color: var(--muted);
  }
  .chip {
    min-height: 26px;
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    box-shadow: none;
    color: var(--text);
    font-size: var(--t2);
  }
  .chip[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .chip:disabled {
    opacity: 0.55;
  }
  .paper {
    fill: var(--surface);
  }
  .grey {
    stop-color: var(--muted);
  }
  .rule {
    stroke: var(--border);
  }
  .machine,
  .member {
    fill: var(--surface);
    stroke: var(--border);
  }
  .idle {
    fill: none;
    stroke: var(--border-strong);
    stroke-dasharray: 2 2;
  }
  .machine.late {
    fill: color-mix(in srgb, var(--bad) 7%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .machine.on,
  .member.on,
  .idle.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .dim {
    opacity: 0.3;
  }
  .nobody {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 2;
    stroke-dasharray: 6 5;
  }
  .cut {
    stroke: var(--bad);
    stroke-width: 5;
    stroke-linecap: round;
  }
  .ring {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
    pointer-events: none;
  }
  .zone {
    fill: transparent;
    cursor: pointer;
    outline: none;
  }
  .bubble {
    pointer-events: none;
  }
  .bubble rect {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  text.onAge {
    fill: #fff;
  }
  .nobody.unknown {
    stroke: var(--muted);
  }
  .machine.late.warn {
    fill: color-mix(in srgb, var(--warn) 9%, var(--surface));
    stroke: var(--warn);
  }
  text.warn {
    fill: var(--warn-ink);
  }
</style>
