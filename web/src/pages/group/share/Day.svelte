<script lang="ts">
  // The day of a share group: what is produced above the axis, what is acknowledged below it, and under them what waits, coloured by the
  // age of its oldest message.
  import TimeMarks from '../../../components/group/draw/TimeMarks.svelte';
  import { agePaint, area } from '../../../lib/groupDraw';
  import { count, hour, per, span as duration } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import { reading, span } from '../../../lib/readout';
  import type { Win } from '../../../lib/fil';
  import { sizeOf, type Sums } from '../../../lib/groupModel';
  import { ageState, type ShareFrame } from './frame';
  import { inBytes } from '../../../lib/volume';

  let { f, win, read, produced, lag, age, total }: { f: ShareFrame; /** The whole of what is drawn: the size of its messages. */ total: Sums; /** The columns of the day. */ win: Win; read: number | null; produced: number | null; lag: number | null; age: number | null } = $props();

  const d = $derived(f.day);
  const made = $derived(area(d.produced, { x0: d.x0, x1: d.x1, base: d.mid - 2, k: d.rateK }));
  const acked = $derived(area(d.acked, { x0: d.x0, x1: d.x1, base: d.mid + 2, k: -d.rateK }));
  const waits = $derived(area(d.lag, { x0: d.x0, x1: d.x1, base: d.wait, k: d.lagK }));
  const value = $derived(d.x1 + 14);
  const state = $derived(ageState(age));
  // The words of the beginning go on the side of the mark that has room.
  const after = $derived(!!d.mark && d.mark.x - d.x0 < 160);
  const colour = (s: number | null) => (s === null ? 'var(--muted)' : agePaint(s));

  const under = (i: number) => {
    const s = d.ages[i] ?? null;
    const said = (v: number | null, side: 'read' | 'produced') => {
      const size = sizeOf(total, side, i);
      return { value: v === null ? null : t('gshare.detail.rate', { v: per(v) }), also: inBytes(v, size?.mean, size?.short) };
    };
    return {
      when: span((win.from + i * win.step) * 1000, win.step * 1000),
      lines: [
        { key: 'made', colour: 'var(--series-1)', name: t('gshare.day.produced'), ...said(d.produced[i], 'produced') },
        { key: 'acked', colour: 'var(--series-2)', name: t('gshare.day.acked'), ...said(d.acked[i], 'read') },
        { key: 'lag', colour: colour(s), name: t('gshare.day.waits'), value: d.lag[i] === null ? null : count(d.lag[i]) },
        { colour: colour(s), name: t('gshare.table.oldest'), value: s === null ? null : duration(s) },
      ],
    };
  };
</script>

<g data-testid="group-share-day" use:reading={{ n: d.produced.length, x0: d.x0, x1: d.x1, top: d.top, bottom: d.wait, read: under }}>
  <rect class="hit" x={d.x0} y={d.top} width={Math.max(0, d.x1 - d.x0)} height={Math.max(0, d.wait - d.top)} />
  {#each d.time.hours as h (h.t)}<line class="grid" x1={h.x} x2={h.x} y1={d.top} y2={d.wait} />{/each}

  <text class="b" x="14" y={d.mid - 4}>{t('gshare.day.flow')}</text>
  <text class="m" x="14" y={d.mid + 13}>msg/s</text>
  {#each made as s, i (i)}<path d={s.fill} fill="url(#gd-produced)" /><path class="made" data-curve="made" d={s.line} />{/each}
  {#each acked as s, i (i)}<path d={s.fill} fill="url(#gd-read-up)" /><path class="acked" data-curve="acked" d={s.line} />{/each}
  <text x={value} y={d.mid - 23}><tspan font-weight="600">{per(produced)}</tspan> msg/s</text>
  <text class="m" x={value} y={d.mid - 6}>{t('gshare.day.produced')}</text>
  <text x={value} y={d.mid + 19}><tspan font-weight="600">{per(read)}</tspan> msg/s</text>
  <text class="m" x={value} y={d.mid + 36}>{t('gshare.day.acked')}</text>

  <linearGradient id="sh-age" gradientUnits="userSpaceOnUse" x1={d.x0} x2={d.x1}>
    {#each d.ages as a, i (i)}<stop offset={(i + 0.5) / d.ages.length} style:stop-color={colour(a)} />{/each}
  </linearGradient>
  {#each waits as s, i (i)}
    <path d={s.fill} fill="url(#sh-age)" opacity="0.6" />
    <path d={s.fill} fill="url(#gd-veil)" />
    <path class="crest" data-curve="lag" d={s.line} stroke="url(#sh-age)" />
  {/each}
  <line class="axis" x1={d.x0} x2={d.x1} y1={d.wait} y2={d.wait} />
  <text class="b" x="14" y={d.wait - 34}>{t('gshare.day.waits')}</text>
  <text class="m" x="14" y={d.wait - 17}>{t('gshare.day.counts')}</text>
  <text class="b" class:bad={state === 'bad'} class:warn={state === 'warn'} x={value} y={d.wait - 34} data-testid="group-share-day-waits">{count(lag)}</text>

  {#if d.mark}
    <line class="mark" x1={d.mark.x} x2={d.mark.x} y1={d.top - 8} y2={d.wait} />
    <text class="b" x={d.mark.x + (after ? 8 : -8)} y={d.top + 3} text-anchor={after ? 'start' : 'end'}>{t('gshare.day.began', { time: hour(d.mark.t) })}</text>
  {/if}
  <TimeMarks axis={d.time} y={d.wait + 18} />
</g>

<style>
  .hit {
    fill: transparent;
  }
  .grid {
    stroke: var(--border);
  }
  .made,
  .acked,
  .crest {
    fill: none;
    stroke-width: 1.8;
  }
  .made {
    stroke: var(--series-1);
  }
  .acked {
    stroke: var(--series-2);
  }
  .axis {
    stroke: var(--border-strong);
  }
  .mark {
    stroke: var(--text);
    stroke-width: 1.6;
  }
</style>
