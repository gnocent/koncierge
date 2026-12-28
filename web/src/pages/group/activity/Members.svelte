<script lang="ts">
  // One row per machine, one layer per member in it: what they read, and on top in red what is produced for them and not read.
  import { zoomable } from '../zoom.svelte';
  import { lateTone } from '../../../lib/groupHolder';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import type { Cells } from '../../../lib/fil';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { area, between, type Shape } from '../../../lib/groupDraw';
  import type { Machine } from '../../../lib/groupModel';
  import { t, tn } from '../../../lib/i18n';
  import { pictos } from '../../../lib/pictos';
  import { tip } from '../../../lib/tip';
  import { reading } from '../../../lib/readout';
  import type { Chosen, DayFrame } from './frame';
  import Holes from './Holes.svelte';
  import { band, machine } from './read';
  import Ring from './Ring.svelte';
  import { per } from './say';

  const zoomAt = zoomable();
  let { f, chosen, onpick, lost = false, unjudged = false }: { f: DayFrame; chosen: Chosen | null; onpick: (c: Chosen) => void; lost?: boolean; unjudged?: boolean } = $props();

  const h = $derived(f.layout.machine);
  const none = $derived(!f.model.members.length);
  const late = $derived(f.model.total.late > 0);
  const n = $derived(f.model.win.cols);
  const fastest = $derived(Math.max(0, ...f.model.members.map((m) => m.read ?? 0)));

  const add = (lists: Cells[]) => Array.from({ length: n }, (_, i) => {
    const v = lists.map((l) => l[i]).filter((x): x is number => x !== null && x !== undefined);
    return v.length ? v.reduce((a, x) => a + x, 0) : null;
  });
  const sums = $derived(
    f.model.machines.slice(0, f.layout.machines).map((m: Machine) => {
      const layers = m.members.map((_, j) => add(m.members.slice(0, j + 1).map((x) => x.readCells)));
      const ok = add(m.rows.filter((r) => !r.past).map((r) => r.producedCells));
      const all = add(m.rows.map((r) => r.producedCells));
      return { m, layers, ok, all, past: m.rows.some((r) => r.past) };
    }),
  );
  // One scale for every machine.
  const most = $derived(Math.max(0, ...sums.flatMap((s) => [...s.all, ...(s.layers.at(-1) ?? [])].map((v) => v ?? 0))));
  const k = $derived((h - 5) / (most || 1));
  const top = $derived(f.y.members.y);
  const rows = $derived(
    sums.map((s, i) => {
      const y = top + 18 + i * (h + 5);
      const base = y + h - 1;
      const plot = { x0: f.x.x0, x1: f.x.xe, base, k };
      return { ...s, y, base, plot };
    }),
  );
  const names = $derived(f.model.cut || !f.story.spell?.since || f.axis.x(f.story.spell.since) >= f.x.x0 + 250 ? f.x.x0 : f.axis.x(f.story.spell.until ?? f.story.spell.since) + 5);

  const room = $derived(f.x.v1 - f.x.v0);
  const WIDE = '600 13px sans-serif';
</script>

{#snippet shapes(list: Shape[], fill: string, stroke: string, width: number, opacity = 1, curve?: string)}
  {#each list as s (s.line)}
    <path d={s.fill} fill={`url(#${fill})`} {opacity} />
    <path data-curve={curve} d={s.line} fill="none" stroke={stroke} stroke-width={width} stroke-linejoin="round" />
  {/each}
{/snippet}

<g data-testid="activity-members" data-anchor="membres">
<text class="b" x="14" y={top + 11}>{t('gactivity.members')}</text>
{#if f.model.manual && !none}
  <!-- Kafka knows nobody here: the band says so, where the machines would be. -->
  {@const centre = (f.x.x0 + f.x.xn) / 2}
  <rect class="none undeclared" data-testid="activity-undeclared" x={f.x.x0} y={top} width={Math.max(0, f.x.xn - f.x.x0)} height="46" rx="9" />
  <svg class="picto" x={centre - 152} y={top + 10} width="26" height="26" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.people}</svg>
  <text class="b" x={centre - 116} y={top + 21} font-size="15">{t('gd.undeclared')}</text>
  <text class="m" x={centre - 116} y={top + 37}>{t('gactivity.members.undeclared.how')}</text>
  <text class="m" x={f.x.v0} y={top + 28}>{t('gactivity.members.undeclared.kafka')}</text>
{:else if lost}
  <rect class="none unknown" data-testid="activity-unknown" x={f.x.x0} y={top} width={Math.max(0, f.x.xn - f.x.x0)} height="46" rx="9" />
  <text class="m" x={(f.x.x0 + f.x.xn) / 2} y={top + 28.5} font-size="15" text-anchor="middle">{t('gactivity.top.membersUnknownVerdict')}, {t('gactivity.top.coordLost')}</text>
{:else if none}
  {@const centre = (f.x.x0 + f.x.xn) / 2}
  <rect class="none" class:unknown={unjudged} x={f.x.x0} y={top} width={Math.max(0, f.x.xn - f.x.x0)} height="46" rx="9" />
  <svg class="picto" x={centre - 74} y={top + 10} width="26" height="26" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.people}</svg>
  <text class="b" class:bad={!unjudged} class:m={unjudged} x={centre - 38} y={top + 28.5} font-size="15">{t('gactivity.members.none')}</text>
{:else}
  <text class="m" x={names} y={top + 11}>{t('gactivity.members.what')}</text>
  <text class="m" x={f.x.v1} y={top + 11} text-anchor="end">{t(late ? 'gactivity.members.head.late' : 'gactivity.members.head')}</text>
  {#each rows as r (r.m.host)}
    {@const on = chosen?.kind === 'host' && chosen.key === r.m.host}
    <DrawPick data-testid="activity-pick" data-kind="host" data-key={r.m.host} label={t('gactivity.pick.host', { name: r.m.host })} pressed={on} zoom={zoomAt({ kind: 'host', key: r.m.host }, f.x.l - 4, r.y + 8)} onpick={() => onpick({ kind: 'host', key: r.m.host })}>
      <Ring y={r.y - 2} h={h + 4} w={f.w} {on} />
      <g use:tip={[r.m.host, r.m.rack ? t('gactivity.members.rack', { rack: r.m.rack }) : ''].filter(Boolean).join('\n')}>
        <svg class="picto" x="14" y={r.y + h / 2 - 15} width="16" height="16" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.host}</svg>
        <text class="b" x="35" y={r.y + h / 2 - 2}>{fitMiddle(r.m.host, f.x.l - 39, WIDE)}</text>
        {#if r.m.rack}<text class="m" x="35" y={r.y + h / 2 + 14} font-size="12">{fitMiddle(t('gactivity.members.rack', { rack: r.m.rack }), f.x.l - 39, '12px sans-serif')}</text>{/if}
      </g>
      <g use:reading={band(f, n, machine(f, r.m, r.m.members, r.ok, r.all))}>
        <rect class="hit" x={f.x.x0} y={r.y} width={Math.max(0, f.x.xe - f.x.x0)} height={h} />
        {@render shapes(between(r.layers.at(-1)!, r.ok, r.plot), 'gd-unread', 'var(--bad)', 1.5)}
        {#if r.past}{@render shapes(between(r.ok, r.all, r.plot), 'gd-missing', 'var(--muted)', 1.5)}{/if}
        <!-- From the top layer down, so that each lower one is drawn over. -->
        {#each r.layers.map((cells, j) => ({ cells, member: r.m.members[j], j })).reverse() as layer (layer.member.id)}
          <g data-testid="activity-layer" data-member={layer.member.id}>
            {@render shapes(area(layer.cells, r.plot), 'gd-read-up', 'var(--series-2)', 1.25, layer.j ? 0.55 : 0.9, layer.member.id)}
          </g>
        {/each}
      </g>
      <Holes cells={r.all} x0={f.x.x0} x1={f.x.xe} y={r.y} h={h - 1} />
      {#if f.ahead}
        {#if r.m.read !== null}<line class="ahead read" x1={f.x.xn} x2={f.x.x1} y1={r.base - r.m.read * k} y2={r.base - r.m.read * k} />{/if}
        {#if r.m.late && r.m.produced !== null}<line class="ahead unread" x1={f.x.xn} x2={f.x.x1} y1={r.base - r.m.produced * k} y2={r.base - r.m.produced * k} />{/if}
      {/if}
      <!-- From the top layer down, as they are stacked. -->
      {#each [...r.m.members].reverse() as x, i (x.id)}
        {@const yy = r.y + h / 2 + (i - (r.m.members.length - 1) / 2) * 16.5 + 4.5}
        {@const label = x.label.replace(/^…/, '')}
        {@const wide = textWidth(`${label}${per(x.read, fastest)} / ${per(x.produced, fastest)}`, WIDE) > room - 8}
        {@const two = x.late ? `${per(x.read, fastest)}${wide ? '/' : ' / '}${per(x.produced, fastest)}` : per(x.read, fastest)}
        <g use:tip={x.client}>
          <text x={f.x.v0} y={yy}>{fitMiddle(label, room - 6 - textWidth(two, WIDE), '13px sans-serif')}</text>
          <text class="b {lateTone(x) ?? ''}" x={f.x.v1} y={yy} text-anchor="end">{two}</text>
        </g>
      {/each}
    </DrawPick>
  {/each}
  {#if f.story.alone.length}
    <text class="b {lateTone(f.model.total) ?? 'bad'}" x={f.x.x0} y={f.y.members.y + f.y.members.h - 3} use:tip={f.story.alone.map((r) => `${r.topic} p${r.partition}`).join('\n')}>{tn('gactivity.members.alone', f.story.alone.length)}</text>
  {/if}
{/if}
</g>

<style>
  .hit {
    fill: transparent;
  }
  .none {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 1.5;
    stroke-dasharray: 6 5;
  }
  .none.undeclared {
    stroke: var(--muted);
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
