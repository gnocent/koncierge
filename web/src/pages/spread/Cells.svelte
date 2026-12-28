<script module lang="ts">
  import { COLUMNS, faint, type Col, type Column, type Line, type Row, type SpreadFacts } from './facts';

  export interface Geometry {
    x1: number;
    cw: number;
    settingsW: number;
    left: (k: number) => number;
    X: (c: Col, k: number, v: number) => number;
  }

  /** Each column has its own scale, from nothing to its highest; the room on its right is for « ×10 ». */
  export function geometry(x0: number, x1: number, n: number, settingsW: number): Geometry {
    const cw = (x1 - x0) / n;
    const room = Math.max(20, cw - 52);
    const left = (k: number) => x0 + k * cw + 6;
    return { x1, cw, settingsW, left, X: (c, k, v) => left(k) + 4 + (Math.min(v, c.most) / c.most) * room };
  }

  export interface Shown extends Pick<Row, 'cells' | 'settings' | 'state'> {
    /** The brokers of the row: more than one for a machine. */
    ids: number[];
    name: string;
    lostSince?: Line['lost_since'];
    drainedAt?: Line['drained_at'];
  }
</script>

<script lang="ts">
  // The figures of one row of the drawing: a dot in the norm; out of it, a bar from the stripe and by how much; the settings at the end.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import LotBar from '../../components/group/draw/LotBar.svelte';
  import { num, shortDate, timeOfDay, times } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  interface Props {
    facts: SpreadFacts;
    row: Shown;
    g: Geometry;
    y: number;
    rh: number;
    say: (m: Column, v: number | undefined) => string;
  }

  let { facts, row, g, y, rh, say }: Props = $props();

  const lost = $derived(row.state === 'lost' || row.state === 'fenced');
  const name = (m: Column) => t(`spreadScreen.col.${m}`).toLowerCase();

  const told = (c: Col) => {
    const cell = row.cells[c.id];
    const id = row.ids.length > 1 ? row.name : row.ids[0]!;
    if (!cell) return t('spreadScreen.missing', { id, what: name(c.id) });
    const vars = { id, what: name(c.id), v: say(c.id, cell.value), median: say(c.id, c.measure?.median) };
    const words = t(c.measure?.median === undefined ? 'spreadScreen.cell.alone' : faint(c.id, c.measure.median) ? 'spreadScreen.cell.faint' : 'spreadScreen.cell', vars);
    return cell.estimated ? `${words} (${t('spreadScreen.estimated')})` : words;
  };
  // Twice less is shown as a division; a share over its threshold without being far from the others says its value.
  const word = (c: Col) => {
    const cell = row.cells[c.id]!;
    if (cell.times === undefined || faint(c.id, c.measure?.median) || (cell.out === 'under' && (!cell.value || faint(c.id, cell.value))) || (cell.out === 'over' && !cell.uneven)) return say(c.id, cell.value);
    return cell.out === 'under' ? `÷${times(1 / Math.max(cell.times, 0.01)).slice(1)}` : `×${num(Math.floor(cell.times))}`;
  };
  const isWorst = (m: Column) => facts.worst?.measure === m && row.ids.includes(facts.worst.id);
</script>

{#if lost || row.state === 'empty'}
  {@const end = lost ? g.x1 : g.left(COLUMNS.indexOf('cpu')) - 8}
  <rect class="span" class:lost x={g.left(0)} y={y - rh / 2 + 4} width={end - g.left(0)} height={rh - 8} rx="6" />
  <text class={lost ? 'b bad' : 'b'} x={g.left(0) + 14} y={y + 4.5}>{!lost ? (row.drainedAt ? t('spreadScreen.drained', { day: shortDate(row.drainedAt) }) : t('spreadScreen.empty')) : row.lostSince ? t('spreadScreen.lostSince', { time: timeOfDay(row.lostSince) }) : t('spreadScreen.lost')}</text>
{/if}
{#each facts.cols as c, k (c.id)}
  {@const cell = row.cells[c.id]}
  {#if !lost && !(row.state === 'empty' && c.id !== 'cpu' && c.id !== 'ram')}
    <g use:tip={told(c)} opacity={row.state === 'stale' ? 0.45 : 1} data-testid="spread-cell-{row.ids[0]}-{c.id}" data-out={cell?.out ?? ''}>
      <rect class="hit" x={g.left(k)} y={y - rh / 2 + 2} width={g.cw - 8} height={rh - 4} />
      {#if !cell}
        <LotBar x={g.left(k)} y={y - 9} w={g.cw - 14} h={18} v={null} max={1} tint="plain" />
      {:else if !cell.out}
        <circle class="dot" class:estimated={cell.estimated} cx={g.X(c, k, cell.value)} cy={y} r="3.5" />
      {:else}
        {@const over = cell.out === 'over'}
        {@const from = over ? Math.min(g.X(c, k, c.measure?.hi ?? 0), g.X(c, k, cell.value) - 4) : g.X(c, k, cell.value)}
        {@const to = over ? g.X(c, k, cell.value) : Math.max(g.X(c, k, c.measure?.lo ?? 0), from + 4)}
        {#if isWorst(c.id)}
          <rect class="worst" class:bad={cell.level === 'bad'} x={g.left(k) - 2} y={y - rh / 2 + 2} width={g.cw - 6} height={rh - 4} rx="7" />
        {/if}
        <LotBar x={from} y={y - 9} w={to - from} h={18} v={1} max={1} estimated={cell.estimated} tint={!over ? 'plain' : cell.level === 'bad' ? 'bad' : 'warn'} />
        <text class={over ? (cell.level === 'bad' ? 'b bad' : 'b warn') : 'b m'} x={(over ? to : Math.max(g.X(c, k, c.measure?.hi ?? 0), to)) + 7} y={y + 4.5}>{word(c)}</text>
      {/if}
    </g>
  {/if}
{/each}
{#if !lost && row.settings.length}
  <g use:tip={row.settings.join(', ')}>
    <rect class="gap" x={g.x1 + 8} y={y - 10} width={g.settingsW - 14} height="20" rx="5" />
    <DrawPicto name="configuration" x={g.x1 + 12} y={y - 8} />
    <text class="b" x={g.x1 + 32} y={y + 4.5}>{tn('spreadScreen.gap', row.settings.length)}</text>
  </g>
{/if}

<style>
  .hit {
    fill: transparent;
  }
  .dot {
    fill: var(--muted);
  }
  .dot.estimated {
    fill: var(--panel);
    stroke: var(--muted);
    stroke-width: 1.4;
  }
  .span {
    fill: var(--panel);
    stroke: var(--muted);
    stroke-width: 1.2;
    stroke-dasharray: 4 3;
  }
  .span.lost {
    stroke: var(--bad);
  }
  .worst {
    fill: color-mix(in srgb, var(--warn) 7%, var(--panel));
    stroke: var(--warn);
    stroke-width: 2;
  }
  .worst.bad {
    fill: color-mix(in srgb, var(--bad) 7%, var(--panel));
    stroke: var(--bad);
  }
  .gap {
    fill: var(--panel);
    stroke: var(--warn);
    stroke-width: 1.5;
  }
</style>
