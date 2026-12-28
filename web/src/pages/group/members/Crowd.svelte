<script lang="ts">
  // The drawing of a large consumer group: a band per rack, a line per member against the fair share, the brokers at the left. The bars of
  // a paint are one path; one transparent zone finds what is under the pointer, and one stop of the keyboard walks the machines and members.
  import { zoomable } from '../zoom.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import type { Chosen } from '../../../lib/groupChoice';
  import type { Member } from '../../../lib/groupModel';
  import { rated } from '../../../lib/groupBytes';
  import { count, DASH, list, part, per } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { hit, worthOf, type Crowd, type Pick } from './crowd';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import { pastOnly, shareOfLag, type GroupModel } from '../../../lib/groupModel';
  import type { Base, Work } from './work';

  const zoomAt = zoomable();
  let {
    c,
    model,
    work,
    base,
    chosen,
    behindEpoch,
    stuck,
    value,
    href,
    onpick,
    onvoid,
  }: {
    c: Crowd;
    model: GroupModel;
    work: Work;
    base: Base;
    chosen: Chosen | null;
    behindEpoch: Set<string>;
    stuck: Map<string, import('./frame').Stuck>;
    value: (m: Member) => string;
    href: (id: number) => string;
    onpick: (c: Chosen) => void;
    /** A click in the empty of the zone, which lies over the whole drawing under a button. */
    onvoid: () => void;
  } = $props();

  const kip = $derived(work.epoch !== null);
  const rackName = (rack: string | null) => (rack === null ? t('gmembersTab.noRack') : t('gmembersTab.rack', { rack }));
  const cut = (text: string, room: number, bold = false) => fitMiddle(text, room, `${bold ? 600 : 400} 13px sans-serif`);
  const percent = (v: number | null) => (v === null ? DASH : part(v, 1));
  const tight = $derived(model.brokers.some((b) => b.partitions > 99));

  // ── what a band says: on a narrow drawing only the load
  function bandSaid(b: Crowd['bands'][number]) {
    const what = c.single ? tn('gmembersTab.crowd.alone', b.machines, { stem: c.stem }) : `${tn('gmembersTab.top.machines', b.machines)} · ${tn('gmembersTab.top.members', b.members)}`;
    return `${what} · ${t(base === 'messages' ? 'gmembersTab.load' : 'gmembersTab.crowd.share', { p: percent(b.load) })}`;
  }

  function head(p: Crowd['panels'][number]) {
    const m = p.machine;
    const load = percent(base === 'messages' ? (!m.partitions ? 0 : m.produced === null || !model.total.produced ? null : m.produced / model.total.produced) : m.partitions / Math.max(1, model.total.partitions));
    const share = p.bad ? shareOfLag(m, model.total) : null;
    const late = share === null ? null : t('gmembersTab.late', { p: percent(share) });
    const room = p.w - 37 - 6;
    const told = late !== null && textWidth(m.host || DASH, '600 13px sans-serif') + textWidth(late, '600 13px sans-serif') + 12 <= room;
    const aside = told ? late : load;
    return { name: cut(m.host || DASH, room - textWidth(aside, `${told ? 600 : 400} 13px sans-serif`) - 10, true), aside, told };
  }

  const memberSaid = (m: Member, host: string) => {
    const rows = [...new Set([m.client || m.label, host])].join(', ');
    const gives = work.gives.get(m.id) ?? [];
    const waits = work.waits.get(m.id) ?? [];
    const stopped = m.rows.filter((r) => stuck.has(`${r.topic}/${r.partition}`)).length;
    return [
      t('gmembersTab.crowd.member', { member: rows, held: tn('gmembersTab.held', m.partitions), produced: rated(m, 'produced'), read: rated(m, 'read'), lag: m.lag === null ? DASH : pastOnly(m) ? t('glag.state.past') : count(m.lag) }),
      ...(m.leads ? [t('gmembersTab.leader', { member: m.client || m.label })] : []),
      ...(kip && behindEpoch.has(m.id) ? [t('gmembersTab.crowd.epoch', { own: m.epoch ?? DASH, group: work.epoch ?? DASH })] : []),
      ...(gives.length ? [t('gmembersTab.mustGive', { list: list(gives.map((r) => `p${r.partition}`)) })] : []),
      ...(waits.length ? [t('gmembersTab.waitsFor', { list: list(waits.map((r) => `p${r.partition}`)) })] : []),
      ...(stopped ? [tn('group.noAdvance', stopped)] : []),
    ].join('\n');
  };
  const hostSaid = (host: string) => {
    const m = model.machines.find((x) => x.host === host)!;
    return [m.host || DASH, rackName(m.rack), tn('gmembersTab.top.members', m.members.length), tn('gmembersTab.held', m.partitions), t('gmembersTab.crowd.rates', { produced: rated(m, 'produced'), read: rated(m, 'read') })].join('\n');
  };
  const said = (p: Pick) => {
    if (p.kind === 'host') return hostSaid(p.key);
    const line = c.lines.find((l) => l.member.id === p.key)!;
    return memberSaid(line.member, line.host);
  };

  // ── the pointer, and the one stop of the keyboard
  let under = $state<Pick | null>(null);
  let cursor = $state(0);
  let focused = $state(false);
  const at = $derived(c.picks[Math.min(cursor, c.picks.length - 1)]);
  const find = (e: MouseEvent) => {
    const svg = (e.currentTarget as SVGElement).ownerSVGElement!.getBoundingClientRect();
    return hit(c, e.clientX - svg.left, e.clientY - svg.top);
  };
  const choose = (p: Pick | null | undefined) => p && onpick({ kind: p.kind, key: p.key });
  function key(e: KeyboardEvent) {
    const step = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : 0;
    if (step) cursor = (cursor + step + c.picks.length) % c.picks.length;
    else if (e.key === 'Enter' || e.key === ' ') choose(at);
    else return;
    e.preventDefault();
  }
  const ring = (p: Pick) => `${p.kind}:${p.key}`;
  const chosenPick = $derived(chosen ? c.picks.find((p) => p.kind === chosen.kind && p.key === chosen.key) : undefined);

  const fairText = $derived(base === 'messages' ? t('gmembersTab.fair.messages', { v: per(c.fair) }) : tn('gmembersTab.fair.partitions', c.fair, { v: Number.isInteger(c.fair) ? count(c.fair) : per(c.fair) }));
  const headText = $derived(c.single ? t('gmembersTab.crowd.head.alone') : t('gmembersTab.crowd.head.machines'));
  // The field of the filter takes the corner: the fair share is said before it.
  const fairRight = $derived(c.r1 - 188);
  const fairWide = $derived(textWidth(fairText, '600 13px sans-serif'));
  const headRoom = $derived(fairRight - fairWide - 20 - c.r0);
</script>

<text class="m" x="14" y="24">{t('gmembersTab.head.broker')}</text>
<text class="m" x="158" y="24" text-anchor="end">{t('gmembersTab.head.partitions')}</text>
<text class="m" x={c.r0} y="24">{cut(headText, headRoom)}</text>
<line class="fair" x1={fairRight - fairWide - 8} x2={fairRight - fairWide - 8} y1="13" y2="28" />
<text class="b" x={fairRight} y="24" text-anchor="end" data-testid="group-members-fair">{fairText}</text>

<path class="ribbon plain" d={c.ribbons.plain} />
<path class="ribbon late" d={c.ribbons.late} />

{#each c.racks as r, i (i)}
  <rect class="band" x="14" y={r.y0} width="144" height={r.y1 - r.y0} rx="9" />
  <Pic name="rack" x={23} y={r.y0 + 6} size={14} />
  <text class="m" x="43" y={r.y0 + 18}>{fitMiddle(rackName(r.rack), 108, '13px sans-serif')}</text>
  {#each r.boxes as b, j (j)}
    {@const h = b.y1 - b.y0}
    {#if b.broker}
      <a href={href(b.broker.id)} aria-label={t('gmembersTab.brokerLink', { id: b.broker.id })} use:tip={tn('gmembersTab.brokerTip', b.broker.lag ?? 2, { id: b.broker.id, rack: b.broker.rack ?? DASH, held: tn('gmembersTab.held', b.partitions), produced: rated(b.broker, 'produced'), lag: b.broker.lag === null ? DASH : count(b.broker.lag) })}>
        <rect class="box" class:heavy={work.heavy?.id === b.broker.id} x="19" y={b.y0 + 1.5} width="134" height={h - 3} rx="6" />
        <Pic name="broker" x={tight ? 24 : 26} y={b.c - 7} size={14} />
        <text class="b" x={tight ? 42 : 47} y={b.c + 4.5}>{t('gmembersTab.broker', { id: b.broker.id })}{#if !tight}<tspan class="go" dx="4">↗</tspan>{/if}</text>
        <text class="m" x="145" y={b.c + 4.5} text-anchor="end">{b.partitions}</text>
      </a>
    {:else}
      <rect class="box" x="19" y={b.y0 + 1.5} width="134" height={h - 3} rx="6" />
      <text class="b" x="28" y={b.c + 4.5}>{tn('gmembersTab.brokers', r.n)}</text>
      <text class="m" x="145" y={b.c + 4.5} text-anchor="end">{b.partitions}</text>
    {/if}
  {/each}
{/each}

{#each c.bands as b, i (i)}
  <rect class="band" x={c.r0} y={b.y0} width={c.r1 - c.r0} height={b.y1 - b.y0} rx="10" />
  <Pic name="rack" x={c.r0 + 10} y={b.y0 + 5} size={14} />
  <text class="b" x={c.r0 + 30} y={b.y0 + 17}>{rackName(b.rack)}<tspan class="m" dx="8">{cut(bandSaid(b), c.r1 - c.r0 - 44 - textWidth(rackName(b.rack), '600 13px sans-serif'))}</tspan></text>
{/each}

{#each c.panels as p, i (i)}
  {#if p.head}
    {@const info = head(p)}
    <rect class="panel" class:bad={p.bad} class:on={p.on} x={p.x} y={p.y} width={p.w} height={p.h} rx="8" />
    <Pic name="host" x={p.x + 8} y={p.y + 5} size={14} />
    <text class="b" x={p.x + 27} y={p.y + 17}>{info.name}</text>
    <text class={info.told ? 'b bad' : 'm'} x={p.x + p.w - 8} y={p.y + 17} text-anchor="end">{info.aside}</text>
  {:else if p.bad || p.on}
    <rect class="panel" class:bad={p.bad} class:on={p.on} x={p.x} y={p.y + 0.5} width={p.w} height={p.h - 1} rx="6" />
  {/if}
{/each}

<path class="track" d={c.bars.track} />
<path class="track bad" d={c.bars.trackBad} />
<path class="paper" d={c.bars.paper} />
{#each c.lines as l, i (i)}
  {#if l.unread}<path d={l.unread} fill="url(#gd-unread)" />{/if}
{/each}
<path class="paper" d={c.bars.cover} />
{#each c.lines as l, i (i)}
  {#if l.read}<path d={l.read} fill="url(#mem-read)" />{/if}
{/each}
<path class="tick" d={c.bars.tick} />
<path class="edge" d={c.bars.edge} />
<path class="edge late" d={c.bars.edgeLate} />

{#each c.lines as l, i (i)}
  {@const m = l.member}
  <text class={m.partitions ? 'b' : 'm'} x={l.x + c.left} y={l.cy + 4.5}>{cut(c.names.get(m.id) ?? m.label, c.nameW - 4, true)}</text>
  {#if m.leads}<Pic name="crown" x={l.x + 3.5} y={l.cy - 6.5} size={12} />{/if}
  {#if c.single}<text class="m" x={l.x + c.left + c.nameW} y={l.cy + 4.5}>{c.stem.endsWith('.') ? '.' : ''}{l.host.slice(c.stem.length)}</text>{/if}
  <text class={l.late ? 'b bad' : m.partitions && worthOf(m, base) ? '' : 'm'} x={l.x + l.w - (c.single ? 6 : 10)} y={l.cy + 4.5} text-anchor="end">{value(m)}</text>
{/each}

{#each c.lines as l, i (i)}
  {#if l.member.rows.some((r) => stuck.has(`${r.topic}/${r.partition}`))}
    <rect class="stuck" x={l.x + c.bx} y={l.cy - l.size / 2} width={Math.max(8, worthOf(l.member, base) * c.px)} height={l.size} rx="3" fill="url(#gd-stuck)" />
  {/if}
  {#if kip && behindEpoch.has(l.member.id)}
    <rect class="behind" x={l.x + 2} y={l.cy - l.size / 2 - 3} width={l.w - 4} height={l.size + 6} rx="5" />
  {/if}
{/each}

{#each c.fairLines as f, i (i)}
  <line class="halo" x1={f.x} x2={f.x} y1={f.y0} y2={f.y1} />
  <line class="fair" x1={f.x} x2={f.x} y1={f.y0} y2={f.y1} />
{/each}

{#if c.waiting}
  {@const w = c.waiting}
  <rect class="waiting" x={c.r0} y={w.y0} width={c.r1 - c.r0} height={w.y1 - w.y0} rx="10" />
  <Pic name="people" x={c.r0 + 14} y={(w.y0 + w.y1) / 2 - 12} size={24} />
  <text class="b" x={c.r0 + 48} y={(w.y0 + w.y1) / 2 - 3} font-size="15" data-testid="group-members-waiting">{tn('gmembersTab.crowd.waiting', w.members)}</text>
  {#if w.machines}<text class="m" x={c.r0 + 48} y={(w.y0 + w.y1) / 2 + 16}>{tn('gmembersTab.crowd.readNothing', w.machines)}</text>{/if}
{/if}

{#if chosenPick}<rect class="chosen" x={chosenPick.x + 1} y={chosenPick.y} width={chosenPick.w - 2} height={chosenPick.h} rx="6" />{/if}
{#if focused && at}<rect class="ring" x={at.x} y={at.y} width={at.w} height={at.h} rx="6" />{/if}

{#if c.picks.length}
  <g
    role="button"
    tabindex="0"
    aria-label={at ? said(at).replaceAll('\n', ', ') : ''}
    data-testid="group-members-crowd"
    data-at={at ? ring(at) : ''}
    onfocus={() => (focused = true)}
    onblur={() => (focused = false)}
    onkeydown={key}
    onclick={(e) => {
      const p = find(e);
      if (p) choose(p);
      else onvoid();
    }}
    onmousemove={(e) => (under = find(e))}
    onmouseleave={() => (under = null)}
  >
    <rect class="zone" class:over={under} x={c.r0} y="34" width={c.r1 - c.r0} height={c.h - 34} use:tip={under ? said(under) : focused && at ? said(at) : ''} />
  </g>
{/if}
{#if chosen && zoomAt(chosen, 0, 0) && chosenPick}
  <g role="presentation" onclick={(e) => (e.stopPropagation(), onpick(chosen))}><Loupe x={chosenPick.x + chosenPick.w - 2} y={chosenPick.y + 2} /></g>
{/if}

<style>
  .ribbon.plain {
    fill: url(#mem-flux);
    opacity: 0.9;
  }
  .ribbon.late {
    fill: url(#gd-late);
    opacity: 0.9;
  }
  .band {
    fill: url(#mem-back);
    stroke: var(--border-strong);
  }
  .box,
  .panel,
  .waiting {
    fill: var(--surface);
    stroke: var(--border);
  }
  .panel,
  .waiting {
    stroke: var(--border-strong);
  }
  .box.heavy {
    stroke: var(--muted);
    stroke-width: 1.75;
  }
  .panel.on {
    stroke: var(--accent);
    stroke-width: 1.75;
  }
  .panel.bad {
    fill: url(#mem-back-late);
    stroke: var(--bad);
    stroke-width: 2;
  }
  .waiting {
    stroke-dasharray: 6 5;
  }
  .go {
    fill: var(--accent);
  }
  .track {
    fill: color-mix(in srgb, var(--series-1) 9%, var(--surface));
  }
  .track.bad {
    fill: color-mix(in srgb, var(--bad) 11%, var(--surface));
  }
  .paper {
    fill: var(--surface);
  }
  .tick {
    fill: var(--series-2);
  }
  .edge {
    fill: none;
    stroke: color-mix(in srgb, var(--series-2) 75%, transparent);
  }
  .edge.late {
    stroke: var(--bad);
  }
  .halo {
    stroke: var(--surface);
    stroke-width: 3.5;
    opacity: 0.75;
    pointer-events: none;
  }
  .stuck {
    opacity: 0.75;
  }
  .behind {
    fill: none;
    stroke: var(--warn);
    stroke-width: 1.5;
  }
  .fair {
    stroke: var(--text);
    stroke-width: 1.5;
    pointer-events: none;
  }
  .chosen,
  .ring {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
    pointer-events: none;
  }
  .ring {
    stroke-dasharray: 4 3;
  }
  .zone {
    fill: transparent;
  }
  .zone.over {
    cursor: pointer;
  }
  g:focus {
    outline: none;
  }
  a:focus-visible .box {
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
