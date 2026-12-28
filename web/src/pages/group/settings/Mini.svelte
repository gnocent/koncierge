<script lang="ts">
  // The small drawing of what a rule watches, in the width its cell leaves it: each member, the margin before deletion, the commits, the
  // committed positions, the rebalances, the coordinator, the share of each member, the epochs.
  import { num } from '../../../lib/format';
  import { t } from '../../../lib/i18n';
  import { reading, span, type Reading } from '../../../lib/readout';
  import { lagReading } from '../lag/read';
  import { area } from '../../../lib/groupDraw';
  import type { GroupModel } from '../../../lib/groupModel';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import type { Rule } from './watch';

  // `onpick`: its cell chooses on a click, and the drawing stands over it to say its columns.
  let { rule, model, onpick }: { rule: Rule; model: GroupModel; onpick?: () => void } = $props();
  const uid = $props.id();
  let w = $state(0);

  const H = 16;
  const m = $derived(rule.state === 'idle' ? null : rule.measure);
  const quiet = $derived(rule.state === 'off');
  const people = (n: number) => n * 19 - 5 <= w;
  const dots = (n: number) => {
    const cols = Math.ceil(n / 2), step = Math.min(8, w / cols), r = Math.min(2.7, step * 0.36);
    return { r, path: Array.from({ length: n }, (_, i) => `M${(r + (i % cols) * step).toFixed(1)} ${i < cols ? 4 : 11}h0`).join('') };
  };
  const lagArea = $derived.by(() => {
    if (m?.type !== 'lag' || !w) return [];
    const top = Math.max(1000, ...m.cells.map((v) => v ?? 0));
    return area(m.cells, { x0: 0, x1: w, base: H - 1, k: (H - 3) / top });
  });
  const commits = $derived.by(() => {
    if (m?.type !== 'commits') return [];
    const p = m.points.slice(-96), max = Math.max(1, ...p.map((q) => q.v)), b = w / (p.length || 1);
    return p.map((q, i) => ({ x: i * b, w: Math.max(1, b - 0.6), h: ((H - 2) * q.v) / max }));
  });
  const read = $derived.by((): { n: number; at: (i: number) => Reading | null } | null => {
    if (m?.type === 'lag') return { n: m.cells.length, at: (i) => lagReading(model.win, i, m.cells[i]) };
    if (m?.type !== 'commits') return null;
    const points = m.points.slice(-96);
    const gaps = points.slice(1).map((p, i) => p.t - points[i].t).sort((a, b) => a - b);
    const step = gaps[Math.floor(gaps.length / 2)] ?? 60;
    return {
      n: points.length,
      at: (i) => (points[i] ? { when: span((points[i].t - step) * 1000, step * 1000), lines: [{ colour: 'var(--ok)', name: t('gsettings.read.commits'), value: num(Math.round(points[i].v * 60 * 10) / 10) }] } : null),
    };
  });
  const shares = $derived.by(() => {
    if (m?.type !== 'shares') return null;
    const top = Math.max(1, ...m.shares.map((v) => v ?? 0)), b = Math.min(18, w / (m.shares.length || 1)), k = (H - 2) / top;
    return { b, k, fair: m.fair, bars: m.shares.map((v) => ({ v, late: v !== null && m.fair !== null && v > m.fair * 1.5 })) };
  });
</script>

<div class="mini" class:quiet class:timed={read} bind:clientWidth={w}>
  {#if w}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <svg width={w} height={H} aria-hidden="true" focusable="false" onclick={onpick} use:reading={{ n: read?.n ?? 0, read: (i) => read?.at(i) ?? null }}>
      <linearGradient id="gs-ok-{uid}" x1="0" x2="1"><stop offset="0" class="ok-low" /><stop offset="1" class="ok-high" /></linearGradient>
      {#if !m || m.type === 'none' || (m.type === 'rebalances' && m.hour && m.count && !m.times.length)}
        <path class="dash" d="M1 8h14" />
      {:else if m.type === 'lag'}
        {#each lagArea as s (s.line)}<path d={s.fill} fill="url(#gs-ok-{uid})" /><path data-curve="lag" class="line" d={s.line} />{/each}
      {:else if m.type === 'members' || (m.type === 'epoch' && people(m.at.length))}
        {@const n = m.type === 'members' ? m.count : m.at.length}
        {#if !n}<path class="dash" d="M1 8h14" />
        {:else if people(n)}
          {#each Array.from({ length: n }, (_, i) => i) as i (i)}
            {#if m.type === 'members'}<Pic name="people" x={i * 19} y={1} size={14} />{:else}<rect class={m.at[i] ? 'grey' : 'late'} x={i * 19} y="1" width="15" height="13" rx="4" />{/if}
          {/each}
        {:else}{@const d = dots(n)}<path class="dots" d={d.path} stroke-width={2 * d.r} />{/if}
      {:else if m.type === 'epoch'}
        <rect class="late" y="3" width={w} height="10" rx="4" /><rect class="grey" y="3" width={(w * m.at.filter(Boolean).length) / (m.at.length || 1)} height="10" rx="4" />
      {:else if m.type === 'margin'}
        {@const k = m.allRead || !m.retentionMs || m.ms === null ? (m.allRead || m.reason ? 1 : 0) : Math.min(1, m.ms / m.retentionMs)}
        <rect class="track" y="3" width={w} height="10" rx="4" /><rect y="3" width={w * k} height="10" rx="4" fill="url(#gs-ok-{uid})" />
      {:else if m.type === 'commits'}
        {#each commits as c, i (i)}<rect class="bar" x={c.x} y={H - 1 - c.h} width={c.w} height={c.h} />{/each}
      {:else if m.type === 'positions'}
        {#if w / (m.total || 1) < 4}
          <rect class="track" y="3" width={w} height="10" rx="4" /><rect y="3" width={(w * m.committed) / (m.total || 1)} height="10" rx="4" fill="url(#gs-ok-{uid})" />
        {:else}
          {@const b = Math.min(15, w / m.total)}
          {#each Array.from({ length: m.total }, (_, i) => i) as i (i)}
            <rect x={i * b} y="2" width={Math.max(1.5, b - 3)} height="12" rx={Math.min(3, b / 4)} class={i < m.committed ? 'held' : 'stuck'} fill={i < m.committed ? `url(#gs-ok-${uid})` : 'url(#gd-stuck)'} />
          {/each}
        {/if}
      {:else if m.type === 'rebalances'}
        <path class={quiet ? 'axis' : 'line'} d="M0 8H{w}" />
        {#if m.since !== null}<rect y="1" width={Math.max(0, ((m.since - model.win.from) / (model.now - model.win.from)) * w)} height="13" fill="url(#gd-missing)" />{/if}
        {#each m.times as at (at)}<rect class={quiet ? 'grey' : 'late'} x={Math.max(0, ((at - model.win.from) / (model.now - model.win.from)) * w - 1.2)} y="1" width="2.4" height="13" rx="1" />{/each}
      {:else if m.type === 'coordinator'}
        <Pic name="broker" x={0} y={0} size={16} /><path class="line" d="M24 8h34" /><Pic name="people" x={66} y={0} size={16} />
      {:else if m.type === 'shares' && shares}
        {#each shares.bars as s, i (i)}
          {#if s.v !== null}<rect class={s.late ? 'late' : 'grey'} x={i * shares.b} y={H - 1 - Math.max(1, s.v * shares.k)} width={Math.max(1, shares.b > 8 ? shares.b - 4 : shares.b * 0.7)} height={Math.max(1, s.v * shares.k)} rx="1.5" />{/if}
        {/each}
        {#if shares.fair !== null}<path class="fair" d="M0 {H - 1 - shares.fair * shares.k}H{shares.bars.length * shares.b}" />{/if}
      {/if}
    </svg>
  {/if}
</div>

<style>
  .mini.timed {
    position: relative;
    z-index: 1;
    cursor: pointer;
  }
  .mini {
    min-width: 0;
    height: 16px;
    overflow: hidden;
  }
  svg {
    display: block;
  }
  .ok-low {
    stop-color: color-mix(in srgb, var(--ok) 22%, var(--surface));
  }
  .ok-high {
    stop-color: color-mix(in srgb, var(--ok) 55%, var(--surface));
  }
  .line {
    fill: none;
    stroke: color-mix(in srgb, var(--ok) 80%, var(--surface));
    stroke-width: 1.8;
  }
  /* A rule cut here judges nothing: what it would watch is drawn without the green of what is well. */
  .quiet .ok-low {
    stop-color: color-mix(in srgb, var(--muted) 14%, var(--surface));
  }
  .quiet .ok-high {
    stop-color: color-mix(in srgb, var(--muted) 36%, var(--surface));
  }
  .quiet .line {
    stroke: color-mix(in srgb, var(--muted) 70%, var(--surface));
  }
  .axis {
    stroke: var(--border-strong);
    stroke-width: 2;
  }
  .dash {
    stroke: var(--muted);
    stroke-width: 2.4;
    stroke-linecap: round;
  }
  .dots {
    stroke: var(--series-2);
    stroke-linecap: round;
  }
  .track {
    fill: var(--border);
  }
  .bar {
    fill: color-mix(in srgb, var(--ok) 55%, var(--surface));
  }
  .grey {
    fill: color-mix(in srgb, var(--muted) 45%, var(--surface));
  }
  .late {
    fill: var(--bad);
  }
  .held,
  .stuck {
    stroke: color-mix(in srgb, var(--ok) 70%, var(--surface));
    stroke-width: 0.8;
  }
  .fair {
    stroke: var(--text);
    stroke-width: 1.2;
  }
</style>
