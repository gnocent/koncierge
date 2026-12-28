<script lang="ts" module>
  // The other works and those to come, under what is disturbed, on the same clock when there is one.
  import type { OperationsLive } from '../../../lib/api/operations';

  const ROWS = 5;
  const count_ = (live: OperationsLive) => (live.work?.length ?? 0) + (live.next?.filter((o) => o.id !== live.operation?.operation.id).length ?? 0);
  const sizes = (n: number) => ({ shown: Math.min(n, ROWS), row: n > 3 ? 22 : 28 });

  /** The room it takes in the drawing. */
  export const workHeight = (live: OperationsLive): number => {
    const { shown, row } = sizes(count_(live));
    return shown ? shown * row + 20 : 0;
  };
</script>

<script lang="ts">
  import { router } from '../../../lib/router.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { textWidth } from '../../../lib/fitText';
  import { count, when } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { headingOf, scopeText } from '../../../lib/operations';
  import type { LiveWork, Operation } from '../../../lib/api/operations';
  import type { Stairs } from './stairs';

  let { live, s, top, w, now, chosen }: { live: OperationsLive; s: Stairs | null; top: number; w: number; now: number; chosen?: number | undefined } = $props();

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const wide = (text: string) => textWidth(text, `13px ${family}`);
  const time = (ms: number) => when(ms / 1000, now / 1000);
  const all = $derived<({ work: LiveWork } | { next: Operation })[]>([
    ...(live.work ?? []).map((work) => ({ work })),
    ...(live.next ?? []).filter((o) => o.id !== live.operation?.operation.id).map((next) => ({ next })),
  ]);
  // The last line counts what does not fit.
  const size = $derived(sizes(all.length));
  const rows = $derived(all.length > ROWS ? all.slice(0, ROWS - 1) : all);

  // With no stairs above, the works give the clock: from the oldest start to the latest end.
  const x0 = $derived(s?.x0 ?? 226);
  const x1 = $derived(s?.x1 ?? w - 16);
  const t0 = $derived(s?.t0 ?? Math.min(now - 600_000, ...(live.work ?? []).map((v) => v.from || now)));
  const t1 = $derived(s?.t1 ?? now + Math.max((now - t0) / 2, ...(live.work ?? []).map((v) => (v.end_ms ?? now) - now)));
  const x = (ms: number) => x0 + ((Math.max(t0, Math.min(t1, ms)) - t0) * (x1 - x0)) / (t1 - t0);

  const name = (v: LiveWork) => t(v.kind === 'placement.leaders' ? 'opb.work.leaders' : v.external ? 'opb.work.external' : 'opb.work.reassignment');
  const done = (v: LiveWork) => {
    if (v.ready !== undefined) return t('opb.work.ready', { ready: count(v.ready), of: count(v.ready + (v.not_ready ?? 0)) });
    if (v.done !== undefined && v.of) return tn('opb.work.done', v.of, { done: count(v.done), of: count(v.of) });
    return v.of ? tn('opb.work.moving', v.of, { n: count(v.of) }) : t('opb.work.unknown');
  };
  // Nobody knows when leaders moved away come back.
  const tail = (v: LiveWork) => {
    if (v.blocked) return v.blocked.since ? t('opb.work.blockedSince', { time: time(v.blocked.since) }) : t('opb.work.blocked');
    if (v.kind === 'placement.leaders') return '';
    return v.end_ms && !live.stale ? t('opb.work.end', { time: time(v.end_ms) }) : t('opb.work.noEnd');
  };
  const laid = (v: LiveWork) => {
    const stop = v.blocked?.since ?? (live.stale && live.at ? live.at : now);
    const a = v.from ? x(v.from) : x(stop);
    const text = done(v);
    const inside = x(stop) - a > wide(text) + 14;
    return { a, z: x(stop), end: v.end_ms && !v.blocked && !live.stale ? x(v.end_ms) : undefined, inside, text, after: [inside ? '' : text, tail(v)].filter(Boolean).join(', ') };
  };
  const open = (id: number) => router.set({ op: String(id), lu: null }, false);
  const openJob = (id: number) => router.set({ op: null, lu: `job:${id}` }, false);
  const scope = (o: Operation) => t('opb.work.next', { scope: scopeText(o) });
</script>

{#if all.length}
  <g data-testid="operations-live-work">
    <rect class="zone" x="14" y={top + 8} width={w - 28} height={workHeight(live) - 8} rx="8" />
    <rect class="bar" x="14" y={top + 8} width="4" height={workHeight(live) - 8} rx="2" />
    {#each rows as r, i (i)}
      {@const y = top + 14 + i * size.row + size.row / 2}
      {@const h = size.row - 7}
      {#if i}<line class="rule" x1="24" x2={w - 16} y1={y - size.row / 2} y2={y - size.row / 2} />{/if}
      {#if 'work' in r}
        {@const v = r.work}
        {@const d = laid(v)}
        {@const job = v.job}
        {#if job !== undefined}
          <rect class="hit" class:on={chosen === job} x="22" y={y - size.row / 2} width={w - 40} height={size.row} role="button" tabindex="0" aria-pressed={chosen === job} aria-label={name(v)} data-testid="operations-live-job" data-job={job} onclick={() => openJob(job)} onkeydown={(e) => e.key === 'Enter' && openJob(job)} />
        {/if}
        <DrawPicto name={v.kind === 'placement.leaders' ? 'crown' : 'reassign'} x={26} y={y - 8} />
        <text x="50" y={y + 4.5}>{name(v)}</text>
        <rect class="run" class:blocked={v.blocked} x={d.a} y={y - h / 2} width={Math.max(3, d.z - d.a)} height={h} rx="3" />
        {#if v.blocked}<rect x={d.z} y={y - h / 2} width={Math.max(0, x(now) - d.z)} height={h} fill="url(#gd-stuck)" opacity="0.75" />{/if}
        {#if d.end !== undefined && d.end > d.z}<rect class="ahead" x={d.z} y={y - h / 2} width={d.end - d.z} height={h} />{/if}
        {#if d.inside}<text x={d.a + 8} y={y + 4.5}>{d.text}</text>{/if}
        <text class={v.blocked ? 'b bad' : 'm'} x={Math.min(x(now) + 10, x1 - wide(d.after) - 4)} y={y + 4.5}>{d.after}</text>
      {:else}
        {@const o = r.next}
        <rect class="hit" x="22" y={y - size.row / 2} width={w - 40} height={size.row} role="button" tabindex="0" aria-label={headingOf(o)} data-testid="operations-live-next" onclick={() => open(o.id)} onkeydown={(e) => e.key === 'Enter' && open(o.id)} />
        {@const at = time(o.start)}
        {@const bw = wide(at) + 24}
        <DrawPicto name="hourglass" x={26} y={y - 8} />
        <text x="50" y={y + 4.5}>{headingOf(o)}</text>
        <rect class="ahead" x={x1 - bw} y={y - size.row / 2 + 3} width={bw} height={size.row - 6} rx="5" />
        <text class="b" x={x1 - bw / 2} y={y + 4.5} text-anchor="middle">{at}</text>
        <text class="m" x={x1 - bw - 12} y={y + 4.5} text-anchor="end">{scope(o)}</text>
      {/if}
    {/each}
    {#if all.length > rows.length}
      {@const more = all.length - rows.length}
      <text class="m" x="50" y={top + 14 + rows.length * size.row + size.row / 2 + 4.5}>{tn('opb.work.more', more, { n: count(more) })}</text>
    {/if}
  </g>
{/if}

<style>
  .hit {
    fill: transparent;
    cursor: pointer;
    pointer-events: all;
  }
  .hit ~ text,
  .hit ~ rect:not(.hit) {
    pointer-events: none;
  }
  .hit.on {
    fill: color-mix(in srgb, var(--accent) 14%, transparent);
  }
  .zone {
    fill: color-mix(in srgb, var(--mute) 8%, var(--surface));
  }
  .bar {
    fill: var(--mute);
    opacity: 0.6;
  }
  .rule {
    stroke: var(--border);
  }
  .run {
    fill: url(#gd-plain);
    stroke: var(--mute);
  }
  .run.blocked {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
  }
  .ahead {
    fill: var(--surface);
    stroke: var(--mute);
    stroke-dasharray: 3 3;
  }
</style>
