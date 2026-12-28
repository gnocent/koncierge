<script lang="ts">
  import { nextNamed, nextSaid, type Next } from '../../lib/again.svelte';
  import Loupe from '../../components/group/draw/Loupe.svelte';
  // Partitioning, several topics to take up again: a line each, the criterion passed against its limit, what is proposed; the rest
  // counted by family.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { bytes, written } from '../../lib/format';
  import { tint } from '../../lib/groupDraw';
  import { count } from '../../lib/groupSay';
  import type { PartitioningView } from '../../lib/api/topics';
  import { t, tn, type Key } from '../../lib/i18n';
  import { overShares, SPLIT_LINE_H, SPLIT_NARROW, sharePercent, type SplitLine, type splitRest } from './split';

  let { lines, rest, cause, chosen, w, h, onpick, next, view }: {
    /** What a second click on a topic does once it is chosen: the magnifying glass. */
    next: (topic: string) => Next | undefined;
    lines: SplitLine[];
    /** The partitioning view: its over partitioned list says what these topics weigh together. */
    view?: PartitioningView;
    /** The topics without a line, once `fits` are named. */
    rest: (named: SplitLine[]) => ReturnType<typeof splitRest>;
    cause: string | null;
    chosen: string | undefined;
    w: number;
    h: number;
    onpick: (topic: string) => void;
  } = $props();

  const wide = $derived(w >= 1000);
  // In a narrow window a line is two: the topic and what is proposed, then the criterion passed.
  const narrow = $derived(w < SPLIT_NARROW);
  const total = $derived(lines.length + rest(lines).total);
  const room = $derived(h - 42 - 74 - (total > 11 ? 40 : 0));
  const fits = $derived(narrow ? Math.min(8, total) : Math.max(1, Math.floor(room / 32)));
  const shown = $derived(lines.slice(0, fits));
  const others = $derived(rest(shown));
  const step = $derived(narrow ? SPLIT_LINE_H : total > fits ? room / Math.max(1, shown.length) : Math.min(44, room / Math.max(1, shown.length)));
  const X = $derived({ n: 14, p: wide ? 330 : 250, r: wide ? 430 : 330, g: wide ? 640 : 500, s: w - (wide ? 230 : 206), e: w - 14 });
  const gw = $derived(X.s - X.g - (wide ? 90 : 74));
  const most = $derived(Math.max(1.6, ...shown.map((l) => (l.reason?.threshold ? l.reason.value / l.reason.threshold : 0))));
  const k = $derived(gw / most);
  const under = $derived(lines.filter((l) => l.way === 'under').length);
  const head = $derived(!under ? tn('tboard.split.tooMany', total, { n: count(total) }) : under < lines.length ? tn('tboard.split.mixed', total, { n: count(total) }) : tn('tboard.split.short', total, { n: count(total) }));

  const pct = (part: number) => {
    const p = sharePercent(part);
    return p.less ? t('tboard.split.pctLess') : t('tboard.split.percent', { v: written(p.v, 1) });
  };
  const said = (s: { replicas: number; writes: number }, key: Key) => t(key, { r: pct(s.replicas), w: pct(s.writes) });
  // Those shares are of the topics cut too much only: they are told of the whole list when it holds no other.
  const sum = $derived(view ? overShares(view) : null);
  // An over partitioned topic says what it weighs in place of the reason, which is only that it has too many partitions.
  const weighs = (l: SplitLine) => (l.reason?.kind === 'over' && l.shares ? said(l.shares, wide ? 'tboard.split.sharesLine' : 'tboard.split.sharesShort') : '');
  const why = (l: SplitLine) => weighs(l) || (l.reason ? t(`tboard.split.why.${l.reason.kind}${wide ? '' : 'Short'}`) : '');
  const whyTitle = (l: SplitLine) => (l.reason?.kind === 'over' && l.shares ? said(l.shares, 'tboard.split.sharesFull') : '');
  const value = (l: SplitLine) => {
    const r = l.reason!;
    if (r.kind === 'size') return t('tboard.split.percent', { v: written(r.value, 1) });
    if (r.kind === 'rate') return `${bytes(r.value)}/s`;
    return t('tboard.split.outOfTen', { v: count(r.value), max: count(r.threshold) });
  };
  // The families of the rest, as many as the line holds.
  const chips = $derived.by(() => {
    let x = X.n + 26 + textWidth(tn('tboard.split.others', others.total, { n: count(others.total) }), '600 13px sans-serif') + 16;
    let left = others.total;
    const out: { x: number; w: number; family: string; topics: number }[] = [];
    for (const f of others.families) {
      const cw = 26 + textWidth(`${f.family} `, '13px sans-serif') + textWidth(count(f.topics), '600 13px sans-serif');
      if (x + cw > X.e - 90) break;
      out.push({ x, w: cw, ...f });
      x += cw + 6;
      left -= f.topics;
    }
    return { out, x, left };
  });
  const restY = $derived(74 + shown.length * step + 10);
  const key = (e: KeyboardEvent, topic: string) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    onpick(topic);
  };
</script>

{#snippet narrowLine(l: SplitLine, y: number)}
  {@const over = l.reason?.threshold ? l.reason.value / l.reason.threshold : 0}
  {@const g = w - 14 - 150}
  <DrawPicto name="messages" size={16} x={16} y={y + 8} />
  <text class="b" x="40" y={y + 21}><title>{l.topic}</title>{fitMiddle(l.topic, w - 190, '600 13px sans-serif')}</text>
  {#if l.proposed !== null}
    {@render chip(w - 134, y + 16, 44, count(l.partitions), false)}
    <path class="arrow" d="M{w - 84} {y + 16}h14m-4-3 4 3-4 3" />
    {@render chip(w - 64, y + 16, 50, count(l.proposed), true)}
  {:else}
    <text class="m" x={w - 14} y={y + 21} text-anchor="end">{t('tboard.split.noHelp')}</text>
  {/if}
  <text class="m" x="16" y={y + 49}>{#if whyTitle(l)}<title>{whyTitle(l)}</title>{/if}{fitMiddle(why(l), g - 26, '13px sans-serif')}</text>
  {#if l.reason}
    <rect class="under" x={g} y={y + 39} width={Math.min(60, (over * 60) / most)} height="12" rx="3" />
    <line class="limit" x1={g + 60 / most} x2={g + 60 / most} y1={y + 34} y2={y + 56} />
    <text class="b bad" x={w - 14} y={y + 49} text-anchor="end">{value(l)}</text>
  {/if}
{/snippet}

{#snippet chip(x: number, y: number, cw: number, text: string, on: boolean)}
  <rect class="chip" class:on {x} y={y - 11} width={cw} height="22" rx="5" fill={tint('kept', 'bed')} />
  <text class="b" x={x + cw / 2} y={y + 4.5} text-anchor="middle">{text}</text>
{/snippet}

<g data-testid="org-split-lines">
  {#if narrow}
    <text class="m" x="14" y="27"><tspan class="strong">{head}</tspan></text>
    <text class="m" x="14" y="50">{fitMiddle(cause ? t('tboard.split.ceiling', { group: cause }).replace(/^[\s,:]+/, '') : sum && !under ? said(sum, 'tboard.split.sharesShort') : t('tboard.split.worst').replace(/^[\s,:]+/, ''), w - 28, '13px sans-serif')}</text>
  {:else}
    <text class="m" x="14" y="27"><tspan class="strong">{head.split(' ')[0]} {head.split(' ')[1]}</tspan>{head.slice(head.indexOf(' ', head.indexOf(' ') + 1))}{#if sum && !under}{said(sum, wide ? 'tboard.split.sharesTotal' : 'tboard.split.sharesTotalShort')}{/if}{#if cause}{t('tboard.split.ceiling', { group: cause })}{:else}{t('tboard.split.worst')}{/if}</text>
    {#each [[X.n, t('tboard.split.col.topic')], [X.p, t('tboard.split.col.partitions')], [X.r, t('tboard.split.col.excess')], [X.s + 14, t('tboard.split.col.proposed')]] as [x, name] (name)}
      <text class="m" x={x} y="58">{name}</text>
    {/each}
    <text class="m" x={X.g + k} y="58" text-anchor="middle">{t('tboard.split.col.limit')}</text>
  {/if}
  {#each shown as l, i (l.topic)}
    {@const y = 74 + i * step}
    {@const c = y + step / 2}
    {@const over = l.reason?.threshold ? l.reason.value / l.reason.threshold : 0}
    <g class="line" role="button" tabindex="0" aria-pressed={l.topic === chosen} aria-label={next(l.topic) ? nextNamed(next(l.topic)!, l.topic) : l.topic} data-testid="org-split-line" data-topic={l.topic} onclick={() => onpick(l.topic)} onkeydown={(e) => key(e, l.topic)}>
      <rect class="hit" class:on={l.topic === chosen} x={X.n - 7} y={y + 1} width={X.e - X.n + 14} height={Math.max(0, step - 2)} rx="8" />
      {#if next(l.topic)}<Loupe x={(narrow ? w - 6 : X.e + 2)} y={y + 6} />{/if}
      {#if i && l.topic !== chosen}<line class="sep" x1={X.n} x2={X.e} y1={y} y2={y} />{/if}
      {#if narrow}
        {@render narrowLine(l, y)}
      {:else}
      <DrawPicto name="messages" size={16} x={X.n + 2} y={c - 8} />
      <text class="b" x={X.n + 26} y={c + 4.5}><title>{l.topic}</title>{fitMiddle(l.topic, X.p - X.n - 40, '600 13px sans-serif')}</text>
      {@render chip(X.p, c, 44, count(l.partitions), false)}
      <text x={X.r} y={c + 4.5}>{#if whyTitle(l)}<title>{whyTitle(l)}</title>{/if}{fitMiddle(why(l), X.g - X.r - 12, '13px sans-serif')}</text>
      {#if l.reason}
        <rect class="under" x={X.g} y={c - 6} width={Math.min(k, over * k)} height="12" rx="3" />
        {#if over > 1}<rect class="excess" x={X.g + k} y={c - 6} width={(over - 1) * k} height="12" rx="3" />{/if}
        <line class="limit" x1={X.g + k} x2={X.g + k} y1={y} y2={y + step} />
        <text class="b bad" x={X.g + Math.max(1, over) * k + 9} y={c + 4.5}>{value(l)}</text>
      {/if}
      {#if l.proposed !== null}
        {@render chip(X.s + 14, c, 44, count(l.partitions), false)}
        <path class="arrow" d="M{X.s + 66} {c}h22m-5-4 5 4-5 4" />
        {@render chip(X.s + 98, c, 50, count(l.proposed), true)}
        {#if l.fresh}<text class="m" x={X.s + 156} y={c + 4.5}>{t(wide ? 'tboard.split.new' : 'tboard.split.newShort')}</text>{/if}
      {:else}
        <text x={X.s + 14} y={c + 4.5}>{t('tboard.split.noHelp')}</text>
      {/if}
      {/if}
    </g>
  {/each}
  {#if others.total > 0}
    <line class="rule" x1={X.n} x2={X.e} y1={restY - 8} y2={restY - 8} />
    <text class="b" x={X.n + 26} y={restY + 16.5} data-testid="org-split-others">{tn('tboard.split.others', others.total, { n: count(others.total) })}</text>
    {#each narrow ? [] : chips.out as f (f.family)}
      <rect class="family" x={f.x} y={restY} width={f.w} height="24" rx="12" />
      <text x={f.x + 10} y={restY + 16.5}>{f.family} <tspan class="b">{count(f.topics)}</tspan></text>
    {/each}
    {#if !narrow && chips.left > 0 && chips.out.length < others.families.length}<text class="m" x={chips.x + 4} y={restY + 16.5}>{t('tboard.split.andMore', { n: count(chips.left) })}</text>{/if}
  {/if}
</g>

<style>
  .strong {
    fill: var(--text);
    font-weight: 600;
  }
  .line {
    cursor: pointer;
  }
  .line:focus-visible .hit {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .hit {
    fill: transparent;
  }
  .hit.on {
    fill: color-mix(in srgb, var(--accent) 5%, var(--surface));
    stroke: var(--accent);
    stroke-width: 2;
  }
  .sep {
    stroke: var(--border);
  }
  .rule {
    stroke: var(--border-strong);
  }
  .chip {
    stroke: var(--kept);
    stroke-width: 1;
  }
  .chip.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .under {
    fill: color-mix(in srgb, var(--muted) 24%, transparent);
  }
  .excess {
    fill: color-mix(in srgb, var(--bad) 40%, var(--surface));
    stroke: var(--bad);
  }
  .limit {
    stroke: var(--bad);
    stroke-width: 1.2;
  }
  .arrow {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .family {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
</style>
