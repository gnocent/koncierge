<script module lang="ts">
  import Loupe from '../../components/group/draw/Loupe.svelte';
  import { useZoom, zoomWords } from '../../lib/zoomContext';
  import type { SpreadFacts } from './facts';

  const TOP = 52;
  const GAP = 12;
  const ROW = 20;
  // The head of a rack holds its name; in a crowd the name stands on the left, beside the machines.
  const headOf = (crowd: boolean) => (crowd ? 5 : 28);
  const rowsOf = (f: SpreadFacts, crowd: boolean) => f.racks.map((r) => (crowd ? [...new Set(r.lines.map((l) => l.machine))].map((name) => ({ name, lines: r.lines.filter((l) => l.machine === name) })) : r.lines.map((l) => ({ name: '', lines: [l] }))));
  export const measureHeight = (f: SpreadFacts, crowd: boolean) => TOP + rowsOf(f, crowd).reduce((n, rows) => n + headOf(crowd) + 5 + GAP + Math.max(crowd ? 4 : 1, rows.length) * ROW, 0);
</script>

<script lang="ts">
  // One measure: every broker on one scale, rack by rack. A line a broker; in a crowd, a line a machine.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import LotBar from '../../components/group/draw/LotBar.svelte';
  import Zone from '../../components/group/draw/Zone.svelte';
  import { fitMiddle } from '../../lib/fitText';
  import { byteUnit } from '../../lib/format';
  import { endedAt } from '../../lib/groupSay';
  import { rackTint, TINTS } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { isFlow, isShare, type Column, type Line } from './facts';
  import type { LotCell } from '../../lib/api';

  interface Props {
    facts: SpreadFacts;
    column: Column;
    crowd: boolean;
    w: number;
    h: number;
    openId: number | null;
    say: (m: Column, v: number | undefined) => string;
    onpick: (id: number) => void;
  }

  let { facts, column, crowd, w, h, openId, say, onpick }: Props = $props();
  const zoom = useZoom();

  const col = $derived(facts.cols.find((c) => c.id === column)!);
  const x0 = $derived(crowd ? 160 : 130);
  const x1 = $derived(w - (crowd ? 190 : 90));
  // A share has nothing beyond the whole.
  const most = $derived(isShare(column) ? Math.min(1, col.most) : col.most);
  const X = (v: number) => x0 + (Math.min(v, most) / most) * (x1 - x0);
  const names = $derived(facts.racks.map((r) => r.name));
  const groups = $derived(rowsOf(facts, crowd));
  const rh = $derived.by(() => {
    const fixed = TOP + groups.length * (headOf(crowd) + 5 + GAP);
    const lines = groups.reduce((n, rows) => n + Math.max(crowd ? 4 : 1, rows.length), 0);
    return Math.max(ROW, (h - fixed) / Math.max(1, lines));
  });
  const blocks = $derived.by(() => {
    let y = TOP;
    return facts.racks.map((rack, i) => {
      const rows = groups[i]!;
      const at = { name: rack.name, rows, y, h: headOf(crowd) + 5 + Math.max(crowd ? 4 : 1, rows.length) * rh };
      y += at.h + GAP;
      return at;
    });
  });

  // Round steps in the unit the values are read in, six at most.
  const ticks = $derived.by(() => {
    const unit = isFlow(column) ? 1024 ** Math.max(0, Math.floor(Math.log(most) / Math.log(1024))) : isShare(column) ? 0.01 : 1;
    const raw = most / unit / 6;
    const ten = 10 ** Math.floor(Math.log10(raw));
    const step = Math.max(isFlow(column) || isShare(column) ? 0 : 1, [1, 2, 5, 10].map((k) => k * ten).find((s) => s >= raw)!) * unit;
    return Array.from({ length: Math.floor(most / step) + 1 }, (_, i) => i * step);
  });
  const tickWord = (v: number) => (!v ? '0' : !isFlow(column) ? say(column, v) : v < 1024 ? `${v} ${byteUnit(0)}/s` : say(column, v));

  const lost = (l: Line) => l.state === 'lost' || l.state === 'fenced';
  const atLeast = (cell: LotCell) => (cell.partial ? t('spreadScreen.floor', { v: say(column, cell.value) }) : say(column, cell.value));
  const told = (l: Line) => {
    const cell = l.cells[column];
    const words = cell ? `${t('spreadScreen.valueOf', { id: l.id, v: atLeast(cell) })}${cell.estimated ? ` (${t('spreadScreen.estimated')})` : ''}` : t('spreadScreen.missing', { id: l.id, what: t(`spreadScreen.col.${column}`).toLowerCase() });
    if (l.state === 'stale' && l.values_at) return `${words}. ${t('spreadScreen.advice.stale', { id: l.id, when: endedAt(l.values_at / 1000, Date.now() / 1000) })}`;
    return l.copied ? `${words}. ${t('spreadScreen.copied', { v: say('bytes_in', l.copied.value), median: copiedMedian(l) })}` : words;
  };
  const copiedMedian = (l: Line) => say('bytes_in', l.copied?.times ? l.copied.value / l.copied.times : 0);
  // What is written after a line: its value; on a line that holds several brokers, only the highest one that stands out above.
  const after = (lines: Line[]) => {
    const far = [...lines].filter((l) => l.cells[column]).sort((a, b) => b.cells[column]!.value - a.cells[column]!.value)[0];
    const cell = far?.cells[column];
    if (!far || !cell || (crowd && cell.out !== 'over')) return null;
    const v = atLeast(cell);
    const text = crowd ? `${t('spreadScreen.fig.broker', { id: far.id })}, ${v}` : v;
    return { text, x: X(cell.value) + 10, level: cell.out === 'over' ? (cell.level ?? 'warn') : undefined };
  };
  const key = (e: KeyboardEvent, act: () => void) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    act();
  };
</script>

<defs>
  <linearGradient id="spread-band" x1="0" x2="1"><stop offset="0" class="s" stop-opacity="0.04" /><stop offset="0.5" class="s" stop-opacity="0.11" /><stop offset="1" class="s" stop-opacity="0.04" /></linearGradient>
</defs>

{#each ticks as v (v)}
  <path class="grid" d="M{X(v)} {TOP}V{h - 2}" />
  <text class="m" x={X(v)} y="22" text-anchor="middle" font-size="13">{tickWord(v)}</text>
{/each}

{#if col.mean !== undefined}
  <text class="m" x={X(col.mean)} y="40" text-anchor="middle" font-size="12" data-testid="spread-mean-{column}">{t('spreadScreen.meanOf', { v: say(column, col.mean) })}</text>
{/if}

{#each blocks as b (b.name)}
  <Zone x={4} y={b.y} w={w - 8} h={b.h} tint={rackTint(b.name, names)} icon={crowd ? undefined : 'rack'} title={crowd ? undefined : b.name} />
  {#if col.measure?.lo !== undefined && col.measure.hi !== undefined}
    <rect class="band" x={X(col.measure.lo)} y={b.y + (crowd ? 0 : 28)} width={Math.max(2, X(col.measure.hi) - X(col.measure.lo))} height={b.h - (crowd ? 0 : 28)} />
  {/if}
  {#if col.mean !== undefined}<path class="mean" d="M{X(col.mean)} {b.y + (crowd ? 0 : 28)}v{b.h - (crowd ? 0 : 28)}" />{/if}
  {#if crowd}
    <g use:tip={b.name}>
      <DrawPicto name="rack" x={28} y={b.y + b.h / 2 - 22} />
      <text class="b" x="36" y={b.y + b.h / 2 + 16} text-anchor="middle" font-size="13">{fitMiddle(b.name, 58, '600 13px sans-serif')}</text>
    </g>
  {/if}
  {#each b.rows as r, k (r.name || r.lines[0]!.id)}
    {@const y = b.y + headOf(crowd) + (k + 0.5) * rh}
    {@const only = r.lines[0]!}
    {@const odd = r.lines.some((l) => l.cells[column]?.out || lost(l))}
    <text class={odd ? 'b' : 'm'} x={crowd ? 72 : 18} y={y + 4.5} font-size="13">{crowd ? fitMiddle(r.name, x0 - 82, '600 13px sans-serif') : t('spreadScreen.fig.broker', { id: only.id })}</text>
    {#each r.lines as l (l.id)}
      {@const cell = l.cells[column]}
      <g class="pick" role="button" tabindex="0" aria-label={t('spreadScreen.open', { id: l.id })} aria-pressed={openId === l.id} use:tip={zoomWords(zoom, l.id)} data-testid="spread-broker-{l.id}" data-state={l.state} opacity={l.state === 'stale' ? 0.45 : 1} use:tip={lost(l) ? '' : told(l)} onclick={() => onpick(l.id)} onkeydown={(e) => key(e, () => onpick(l.id))}>
        <!-- What is pressed is wider than the mark: the whole line of a broker, a disc where a line holds several. -->
        {#if !crowd}<rect class="hit" x="10" y={y - rh / 2 + 1} width={w - 20} height={rh - 2} rx="8" />{:else if cell}<circle class="hit" cx={X(cell.value)} cy={y} r="7" />{/if}
        {#if zoom(l.id)}<Loupe x={crowd && cell ? X(cell.value) + 10 : w - 30} y={crowd ? y - 14 : y - rh / 2 + 14} />{/if}
        {#if lost(l)}
          <rect class="span" x={x0} y={y - rh / 2 + 3} width={x1 - x0} height={rh - 6} rx="5" />
          <text class="b bad" x={x0 + 12} y={y + 4.5} font-size="13">{crowd ? `${t('spreadScreen.fig.broker', { id: l.id })}, ` : ''}{t('spreadScreen.lost')}</text>
        {:else if !cell}
          {#if !crowd || (l === only && r.lines.every((x) => !x.cells[column]))}<text class="m" x={x0 + 8} y={y + 4.5} font-size="13">{t('spreadScreen.notRead')}</text>{/if}
        {:else if cell.out === 'over'}
          {@const from = Math.min(X(col.measure?.hi ?? 0), X(cell.value) - 4)}
          <LotBar x={from} y={y - 9} w={X(cell.value) - from} h={18} v={1} max={1} estimated={cell.estimated} tint={cell.level === 'bad' ? 'bad' : 'warn'} />
        {:else}
          <circle class="dot" class:hollow={cell.out === 'under' || cell.estimated || l.state === 'empty'} cx={X(cell.value)} cy={y} r={crowd ? 3.5 : 5} stroke={TINTS.plain} />
        {/if}
        {#if openId === l.id && cell}<circle class="on" cx={X(cell.value)} cy={y} r="8" />{/if}
      </g>
    {/each}
    {@const said = after(r.lines)}
    {#if said}
      {@const end = said.x + said.text.length * 7 > w - 12}
      <text class={said.level ? `b ${said.level}` : ''} x={end ? w - 14 : said.x + (r.lines.some((l) => l.id === openId) ? 5 : 0)} y={y + 4.5} text-anchor={end ? 'end' : undefined} font-size="13">{said.text}</text>
    {/if}
  {/each}
{/each}

<style>
  .pick {
    cursor: pointer;
  }
  .grid {
    stroke: var(--border);
  }
  .band {
    fill: url(#spread-band);
    pointer-events: none;
  }
  .mean {
    stroke: var(--muted);
    stroke-width: 1;
    pointer-events: none;
  }
  .s {
    stop-color: var(--muted);
  }
  .dot {
    fill: var(--muted);
    stroke-width: 1.4;
  }
  .dot.hollow {
    fill: var(--panel);
  }
  .hit {
    fill: transparent;
  }
  .on {
    fill: none;
  }
  .on,
  .pick:focus-visible > .hit {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .pick:focus-visible {
    outline: none;
  }
  .span {
    fill: var(--panel);
    stroke: var(--bad);
    stroke-width: 1.2;
    stroke-dasharray: 4 3;
  }
</style>
