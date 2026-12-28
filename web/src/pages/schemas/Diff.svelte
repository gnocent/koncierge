<script lang="ts">
  // Two versions face to face in the order of the schema: what comes in, goes out and changes, joined by ribbons, in red what the level
  // does not let read. The arrows at the head of each column step its version. A click on a field chooses it.
  import type { Snippet } from 'svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import type { SchemaShape } from '../../lib/api/ecosystem';
  import type { SchemaDiffOut, SchemaField, SchemaRow } from '../../lib/api/schemas';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { num } from '../../lib/format';
  import { date, when } from '../../lib/groupSay';
  import { t, tk, tn, type Key } from '../../lib/i18n';
  import { causeWords, changeWord, chosenRow, faults, sides, typeWord, type Compared, type Line } from './fields';
  import { badge } from './Marks.svelte';
  import { dateSaid, type Dated } from './top';

  let { pair, diff, single, level, shapes, dates, readAt, field, onfield, onside, textHref, verdict }: {
    pair: Compared;
    /** Undefined: not answered yet; null: the reading failed. */
    diff: SchemaDiffOut | null | undefined;
    /** The fields of the only version held. */
    single?: SchemaField[];
    level: string;
    shapes: SchemaShape[];
    dates: Map<number, Dated>;
    readAt?: number;
    field?: string;
    onfield: (path: string) => void;
    onside: (side: 'old' | 'new', version: number) => void;
    textHref: string;
    /** What the levels say, at the right of the columns. */
    verdict?: Snippet;
  } = $props();

  const words = { t, tn };
  const TOP = 8;
  // Written `testid: '…'`, the form the guard of the identifiers reads.
  const ITEM = { testid: 'schema-change-item' };
  // The first line drawn of a long schema.
  let from = $state(0);

  const rows = $derived<SchemaRow[]>(single ? single.map((f) => ({ state: 'same', new: f })) : (diff?.fields ?? []));
  const changed = $derived(rows.filter((r) => r.state !== 'same'));
  const nameOf = (r: SchemaRow) => (r.new ?? r.old)!.path;
  const chosen = $derived([chosenRow(rows, level, field)].flatMap((r) => (r ? [nameOf(r)] : []))[0]);
  const trouble = $derived(
    single ? '' : diff === null ? 'failed' : diff === undefined ? 'reading' : !diff.comparable ? 'unreadable' : !diff.fields ? 'unmeasured' : '',
  );

  function layout(w: number, h: number) {
    const narrow = w < 1050;
    const tall = h - TOP - 6;
    const model = sides(rows, { height: tall, from, whole: !!single, fault: (r) => faults(r, level).length > 0 });
    const map = model.map ? 44 : 0;
    const extra = Math.max(0, w - 1131);
    const LW = (narrow ? 216 : 278) + extra * 0.22 - map / 2;
    const G = (narrow ? 86 : 122) + extra * 0.1;
    const A = 15 + map;
    const B = A + LW + G;
    const P = B + LW + (narrow ? 22 : 28);
    return { narrow, model, LW, G, A, B, P, xa: A + LW, xm: A + LW + G / 2, tall };
  }

  /** The middle of the name of a line, and the height of its row without its cause. */
  function middle(line: Line, side: 'old' | 'new'): number {
    const span = line[side]!;
    if (!line.row) return TOP + span.y + span.h / 2;
    const cause = faults(line.row, level).length && (side === 'new' || !line.row.new) ? 20 : 0;
    return TOP + span.y + (span.h - cause) / 2;
  }

  const count = (side: 'old' | 'new') => rows.filter((r) => r[side]).length;
  // The date is written short when the long one does not hold beside the version and its arrows.
  function headWords(v: number, side: 'old' | 'new', narrow: boolean, room: number): string {
    const at = dates.get(v);
    const n = trouble ? shapes.find((s) => s.version === v)?.fields : count(side);
    const fields = n === undefined ? '' : tn('sch.diff.fields', n, { n: num(n) });
    const said = (when: string) => (when && fields ? t('sch.diff.head', { when, fields }) : when || fields);
    // Then the date goes: the rail above says it too.
    const short = at ? dateSaid(at, words, true) : '';
    const forms = [said(at && !narrow ? (at.bounded ? dateSaid(at, words) : when(at.at / 1000, (readAt ?? at.at) / 1000)) : short), said(short), fields || short];
    return forms.find((x) => textWidth(x, '13px sans-serif') <= room) ?? fitMiddle(forms[2], room, '13px sans-serif');
  }

  function bubble(r: SchemaRow, f: SchemaField): string {
    return [
      `${f.path} : ${f.type}${f.default === undefined ? '' : ` = ${f.default}`}`,
      ...(r.changes ?? []).map((c) => t(`sreg.diff.kind.${c.kind}` as Key, { path: c.path, old: c.old ?? '', new: c.new ?? '' })),
      ...(r.why ?? []).map((w) => `${w.split(':')[0].toUpperCase()} : ${tk(`sreg.diff.why.${w.split(':')[1]}`, {}, '')}`),
    ].join('\n');
  }
</script>

<div class="diff" data-testid="schema-changes" data-judged={diff?.judged ?? ''}>
  {#if trouble}
    <div class="said">
      {#if trouble === 'reading'}
        <p class="muted loading">{t('common.loading')}</p>
      {:else if trouble === 'failed'}
        <p class="muted" data-testid="schema-changes-failed">{t('sreg.diff.failed')}</p>
      {:else if trouble === 'unreadable'}
        <p class="muted" data-testid="schema-changes-unreadable">{t(diff?.reason === 'format' ? 'sreg.diff.format' : diff?.reason === 'reference' ? 'sreg.diff.reference' : 'sreg.diff.unreadable')}</p>
        <p><a data-go href={textHref}>{t('sch.diff.seeText')}</a></p>
      {:else}
        <p class="muted">{t('sch.top.unmeasured')}</p>
        <p><a data-go href={textHref}>{t('sch.diff.seeText')}</a></p>
      {/if}
    </div>
  {/if}
  <DrawBox label={t('sch.diff.draw')} minH={trouble ? 60 : 360}>
    {#snippet children(w, h)}
      {@const m = layout(w, h)}
      {#if single}
        {@render column(m, m.A, pair.to, 'new')}
      {:else if pair.from !== undefined}
        {@render column(m, m.A, pair.from, 'old')}
        {@render column(m, m.B, pair.to, 'new')}
      {/if}
      {#if single}
        {#each m.model.lines as line, i (i)}{@render cell(m, line, 'new', m.A)}{/each}
        <text class="m" x={m.B} y={TOP + 23}>{t('sch.diff.single')}</text>
        {#if m.model.next !== undefined}{@render button(m.A + m.LW - 208, TOP + m.tall - 30, 200, t('sch.diff.more'), () => (from = m.model.next!))}{/if}
        {#if from > 0}{@render button(m.A + 8, TOP + m.tall - 30, 170, t('sch.diff.top'), () => (from = 0))}{/if}
      {:else if !trouble}
        {#each m.model.lines as line, i (i)}{@render ribbon(m, line)}{/each}
        {#each m.model.lines as line, i (i)}
          {#if line.old}{@render cell(m, line, 'old', m.A)}{/if}
          {#if line.new}{@render cell(m, line, 'new', m.B)}{/if}
        {/each}
        {#each m.model.lines as line, i (i)}{@render pill(m, line)}{/each}
        {#if m.model.map}
          <rect class="map" x="15" y={TOP} width="26" height={m.tall} rx="7" />
          {#each m.model.map.marks as k, i (i)}<rect class="mark" class:gone={k.state === 'removed'} x="19" y={TOP + k.y - 1} width="18" height="2.6" />{/each}
          <rect class="window" x="14" y={TOP + m.model.map.window.y - 3} width="28" height={m.model.map.window.h + 3} rx="6" />
        {/if}
        {@const bottom = TOP + m.tall - 11}
        {#if m.model.next !== undefined}
          {@render button(m.B + m.LW - 210, bottom - 19, 200, m.model.below ? tn('sch.diff.below', m.model.below, { n: num(m.model.below) }) : t('sch.diff.more'), () => (from = m.model.next!))}
        {/if}
        {#if from > 0}{@render button(m.A + 8, bottom - 19, 170, t('sch.diff.top'), () => (from = 0))}{/if}
        {#if !changed.length}<text class="m" x={m.A} y={Math.min(h - 6, TOP + m.model.tall + 18)} data-testid="schema-changes-none">{t('sreg.diff.none')}</text>{/if}
      {/if}
      {#if verdict}
        <foreignObject x={m.P} y={TOP} width={Math.max(0, w - 15 - m.P)} height={Math.max(0, h - TOP)}>
          <div class="side">{@render verdict()}</div>
        </foreignObject>
      {/if}
    {/snippet}
  </DrawBox>
</div>

{#snippet button(x: number, y: number, width: number, text: string, run: () => void)}
  <DrawPick label={text} pressed={false} onpick={run}>
    <rect class="btn" {x} {y} {width} height="26" rx="13" />
    <text class="b" x={x + width / 2} y={y + 17.5} text-anchor="middle">{text}</text>
  </DrawPick>
{/snippet}

{#snippet arrow(x: number, y: number, sign: '‹' | '›', label: string, target: number | undefined, side: 'old' | 'new', testid: string)}
  {#if target === undefined}
    <g aria-hidden="true" data-testid={testid} data-off="true"><text class="m off" x={x + 16} y={y + 22} text-anchor="middle">{sign}</text></g>
  {:else}
    <DrawPick {label} pressed={false} onpick={() => onside(side, target)} data-testid={testid}>
      <rect class="hit" {x} {y} width="32" height="32" rx="6" />
      <text class="b step" x={x + 16} y={y + 22} text-anchor="middle">{sign}</text>
    </DrawPick>
  {/if}
{/snippet}

{#snippet column(m: ReturnType<typeof layout>, x: number, v: number | undefined, side: 'old' | 'new')}
  {#if v !== undefined}
    {@const step = side === 'old' ? pair.older : pair.newer}
    <rect class="col" class:draft={v === 0} {x} y={TOP} width={m.LW} height={m.model.tall} rx="10" />
    {#if !single && pair.to !== 0}
      {@render arrow(x + 1, TOP + 1, '‹', t(side === 'old' ? 'sch.diff.older' : 'sch.diff.newer'), step.prev, side, `schema-${side}-prev`)}
      {@render arrow(x + 63, TOP + 1, '›', t(side === 'old' ? 'sch.diff.olderNext' : 'sch.diff.newerNext'), step.next, side, `schema-${side}-next`)}
    {/if}
    {@const plain = single || pair.to === 0}
    <text class="b v" x={x + (plain ? 13 : 48)} y={TOP + 23} text-anchor={plain ? 'start' : 'middle'}>{v ? `v${v}` : t('sch.test.yours')}</text>
    <text class="m" x={x + m.LW - 10} y={TOP + 22} text-anchor="end">{headWords(v, side, m.narrow, m.LW - (v === 0 ? 140 : plain ? 50 : 104))}</text>
  {/if}
{/snippet}

{#snippet cell(m: ReturnType<typeof layout>, line: Line, side: 'old' | 'new', x: number)}
  {@const y = TOP + line[side]!.y}
  {#if !line.row}
    <rect class="fold" x={x + 5} y={y + 2} width={m.LW - 10} height="19" rx="5" />
    <text class="m" x={x + m.LW / 2} y={y + 16} text-anchor="middle">{tn('sch.diff.folded', line.fold!, { n: num(line.fold!) })}</text>
  {:else}
    {@const r = line.row}
    {@const f = r[side]!}
    {@const why = faults(r, level)}
    {@const red = why.length > 0 && (side === 'new' || !r.new)}
    {@const on = nameOf(r) === chosen}
    {@const c = middle(line, side)}
    {@const nw = Math.min(m.LW * 0.64, textWidth(f.path, '600 13px sans-serif'))}
    <DrawPick label={t('sch.diff.pick', { field: f.path, type: f.type })} pressed={on} onpick={() => onfield(nameOf(r))}>
      <g data-testid={r.state !== 'same' && (side === 'new' || !r.new) ? ITEM.testid : undefined} data-kind={r.changes?.[0]?.kind} data-path={f.path}>
        <title>{bubble(r, f)}</title>
        <rect class="hit" x={x + 5} y={y + 1} width={m.LW - 10} height={line[side]!.h - 2} rx="7" />
        {#if r.state === 'same' && !on && !red}
          <line class="rule" x1={x + 12} x2={x + m.LW - 12} y1={y} y2={y} />
        {:else}
          <rect class="row" class:red class:on class:in={r.state === 'added'} class:out={r.state === 'removed'} x={x + 5} y={y + 1.5} width={m.LW - 10} height={line[side]!.h - 3} rx="7" />
        {/if}
        <text class={r.state === 'removed' ? 'm' : 'b'} x={x + 13} y={c + 4.5}>{fitMiddle(f.path, nw + 1, '600 13px sans-serif')}</text>
        <text class="m" x={x + m.LW - 13} y={c + 4.5} text-anchor="end">{fitMiddle(typeWord(f, words), m.LW - 40 - nw, '13px sans-serif')}</text>
        {#if red}<text class="bad" x={x + 13} y={y + line[side]!.h - 8}>{fitMiddle([causeWords(r, why[0], words), why.length > 1 ? `+${why.length - 1}` : ''].filter(Boolean).join(' '), m.LW - 22, '13px sans-serif')}</text>{/if}
      </g>
    </DrawPick>
  {/if}
{/snippet}

{#snippet ribbon(m: ReturnType<typeof layout>, line: Line)}
  {@const r = line.row}
  {@const red = !!r && faults(r, level).length > 0}
  {#if line.old && line.new}
    {@const a = middle(line, 'old')}
    {@const b = middle(line, 'new')}
    {@const bend = `M${m.xa} ${a}C${m.xm} ${a} ${m.xm} ${b} ${m.B} ${b}`}
    {#if r?.state === 'changed'}
      <path class="band" class:red d={bend} />
      <path class="thread" class:red d={bend} />
    {:else}
      <path class="same" d={bend} stroke-width={r ? 9 : 17} />
    {/if}
  {:else if line.new && r}
    {@const b = middle(line, 'new')}
    <rect x={m.xm} y={b - 6} width={m.B + 5 - m.xm} height="12" fill="url(#gt-produced-flow)" opacity="0.4" />
    {@render badge('plus', m.B - 14, b)}
  {:else if line.old && r}
    {@const a = middle(line, 'old')}
    <rect class="away" x={m.xa - 5} y={a - 6} width={m.xm - m.xa + 5} height="12" />
    {@render badge('minus', m.xa + 14, a)}
  {/if}
{/snippet}

{#snippet pill(m: ReturnType<typeof layout>, line: Line)}
  {#if line.row?.state === 'changed' && line.old && line.new}
    {@const red = faults(line.row, level).length > 0}
    {@const text = fitMiddle(changeWord(line.row, m.narrow, words), m.G - 22, '600 13px sans-serif')}
    {#if text}
      {@const width = textWidth(text, '600 13px sans-serif') + 16}
      {@const y = (middle(line, 'old') + middle(line, 'new')) / 2}
      <rect class="pill" class:red x={m.xm - width / 2} y={y - 10} {width} height="20" rx="10" />
      <text class={red ? 'b bad' : 'b'} x={m.xm} y={y + 4.5} text-anchor="middle">{text}</text>
    {/if}
  {/if}
{/snippet}

<style>
  .diff {
    display: flex;
    flex: 1 0 auto;
    flex-direction: column;
  }
  .diff > :global(.box.fill) {
    flex: 1 1 0;
  }
  .said {
    padding: var(--s2) var(--s3);
  }
  .said p {
    margin: 0 0 var(--s1);
  }
  .side {
    height: 100%;
    overflow: auto;
    font-size: var(--t1);
  }
  .col {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .col.draft {
    stroke: var(--accent);
    stroke-dasharray: 6 4;
  }
  .v {
    font-size: var(--t3);
  }
  .step {
    font-size: var(--t3);
  }
  .off {
    font-size: var(--t3);
    opacity: 0.4;
  }
  .hit {
    fill: transparent;
  }
  .rule {
    stroke: var(--border);
  }
  .row {
    fill: var(--surface);
    stroke: var(--series-1);
  }
  .row.in {
    fill: color-mix(in srgb, var(--series-1) 10%, var(--surface));
  }
  .row.out {
    stroke: var(--muted);
    stroke-dasharray: 4 3;
  }
  .row.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .row.red {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .fold {
    fill: var(--surface-2);
  }
  .same {
    fill: none;
    stroke: var(--surface-2);
  }
  .band {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 12;
    opacity: 0.2;
  }
  .thread {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.6;
  }
  .band.red,
  .thread.red {
    stroke: var(--bad);
  }
  .away {
    fill: var(--muted);
    opacity: 0.18;
  }
  .pill {
    fill: var(--surface);
    stroke: var(--series-1);
    stroke-width: 1.4;
  }
  .pill.red {
    stroke: var(--bad);
  }
  .map {
    fill: var(--surface-2);
    stroke: var(--border-strong);
  }
  .mark {
    fill: var(--series-1);
  }
  .mark.gone {
    fill: var(--muted);
  }
  .window {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2.2;
  }
  .btn {
    fill: var(--surface);
    stroke: var(--accent);
  }
</style>
