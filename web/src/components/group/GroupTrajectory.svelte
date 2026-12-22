<script lang="ts">
  // The trajectory of a group (tab Retard): two bands on the same time axis, drawn by hand. Rates: what is produced (hatched area, read as a
  // line) against what is read, with the usual p95 and the ceiling read. Lag and age: the lag in messages (a fading area, its crest
  // underlined), the age of the oldest message not read (a line on a second scale) and the retention; beyond "now", two projections (at the
  // present rhythm, at the usual p95) and the episodes as light bands. The third band (the partitions in time, grouped by an axis) is TrajectoryHeat.
  import type { Snippet } from 'svelte';
  import { api, type CatchUp, type GroupAxes, type GroupUsual, type Position, type RetentionLeft } from '../../lib/api';
  import { dateTime, duration, rate, timeOfDay } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { keep } from '../../lib/links';
  import { periodColumns } from '../../lib/period';
  import { enc } from '../../lib/router.svelte';
  import type { AxisCtx } from '../../lib/groupAxes';
  import TrajectoryHeat from './TrajectoryHeat.svelte';
  import {
    PROJECTION_SECONDS,
    headlineText,
    historySince,
    retentionCrossing,
    trajectoryHeadline,
    trajectoryRebalances,
    lagScaleMax,
    loadTrajectory,
    netRate,
    oldestAge,
    projectionNow,
    projectionP95,
    readCeiling,
    trajectoryEpisodes,
    trajectorySeries,
    type TrajectoryLoad,
  } from '../../lib/groupTrajectory';

  interface Summary {
    catchup?: CatchUp;
    usual?: GroupUsual;
    retention_left?: RetentionLeft;
    lag?: number;
  }
  let {
    cluster,
    name,
    at,
    win,
    summary,
    by,
    positions,
    ctx,
    axes = null,
    topicsTotal = 0,
    after,
  }: { cluster: string; name: string; at: number | undefined; win: string; summary: Summary; by: string; positions: Position[]; ctx: AxisCtx; axes?: GroupAxes | null; topicsTotal?: number; after?: Snippet } = $props();

  let data = $state<TrajectoryLoad | null>(null);
  let failed = $state(false);
  let loading = $state(true);
  /** The columns of the window as loaded (Unix s): the band of the partitions needs them even when the series of the group are missing. */
  let columns = $state({ from: 0, step: 900, cols: 0 });

  $effect(() => {
    const [c, n, a, w] = [cluster, name, at, win];
    const ctl = new AbortController();
    loading = true;
    failed = false;
    const now = a ?? Date.now();
    const pc = periodColumns(w);
    columns = { from: Math.round(now / 1000 - pc.cols * pc.step), step: pc.step, cols: pc.cols };
    loadTrajectory(api, c, n, a, w, now, ctl.signal)
      .then((d) => {
        data = d;
        loading = false;
      })
      .catch(() => {
        if (ctl.signal.aborted) return;
        data = null;
        failed = true;
        loading = false;
      });
    return () => ctl.abort();
  });

  const WIN_W = 640;
  const PJ_W = 160;
  const X0 = 16;
  const LABEL_W = 170;
  const W = X0 + WIN_W + PJ_W + LABEL_W;
  const H1 = 110;
  const H2 = 150;
  const GAP = 38;
  const TOP = 22;
  const H = TOP + H1 + GAP + TOP + H2 + 30;

  const series = $derived(data ? trajectorySeries(data.flow, name) : null);
  const episodes = $derived(trajectoryEpisodes(data?.chronicle));
  const rebalances = $derived(trajectoryRebalances(data?.chronicle));
  const hasData = $derived(!!series && [...series.produced, ...series.read, ...series.lag].some((v) => v != null));

  const lagNow = $derived(summary.lag ?? 0);
  const p95 = $derived(summary.usual?.read_p95?.value ?? summary.catchup?.hypothesis?.read_p95 ?? null);
  const retMs = $derived(summary.retention_left?.retention_ms ?? null);
  const geo = $derived.by(() => {
    const s = series;
    if (!s) return null;
    const n = s.produced.length;
    const cw = WIN_W / n;
    const fromMs = s.from * 1000;
    const spanMs = n * s.step * 1000;
    const nowMs = fromMs + spanMs;
    const x = (ms: number) => X0 + ((ms - fromMs) / spanMs) * WIN_W;
    const xi = (i: number) => X0 + (i + 0.5) * cw;
    return { s, n, cw, fromMs, spanMs, nowMs, x, xi, xNow: X0 + WIN_W };
  });

  const lost = $derived(!!summary.retention_left?.lost);
  const crossing = $derived(lost && geo ? retentionCrossing(data?.behind ?? [], retMs, geo.fromMs) : null);
  const headline = $derived.by(() => {
    if (!series || !geo) return '';
    const last = (c: (number | null)[]) => {
      for (let i = c.length - 1; i >= 0; i--) if (c[i] != null) return c[i] as number;
      return null;
    };
    const h = trajectoryHeadline({
      ceiling: readCeiling(series.read),
      p95,
      net: netRate(summary.catchup, series),
      producedNow: last(series.produced),
      catchup: summary.catchup,
      lossInMs: summary.retention_left?.ms ?? null,
      lost,
      behind: data?.behind ?? [],
      retentionMs: retMs,
      windowStart: geo.fromMs,
    });
    return headlineText(h, { tr: (k, p) => t(k as Key, p), rate, duration, time: timeOfDay });
  });
  const groupPath = $derived(`/c/${enc(cluster)}/g/${enc(name)}`);
  const rebalanceHref = (ref?: number) => keep(groupPath, { view: 'activity', rb: ref === undefined ? undefined : String(ref) });
  const instant = $derived({
    produced: summary.catchup?.produced,
    read: summary.catchup?.read,
    age: data ? oldestAge(data.behind) : null,
    since: data ? historySince(series, data.behind) : null,
  });

  /** A polyline through the measured cells; a hole cuts the line. */
  function path(cells: (number | null)[], xi: (i: number) => number, y: (v: number) => number): string {
    let d = '';
    let pen = false;
    cells.forEach((v, i) => {
      if (v == null) {
        pen = false;
        return;
      }
      d += `${pen ? 'L' : 'M'}${xi(i).toFixed(1)},${y(v).toFixed(1)}`;
      pen = true;
    });
    return d;
  }

  /** The area under a line, one closed shape per run of measured cells. */
  function area(cells: (number | null)[], xi: (i: number) => number, y: (v: number) => number, base: number): string {
    let d = '';
    let start = -1;
    const close = (end: number) => {
      if (start < 0) return;
      d += `M${xi(start).toFixed(1)},${base}`;
      for (let i = start; i <= end; i++) d += `L${xi(i).toFixed(1)},${y(cells[i] as number).toFixed(1)}`;
      d += `L${xi(end).toFixed(1)},${base}Z`;
      start = -1;
    };
    cells.forEach((v, i) => {
      if (v == null) close(i - 1);
      else if (start < 0) start = i;
    });
    close(cells.length - 1);
    return d;
  }

  /** Labels on the right of a band, pushed down so that two never overlap. */
  function spread(labels: { y: number; text: string; cls: string }[], min: number, max: number) {
    const sorted = [...labels].sort((a, b) => a.y - b.y);
    for (let i = 0; i < sorted.length; i++) sorted[i].y = Math.max(sorted[i].y, i ? sorted[i - 1].y + 12 : min);
    const over = sorted.length ? sorted[sorted.length - 1].y - max : 0;
    if (over > 0) for (const l of sorted) l.y -= over;
    return sorted;
  }

  const rates = $derived.by(() => {
    const g = geo;
    if (!g) return null;
    const { s } = g;
    const ceiling = readCeiling(s.read);
    const top = Math.max(...s.produced.map((v) => v ?? 0), ...s.read.map((v) => v ?? 0), p95 ?? 0, ceiling ?? 0, 1) * 1.12;
    const y0 = TOP;
    const y = (v: number) => y0 + H1 - (v / top) * H1;
    const last = (c: (number | null)[]) => {
      for (let i = c.length - 1; i >= 0; i--) if (c[i] != null) return c[i] as number;
      return null;
    };
    const lp = last(s.produced);
    const lr = last(s.read);
    const labels: { y: number; text: string; cls: string }[] = [];
    if (lp != null) labels.push({ y: y(lp) + 4, text: t('group.trajectory.produced', { v: rate(lp) }), cls: 'prod' });
    if (lr != null) labels.push({ y: y(lr) + 4, text: t('group.trajectory.read', { v: rate(lr) }), cls: 'read' });
    if (p95 != null) labels.push({ y: y(p95) + 4, text: t('group.trajectory.usualP95', { v: rate(p95) }), cls: 'usual' });
    if (ceiling != null) labels.push({ y: y(ceiling) + 4, text: t('group.trajectory.ceiling', { v: rate(ceiling) }), cls: 'ceil' });
    // The gap between produced and read, column by column: red where the lag builds up, green where it drains.
    const gaps: { x: number; y: number; h: number; up: boolean }[] = [];
    s.produced.forEach((p, i) => {
      const r = s.read[i];
      if (p == null || r == null || p === r) return;
      gaps.push({ x: g.x(( s.from + i * s.step) * 1000), y: Math.min(y(p), y(r)), h: Math.abs(y(p) - y(r)), up: p > r });
    });
    return {
      y0,
      gaps,
      yP95: p95 != null ? y(p95) : null,
      yCeil: ceiling != null ? y(ceiling) : null,
      prodPath: path(s.produced, g.xi, y),
      prodArea: area(s.produced, g.xi, y, y0 + H1),
      readPath: path(s.read, g.xi, y),
      labels: spread(labels, y0 + 8, y0 + H1 + 4),
    };
  });

  const lagBand = $derived.by(() => {
    const g = geo;
    if (!g || !data) return null;
    const { s } = g;
    const y0 = TOP + H1 + GAP + TOP;
    const top = lagScaleMax(s.lag, lagNow);
    const y = (v: number) => y0 + H2 - (Math.min(v, top) / top) * H2;
    const behind = data.behind;
    const age = oldestAge(behind);
    const ageTop = Math.max(...behind.map((p) => p.v), retMs != null ? retMs / 1000 : 0, 1) * 1.1;
    const ya = (v: number) => y0 + H2 - (v / ageTop) * H2;
    const agePath = behind.map((p, i) => `${i ? 'L' : 'M'}${g.x(p.t * 1000).toFixed(1)},${ya(p.v).toFixed(1)}`).join('');
    const net = netRate(summary.catchup, s);
    const pn = net != null ? projectionNow(lagNow, net, top) : null;
    const pp = projectionP95(summary.catchup, lagNow, g.nowMs);
    const pxPerSec = PJ_W / PROJECTION_SECONDS;
    const labels: { y: number; text: string; cls: string }[] = [];
    let nowLine: { x2: number; y2: number } | null = null;
    if (pn) {
      nowLine = { x2: g.xNow + pn.sec * pxPerSec, y2: y(pn.to) };
      const text = t('group.trajectory.atRhythm', { v: `${(net as number) >= 0 ? '+' : ''}${rate((net as number) * 3600)}` });
      labels.push({ y: nowLine.y2 + 4, text: pn.truncated ? `${text} · ${t('group.trajectory.cut', { v: rate(pn.fullTo ?? 0), h: PROJECTION_SECONDS / 3600 })}` : text, cls: 'now' });
    }
    let p95Line: { x2: number; y2: number } | null = null;
    if (pp) {
      if (pp.never) {
        labels.push({ y: y(lagNow) + 4, text: `${t('group.trajectory.atP95', { v: rate(pp.readP95) })} : ${t('group.trajectory.never')}`, cls: 'p95' });
      } else {
        p95Line = { x2: g.xNow + (pp.sec ?? 0) * pxPerSec, y2: y(pp.to ?? 0) };
        const text = pp.endsAt != null ? t('group.trajectory.caughtUp', { time: timeOfDay(pp.endsAt) }) : t('group.trajectory.atP95', { v: rate(pp.readP95) });
        labels.push({ y: p95Line.y2 + 4, text, cls: 'p95' });
      }
    }
    return {
      y0,
      lagPath: path(s.lag, g.xi, y),
      lagArea: area(s.lag, g.xi, y, y0 + H2),
      agePath,
      age,
      yAge: age != null ? ya(age) : null,
      yRet: retMs != null ? ya(retMs / 1000) : null,
      yNow: y(lagNow),
      nowLine,
      p95Line,
      labels: spread(labels, y0 + 8, y0 + H2 + 4),
    };
  });

  const bands = $derived.by(() => {
    const g = geo;
    if (!g) return [];
    return episodes
      .map((e) => {
        const a = Math.max(g.fromMs, e.start);
        const b = Math.min(g.nowMs, e.end ?? g.nowMs);
        return b > a ? { x: g.x(a), w: Math.max(2, g.x(b) - g.x(a)), type: e.type, ongoing: e.end === undefined } : null;
      })
      .filter((b) => b !== null);
  });

  const ticks = $derived.by(() => {
    const g = geo;
    if (!g) return [];
    const out: { x: number; text: string }[] = [];
    for (let i = 0; i <= 4; i++) {
      const ms = g.fromMs + (g.spanMs * i) / 4;
      out.push({ x: g.x(ms), text: i === 4 ? t('group.trajectory.now') : timeOfDay(ms) });
    }
    return out;
  });
</script>

<section class="traj" data-testid="group-trajectory">
  {#if loading && !data}
    <p class="note" data-testid="group-trajectory-loading">{t('group.trajectory.loading')}</p>
  {:else if failed}
    <p class="note err" data-testid="group-trajectory-error">{t('group.trajectory.error')}</p>
  {:else if !geo || !hasData || !rates || !lagBand}
    <div class="note" data-testid="group-trajectory-empty">
      <p data-testid="group-trajectory-now-values">
        {t('group.trajectory.nowValues', {
          produced: instant.produced != null ? `${rate(instant.produced)} msg/s` : t('group.trajectory.unknown'),
          read: instant.read != null ? `${rate(instant.read)} msg/s` : t('group.trajectory.unknown'),
          lag: `${rate(lagNow)} msg`,
          age: instant.age != null ? duration(instant.age * 1000) : t('group.trajectory.unknown'),
        })}
      </p>
      <p data-testid="group-trajectory-building">{instant.since != null ? t('group.trajectory.building', { since: dateTime(instant.since) }) : t('group.trajectory.buildingNoDate')}</p>
    </div>
    {#if columns.cols > 0}
      <TrajectoryHeat {cluster} {name} {at} {by} {positions} {ctx} {axes} {topicsTotal} usual={summary.usual} from={columns.from} step={columns.step} cols={columns.cols} x0={X0} winW={WIN_W} width={W} />
    {/if}
  {:else}
    {#if headline}<p class="head" data-testid="group-trajectory-headline">{headline}</p>{/if}
    <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`${t('group.trajectory.rates')} · ${t('group.trajectory.lag')}`}>
      <defs>
        <linearGradient id="gt-prod" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#4655d4" stop-opacity=".22" /><stop offset="1" stop-color="#4655d4" stop-opacity=".02" /></linearGradient>
        <linearGradient id="gt-lag" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--bad)" stop-opacity=".55" /><stop offset="1" stop-color="var(--bad)" stop-opacity=".05" /></linearGradient>
        <linearGradient id="gt-proj" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#4655d4" stop-opacity=".10" /><stop offset="1" stop-color="#4655d4" stop-opacity=".01" /></linearGradient>
        <linearGradient id="gt-ep" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#e08a00" stop-opacity=".16" /><stop offset="1" stop-color="#e08a00" stop-opacity=".03" /></linearGradient>
        <pattern id="gt-gap-up" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><line x1="0" y1="0" x2="0" y2="5" stroke="var(--bad)" stroke-opacity=".6" stroke-width="1.6" /></pattern>
        <pattern id="gt-gap-down" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><line x1="0" y1="0" x2="0" y2="5" stroke="var(--ok)" stroke-opacity=".6" stroke-width="1.6" /></pattern>
      </defs>

      <g data-testid="group-trajectory-rates">
        <text x={X0} y={rates.y0 - 8} class="ln">{t('group.trajectory.rates')}</text>
        <text x={X0 + 70} y={rates.y0 - 8} class="lns">{t('group.trajectory.ratesSub')}</text>
        <path d={rates.prodArea} fill="url(#gt-prod)" />
        {#each rates.gaps as q, i (i)}
          <rect x={q.x} y={q.y} width={Math.max(1, geo.cw - 0.4)} height={q.h} fill={q.up ? 'url(#gt-gap-up)' : 'url(#gt-gap-down)'} data-testid={q.up ? 'group-trajectory-gap-up' : 'group-trajectory-gap-down'} />
        {/each}
        <path d={rates.prodPath} fill="none" stroke="#4655d4" stroke-width="2" />
        <path d={rates.readPath} fill="none" stroke="#8b3fd4" stroke-width="2" />
        {#if rates.yP95 != null}<line x1={X0} x2={geo.xNow} y1={rates.yP95} y2={rates.yP95} stroke="var(--ok)" stroke-dasharray="2 3" />{/if}
        {#if rates.yCeil != null}<line x1={X0} x2={geo.xNow} y1={rates.yCeil} y2={rates.yCeil} stroke="#8b3fd4" stroke-dasharray="6 3" />{/if}
        {#each rates.labels as l (l.cls)}<text x={geo.xNow + 6} y={l.y} class={`an ${l.cls}`}>{l.text}</text>{/each}
      </g>

      <g data-testid="group-trajectory-lag">
        <text x={X0} y={lagBand.y0 - 8} class="ln">{t('group.trajectory.lag')}</text>
        <text x={X0 + 90} y={lagBand.y0 - 8} class="lns">{t('group.trajectory.lagSub')}</text>
        {#each bands as b, i (i)}
          <rect x={b.x} y={lagBand.y0 - 2} width={b.w} height={H2 + 4} fill="url(#gt-ep)" data-testid="group-trajectory-episode" data-type={b.type} data-ongoing={b.ongoing ? '1' : '0'} />
        {/each}
        <path d={lagBand.lagArea} fill="url(#gt-lag)" />
        <path d={lagBand.lagPath} fill="none" stroke="var(--bad)" stroke-width="1.6" />
        <path d={lagBand.agePath} fill="none" stroke="#171d2b" stroke-width="1.4" />
        {#if lagBand.age != null && lagBand.yAge != null}
          <text x={geo.xNow - 4} y={lagBand.yAge - 5} class="an" text-anchor="end">{t('group.trajectory.age', { v: duration(lagBand.age * 1000) })}</text>
        {/if}
        {#if lagBand.yRet != null && retMs != null}
          <line x1={X0} x2={geo.xNow + PJ_W} y1={lagBand.yRet} y2={lagBand.yRet} stroke="#171d2b" stroke-dasharray="5 3" />
          <text x={X0 + 4} y={lagBand.yRet - 4} class="an">{t('group.trajectory.retention', { v: duration(retMs) })}</text>
        {/if}
        {#if summary.retention_left?.lost}
          <text x={geo.xNow + 6} y={lagBand.y0 + 10} class="an bad" data-testid="group-trajectory-lost">{crossing ? t(crossing.before ? 'group.trajectory.retentionLostBefore' : 'group.trajectory.retentionLostSince', { time: timeOfDay(crossing.at) }) : t('group.trajectory.retentionLost')}</text>
        {/if}
      </g>

      <g data-testid="group-trajectory-projection">
        <rect x={geo.xNow} y={lagBand.y0 - 2} width={PJ_W} height={H2 + 4} fill="url(#gt-proj)" />
        <line x1={geo.xNow} x2={geo.xNow} y1={TOP - 4} y2={lagBand.y0 + H2} stroke="#5a6478" stroke-dasharray="1 3" />
        {#if lagBand.nowLine}
          <line x1={geo.xNow} x2={lagBand.nowLine.x2} y1={lagBand.yNow} y2={lagBand.nowLine.y2} stroke="var(--bad)" stroke-width="1.6" stroke-dasharray="5 3" data-testid="group-trajectory-line-now" />
        {/if}
        {#if lagBand.p95Line}
          <line x1={geo.xNow} x2={lagBand.p95Line.x2} y1={lagBand.yNow} y2={lagBand.p95Line.y2} stroke="var(--ok)" stroke-width="1.6" stroke-dasharray="5 3" data-testid="group-trajectory-line-p95" />
        {/if}
        {#each lagBand.labels as l (l.cls)}<text x={geo.xNow + PJ_W + 6} y={l.y} class={`an ${l.cls}`}>{l.text}</text>{/each}
        <text x={geo.xNow + PJ_W} y={lagBand.y0 + H2 + 26} class="ax" text-anchor="middle">{t('group.trajectory.ahead', { h: PROJECTION_SECONDS / 3600 })}</text>
      </g>

      {#each rebalances as r, i (i)}
        {#if r.at >= geo.fromMs && r.at <= geo.nowMs}
          <a href={rebalanceHref(r.ref)} data-testid="group-trajectory-rebalance" data-at={r.at}>
            <title>{t('group.trajectory.rebalance', { time: timeOfDay(r.at) })}</title>
            <line x1={geo.x(r.at)} x2={geo.x(r.at)} y1={TOP} y2={lagBand.y0 + H2} stroke="#2f6fd4" stroke-opacity=".35" stroke-dasharray="2 3" />
            <path d={`M${geo.x(r.at) - 4},${lagBand.y0 + H2 + 5} L${geo.x(r.at) + 4},${lagBand.y0 + H2 + 5} L${geo.x(r.at)},${lagBand.y0 + H2 + 0.5} Z`} fill="#2f6fd4" />
            <rect x={geo.x(r.at) - 5} y={lagBand.y0 + H2 - 2} width="10" height="9" fill="transparent" />
          </a>
        {/if}
      {/each}

      {#each ticks as k, i (i)}
        <line x1={k.x} x2={k.x} y1={lagBand.y0 + H2} y2={lagBand.y0 + H2 + 4} stroke="#5a6478" />
        <text x={k.x} y={lagBand.y0 + H2 + 15} class="ax" text-anchor={i === 0 ? 'start' : 'middle'}>{k.text}</text>
      {/each}
    </svg>
    <TrajectoryHeat {cluster} {name} {at} {by} {positions} {ctx} {axes} {topicsTotal} usual={summary.usual} from={geo.s.from} step={geo.s.step} cols={geo.n} x0={X0} winW={WIN_W} width={W} />
  {/if}
  {@render after?.()}
</section>

<style>
  .traj {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  svg {
    width: 100%;
    height: auto;
    display: block;
  }
  .note {
    color: var(--muted, #5a6478);
    font-size: var(--t2);
  }
  .err {
    color: var(--bad);
  }
  .head {
    margin: 0;
    font-size: var(--t2);
    color: var(--text, inherit);
  }
  .note p {
    margin: 0;
  }
  .ln {
    font-size: var(--t1);
    font-weight: 600;
    fill: currentColor;
  }
  .lns,
  .ax {
    font-size: var(--t1);
    fill: #5a6478;
  }
  .an {
    font-size: var(--t1);
    fill: #3a4257;
  }
  .an.prod {
    fill: #4655d4;
  }
  .an.read,
  .an.ceil {
    fill: #8b3fd4;
  }
  .an.usual,
  .an.p95 {
    fill: var(--ok);
  }
  .an.now,
  .an.bad {
    fill: var(--bad);
  }
</style>
