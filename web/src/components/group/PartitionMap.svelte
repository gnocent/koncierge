<script lang="ts">
  // v34 hd: the map of the lag by partition, a treemap of two levels. A frame per topic (name, worst lag in time, msg/s), a cell per partition in it:
  // the area is what the partition reads (what arrives on it when it is blocked), the colour its lag in time on the scale A, a grey hatched cell
  // has no rate, a blocked one is ringed and signed «!». A click on a cell picks the partition (the sheet opens on the right). Presentation only:
  // the page gives the weights and the readings, the layout is lib/partmap.ts.
  import type { ReadRef } from '../../lib/lagtime';
  import type { Position } from '../../lib/api';
  import { delayScale } from '../../lib/heat';
  import { duration, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { layMap, type Cell, type Frame, type MapTopic } from '../../lib/partmap';

  let {
    topics,
    rowsOf,
    level,
    seconds,
    rateOf,
    slopeOf,
    holderOf,
    manual,
    picked,
    onpick,
    refOf,
    height,
  }: {
    topics: MapTopic[];
    rowsOf: (topic: string) => Position[];
    /** The class of colour of a partition (scale A), null without a rate. */
    level: (topic: string) => (p: Position) => string | null;
    /** The lag of a partition in time, null without a rate. */
    seconds: (topic: string, lag: number | undefined) => number | null;
    rateOf: (topic: string) => number;
    /** The slope of the lag of a topic, said in words; empty when none is read. */
    slopeOf: (topic: string) => string;
    holderOf: (p: Position) => string | undefined;
    manual: boolean;
    picked: { topic: string; partition: number } | null;
    onpick: (topic: string, partition: number) => void;
    /** The reference rate of a topic (its source: the mean of the period or the usual), null when none. */
    refOf: (topic: string) => ReadRef | null;
    height: number;
  } = $props();

  let width = $state(0);
  const frames = $derived(layMap(topics, width, height));
  const scale = delayScale(1);
  const rate = (n: number) => num(Math.round(n * 10) / 10);
  const clsIndex = (c: string | null) => (c === null ? -1 : Number(c.slice(1)));
  const lagText = (s: number | null, lag: number | undefined) => (lag === 0 ? t('group.map.upToDate') : s === null ? '—' : s < 1 ? '< 1 s' : duration(s * 1000));

  /** The worst partition of some topics: the most advanced class of the scale, then the biggest lag. Null when none has a colour (nothing is read). */
  function worstIn(names: string[]) {
    let best: { row: Position; i: number; topic: string } | null = null;
    for (const topic of names) {
      const lv = level(topic);
      for (const row of rowsOf(topic)) {
        const i = clsIndex(lv(row));
        if (i < 0) continue;
        if (!best || i > best.i || (i === best.i && (row.lag ?? 0) > (best.row.lag ?? 0))) best = { row, i, topic };
      }
    }
    return best ? { cls: level(best.topic)(best.row), secs: seconds(best.topic, best.row.lag), lag: best.row.lag } : null;
  }
  const worstOf = (topic: string) => worstIn([topic]);
  const headOf = (f: Frame) => {
    const name = f.topic!.topic;
    const w = worstOf(name);
    const r = rate(rateOf(name));
    const meta = w ? t(f.w < 130 ? 'group.map.meta' : 'group.map.metaLong', { lag: lagText(w.secs, w.lag), rate: r }) : t('group.map.stopped');
    return { name, w, meta };
  };
  const restRate = (f: Frame) => (f.left ?? []).reduce((n, x) => n + rateOf(x.topic), 0);
  const restMeta = (f: Frame) => {
    const w = worstIn((f.left ?? []).map((x) => x.topic));
    return w ? t('group.map.restMeta', { lag: lagText(w.secs, w.lag), rate: rate(restRate(f)) }) : t('group.map.restMetaNone', { rate: rate(restRate(f)) });
  };
  /** The worst lag among partitions gathered in a cell, said in time; empty when none has a rate. */
  const moreWorst = (topic: string, c: Cell) => {
    const lv = level(topic);
    const rows = rowsOf(topic);
    let best: Position | null = null;
    for (const h of c.hidden ?? []) {
      const row = rows.find((r) => r.partition === h.partition);
      if (row && lv(row) !== null && (!best || (row.lag ?? 0) > (best.lag ?? 0))) best = row;
    }
    return best ? lagText(seconds(topic, best.lag), best.lag) : '';
  };
  const info = (topic: string, c: Cell) => {
    const p = c.part!.partition;
    const row = rowsOf(topic).find((r) => r.partition === p);
    const cls = row ? level(topic)(row) : null;
    const read = (row?.rate ?? 0) > 0;
    const blocked = !!row && !read && (row.lag ?? 0) > 0 && cls !== null;
    const secs = row ? seconds(topic, row.lag) : null;
    const grey = cls === null;
    const sign = row?.beyond_end ? 'beyond' : manual ? 'manual' : undefined;
    const reasons = [row?.beyond_end ? t('group.pg.beyond', { n: num(row.beyond_end) }) : '', manual ? t('group.pg.manual') : ''].filter(Boolean);
    const unknownArrival = blocked && c.part!.weight <= 0;
    const speed = unknownArrival ? t('group.map.arrivalUnknown') : `${rate(read ? row!.rate! : c.part!.weight)} msg/s`;
    const state = grey ? t('group.map.noRate') : `${lagText(secs, row?.lag)} · ${speed}${blocked ? ` (${t('group.map.blocked')})` : ''}`;
    const tip = [`${topic} p${p} · ${state}`, row ? (holderOf(row) ?? t('group.pg.noReader')) : '', ...reasons].filter(Boolean).join(' · ');
    return { p, secs, cls, blocked, grey, sign, tip, big: c.w >= 58 && c.h >= 34, mid: c.w >= 30 && c.h >= 18, lag: grey ? t('group.map.noLag') : lagText(secs, row?.lag) };
  };
</script>

<div class="wrap" data-testid="group-map">
  <div class="map" style:height={`${height}px`} bind:clientWidth={width} data-testid="group-map-area">
    {#each frames as f (f.kind === 'rest' ? '·rest' : f.topic!.topic)}
      {#if f.kind === 'rest'}
        <div class="frame plus" style:left="{f.x}px" style:top="{f.y}px" style:width="{f.w}px" style:height="{f.h}px" title={t('group.map.restTip', { n: num(f.n ?? 0) })} data-testid="group-map-rest" data-n={f.n}>
          <b>{t('group.map.rest', { n: num(f.n ?? 0) })}</b>
          <span>{restMeta(f)}</span>
        </div>
      {:else}
        {@const h = headOf(f)}
        <div class="frame" class:stopped={!h.w} style:left="{f.x}px" style:top="{f.y}px" style:width="{f.w}px" style:height="{f.h}px" use:tip={[h.name, tn('unit.partitions', f.topic!.parts.length), h.meta, slopeOf(h.name) ? t('lagtrend.tree.slope', { s: slopeOf(h.name) }) : ''].filter(Boolean).join(' · ')} data-testid="group-map-frame" data-topic={h.name} data-nopos={f.topic!.parts.length === 0 ? '' : undefined}>
          {#if f.head}
            <div class="head" style:height="{f.head}px">
              <div class="name" data-testid="group-map-title">{#each h.name.split(/(?<=[.-])/) as bit}{bit}<wbr />{/each}</div>
              <div class="meta"><i class="dot" style:background={h.w?.cls ? `var(--hm-${h.w.cls})` : 'var(--mute)'}></i>{h.meta}</div>
            </div>
          {/if}
          {#if f.topic!.parts.length === 0 && f.h > 40}<span class="nopos muted">{t('group.map.noPosition')}</span>{/if}
        </div>
        {#each f.cells as c (c.kind === 'more' ? '·more' : c.part!.partition)}
          {@const box = `left:${c.x + 1}px;top:${c.y + 1}px;width:${Math.max(c.w - 2, 1)}px;height:${Math.max(c.h - 2, 1)}px`}
          {#if c.kind === 'more'}
            {@const worst = moreWorst(f.topic!.topic, c)}
            {@const tip = t('group.map.moreTip', { n: num(c.n ?? 0), topic: f.topic!.topic }) + (worst ? t('group.map.moreWorst', { lag: worst }) : '')}
            <div class="cell plus" style={box} title={tip} data-testid="group-map-more" data-n={c.n}>{c.w > 56 && c.h > 20 ? t('group.map.more', { n: num(c.n ?? 0) }) : ''}</div>
          {:else}
            {@const i = info(f.topic!.topic, c)}
            {@const ref = refOf(f.topic!.topic)}
            <button
              type="button"
              class="cell"
              class:grey={i.grey}
              class:blocked={i.blocked}
              class:hatch={i.grey}
              style={box}
              style:--c={i.cls ? `var(--hm-${i.cls})` : 'var(--mute)'}
              data-sign={i.sign}
              data-level={i.cls ?? 'none'}
              data-blocked={i.blocked ? '' : undefined}
              data-secs={i.secs ?? undefined}
              data-source={ref?.source}
              data-ref-rate={ref?.rate}
              data-topic={f.topic!.topic}
              data-partition={i.p}
              title={i.tip}
              aria-label={i.tip}
              aria-pressed={picked?.topic === f.topic!.topic && picked.partition === i.p}
              data-testid="group-part-{f.topic!.topic}-{i.p}"
              onclick={() => onpick(f.topic!.topic, i.p)}>{#if i.mid}<b>p{i.p}</b>{/if}{#if i.big}{i.lag}{/if}{#if i.sign}<i class="sign" aria-hidden="true">{i.sign === 'beyond' ? '»' : '✎'}</i>{/if}</button>
          {/if}
        {/each}
      {/if}
    {/each}
  </div>
  <div class="legend" data-testid="group-map-legend">
    <span>{t('group.map.legend')}</span>
    <span class="scale" style:background={scale.gradient}>
      {#each scale.ticks as k, n (n)}<span class:last={k.at >= 1} style:left={k.at >= 1 ? undefined : `${k.at * 100}%`}>{k.text}</span>{/each}
    </span>
    <span class="it"><i class="sw g"></i>{t('group.map.legendGrey')}</span>
    <span class="it"><i class="sw b"></i>{t('group.map.legendBlocked')}</span>
    <span class="it"><i class="sw p"></i>{t('group.map.legendMore')}</span>
    <span>{t('group.map.legendArea')}</span>
  </div>
</div>

<style>
  .wrap {
    min-width: 0;
  }
  .map {
    position: relative;
    width: 100%;
    background: var(--surface-2);
    border-radius: var(--r1);
    overflow: hidden;
  }
  .frame {
    position: absolute;
    box-sizing: border-box;
    background: var(--surface);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    overflow: hidden;
  }
  .frame.stopped {
    background: var(--surface-2);
  }
  .head {
    padding: var(--s1) var(--s2) 0;
    overflow: hidden;
    line-height: 16px;
  }
  .name {
    font-size: var(--t1);
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .meta {
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .dot {
    display: inline-block;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    margin-right: var(--s1);
  }
  .nopos {
    position: absolute;
    left: 6px;
    bottom: 4px;
    font-size: var(--t1);
  }
  .cell {
    --c: var(--hm-a0);
    position: absolute;
    box-sizing: border-box;
    z-index: 1;
    padding: 0 var(--s1);
    border: 1px solid var(--c);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--c) 70%, var(--surface-2));
    box-shadow: none;
    color: var(--text);
    font-size: var(--t1);
    line-height: 14px;
    text-align: left;
    overflow: hidden;
    display: block;
    cursor: pointer;
  }
  .cell b {
    display: block;
    font-family: var(--mono);
    font-weight: 600;
  }
  .cell:hover {
    filter: brightness(1.08);
    z-index: 2;
  }
  .cell.grey {
    background: var(--surface-2);
    color: var(--muted);
    border-style: dotted;
  }
  /* A partition nobody reads, or a stopped topic: hatched, as what is not known elsewhere. */
  .cell.hatch {
    background: repeating-linear-gradient(135deg, var(--mute) 0 2px, var(--surface-2) 2px 5px);
  }
  .cell.blocked {
    box-shadow: inset 0 0 0 2px var(--text);
  }
  /* The focus ring is inside the cell (nothing clips or covers it) and above its neighbours; on a blocked cell it sits inside the blocked ring. */
  .cell:focus-visible {
    outline: 3px solid var(--accent);
    outline-offset: -3px;
    z-index: 5;
  }
  .cell.blocked:focus-visible {
    outline-offset: -5px;
  }
  .cell .sign {
    position: absolute;
    right: 2px;
    bottom: 0;
    font-style: normal;
    font-weight: 700;
    line-height: 14px;
  }
  .cell.blocked::after {
    content: '!';
    position: absolute;
    top: 0;
    right: 0;
    width: 14px;
    height: 14px;
    background: var(--text);
    color: var(--surface);
    font-weight: 700;
    line-height: 14px;
    text-align: center;
    border-bottom-left-radius: 4px;
  }
  .cell[aria-pressed='true'] {
    box-shadow:
      0 0 0 2px var(--accent),
      0 0 0 4px var(--surface);
    z-index: 4;
  }
  .cell.plus,
  .frame.plus {
    background: var(--surface);
    border: 1px dashed var(--muted);
    color: var(--muted);
    cursor: default;
  }
  .frame.plus {
    cursor: default;
    display: flex;
    flex-direction: column;
    justify-content: center;
    align-items: center;
    gap: var(--s1);
    padding: var(--s2);
    text-align: center;
    font-size: var(--t1);
  }
  .frame.plus b {
    color: var(--text);
    font-size: var(--t2);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s4);
    margin-top: var(--s3);
    font-size: var(--t1);
    color: var(--muted);
  }
  .scale {
    position: relative;
    width: 480px;
    max-width: 100%;
    height: 16px;
    border-radius: var(--r1);
    flex: none;
  }
  .scale span {
    position: absolute;
    top: 0;
    padding: 0 var(--s1);
    font-size: var(--t1);
    line-height: 16px;
    font-weight: 600;
    color: var(--text);
    text-shadow: 0 0 3px var(--surface);
  }
  .scale span.last {
    right: 0;
  }
  .it {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .sw {
    width: 14px;
    height: 14px;
    border-radius: var(--r1);
    flex: none;
    box-sizing: border-box;
  }
  .sw.g {
    background: repeating-linear-gradient(135deg, var(--mute) 0 2px, var(--surface-2) 2px 5px);
    border: 1px solid var(--border-strong);
  }
  .sw.b {
    background: var(--bad);
    outline: 2px solid var(--text);
    outline-offset: -2px;
  }
  .sw.p {
    border: 1px dashed var(--muted);
  }
</style>
