<script lang="ts">
  // Band 2 past ten members: who is late, left or holds everything keeps a ribbon; the others are thin lines under one name. `crowd.ts` says who.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { arrows } from '../../../lib/arrows';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import type { Chosen } from '../../../lib/groupChoice';
  import { common } from '../../../lib/groupCrowd';
  import type { Member } from '../../../lib/groupModel';
  import { t, tn } from '../../../lib/i18n';
  import { pictos } from '../../../lib/pictos';
  import { tip } from '../../../lib/tip';
  import { crowdAt, crowdSides, type CrowdRow, type CrowdSide } from './crowd';
  import { FOLD, type HistoryFrame } from './frame';
  import Ribbon from './Ribbon.svelte';

  let { frame: f, chosen, onpick }: { frame: HistoryFrame; chosen: Chosen | null; onpick: (c: Chosen) => void } = $props();

  const band = $derived(f.bands.who!);
  const c = $derived(band.y + band.h / 2);
  const layout = $derived(f.crowd!);
  const thin = $derived(layout.thin);
  const sides = $derived(crowdSides(layout.rows));
  const names = $derived(f.cols.a - (f.model.cut ? FOLD : 0) - f.cols.n - 6);
  const wide = $derived(Math.max(0, f.cols.b - f.cols.a));
  const BOLD = '600 13px sans-serif';
  const PLAIN = '13px sans-serif';
  /** When a name does not fit, the beginning that all the members share is written once, under the title of the band. */
  const stem = $derived(
    layout.rows.some((v) => v.of.length === 1 && textWidth(v.name, BOLD) > names) ? common(f.model.members.map((m) => m.label)) : '',
  );
  const nameOf = (v: CrowdRow) => (v.of.length === 1 && v.name.startsWith(stem) ? v.name.slice(stem.length) : v.name);

  const lane = (v: CrowdRow) => (v.of.length === 1 ? f.lanes.findIndex((l) => l.id === v.of[0].id) : -1);
  const choiceOf = (v: CrowdRow): Chosen => (v.of.length === 1 ? { kind: 'member', key: v.of[0].id } : { kind: 'host', key: v.host });
  const on = (v: CrowdRow) => (chosen?.kind === 'host' && chosen.key === v.host) || (chosen?.kind === 'member' && v.of.some((m) => m.id === chosen.key));
  /** The chosen member, when it is one of the lines of the others. */
  const line = $derived(thin && chosen ? thin.of.findIndex((m) => (chosen.kind === 'member' ? m.id === chosen.key : false)) : -1);

  // ── the pointer finds its member by its height
  let hover = $state.raw<Member | null>(null);
  function under(e: MouseEvent): Member | null {
    const rect = e.currentTarget as SVGRectElement;
    const box = rect.getBoundingClientRect();
    return crowdAt(layout, rect.y.baseVal.value + ((e.clientY - box.top) / (box.height || 1)) * rect.height.baseVal.value);
  }
  const said = (m: Member) => `${m.client}, ${m.host} : ${m.partitions ? tn('ghistoryTab.who.partitions', m.partitions) : t('ghistoryTab.who.nothing')}`;
  function pickAt(e: MouseEvent) {
    const m = under(e);
    if (!m) return;
    e.stopPropagation();
    onpick({ kind: 'member', key: m.id });
  }

  // ── what the lines of the others say
  const others = $derived.by(() => {
    if (!thin) return null;
    const n = thin.of.length;
    const name = layout.rows.length ? tn('ghistoryTab.crowd.others', n) : tn('ghistoryTab.moves.members', n);
    if (thin.idle === n) return { name, head: t('ghistoryTab.crowd.idle'), sub: t('ghistoryTab.crowd.idleSub'), bad: false };
    const sub = [
      thin.late ? tn('ghistoryTab.crowd.lateToo', thin.late) : t(thin.ever ? 'ghistoryTab.crowd.nowOntime' : 'ghistoryTab.crowd.neverLate'),
      thin.idle ? tn('ghistoryTab.crowd.idleN', thin.idle) : '',
    ].filter(Boolean).join(', ');
    return { name, head: tn('ghistoryTab.crowd.machines', thin.hosts), sub, bad: thin.late > 0 };
  });
  const two = $derived(!!thin && thin.h >= 30);

  const yOf = (g: CrowdSide) => {
    const top = layout.rows[g.from].y, h = layout.rows[g.to - 1].y + layout.rows[g.to - 1].h - top;
    return { top, h, mid: top + h / 2 };
  };
  const brace = (y0: number, y1: number) => `M${f.cols.b + 5} ${y0 + 5}q5 0 5 5V${(y0 + y1) / 2 - 4}q0 4 4 4q-4 0-4 4V${y1 - 10}q0 5-5 5`;
  const room = $derived(f.cols.e - f.cols.v);
</script>

<g use:tip={t('ghistoryTab.crowd.tip')}>
  <svg class="picto" x={f.cols.t} y={c - 12} width="24" height="24" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.people}</svg>
  <text class="b" x={f.cols.t + 34} y={c - 2} font-size="15">{t('ghistoryTab.who.title')}</text>
  <text class="m" x={f.cols.t + 34} y={c + 15}>{tn('ghistoryTab.who.present', f.model.members.length)}</text>
  {#if stem}<text class="m" x={f.cols.t + 34} y={c + 32}>{fitMiddle(`${stem}…`, f.cols.n - f.cols.t - 42, PLAIN)}</text>{/if}
</g>

<g role="group" aria-label={t('ghistoryTab.who.title')} data-testid="group-history-crowd" use:arrows={layout}>
  {#each layout.paths as p, i (i)}<path d={p.d} fill={p.paint} />{/each}

  {#each layout.rows as v, i (i)}
    {@const l = lane(v)}
    {@const late = v.of.some((m) => m.late > 0)}
    {#if on(v)}<rect class="ring" x={f.cols.n - 24} y={v.y} width={f.cols.e - f.cols.n + 28} height={v.h} rx="4" />{/if}
    <DrawPick label={t(v.of.length === 1 ? 'ghistoryTab.who.pick' : 'ghistoryTab.who.pickHost', { name: v.of.length === 1 ? v.of[0].client : v.host })} pressed={chosen?.kind === choiceOf(v).kind && chosen.key === choiceOf(v).key} onpick={() => onpick(choiceOf(v))}>
      {#if l >= 0}
        <Ribbon frame={f} lane={f.lanes[l]} i={l} rowH={v.h} />
      {:else}
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <rect class="hit" x={f.cols.a} y={v.y} width={wide} height={v.h} onmousemove={(e) => (hover = under(e))} onclick={pickAt}><title>{hover ? said(hover) : v.name}</title></rect>
      {/if}
      <g use:tip={v.of.length === 1 ? v.of[0].client : v.host}>
        <text class:b={late} x={f.cols.n} y={v.y + v.h / 2 + 4.5}>{fitMiddle(nameOf(v), names, late ? BOLD : PLAIN)}</text>
      </g>
    </DrawPick>
    {#if v.of.length === 1 && v.of[0].leads}
      <g use:tip={t('ghistoryTab.who.leader')}>
        <svg class="picto" x={f.cols.n - 20} y={v.y + v.h / 2 - 7} width="14" height="14" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.crown}</svg>
      </g>
    {/if}
  {/each}

  {#if thin && others}
    {@const mid = thin.y + thin.h / 2}
    {#if line >= 0}<rect class="ring" x={f.cols.a - 2} y={thin.y + line * thin.line - 1.5} width={wide + 4} height={thin.line + 2} />{/if}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <rect class="hit" x={f.cols.a} y={thin.y} width={wide} height={thin.h} onmousemove={(e) => (hover = under(e))} onclick={pickAt}><title>{hover ? said(hover) : others.name}</title></rect>
    {#if thin.idle === thin.of.length}<rect class="away" x={f.cols.a - 3} y={thin.y - 3} width={wide + 6} height={thin.h + 5} rx="6" />{/if}
    <text x={f.cols.n} y={mid + 4.5}>{others.name}</text>
    {#if two}
      <text class="b" class:bad={others.bad} x={f.cols.v} y={mid - 3}>{others.head}</text>
      <text class={others.bad ? 'bad' : 'm'} x={f.cols.v} y={mid + 14}>{others.sub}</text>
    {:else}
      <text class={others.bad ? 'bad' : 'm'} x={f.cols.v} y={mid + 4.5}>{thin.idle === thin.of.length ? others.head : others.sub}</text>
    {/if}
  {/if}
</g>

{#if sides.same}
  {@const first = sides.groups[0]}
  {@const top = layout.rows[0].y}
  {@const end = layout.rows.at(-1)!.y + layout.rows.at(-1)!.h}
  <path class="brace" d={brace(top, end)} />
  <text class="b" x={f.cols.v} y={(top + end) / 2 - 3}>{tn('ghistoryTab.crowd.membersEach', first.members)}</text>
  <text class="m" x={f.cols.v} y={(top + end) / 2 + 14}>{tn('ghistoryTab.crowd.partitionsEach', first.partitions)}</text>
{:else}
  {#each sides.groups as g, i (i)}
    {@const at = yOf(g)}
    {@const who = tn('ghistoryTab.moves.members', g.members)}
    {@const held = tn('ghistoryTab.who.partitions', g.partitions)}
    {@const slow = g.late || layout.rows.slice(g.from, g.to).some((v) => v.of.some((m) => f.lanes.some((l) => l.id === m.id && l.culprit)))}
    {#if g.to - g.from > 1}<path class="brace" class:slow d={brace(at.top, at.top + at.h)} />{/if}
    <g use:tip={g.host}>
      {#if g.machine}
        <text class="m" x={f.cols.v} y={at.mid + 4.5}>{who}</text>
        <text class="m" x={f.cols.e} y={at.mid + 4.5} text-anchor="end">{held}</text>
      {:else if at.h >= 30}
        <text class="b" class:bad={slow} x={f.cols.v} y={at.mid - 3}>{fitMiddle(g.host, room, BOLD)}</text>
        <text class="m" x={f.cols.v} y={at.mid + 14}>{g.members > 1 && textWidth(`${who}, ${held}`, PLAIN) <= room ? `${who}, ${held}` : held}</text>
      {:else}
        <text class={slow ? 'b bad' : 'm'} x={f.cols.v} y={at.mid + 4.5}>{fitMiddle(g.host, room, slow ? BOLD : PLAIN)}</text>
        {#if textWidth(g.host, BOLD) + textWidth(held, PLAIN) + 10 < room}<text class="m" x={f.cols.e} y={at.mid + 4.5} text-anchor="end">{held}</text>{/if}
      {/if}
    </g>
  {/each}
{/if}

<style>
  /* Chrome focuses an SVG element that listens to the focus: a click on a line must not ring the whole band. */
  g[role='group']:focus {
    outline: none;
  }
  .hit {
    fill: transparent;
    cursor: pointer;
  }
  .ring {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .away {
    fill: none;
    stroke: var(--border-strong);
    stroke-width: 1.4;
    stroke-dasharray: 6 5;
    pointer-events: none;
  }
  .brace {
    fill: none;
    stroke: var(--border-strong);
    stroke-width: 1.4;
  }
  .brace.slow {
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
</style>
