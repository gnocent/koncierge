<script lang="ts" module>
  import type { ChecksFull, PopulationTopic } from '../../lib/api/checks';
  import { textWidth } from '../../lib/fitText';
  import { t, tn } from '../../lib/i18n';
  import { atRisk, chips, flow, justify } from './copies';
  import { FEW_TOPICS } from './shape';

  function label(v: PopulationTopic): string {
    if (v.copies === 'few' && v.replicas !== undefined) return tn('cb.copies.replicas', v.replicas, { name: v.name });
    if (v.copies === 'moving') return t('cb.copies.moving', { name: v.name });
    if (v.copies === 'unread') return `? ${v.name}`;
    if (v.copies === 'few') return v.name;
    return `${v.copies === 'weak' ? '✗' : '✓'} ${v.name}`;
  }
  /** The named topics of a small cluster in lines `room` wide, without the one drawn apart. */
  function named(report: ChecksFull, room: number) {
    const apart = atRisk(report)?.topic;
    const list = chips(report.population.topics).filter((v) => v !== apart);
    const labels = list.map(label);
    return { list, labels, lines: justify(flow(labels.map((l) => textWidth(l, '13px sans-serif') + 18), room), room) };
  }
  /** How many lines the names take, for the height of the row. */
  export const copyLines = (report: ChecksFull, room: number): number => (report.population.topics_total <= FEW_TOPICS ? named(report, room).lines.length : 1);
</script>

<script lang="ts">
  // The topics and the copies their writes wait for: each one named when they are few, one square each beyond, bands once the
  // server no longer lists them all. One at risk comes out of the lot, with its copies.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { fitMiddle } from '../../lib/fitText';
  import { tint } from '../../lib/groupDraw';
  import { bands, squares, stateOf, type CopyState } from './copies';
  import { status } from './shape';
  import type { Box } from './Rows.svelte';

  let { report, box, stale, narrow, onpick, onrow }: { report: ChecksFull; box: Box; stale: boolean; narrow: boolean; onpick: (lu: string) => void; onrow: () => void } = $props();

  const s = $derived(status(report, 'min_isr_one'));
  // Which topics were kept from a past reading is not said: none is green then.
  const past = $derived(stale || s.old + (s.topics?.old ?? 0) > 0);
  const p = $derived(report.population);
  const few = $derived(p.topics_total <= FEW_TOPICS);
  const listed = $derived(p.topics.length >= p.topics_total);
  const risk = $derived(atRisk(report));
  const top = $derived(box.y + (risk ? 72 : 0));
  const h = $derived(box.y + box.h - top);

  const names = $derived(few ? named(report, box.w) : undefined);
  const step = $derived(names ? Math.min(30, (h - 10) / names.lines.length) : 0);
  const grid = $derived(!few && listed ? squares(p.topics.length, box.w) : undefined);
  const dots = $derived(grid ? chips(p.topics) : []);
  const side = $derived(grid ? grid.step - (grid.step > 5 ? 1.4 : 1) : 0);
  const bars = $derived(!few && !listed ? bands(p.copies, box.w) : []);
  const bandSaid = (state: CopyState, n: number) => t(`cb.copies.band.${state === 'ok' && past ? 'past' : (state as 'weak')}`, { n });
  const look = (state: CopyState) => (state === 'ok' ? tint('ok', 'chip') : state === 'past' ? tint('plain', 'chip') : state === 'unread' ? 'url(#gd-missing)' : state === 'weak' ? 'url(#gd-stripe-warn)' : undefined);

  function tip(v: PopulationTopic): string {
    if (v.copies === 'unread') return t('cb.copies.unread', { name: v.name });
    if (v.copies === 'few' || v.copies === 'moving') return v.copies === 'few' ? t('cb.copies.out', { name: v.name }) : t('cb.copies.moving', { name: v.name });
    if (v.min_isr === undefined || v.replicas === undefined) return v.name;
    return t(past ? 'cb.copies.tipPast' : 'cb.copies.tip', { name: v.name, min: v.min_isr, of: v.replicas });
  }

  const press = (go: () => void) => (e: KeyboardEvent) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), go());

  // The banner of the topic at risk: its copies, then two lines.
  const cubes = $derived(Math.min(6, risk?.topic.replicas ?? 0));
  const tx = $derived(box.x + 15 + cubes * 40 + 10);
  const partitions = $derived(risk?.partitions === undefined ? '' : `, ${tn('cb.copies.partitions', risk.partitions)}`);
  const more = $derived(risk?.others ? tn('cb.copies.more', risk.others) : '');
  const why = $derived.by(() => {
    if (!risk || risk.topic.min_isr === undefined) return '';
    const lost = (risk.inherited ? `${t('cb.copies.inherited')}, ` : '') + t(narrow ? 'cb.copies.lostShort' : 'cb.copies.lost');
    const min = risk.topic.min_isr;
    return risk.topic.replicas === undefined ? t('cb.copies.riskUnknown', { min, why: lost }) : t('cb.copies.risk', { min, of: risk.topic.replicas, why: lost });
  });
</script>

<g class="copies" data-testid="checks-copies">
  {#if risk}
    {@const name = fitMiddle(risk.topic.name, box.x + box.w - tx - 30 - textWidth(`${partitions} ${more}`, '13px sans-serif'), '600 13px sans-serif')}
    <rect class="banner" x={box.x + 1} y={box.y + 11} width={box.w - 2} height="58" rx="9" />
    {#each { length: cubes } as _, i (i)}
      {@const x = box.x + 15 + i * 40}
      {@const waited = i < (risk.topic.min_isr ?? 0)}
      <rect class="cube" class:waited {x} y={box.y + 26} width="34" height="28" rx="6" />
      <g opacity={waited ? 1 : 0.3}><DrawPicto name="copies" x={x + 9} y={box.y + 32} size={16} /></g>
    {/each}
    <text x={tx} y={box.y + 36}>
      <tspan class="warn strong">✗</tspan>
      <tspan class="strong link" role="button" tabindex="0" data-testid="checks-risk" onclick={() => onpick(`topic:${risk.topic.name}`)} onkeydown={press(() => onpick(`topic:${risk.topic.name}`))}>{name}<title>{risk.topic.name}</title></tspan>
      {#if more}<tspan class="link" role="button" tabindex="0" data-testid="checks-copies-more" onclick={onrow} onkeydown={press(onrow)}>{more}</tspan>{/if}<tspan class="muted">{partitions}</tspan>
    </text>
    <text class="muted" x={tx} y={box.y + 55}>{fitMiddle(why, box.x + box.w - tx - 10, '13px sans-serif')}<title>{why}</title></text>
  {/if}

  {#if names}
    {#each names.lines as line, l (l)}
      {@const c = top + (h - step * names.lines.length) / 2 + (l + 0.5) * step}
      {#each line as at (at.i)}
        {@const v = names.list[at.i]}
        {@const state = stateOf(v, past)}
        {@const high = Math.max(14, Math.min(23, step - 3))}
        <g class="chip {state}" role="button" tabindex="0" data-testid="checks-topic" data-state={state} onclick={() => onpick(`topic:${v.name}`)} onkeydown={press(() => onpick(`topic:${v.name}`))}>
          <title>{tip(v)}</title>
          <rect x={box.x + at.x} y={c - high / 2} width={at.w} height={high} rx="6" style:fill={state === 'unread' ? 'url(#gd-missing)' : undefined} />
          <text x={box.x + at.x + 9} y={c + 4.5}>
            {#if state === 'ok' || state === 'past'}<tspan class="tick strong">✓</tspan> {fitMiddle(v.name, at.w - 30, '13px sans-serif')}{:else if state === 'weak'}<tspan class="warn strong">✗</tspan> {fitMiddle(v.name, at.w - 30, '13px sans-serif')}{:else}{fitMiddle(names.labels[at.i], at.w - 18, '13px sans-serif')}{/if}
          </text>
        </g>
      {/each}
    {/each}
  {:else if grid}
    {@const y0 = top + (h - grid.rows * grid.step) / 2}
    {#each dots as v, i (v.name)}
      {@const state = stateOf(v, past)}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <rect role="button" tabindex="-1" class="sq {state}" data-state={state} x={box.x + Math.floor(i / grid.rows) * grid.step} y={y0 + (i % grid.rows) * grid.step} width={side} height={side} rx={side > 7 ? 2 : 1} fill={look(state)} onclick={() => onpick(`topic:${v.name}`)}><title>{tip(v)}</title></rect>
    {/each}
  {:else}
    {@const y = top + h / 2 - 18}
    {#each bars as b (b.state)}
      <rect class="sq {b.state}" data-testid="checks-copies-band" data-state={b.state} x={box.x + b.x} {y} width={b.w} height="22" rx="3" fill={look(b.state)}><title>{bandSaid(b.state, b.n)}</title></rect>
    {/each}
    <text class="muted" x={box.x} y={y + 38}>{bars.map((b) => bandSaid(b.state, b.n)).join(' · ')}</text>
  {/if}
</g>

<style>
  .muted {
    fill: var(--muted);
  }
  .strong {
    font-weight: 600;
  }
  .warn {
    fill: var(--warn-ink);
  }
  .banner {
    fill: color-mix(in srgb, var(--warn) 8%, var(--surface));
    stroke: var(--warn);
    stroke-width: 2;
  }
  .cube {
    fill: var(--surface);
    stroke: var(--border-strong);
    stroke-width: 1.2;
    stroke-dasharray: 4 3;
  }
  .cube.waited {
    stroke: var(--warn);
    stroke-width: 2;
    stroke-dasharray: none;
  }
  [role='button'] {
    cursor: pointer;
    outline: none;
  }
  [role='button']:focus-visible {
    text-decoration: underline;
  }
  .chip rect {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .chip.out rect {
    stroke-dasharray: 4 3;
  }
  .chip.out text,
  .chip.unread text {
    fill: var(--muted);
  }
  .chip.weak rect {
    stroke: var(--warn);
    stroke-width: 2;
  }
  .chip:focus-visible rect {
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .tick {
    fill: var(--ok-ink);
  }
  .past .tick {
    fill: var(--muted);
  }
  .sq {
    stroke-width: 0.7;
  }
  rect.sq.ok {
    stroke: var(--ok);
  }
  rect.sq.past {
    stroke: var(--muted);
  }
  rect.sq.weak {
    stroke: var(--warn);
    stroke-width: 1.4;
  }
  rect.sq.unread {
    stroke: var(--border-strong);
  }
  rect.sq.out {
    fill: var(--surface);
    stroke: var(--border-strong);
    stroke-dasharray: 2 1.5;
  }
</style>
