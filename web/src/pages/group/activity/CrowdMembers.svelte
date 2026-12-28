<script lang="ts">
  // The members of a large group: the machines that say something tall, a layer per member and what is not read in red on top; all the
  // others one line each, in the colour of their lag, one path per colour.
  import { zoomable } from '../zoom.svelte';
  import { lateTone } from '../../../lib/groupHolder';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import type { Cells } from '../../../lib/fil';
  import { fitMiddle } from '../../../lib/fitText';
  import { area, between, type Shape } from '../../../lib/groupDraw';
  import { sizeOf, type Machine, type Member } from '../../../lib/groupModel';
  import { t, tn } from '../../../lib/i18n';
  import { pictos } from '../../../lib/pictos';
  import { tip } from '../../../lib/tip';
  import { reading } from '../../../lib/readout';
  import { heatPaths, memberPlaces } from './crowd';
  import type { Chosen, DayFrame } from './frame';
  import Holes from './Holes.svelte';
  import { band, lagLine, machine, said, when } from './read';
  import Ring from './Ring.svelte';
  import { per } from './say';
  import { zones } from './zones';

  const zoomAt = zoomable();
  let { f, chosen, onpick, lost = false, unjudged = false }: { f: DayFrame; chosen: Chosen | null; onpick: (c: Chosen) => void; lost?: boolean; unjudged?: boolean } = $props();

  const c = $derived(f.crowd!.story);
  const b = $derived(f.crowd!.bands);
  const top = $derived(f.y.members.y);
  const n = $derived(f.model.win.cols);
  const none = $derived(!f.model.members.length);
  const late = $derived(f.model.total.late > 0);
  const places = $derived(memberPlaces({ tall: c.tall.length, thin: c.thin.length, equal: c.equal, machine: b.machine, line: b.line }, top));
  const isMember = (w: Machine | Member): w is Member => 'client' in w;
  const nameOf = (w: Machine | Member) => (isMember(w) ? w.label : w.host);
  const kindOf = (w: Machine | Member): Chosen => (isMember(w) ? { kind: 'member', key: w.id } : { kind: 'host', key: w.host });
  const two = $derived(b.machine >= 30);

  const add = (lists: Cells[]) => Array.from({ length: n }, (_, i) => {
    const v = lists.map((l) => l[i]).filter((x): x is number => x !== null && x !== undefined);
    return v.length ? v.reduce((a, x) => a + x, 0) : null;
  });
  const sums = $derived(c.tall.map((w) => {
    const members = isMember(w) ? [w] : w.members;
    return { w, members, layers: members.map((_, j) => add(members.slice(0, j + 1).map((x) => x.readCells))) };
  }));
  const most = $derived(Math.max(0.001, ...sums.flatMap((s) => [...s.w.producedCells, ...s.w.readCells].map((v) => v ?? 0))));
  const k = $derived((b.machine - (c.equal ? 2 : 5)) / most);
  const rows = $derived(sums.map((s, i) => {
    const y = places.tall[i];
    const base = y + b.machine - 1;
    return { ...s, y, base, plot: { x0: f.x.x0, x1: f.x.xe, base, k } };
  }));

  const heat = $derived(heatPaths(c.thin.map((w, i) => ({ cells: w.partitions ? w.behindCells : null, y: places.thin[i], h: Math.max(0.4, b.line * 0.72) })), f.x.x0, f.x.xe, n));
  const thinRead = (w: Machine | Member) => (i: number) => ({
    when: when(f.model.win, i),
    lines: w.partitions ? [{ colour: 'var(--series-2)', name: nameOf(w), ...said(w.readCells[i], sizeOf(w, 'read', i)) }, lagLine(w.behindCells[i])] : [],
    more: [w.partitions ? '' : `${nameOf(w)}, ${t('gactivity.crowd.noPartition')}`, w.rack ? t('gactivity.members.rack', { rack: w.rack }) : ''].filter(Boolean).join(', '),
  });
  const thinZones = $derived(c.thin.map((w, i) => ({ y0: places.thin[i], y1: places.thin[i] + b.line, read: thinRead(w), pick: () => onpick(kindOf(w)) })));
  const thinEnd = $derived((places.thin.at(-1) ?? 0) + b.line);
  const rest = $derived.by(() => {
    if (!c.thin.length) return null;
    const busy = c.thin.filter((w) => w.partitions);
    const behind = c.thin.filter((w) => w.late).length;
    const count = c.thin.length;
    if (!busy.length) return { first: tn('gactivity.crowd.idle', count), tone: '', second: t('gactivity.crowd.idle.what') };
    const undated = c.thin.reduce((a, w) => a + w.undated, 0);
    const reads = busy.map((w) => w.read).filter((v): v is number => v !== null);
    const who = c.tall.length ? (behind ? 'gactivity.crowd.othersLate' : 'gactivity.crowd.othersOk') : c.alone ? (behind ? 'gactivity.crowd.membersLate' : 'gactivity.crowd.membersOk') : behind ? 'gactivity.crowd.hostsLate' : 'gactivity.crowd.hostsOk';
    const hi = reads.length ? Math.max(...reads) : null;
    // Of an age not known: neither on time nor late.
    if (!behind && undated) return { first: tn(c.alone ? 'gactivity.p.count' : 'gactivity.crowd.members', count), tone: '', second: tn('gactivity.undated', undated) };
    return { first: tn(who, count), tone: behind ? (lateTone({ late: behind, behind: Math.max(0, ...c.thin.map((w) => w.behind ?? 0)) }) ?? 'bad') : 'ok', second: hi === null ? '' : t('gactivity.crowd.rate', { lo: per(Math.min(...reads), hi), hi: per(hi) }) };
  });
  const mid = $derived(((places.thin[0] ?? 0) + thinEnd) / 2);

  const WIDE = '600 13px sans-serif';
</script>

{#snippet shapes(list: Shape[], fill: string, stroke: string, width: number, opacity = 1, curve?: string)}
  {#each list as s, i (i)}
    <path d={s.fill} fill={`url(#${fill})`} {opacity} />
    <path data-curve={curve} d={s.line} fill="none" stroke={stroke} stroke-width={width} stroke-linejoin="round" />
  {/each}
{/snippet}

<g data-testid="activity-members" data-anchor="membres">
<text class="b" x="14" y={top + 11}>{t('gactivity.members')}</text>
{#if lost}
  <rect class="none unknown" data-testid="activity-unknown" x={f.x.x0} y={top} width={Math.max(0, f.x.xn - f.x.x0)} height="46" rx="9" />
  <text class="m" x={(f.x.x0 + f.x.xn) / 2} y={top + 28.5} font-size="15" text-anchor="middle">{t('gactivity.top.membersUnknownVerdict')}, {t('gactivity.top.coordLost')}</text>
{:else if none}
  {@const centre = (f.x.x0 + f.x.xn) / 2}
  <rect class="none" class:unknown={unjudged} x={f.x.x0} y={top} width={Math.max(0, f.x.xn - f.x.x0)} height="46" rx="9" />
  <svg class="picto" x={centre - 74} y={top + 10} width="26" height="26" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.people}</svg>
  <text class="b" class:bad={!unjudged} class:m={unjudged} x={centre - 38} y={top + 28.5} font-size="15">{t('gactivity.members.none')}</text>
{:else}
  <text class="m" x={f.x.x0 + 5} y={top + 11}>{t(c.alone ? 'gactivity.crowd.each' : 'gactivity.members.what')}</text>
  <text class="m" x={f.x.v1} y={top + 11} text-anchor="end">{t(late ? 'gactivity.members.head.late' : 'gactivity.members.head')}</text>
  {#each rows as r, i (i)}
    {@const choice = kindOf(r.w)}
    {@const on = chosen?.kind === choice.kind && chosen.key === choice.key}
    {@const name = nameOf(r.w)}
    {@const middle = r.y + b.machine / 2}
    <DrawPick data-testid="activity-pick" data-kind={choice.kind} data-key={choice.key} label={t(isMember(r.w) ? 'gactivity.pick.member' : 'gactivity.pick.host', { name })} pressed={on} zoom={zoomAt(choice, f.x.l - 4, r.y + 8)} onpick={() => onpick(choice)}>
      <Ring y={r.y - (c.equal ? 0 : 2)} h={b.machine + (c.equal ? 0.5 : 4)} w={f.w} {on} />
      <g use:tip={[name, r.w.rack ? t('gactivity.members.rack', { rack: r.w.rack }) : ''].filter(Boolean).join('\n')}>
        <svg class="picto" x="14" y={middle - (two ? 15 : 7)} width={two ? 16 : 13} height={two ? 16 : 13} viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html isMember(r.w) ? pictos.people : pictos.host}</svg>
        <text class="b" x={two ? 35 : 32} y={two ? middle - 2 : middle + 4.5}>{fitMiddle(name, f.x.l - 39, WIDE)}</text>
        {#if two}<text class="m" x="35" y={middle + 14} font-size="12">{fitMiddle(isMember(r.w) ? tn('gfilter.partitions', r.w.partitions) : r.w.rack ? t('gactivity.members.rack', { rack: r.w.rack }) : '', f.x.l - 39, '12px sans-serif')}</text>{/if}
      </g>
      <g use:reading={band(f, n, machine(f, r.w, r.members, r.w.producedCells))}>
        <rect class="hold" x={f.x.x0} y={r.y} width={Math.max(0, f.x.xe - f.x.x0)} height={b.machine} />
        {@render shapes(between(r.layers.at(-1)!, r.w.producedCells, r.plot), 'gd-unread', 'var(--bad)', 1.5)}
        <!-- From the top layer down, so that each lower one is drawn over. -->
        {#each r.layers.map((cells, j) => ({ cells, member: r.members[j], j })).reverse() as layer (layer.j)}
          <g data-testid="activity-layer" data-member={layer.member.id}>
            {@render shapes(area(layer.cells, r.plot), 'gd-read-up', 'var(--series-2)', two ? 1.25 : 1, layer.j ? 0.55 : 0.9, layer.member.id)}
          </g>
        {/each}
      </g>
      <Holes cells={r.w.producedCells} x0={f.x.x0} x1={f.x.xe} y={r.y} h={b.machine - 1} />
      {#if f.ahead}
        {#if r.w.read !== null}<line class="ahead read" x1={f.x.xn} x2={f.x.x1} y1={r.base - r.w.read * k} y2={r.base - r.w.read * k} />{/if}
        {#if r.w.late && r.w.produced !== null}<line class="ahead unread" x1={f.x.xn} x2={f.x.x1} y1={r.base - r.w.produced * k} y2={r.base - r.w.produced * k} />{/if}
      {/if}
      {#if !isMember(r.w)}<text x={f.x.v0} y={middle + 4.5}>{tn('gactivity.crowd.members', r.members.length)}</text>{/if}
      <text class="b {lateTone(r.w) ?? ''}" x={f.x.v1} y={middle + 4.5} text-anchor="end">{r.w.late ? `${per(r.w.read)} / ${per(r.w.produced)}` : per(r.w.read)}</text>
    </DrawPick>
  {/each}
  {#if rest}
    {#each heat as p (p.paint)}<path d={p.d} fill={p.paint} />{/each}
    <rect class="zone" x={f.x.x0} y={places.thin[0]} width={Math.max(0, f.x.xe - f.x.x0)} height={thinEnd - places.thin[0]} use:zones={{ f, n, list: thinZones }} data-testid="activity-thin" />
    <text class="b" class:bad={rest.tone === 'bad'} class:warn={rest.tone === 'warn'} class:ok={rest.tone === 'ok'} x={f.x.v0} y={thinEnd - places.thin[0] >= 32 ? mid - 3 : mid + 4.5}>{rest.first}</text>
    {#if thinEnd - places.thin[0] >= 32}<text class="m" x={f.x.v0} y={mid + 14}>{rest.second}</text>{/if}
  {/if}
{/if}
</g>

<style>
  .hold {
    fill: transparent;
  }
  .none {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 1.5;
    stroke-dasharray: 6 5;
  }
  .zone {
    fill: transparent;
    cursor: pointer;
  }
  text.ok {
    fill: var(--ok-ink);
  }
  .ahead {
    stroke-width: 1.5;
    stroke-dasharray: 4 4;
  }
  .ahead.read {
    stroke: var(--series-2);
  }
  .ahead.unread {
    stroke: var(--bad);
  }
  .picto :global(.k) {
    stroke: var(--pic-line);
  }
  .picto :global(.w) {
    fill: var(--pic-paper);
  }
  .picto :global(.i) {
    fill: var(--pic-line);
  }
  .picto :global(.a) {
    stroke: var(--pic-paper);
    stroke-width: 1.8;
  }
  .none.unknown {
    stroke: var(--muted);
  }
  text.warn {
    fill: var(--warn-ink);
  }
</style>
