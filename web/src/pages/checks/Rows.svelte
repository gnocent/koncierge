<script lang="ts" module>
  import type { CheckId } from '../../lib/api/checks';
  /** The room of the population of one row, or of the whole of it under its head for the families. */
  export interface Box {
    check: CheckId;
    x: number;
    y: number;
    w: number;
    h: number;
  }
</script>

<script lang="ts">
  // The six rows: the check and what it spares, the population in the middle, what was found on the right. The racks cross
  // the four rows of the brokers: one broker, one column.
  import type { Snippet } from 'svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { ChecksFull } from '../../lib/api/checks';
  import { fitLines, textWidth } from '../../lib/fitText';
  import { rackTint, TINTS } from '../../lib/groupDraw';
  import { t, tn, type Key } from '../../lib/i18n';
  import { copyLines } from './Copies.svelte';
  import { familyLines } from './Few.svelte';
  import Mark from './Mark.svelte';
  import { BROKER_ROWS, FEW_TOPICS, ROWS, TOP, findingsOf, heights, markOf, racksOf, rowSaid, type Context, PICTO } from './shape';

  let {
    report,
    w,
    h,
    narrow,
    stale,
    context,
    chosen,
    onpick,
    population,
  }: {
    report: ChecksFull;
    /** The room of the card. */
    w: number;
    h: number;
    narrow: boolean;
    stale: boolean;
    context: Context;
    chosen: CheckId | null;
    onpick: (k: CheckId) => void;
    /** What a row looked at, drawn in its room. */
    population?: Snippet<[Box]>;
  } = $props();

  const LONG: CheckId[] = ['broker_config_differs', 'unclean_election', 'min_isr_one'];

  const A = 14;
  // Past four racks the names give way: the racks and what was found must both stay in sight.
  const many = $derived(racksOf(report.population.brokers).length > 4);
  const B = $derived(A + (many ? 300 : w > 1100 ? 380 : narrow ? 290 : 324));
  const D = $derived(w - 14);
  const C = $derived(D - (narrow ? 150 : 170));
  const hs = $derived(heights(report, h, Math.max(1, C - B), { copies: copyLines(report, C - B), families: report.population.topics_total <= FEW_TOPICS ? familyLines(report, C - B - 2) : 1 }, ROWS.filter((k) => rowSaid(report, k, context).note)));
  const ys = $derived(hs.map((_, i) => TOP + hs.slice(0, i).reduce((a, v) => a + v, 0)));
  const height = $derived(TOP + hs.reduce((a, v) => a + v, 0) + 4);
  const few = $derived(report.population.topics_total <= FEW_TOPICS);
  const racks = $derived(racksOf(report.population.brokers));
  const zw = $derived((C - B - 12 * (racks.length - 1)) / racks.length);
  const names = $derived(racks.map((r) => r.name));
  const rackName = (name: string) => (name ? t('cb.rack', { name }) : t('cb.noRack'));
  /** The number of brokers in words where it stands beside the name of the rack. */
  const inWords = (name: string, n: number) => !narrow && textWidth(rackName(name), '600 13px sans-serif') + textWidth(tn('cb.brokers', n), '13px sans-serif') + 36 <= zw;
  /** A narrow column keeps the name of the rack and drops the word, so that two racks never read alike. */
  const head = (name: string, room: number) => (textWidth(rackName(name), '600 13px sans-serif') <= room || !name ? cut(rackName(name), room, true) : cut(name, room, true));
  const brokersEnd = $derived(ys[BROKER_ROWS.length]);

  const rows = $derived(
    ROWS.map((k, i) => {
      const y = ys[i];
      // Many topics apart: the families take the width under the head of their row.
      const head = k === 'family_outlier' && !few ? Math.min(hs[i], findingsOf(report, k).length ? 62 : 50) : hs[i];
      const c = y + head / 2;
      const box: Box = k === 'family_outlier' && !few ? { check: k, x: A, y: y + head, w: D - A, h: hs[i] - head } : { check: k, x: B, y, w: C - B, h: hs[i] };
      const spares = !narrow && !many && LONG.includes(k) ? `cb.spares.long.${k}` : `cb.spares.${k}`;
      return { k, y, c, box, name: t(`cb.row.${k}` as Key), spares: t(spares as Key), rule: t(`checks.about.${k}` as Key), mark: markOf(report, k, stale), said: rowSaid(report, k, context) };
    }),
  );
  /** Where the first of the lines found stands, from the middle of the row: a third line raises the block to hold in it. */
  const first = (said: { note?: string }) => (said.note ? -11 : -3);
  /** One line, cut from its end; the whole of it is in the bubble. */
  const cut = (s: string, room: number, bold = false) => fitLines(s, room, `${bold ? '600 ' : ''}13px sans-serif`, 1);
</script>

<svg width={w} {height} viewBox="0 0 {w} {height}" data-testid="checks-drawing">
  {#each racks as r, i (r.name)}
    {@const x = B + i * (zw + 12)}
    {@const words = inWords(r.name, r.brokers.length)}
    {@const bare = !words && textWidth(r.name, '600 13px sans-serif') > zw - 40}
    <g class="rack" style:--rack={TINTS[rackTint(r.name, names)]}>
      <rect class="zone" {x} y="8" width={zw} height={brokersEnd - 12} rx="10" />
      <rect class="edge" {x} y="8" width={zw} height="4" rx="2" />
      {#if bare}
        <!-- No room for the name beside the count: the boxes below already count. -->
        <text class="strong" x={x + 5} y="27"><title>{rackName(r.name)}</title>{head(r.name, zw - 10)}</text>
      {:else}
        <DrawPicto name="rack" x={x + 6} y={15} size={14} />
        <text class="strong" x={x + 24} y="27">{head(r.name, zw - (words ? 36 : 40))}</text>
        <text class="muted" x={x + zw - 6} y="27" text-anchor="end">{words ? tn('cb.brokers', r.brokers.length) : r.brokers.length}</text>
      {/if}
    </g>
  {/each}
  <text class="muted" x={A} y="27">{t('cb.column.check')}</text>
  <text class="muted" x={C + 14} y="27">{t('cb.column.found')}</text>
  {#each rows as row, i (row.k)}
    {#if i}<path class="rule" d="M{A} {row.y}H{D}" />{/if}
    <g class="row" class:chosen={chosen === row.k} data-testid="checks-row-{row.k}">
      <!-- svelte-ignore a11y_click_events_have_key_events -->
      <g role="button" tabindex="0" aria-pressed={chosen === row.k} onclick={() => onpick(row.k)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onpick(row.k))}>
        <title>{row.rule} {row.spares}</title>
        <rect class="hit" x={A - 6} y={row.c - 20} width={B - A - 8} height="40" rx="8" />
        <Mark x={A} y={row.c} mark={row.mark} label={row.said.a} />
        <DrawPicto name={PICTO[row.k]} x={A + 24} y={row.c - 12} size={24} />
        <text class="name" x={A + 58} y={row.c - 3}>{row.name}</text>
        <text class="muted" x={A + 58} y={row.c + 14}>{cut(row.spares, B - A - 68)}</text>
      </g>
      <g>
        <title>{[row.said.a, row.said.b, row.said.note].filter(Boolean).join(' · ')}</title>
        <text class="strong {row.said.level ?? ''}" x={C + 14} y={row.c + first(row.said)}>{cut(row.said.a, D - C - 14, true)}</text>
        <text class="muted" x={C + 14} y={row.c + first(row.said) + 17}>{cut(row.said.b, D - C - 14)}</text>
        {#if row.said.note}<text class="warn" x={C + 14} y={row.c + first(row.said) + 34}>{cut(row.said.note, D - C - 14)}</text>{/if}
      </g>
    </g>
    {@render population?.(row.box)}
  {/each}
  <path class="rule" d="M{A} {height - 4}H{D}" />
</svg>

<style>
  svg {
    display: block;
    font-size: var(--t2);
    fill: var(--text);
  }
  .zone {
    fill: var(--rack);
    opacity: 0.08;
  }
  .edge {
    fill: var(--rack);
    opacity: 0.75;
  }
  .rule {
    stroke: var(--border);
    fill: none;
  }
  .strong,
  .name {
    font-weight: 600;
  }
  .name {
    font-size: var(--t3);
  }
  .muted {
    fill: var(--muted);
  }
  .warn {
    fill: var(--warn-ink);
  }
  .bad {
    fill: var(--bad-ink);
  }
  [role='button'] {
    cursor: pointer;
    outline: none;
  }
  .hit {
    fill: transparent;
  }
  .chosen .hit,
  [role='button']:focus-visible .hit {
    stroke: var(--accent);
    stroke-width: 1.5;
  }
</style>
