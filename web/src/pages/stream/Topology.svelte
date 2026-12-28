<script lang="ts">
  // The summary of an application of 4 steps at most: what it reads, its steps and the state they keep. The geometry is `topology.ts`.
  import AgedArea from '../../components/group/draw/AgedArea.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import Pic from '../../components/group/draw/DrawPicto.svelte';
  import Barrel from '../../components/streams/Barrel.svelte';
  import StreamDefs from '../../components/streams/StreamDefs.svelte';
  import type { StreamNodeKind } from './detail';
  import type { StreamApp } from '../../lib/api/ecosystem';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { windowMs } from '../../components/TimeBand.svelte';
  import { bytes } from '../../lib/format';
  import { spanWords } from '../../lib/heat';
  import type { Key } from '../../lib/i18n';
  import Legend from './Legend.svelte';
  import { lateLevel } from '../../lib/groupFacts';
  import { link, tint } from '../../lib/groupDraw';
  import { kilo, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { areaOf, type StreamPeriod } from '../../lib/streamsDraw';
  import { topology, waiting, type Step } from './topology';
  import Pipe from './Pipe.svelte';
  import { lagRead } from '../../components/streams/lagRead';
  import { reading } from '../../lib/readout';

  let { app, period, selected, onpick }: { app: StreamApp; period: StreamPeriod; selected: string | null; onpick: (kind: StreamNodeKind, id: string) => void } = $props();

  let width = $state(0);
  /** Under it the drawing scrolls: a card of a window of 1280 is wider, its outputs stay in sight. */
  const LEAST = 940;
  let innerHeight = $state(900);
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const fit = (text: string, w: number) => fitMiddle(text, w, `600 13px ${family}`);
  const draw = (w: number) => topology(app, w, Math.max(360, innerHeight - 400));
  const height = $derived(draw(Math.max(LEAST, width)).height);

  const tone = (ms: number | null) => {
    const l = lateLevel(ms);
    return l === 'bad' || l === 'warn' ? l : null;
  };
  const known = (v: number | null | undefined): v is number => v !== null && v !== undefined;

  /** The words under the curve of a step; an age that is not known is never said up to date. */
  function said(s: Step) {
    const w = waiting(app, s.index);
    if (w.lag === null) return { text: t('sapp.life.unmeasured'), tone: 'm' };
    const unread = t(w.lag === 1 ? 'slist.top.unread.one' : 'slist.top.unread.other', { v: kilo(w.lag) });
    const age = w.behind_ms !== null && w.behind_ms >= 60_000 ? t('sapp.life.oldest', { d: span(w.behind_ms / 1000) }) : app.behind_judged !== false && (w.behind_ms !== null || w.lag === 0) ? t('sapp.life.upToDate') : t('sapp.life.notJudged');
    return { text: s.w > 200 ? `${unread}, ${age}` : unread, tone: tone(w.behind_ms) ?? '' };
  }
  function curve(s: Step, base: number) {
    const l = app.lags?.find((x) => x.index === s.index);
    const series = areaOf(l?.day, l?.hours, period);
    if (!series?.lag.some(known)) return null;
    const max = Math.max(1, ...series.lag.filter(known));
    return { cells: series.lag, ages: series.behind, x0: s.x + 12, x1: s.x + s.w - 12, base, k: 36 / (max * 1.08), from: series.from, step: series.step * 1000 };
  }
  const copies = (n: number | null) => (n === null ? '' : `, ${tn('sapp.topo.copies', n)}`);
</script>

<svelte:window bind:innerHeight />

<Legend testid="stream-legend" items={['certain', 'supposed', ...(app.stores.some((k) => k.approx) ? ['approx' as const] : []), ...(draw(900).pipes.some((p) => p.stuck) ? ['stuck' as const] : []), 'scale']}>
<div class="topo" data-testid="stream-drawing" bind:clientWidth={width}>
  <DrawDefs />
  <StreamDefs />
  {#if width}
    <DrawBox label={t('sapp.topo.draw')} h={height} minW={draw(Math.max(LEAST, width)).width}>
      {#snippet children(w)}
        {@const f = draw(w)}
        {@const first = f.steps[0]}
        {@const last = f.steps.at(-1)}
        {@const mid = f.steps[0] ? f.steps[0].y + f.steps[0].h / 2 : 0}
        <text class="m" font-size="13" x="14" y="24">{t('sapp.topo.head.read')}</text>
        {#if first}<text class="m" font-size="13" x={first.x} y="24">{t('sapp.topo.head.steps', { d: spanWords(windowMs(period) / 1000) })}</text>{/if}
        {#if first}
          {@const total = f.sources.reduce((n, s) => n + s.thick, 0)}
          {#each f.sources as s, i (s.topic)}
            {@const at = first.y + first.h / 2 - total / 2 + f.sources.slice(0, i).reduce((n, o) => n + o.thick, 0)}
            <path d={link(s.x + s.w, s.y + s.h / 2 - s.thick / 2, first.x, at, s.thick, s.thick)} fill={tint('read', 'flow')}><title>{t('sapp.topo.assumed', { name: s.topic })}</title></path>
          {/each}
        {/if}
        {#each f.sources as s (s.topic)}
          {@const mid = s.y + s.h / 2}
          {@const late = tone(s.behind_ms)}
          <DrawPick label={s.topic} pressed={selected === `src:${s.topic}`} onpick={() => onpick('src', s.topic)} data-testid="stream-source" data-topic={s.topic}>
            <rect class="box {late === 'bad' ? 'bad' : ''}" class:chosen={selected === `src:${s.topic}`} x={s.x} y={s.y} width={s.w} height={s.h} rx="9" />
            <Pic name="messages" x={s.x + 9} y={mid - 17} size={18} />
            <text class="b" font-size="13" x={s.x + 34} y={mid - 4}><title>{s.topic}</title>{fit(s.topic, s.w - 42)}</text>
            <text class={late ?? 'm'} font-size="13" x={s.x + 34} y={mid + 14}>{s.lag === null ? t('sapp.life.unmeasured') : t(s.lag === 1 ? 'slist.top.unread.one' : 'slist.top.unread.other', { v: kilo(s.lag) })}</text>
          </DrawPick>
        {/each}
        {#if f.moreSources}<text class="m" font-size="12" x="14" y={f.sources.at(-1)!.y + f.sources.at(-1)!.h + 16}>{t('slist.more', { n: f.moreSources })}</text>{/if}

        {#each f.steps as s (s.index)}
          {@const foot = s.y + s.h - 34}
          {@const words = said(s)}
          {@const area = curve(s, foot)}
          <rect class="step" class:bad={s.bad || tone(waiting(app, s.index).behind_ms) === 'bad'} x={s.x} y={s.y} width={s.w} height={s.h} rx="12" />
          <DrawPick label={t('sapp.topo.step', { n: s.index })} pressed={selected === `step:${s.index}`} onpick={() => onpick('step', String(s.index))} data-testid="stream-step">
            <text class="b" font-size="15" x={s.x + 14} y={s.y + 25}>{t('sapp.topo.step', { n: s.index })}</text>
          </DrawPick>
          {#if s.w > 200}<text class="m" font-size="13" x={s.x + s.w - 14} y={s.y + 25} text-anchor="end">{tn('unit.partitions', s.partitions)}</text>{/if}
          {#each s.stores as k (k.changelog)}
            {@const bx = s.x + 16}
            {@const size = k.bytes === null ? t('sdraw.legend.unsized') : bytes(k.bytes)}
            <DrawPick label={k.name} pressed={selected === `store:${k.name}`} onpick={() => onpick('store', k.name)} data-testid="stream-store" data-store={k.name} data-approx={String(k.approx)}>
              <rect class="store" class:chosen={selected === `store:${k.name}`} x={s.x + 8} y={k.y} width={s.w - 16} height={k.h - 4} rx="7" />
              <Barrel x={bx} base={k.y + k.h - 7} w={22} h={k.h - 11} part={k.part} red={k.copies === 1} />
              <text class="b" font-size="13" x={bx + 32} y={k.y + k.h / 2 - 3}><title>{k.name}</title>{fit(k.name, s.w - 68 - (k.approx ? 14 : 0))}{k.approx ? ' ≈' : ''}</text>
              <text class={k.copies === 1 ? 'bad' : 'm'} font-size="13" x={bx + 32} y={k.y + k.h / 2 + 14}>{fit(`${size}${copies(k.copies)}`, s.w - 58)}</text>
            </DrawPick>
          {/each}
          {#if s.moreStores}<text class="m" font-size="12" x={s.x + 16} y={foot - 60}>{t('slist.more', { n: s.moreStores })}</text>{/if}
          {#if !s.stores.length}<text class="m" font-size="13" x={s.x + s.w / 2} y={s.y + 38 + (s.h - 146) / 2 + 5} text-anchor="middle">{t('slist.stateless')}</text>{/if}
          <line class="rule" x1={s.x + 1} x2={s.x + s.w - 1} y1={foot - 52} y2={foot - 52} />
          {#if area}
            <g use:reading={{ n: area.cells.length, x0: area.x0, x1: area.x1, top: foot - 44, bottom: foot, read: lagRead(area.from, area.step, area.ages, area.cells) }}>
              <AgedArea cells={area.cells} ages={area.ages} x0={area.x0} x1={area.x1} base={area.base} k={area.k} curve="lag" />
              <rect class="read-zone" x={area.x0} y={foot - 44} width={Math.max(0, area.x1 - area.x0)} height="44" />
            </g>
          {:else}<rect x={s.x + 12} y={foot - 44} width={s.w - 24} height="44" rx="5" fill="url(#gd-missing)" opacity="0.5" />{/if}
          <line class="rule" x1={s.x + 12} x2={s.x + s.w - 12} y1={foot} y2={foot} />
          <text class={words.tone} font-size="13" x={s.x + 14} y={foot + 21}>{textWidth(words.text, `600 13px ${family}`) > s.w - 20 ? fit(words.text, s.w - 20) : words.text}</text>
        {/each}
        {#each f.pipes as p (p.topic)}
          <Pipe pipe={p} app={app.name} selected={selected === `rep:${p.topic}`} onpick={() => onpick('rep', p.topic)} />
        {/each}
        {#if last}
          {#each f.outputs as o (o.topic)}
            {@const c = o.y + o.h / 2}
            {@const from = last.x + last.w}
            <path class="out" d="M{from + 3} {mid}C{(from + o.x) / 2} {mid} {(from + o.x) / 2} {c} {o.x - 8} {c}" />
            <path class="arrow" d="M{o.x - 9} {c - 5}l7 5l-7 5z" />
            {#if o.topic === null}
              <g data-testid="stream-unseen">
                <title>{app.blind.map((code) => t(`streams.blind.${code}` as Key)).join(' ')}</title>
                <rect class="unseen" x={o.x} y={c - 32} width={o.w} height="64" rx="9" />
                <text class="m" font-size="13" x={o.x + o.w / 2} y={c - 4} text-anchor="middle">{t('sapp.topo.out.unseen1')}</text>
                <text class="m" font-size="13" x={o.x + o.w / 2} y={c + 14} text-anchor="middle">{t('sapp.topo.out.unseen2')}</text>
              </g>
            {:else}
              {@const topic = o.topic}
              <DrawPick label={topic} pressed={selected === `out:${topic}`} onpick={() => onpick('out', topic)} data-testid="stream-written-topic" data-topic={topic}>
                <rect class="box" class:chosen={selected === `out:${topic}`} x={o.x} y={o.y} width={o.w} height={o.h} rx="9" />
                <text class="b" font-size="13" x={o.x + o.w / 2} y={c + 4.5} text-anchor="middle"><title>{topic}</title>{fit(topic, o.w - 10)}</text>
              </DrawPick>
            {/if}
          {/each}
          {#if f.moreOutputs}<text class="m" font-size="12" x={f.outputs[0].x} y={f.outputs.at(-1)!.y + f.outputs.at(-1)!.h + 16}>{t('slist.more', { n: f.moreOutputs })}</text>{/if}
        {/if}
      {/snippet}
    </DrawBox>
  {/if}
</div>
</Legend>

<style>
  .read-zone {
    fill: transparent;
  }
  .out {
    fill: none;
    stroke: var(--border-strong);
    stroke-width: 1.8;
    stroke-dasharray: 4 3;
  }
  .arrow {
    fill: var(--border-strong);
  }
  .unseen {
    fill: var(--surface);
    stroke: var(--border-strong);
    stroke-dasharray: 4 3;
  }
  .topo {
    min-width: 0;
    overflow-x: auto;
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.bad {
    stroke: var(--bad);
  }
  .step {
    fill: color-mix(in srgb, var(--accent) 3%, var(--surface));
    stroke: color-mix(in srgb, var(--accent) 60%, var(--surface));
    stroke-width: 1.4;
  }
  .step.bad {
    stroke: var(--bad);
    stroke-width: 2;
  }
  .store {
    fill: transparent;
  }
  .chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .rule {
    stroke: var(--border);
  }
</style>
