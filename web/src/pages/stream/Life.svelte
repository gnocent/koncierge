<script lang="ts">
  // Under the checks, over one scale of time: what waits, a band by step when there are many, the instances, and what happened. The
  // geometry is `life.ts`; this file puts the words and the paints on it.
  import AgedArea from '../../components/group/draw/AgedArea.svelte';
  import { minutesAt } from '../../lib/localDate';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import Pic from '../../components/group/draw/DrawPicto.svelte';
  import TimeMarks from '../../components/group/draw/TimeMarks.svelte';
  import type { StreamApp } from '../../lib/api/ecosystem';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { lateLevel } from '../../lib/groupFacts';
  import { holes } from '../../lib/groupDraw';
  import { count, kilo, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { prefs } from '../../lib/prefs.svelte';
  import type { StreamPeriod } from '../../lib/streamsDraw';
  import { whyText } from '../../lib/streamsWhy';
  import StreamDefs from '../../components/streams/StreamDefs.svelte';
  import { bare } from '../../lib/streamsDraw';
  import { viewAt } from './facts';
  import { life, type Life as Drawing } from './life';
  import { lagRead } from '../../components/streams/lagRead';
    import { lagColumns } from '../../components/streams/lagRead';
  import { reading, span as when, type Reading } from '../../lib/readout';

  /** The height of a line of an internal topic. */
  const ROW = 25;

  let { app, period, past, base, keep }: { app: StreamApp; period: StreamPeriod; past: boolean; base: string; keep: (path: string, extra?: Record<string, string | undefined>) => string } = $props();

  let width = $state(0);
  let all = $state(false);
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const wide = (text: string) => textWidth(text, `600 13px ${family}`);
  // What the window leaves under the top of the drawing, once the legend and the time band are taken.
  const BELOW = 96;
  let root = $state<HTMLElement>();
  let innerHeight = $state(900);
  const room = $derived(width && root ? innerHeight - (root.getBoundingClientRect().top + window.scrollY) - BELOW : undefined);
  const draw = (w: number) => life({ app, period, width: w, past: past && Date.now() / 1000, offsetMin: minutesAt, all, room });
  const height = $derived(draw(Math.max(900, width)).height);
  const sideRoom = $derived(Math.max(900, width) - draw(Math.max(900, width)).columns.v - 4);

  const why = $derived(t(!app.live ? 'sapp.health.wait.past' : app.computing ? 'sapp.health.wait.computing' : 'sapp.life.unmeasured'));
  const tone = (ms: number | null) => {
    const l = lateLevel(ms);
    return l === 'bad' || l === 'warn' ? l : null;
  };
  // The short words where the long ones would leave the drawing.
  const said = (d: string, room: number) => (wide(t('sapp.life.oldest', { d })) <= room ? t('sapp.life.oldest', { d }) : t('sapp.life.oldest.short', { d }));
  const oldest = $derived(app.behind_judged === false ? t('sapp.life.notJudged') : app.behind_ms != null && app.behind_ms >= 60_000 ? said(span(app.behind_ms / 1000), sideRoom) : app.behind_ms != null || (app.lag_known && app.lag === 0) ? t('sapp.life.upToDate') : '');
  const running = $derived(app.instances?.known ? (app.instances.items?.length ?? null) : null);
  const dropped = $derived(app.instances?.before.state === 'dropped' && running !== null && app.instances.before.count > running ? app.instances.before.count : 0);

  /** What of the scale the area says nothing of: before its first cell, and its holes. */
  function blanks(f: Drawing) {
    const a = f.lag.area;
    if (!a) return [];
    const w = (a.x1 - a.x0) / a.cells.length;
    const inside = holes(a.cells).map((h) => ({ x: a.x0 + h.from * w, w: (h.to - h.from) * w }));
    return [{ x: f.axis.x0, w: a.x0 - f.axis.x0 }, ...inside].filter((b) => b.w >= 1);
  }

  /** The labels of the events, pushed right of the one before when they would touch. */
  function labels(f: Drawing) {
    let edge = f.axis.x0;
    return f.events.map((e) => {
      const text = t(e.kind === 'change' ? 'sapp.life.change' : 'sapp.life.leave');
      const w = wide(text) + 14;
      const lx = Math.min(f.columns.b - w, Math.max(edge, e.x - w / 2));
      edge = lx + w + 4;
      return { ...e, text, w, lx };
    });
  }

  /** How many instances were there at the column under the pointer. */
  function countRead(many: NonNullable<Drawing['instances']['crowd']>, i: number): Reading {
    return { when: when(many.points[i].t * 1000, 0), lines: [{ colour: 'var(--ok)', name: t('sapp.health.instances'), value: count(many.points[i].n), on: true }] };
  }

  /** The band of many instances: thick as they are many. */
  const crowd = (c: NonNullable<Drawing['instances']['crowd']>) => {
    const low = c.y + c.h;
    return `M${c.points[0].x} ${low}${c.points.map((p) => `L${p.x} ${low - (p.n / c.max) * c.h}`).join('')}L${c.points.at(-1)!.x} ${low}Z`;
  };
</script>

<svelte:window bind:innerHeight />

<div bind:this={root} class="life" data-testid="stream-life" data-app={app.name} data-slot="life" bind:clientWidth={width}>
  <DrawDefs />
  <StreamDefs />
  {#if width}
    <DrawBox label={t('sapp.life.draw')} h={height + (all ? 20 : 0)} minW={900}>
      {#snippet children(w)}
        {@const f = draw(w)}
        {@const X = f.columns}
        {@const lagMid = f.lag.y + f.lag.h / 2}
        {@const mid = f.instances.y + f.instances.h / 2}
        <line class="rule" x1={X.t} x2={w - X.t} y1="6" y2="6" />
        {#each f.axis.hours as h (h.t)}<line class="grid" x1={h.x} x2={h.x} y1={f.top} y2={f.foot} />{/each}

        <Pic name="messages" x={X.t} y={lagMid - 11} size={22} />
        <text class="b" font-size="15" x={X.t + 32} y={lagMid + 5}>{t('sapp.life.unread')}</text>
        {#if f.lag.area}
          {#each blanks(f) as b (b.x)}<rect x={b.x} y={f.lag.y + 8} width={b.w} height={f.lag.h - 8} fill="url(#gd-missing)" opacity="0.5" />{/each}
          {@const c = f.lag.area}
          <g use:reading={{ n: c.cells.length, x0: c.x0, x1: c.x1, top: f.lag.y + 8, bottom: f.lag.y + f.lag.h, read: lagRead(c.from, c.step, c.ages, c.cells) }}>
            <AgedArea cells={c.cells} ages={c.ages} x0={c.x0} x1={c.x1} base={c.base} k={c.k} curve="lag" />
            <rect class="read-zone" x={c.x0} y={f.lag.y + 8} width={Math.max(0, c.x1 - c.x0)} height={f.lag.h - 8} />
          </g>
        {:else}
          <rect x={f.axis.x0} y={f.lag.y + 8} width={f.axis.x1 - f.axis.x0} height={f.lag.h - 8} rx="5" fill="url(#gd-missing)" opacity="0.5" />
          <text class="m" x={(f.axis.x0 + f.axis.x1) / 2} y={lagMid + 8} text-anchor="middle">{why}</text>
        {/if}
        <line class="base" x1={f.axis.x0} x2={f.axis.x1} y1={f.lag.y + f.lag.h} y2={f.lag.y + f.lag.h} />
        <text class="b" font-size="15" x={X.v} y={lagMid - 2}>{app.lag_known ? count(app.lag) : '—'}</text>
        <text class={tone(app.behind_ms) ?? 'm'} x={X.v} y={lagMid + 16}>{app.lag_known ? oldest : why}</text>

        {#each f.steps as s (s.index)}
          {@const c = s.y + 8}
          {@const late = tone(s.behind_ms)}
          <text class={late ? `b ${late}` : 'm'} font-size="12" x={X.t + 32} y={c + 4}>{t('sapp.life.step', { n: s.index })}</text>
          <rect x={f.axis.x0} y={c - 5} width={f.axis.x1 - f.axis.x0} height="10" rx="3" fill="url(#gd-missing)" opacity="0.5" />
          {#if s.series}
            {@const a = s.series}
            <g use:reading={lagColumns(a.x0, a.x1, a.from, a.step * a.cells.length, a.ages, a.cells)}>
              {#each s.paints as p (p.x)}<rect x={p.x} y={c - 5} width={p.w} height="10" fill={p.paint} opacity="0.7" />{/each}
            </g>
          {/if}
          <text class={late ? `b ${late}` : 'm'} font-size="12" x={X.v} y={c + 4}>{s.lag === null ? '—' : late ? `${kilo(s.lag)}, ${span(s.behind_ms! / 1000)}` : count(s.lag)}</text>
        {/each}
        {#if f.more}<text class="m" font-size="12" x={X.t + 32} y={f.steps.at(-1)!.y + 30}>{tn('sapp.life.more', f.more)}</text>{/if}

        <Pic name="machine" x={X.t} y={mid - 11} size={22} />
        <text class="b" font-size="15" x={X.t + 32} y={mid + 5}>{t('sapp.health.instances')}</text>
        {#if app.presence && f.instances.from > f.axis.x0}<rect x={f.axis.x0} y={f.instances.y} width={f.instances.from - f.axis.x0} height={f.instances.h} rx="3" fill="url(#gd-missing)" opacity="0.5" />{/if}
        {#each f.instances.seats as s (s.id)}
          <g>
            <title>{s.host || s.id}</title>
            {#if !s.here}<rect class="gone" x={f.instances.from} y={s.y + 2} width={Math.max(0, f.axis.x1 - f.instances.from)} height="6" rx="3" />{/if}
            {#each s.spans as p (p.x)}<rect class="on" x={p.x} y={s.y + 1.5} width={p.w} height="7" rx="3" fill="url(#gd-ok)" />{/each}
          </g>
        {/each}
        {#if !f.instances.seats.length && !f.instances.crowd}
          {#if app.presence}
            <rect class="gone" x={f.instances.from} y={f.instances.y + 2} width={Math.max(0, f.axis.x1 - f.instances.from)} height="6" rx="3" />
          {:else}
            <rect x={f.axis.x0} y={f.instances.y + 1} width={f.axis.x1 - f.axis.x0} height="8" rx="3" fill="url(#gd-missing)" opacity="0.5"><title>{whyText(app.presence_why)}</title></rect>
          {/if}
        {/if}
        {#if f.instances.crowd}
          {@const many = f.instances.crowd}
          <g use:reading={{ n: many.points.length, x0: many.points[0].x, x1: many.points.at(-1)!.x, top: many.y, bottom: many.y + many.h, read: (i) => countRead(many, i) }}>
            <path class="on" d={crowd(many)} fill="url(#gd-ok)" />
            <rect class="read-zone" x={many.points[0].x} y={many.y} width={Math.max(0, many.points.at(-1)!.x - many.points[0].x)} height={many.h} />
          </g>
        {/if}
        <text class="b {running === 0 ? 'bad' : dropped && app.instances?.before.red ? 'warn' : ''}" font-size="15" x={X.v} y={dropped ? mid - 2 : mid + 5}>{running === null ? '—' : running || t('sapp.life.noInstance')}</text>
        {#if dropped}<text class={app.instances?.before.red ? 'warn' : 'm'} x={X.v} y={mid + 16}>{t('sapp.life.were', { n: dropped })}</text>{/if}

        {#each f.topics as r (r.topic)}
          {@const c = r.y + ROW / 2}
          <g data-testid="stream-life-topic" data-topic={r.topic} data-status={r.said}>
            <title>{r.topic}</title>
            <Pic name={r.repartition ? 'queue' : 'cylinder'} x={X.t + 3} y={c - 8} size={16} />
            <text font-size="13" x={X.t + 32} y={c + 4.5}>{fitMiddle(bare(r.topic, app.name, t), X.a - X.t - 40, `400 13px ${family}`)}</text>
            {#if r.said === 'unknown'}<rect x={f.axis.x0} y={c - 5} width={f.axis.x1 - f.axis.x0} height="10" rx="4" fill="url(#gd-missing)" opacity="0.5" />{/if}
            {#if r.bar}<rect class={r.repartition ? 'rep' : 'store'} x={r.bar.x} y={c - 5} width={r.bar.w} height="10" rx="4" fill="url(#{r.repartition ? 's-rep' : 's-store-l'})" />{/if}
            {#if r.off}<rect class={r.off.gone ? 'left' : ''} x={r.off.x + 2} y={c - 3.5} width={Math.max(0, r.off.w - 2)} height="7" rx="3" fill={r.off.gone ? undefined : 'url(#s-idle)'} />{/if}
            <text class={r.said === 'abandoned' ? 'warn' : r.said === 'written' ? '' : 'm'} font-size="13" x={X.v} y={c + 4.5} data-testid="stream-life-status">{t(`sapp.life.topic.${r.said}`)}</text>
          </g>
        {/each}
        {#if f.rest}
          {@const c = f.rest.y + ROW / 2}
          <Pic name="cylinder" x={X.t + 3} y={c - 8} size={16} />
          <rect x={f.axis.x0} y={c - 5} width={f.axis.x1 - f.axis.x0} height="10" rx="4" fill="url(#{f.rest.blank || f.rest.moved ? 'gd-missing' : 's-store-l'})" opacity="0.75" />
          <text class={f.rest.blank ? 'm' : ''} font-size="13" x={X.v} y={c + 4.5}>{f.rest.blank ? t('sapp.life.rest.unread') : f.rest.moved ? tn('sapp.life.rest.moved', f.rest.moved) : tn('sapp.life.rest.written', f.rest.n)}</text>
        {/if}
        {#if f.rest && app.lives}
          <g class="fold" role="button" tabindex="0" data-testid="stream-life-more" onclick={() => (all = true)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), (all = true))}>
            <text class="change" font-size="13" x={X.t + 32} y={f.rest.y + ROW / 2 + 4.5}>{tn(f.topics.length ? 'sapp.life.others' : 'sapp.life.inner', f.rest.n)} ▾</text>
          </g>
        {:else if f.rest}
          <text font-size="13" x={X.t + 32} y={f.rest.y + ROW / 2 + 4.5}>{tn('sapp.life.inner', f.rest.n)}</text>
        {:else if all && f.topics.length}
          <g class="fold" role="button" tabindex="0" onclick={() => (all = false)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), (all = false))}>
            <text class="change" font-size="13" x={X.t + 32} y={f.foot + 36}>{t('sapp.life.fold')} ▴</text>
          </g>
        {/if}

        {#if app.changes === null}<text class="m" font-size="12" x={X.t} y={f.top - 12.5}>{t('sapp.life.changesUnread')}</text>{/if}

        <!-- No key: two events of a kind may have the same date. -->
        {#each labels(f) as e}
          <a href={keep(`${base}/events`, { at: String(e.at) })} data-testid="stream-life-events">
            {#if e.kind === 'change'}<title>{[e.gone ? tn('sapp.life.gone', e.gone.length, { names: e.gone.slice(0, 3).map((n) => bare(n, app.name, t)).join(', ') + (e.gone.length > 3 ? ' …' : '') }) : '', t('sapp.life.change.help')].filter(Boolean).join('\n')}</title>{/if}
            <line class={e.kind} x1={e.x} x2={e.x} y1={f.top - 4} y2={f.foot} />
            <rect class="plate {e.kind}" x={e.lx} y={f.top - 27} width={e.w} height="20" rx="6" />
            <text class="b {e.kind === 'leave' ? 'warn' : 'change'}" x={e.lx + e.w / 2} y={f.top - 12.5} text-anchor="middle">{fitMiddle(e.text, e.w, `600 13px ${family}`)}</text>
          </a>
        {/each}

        <TimeMarks axis={f.axis} y={f.foot + 16} folded={f.folded ?? undefined} />
      {/snippet}
    </DrawBox>
  {/if}
</div>

<style>
  .read-zone {
    fill: transparent;
  }
  .life {
    min-width: 0;
  }
  .rule,
  .base {
    stroke: var(--border-strong);
  }
  .grid {
    stroke: var(--border);
  }
  .gone {
    fill: none;
    stroke: var(--bad);
    stroke-width: 0.9;
    stroke-dasharray: 3 2.5;
  }
  .on {
    stroke: color-mix(in srgb, var(--ok) 65%, var(--surface));
    stroke-width: 0.8;
  }
  line.change {
    stroke: var(--accent);
    stroke-width: 1.6;
  }
  line.leave {
    stroke: var(--warn);
    stroke-width: 1.6;
  }
  .plate.change {
    fill: var(--accent-soft);
  }
  .plate.leave {
    fill: color-mix(in srgb, var(--warn) 18%, var(--surface));
  }
  .store {
    stroke: color-mix(in srgb, var(--accent) 65%, var(--surface));
    stroke-width: 1.2;
  }
  .rep {
    stroke: color-mix(in srgb, var(--accent-2) 75%, var(--surface));
    stroke-width: 1.2;
  }
  .left {
    fill: var(--border);
  }
  .fold {
    cursor: pointer;
  }
  .life :global(text.change) {
    fill: var(--accent);
  }
</style>
