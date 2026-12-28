<script lang="ts">
  // « Why it can stop »: what stops among the brokers of its rack, the other copies of its partitions on both sides, and beside them what
  // else was looked at (Checks.svelte). A copy that is not told is drawn as unknown, never as up to date.
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawFlow from '../../../components/group/draw/DrawFlow.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../../components/group/draw/Zone.svelte';
  import type { BrokerRuns } from '../../../lib/api/home';
  import type { RestartReady } from '../../../lib/api/operations';
  import { fitMiddle } from '../../../lib/fitText';
  import { num, timeOfDay } from '../../../lib/format';
  import { rackTint, tint } from '../../../lib/groupDraw';
  import { t, tk, tn, tnk, type Key, type PluralKey } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import type { Scope } from './address';
  import Checks from './Checks.svelte';
  import { checks } from './checks';
  import { safe, type Placed, type Row } from './safe';

  let {
    ready,
    placed,
    by,
    name,
    away = false,
    catching,
    failed = false,
  }: {
    /** Absent: not read. */
    ready?: RestartReady;
    placed: Placed[];
    by: Scope;
    /** What stops, as said on the screen. */
    name: string;
    away?: boolean;
    catching?: NonNullable<BrokerRuns['now']>;
    failed?: boolean;
  } = $props();


  // A low window: the boxes of the brokers are lower.
  let tall = $state(900);
  const racks = $derived([...new Set(placed.map((b) => b.rack))].sort());
  const stoppedAt = $derived(new Map((ready?.stopped ?? []).map((s) => [s.broker, s.since])));
  const others = $derived(new Map((ready?.others ?? []).map((o) => [o.broker, o])));
  const counts = $derived(ready?.ready.counts ?? {});
  const family = () => getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';

  const nameOf = (r: Row) => r.machine ?? t('brst.scope.broker', { id: r.ids[0]! });
  const offWord = (id: number | undefined) => {
    const since = id === undefined ? undefined : stoppedAt.get(id);
    return since === undefined ? t('brst.safe.off') : t('brst.safe.offSince', { time: timeOfDay(since) });
  };
  const wordOf = (r: Row) =>
    r.state === 'stopped' ? `✗ ${offWord(r.off[0])}`
    : r.state === 'late' ? `✗ ${t('brst.safe.late', { n: num(r.late!), total: num(r.copies!) })}`
    : r.state === 'ok' ? `✓ ${t('brst.safe.upToDate', { n: num(r.copies!) })}`
    : r.state === 'none' ? t('brst.safe.none')
    : t('brst.safe.unread');
  const bubbleOf = (r: Row) => `${nameOf(r)} : ${wordOf(r)}${r.takes ? `, ${tn('brst.safe.takes', r.takes, { n: num(r.takes) })}` : ''}`;
  const bad = (r: Row) => r.state === 'late' || r.state === 'stopped';

  const mate = (id: number, off: boolean) => {
    const o = others.get(id);
    const word = off ? offWord(id) : o?.late ? t('brst.safe.late', { n: num(o.late), total: num(o.copies) }) : o?.copies ? t('brst.safe.upToDate', { n: num(o.copies) }) : t('brst.safe.running');
    return { wrong: off || !!o?.late, bubble: `${t('brst.scope.broker', { id })} : ${word}` };
  };

  const COUNTED = ['hopeless', 'offline', 'under_min', 'out_of_isr', 'reassigning', 'already', 'acks_all_refused', 'at_mercy'];
  const reason = (code: string, n: number | undefined) => {
    const counted = COUNTED.includes(code);
    const said = counted ? tnk(`ready.r.${code}` as PluralKey, n ?? 0) : tk(`ready.r.${code}` as Key, {}, '');
    return `${counted ? `${n === undefined ? '–' : num(n)} ` : ''}${said || `${t('ready.r.unknown')} (${code})`}`;
  };
  const looked = $derived(ready ? checks(ready, placed, { t, tn, num, clock: timeOfDay, reason }) : null);
</script>

<svelte:window bind:innerHeight={tall} />

<section class="safe" aria-label={t('brst.safe.title')} data-testid="restart-ready" data-verdict={ready?.ready.verdict ?? (failed ? 'unknown' : '')} data-scope={by}>
  {#if ready && placed.length}
    <DrawDefs />
    <DrawBox label={t('brst.safe.title')} h={placed.length > 24 ? 420 : tall <= 900 ? 318 : 348}>
      {#snippet children(w, h)}
        {@const g = safe(ready, placed, { width: w, top: 4, bottom: h - 4 })}
        {@const b = g.home.body}
        {@const mid = b.x + b.w / 2}
        {@const ty = b.y + Math.max(0, (b.h - 104) / 2)}
        {#each g.zones as z (z.rack)}
          <Zone x={z.x} y={z.y} w={z.w} h={z.h} tint={rackTint(z.rack, racks)} icon="rack" title={z.rack} right={z.copies === undefined || z.w < 220 ? undefined : tn('brst.safe.copies', z.copies, { n: num(z.copies) })} edge={z.side ? 'right' : 'left'} />
          {#each z.rows as r (r.ids.join())}
            {#if r.ribbon}
              <DrawFlow points={[{ x: r.ribbon.from[0], y: r.ribbon.from[1], w: r.ribbon.w }, { x: r.ribbon.to[0], y: r.ribbon.to[1], w: r.ribbon.w }]} tint={bad(r) ? 'bad' : rackTint(z.rack, racks)} strong={!away} />
            {/if}
          {/each}
        {/each}
        <Zone x={g.home.x} y={g.home.y} w={g.home.w} h={g.home.h} tint={rackTint(g.home.rack, racks)} icon="rack" title={g.home.rack} edge="top" />
        {#each g.zones as z (z.rack)}
          {#each z.rows as r (r.ids.join())}
            {@const c = r.y + r.h / 2}
            {@const two = !g.crowd && r.h >= 40}
            <g use:tip={bubbleOf(r)} data-row={r.ids.join()} data-state={r.state}>
              <rect x={r.x} y={r.y} width={r.w} height={r.h} rx={g.crowd ? 5 : 8} class="row" class:bad={bad(r)} />
              {#if r.state === 'stopped' || r.state === 'unknown'}
                <rect x={r.x + 3} y={r.y + 3} width="6" height={Math.max(0, r.h - 6)} rx="2" fill="url(#gd-{r.state === 'stopped' ? 'shut' : 'unknown'})" />
              {/if}
              {#if g.crowd}
                <text class="b" x={r.x + 14} y={c + 4.5}>{fitMiddle(bad(r) ? t('brst.scope.broker', { id: (r.off[0] ?? r.behind[0])! }) : nameOf(r), r.w * 0.55, `600 13px ${family()}`)}</text>
                <text class:bad={bad(r)} class:m={r.state === 'unknown' || r.state === 'none'} x={r.x + r.w - 9} y={c + 4.5} text-anchor="end">{r.state === 'ok' ? `✓ ${num(r.copies!)}` : r.state === 'late' ? `✗ ${num(r.late!)}` : wordOf(r)}</text>
              {:else}
                <DrawPicto name="broker" x={r.x + 12} y={c - (two ? 11 : 8)} size={two ? 22 : 16} />
                <text class="b" x={r.x + 42} y={two ? c - 3 : c + 4.5}>{nameOf(r)}</text>
                <text class:bad={bad(r)} class:m={r.state === 'unknown' || r.state === 'none'} x={two ? r.x + 42 : r.x + r.w - 10} y={two ? c + 14 : c + 4.5} text-anchor={two ? 'start' : 'end'}>{wordOf(r)}</text>
                {#if two && r.takes}
                  <text class="b" x={r.x + r.w - 10} y={c - 3} text-anchor="end">+{num(r.takes)}</text>
                  <DrawPicto name="crown" x={r.x + r.w - 32 - num(r.takes).length * 8} y={c - 16} />
                {/if}
              {/if}
            </g>
          {/each}
        {/each}

        <rect x={b.x} y={b.y} width={b.w} height={b.h} rx="14" fill={away ? 'url(#gd-shut)' : 'url(#gd-body)'} class="body" />
        {#if away}<rect x={b.x + 12} y={b.y + 10} width={b.w - 24} height={b.h - 20} rx="9" class="veil" />{/if}
        <DrawPicto name={by} x={mid - 11} y={ty} size={22} />
        <text class="b" x={mid} y={ty + 40} text-anchor="middle" font-size="15">{fitMiddle(name, b.w - 24, `600 15px ${family()}`)}</text>
        {#if catching}
          <text class="b" x={mid} y={ty + 66} text-anchor="middle" style="font-size: var(--t4)">{num(catching.in_sync)} / {num(catching.partitions)}</text>
          <text x={mid} y={ty + 84} text-anchor="middle">{t('brst.top.copies')}</text>
        {:else}
          <text class="b" x={mid} y={ty + 66} text-anchor="middle" style="font-size: var(--t4)">{counts.partitions === undefined ? '—' : num(counts.partitions)}</text>
          <text x={mid} y={ty + 84} text-anchor="middle">{tn('brst.safe.partitions', counts.partitions ?? 0)}</text>
        {/if}
        <text class:bad={away} x={mid} y={ty + 102} text-anchor="middle">{away ? offWord(ready.brokers[0]) : counts.leaders === undefined ? '' : t('brst.safe.leads', { n: num(counts.leaders) })}</text>
        {#if ready.brokers.length > 1}
          <text class="m" x={mid} y={b.y + b.h - 10} text-anchor="middle">{fitMiddle([...ready.brokers].sort((x, y) => x - y).join(', '), b.w - 16, `13px ${family()}`)}</text>
        {/if}
        {#each g.home.mates as m (m.id)}
          {@const s = mate(m.id, m.off)}
          <g use:tip={s.bubble} data-mate={m.id}>
            <rect x={m.x} y={m.y} width={m.w} height={m.h} rx={g.crowd ? 2 : 8} class="row" class:bad={s.wrong} class:square={g.crowd} />
            {#if !g.crowd}
              <text class="b" class:bad={s.wrong} x={m.x + m.w / 2} y={m.y + m.h / 2 + 4.5} text-anchor="middle">{s.wrong ? '✗' : '✓'} {m.id}</text>
            {/if}
          </g>
        {/each}

        <foreignObject x={g.checks.x} y={g.checks.y} width={g.checks.w} height={g.checks.h}>
          {@render side()}
        </foreignObject>
      {/snippet}
    </DrawBox>
  {:else if ready}
    <p class="muted" data-testid="restart-ready-nomap">{t('brst.safe.noMap')}</p>
    {@render side()}
  {:else if failed}
    <p class="muted" data-testid="restart-ready-failed">{t('ready.failed')}</p>
  {:else}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}
</section>

{#snippet side()}
  {#if looked}<Checks checks={looked} {racks} />{/if}
{/snippet}

<style>
  .safe {
    outline: none;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin: 0;
    min-width: 0;
  }
  .row {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .row.bad {
    fill: color-mix(in srgb, var(--bad) 10%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .square:not(.bad) {
    fill: color-mix(in srgb, var(--ok) 30%, var(--surface));
    stroke: var(--ok);
  }
  .body {
    stroke: var(--border-strong);
  }
  .veil {
    fill: var(--surface);
    opacity: 0.9;
  }
</style>
