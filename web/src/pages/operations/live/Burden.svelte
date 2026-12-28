<script lang="ts" module>
  // What the stops disturb, under the stairs and on their clock: partitions short of copies, leaders gone, alerts held back.
  import type { OperationsLive } from '../../../lib/api/operations';

  const shown = (live: OperationsLive) => !!live.operation || !!live.seen_open?.length;
  // Smaller lines when the stairs are long.
  const sizes = (live: OperationsLive) => ((live.operation?.defs?.length ?? 0) > 5 ? { line: 22, curve: 68 } : { line: 28, curve: 92 });

  /** The room it takes in the drawing. */
  export const burdenHeight = (live: OperationsLive): number => (shown(live) ? sizes(live).line * 3 + sizes(live).curve + 8 : 0);
</script>

<script lang="ts">
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { reading, span } from '../../../lib/readout';
  import { textWidth } from '../../../lib/fitText';
  import { count } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import type { Stairs } from './stairs';
  import { alertsGone, lossAlert, unitName } from './top';

  let { live, s, top, w, now }: { live: OperationsLive; s: Stairs | null; top: number; w: number; now: number } = $props();

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const wide = (text: string) => textWidth(text, `600 13px ${family}`);
  const size = $derived(sizes(live));
  const planned = $derived(live.operation?.state === 'programmed' && !live.seen_open?.length);
  const x = (ms: number) => (s ? s.x0 + ((Math.max(s.t0, Math.min(s.t1, ms)) - s.t0) * (s.x1 - s.x0)) / (s.t1 - s.t0) : 0);
  // Frozen: what is measured stops at the latest capture.
  const measured = $derived(live.stale && live.at ? live.at : now);
  // The three lines: partitions, leaders, alerts.
  const yp = $derived(top + size.line);
  const base = $derived(yp + size.curve - 5);
  const yl = $derived(yp + size.curve);
  const ya = $derived(yl + size.line);

  const past = $derived(planned ? [] : (live.course?.points ?? []).filter((p) => p[0] <= measured));
  const ahead = $derived(live.stale ? [] : (live.ahead ?? []));
  const most = $derived(Math.max(1, live.course?.most ?? 0, ...past.map((p) => p[1]), ...ahead.map((p) => p[1])));
  const y = (v: number) => base - (v * (size.curve - 24)) / most;
  // A gap in the capture cuts the curve.
  const pieces = $derived.by(() => {
    const out: [number, number][][] = [[]];
    let last = 0;
    for (const [at, v] of past) {
      if (live.course?.gaps?.some(([from, to]) => from >= last && to <= at) && out[out.length - 1].length) out.push([]);
      out[out.length - 1].push([at, v]);
      last = at;
    }
    return out.filter((l) => l.length > 1);
  });
  const line = (l: [number, number][]) => l.map(([at, v]) => `${x(at)} ${y(v)}`).join('L');

  // After the end of what is forecast when the words hold there, else after now.
  const after = $derived(s?.nowX ?? s?.x0 ?? 0);
  const said = $derived.by(() => {
    const n = live.now;
    if (planned) {
      const each = Math.max(0, ...Object.values(live.impact ?? {}).map((i) => i.missing.of));
      return { main: live.impact ? tn('opb.burden.each', each, { n: count(each) }) : t('opb.burden.unknown'), more: '', bad: false };
    }
    if (!n) return { main: t('opb.burden.unknown'), more: '', bad: false };
    const main = `${tn('opb.fig.partitions', n.under_replicated, { n: count(n.under_replicated) })} ${n.under_replicated && n.copies ? tn('opb.fig.copies', n.copies.left, { left: n.copies.left, of: n.copies.of }) : t('opb.fig.short')}`;
    if (n.offline) return { main, more: t('opb.burden.offline', { n: count(n.offline) }), bad: true };
    if (n.under_min_isr) return { main, more: t('opb.burden.refuse', { n: count(n.under_min_isr) }), bad: true };
    return { main, more: past.length ? t('opb.burden.most', { n: count(Math.max(...past.map((p) => p[1]), live.course?.most ?? 0)) }) : '', bad: false };
  });
  const saidX = $derived.by(() => {
    if (!s) return 0;
    if (planned) return s.x0 + 6;
    const room = Math.max(wide(said.main), wide(said.more)) + 16;
    return s.done && s.done.x + room < s.x1 ? s.done.x + 12 : Math.min(after + 12, s.x1 - room);
  });

  const leaders = $derived(planned ? [] : (live.course?.leaders ?? []).filter(([at]) => at <= measured));
  const lk = $derived((size.line - 9) / Math.max(1, ...leaders.map((p) => p[1])));
  const steps = $derived(leaders.length ? `M${x(leaders[0][0])} ${ya - 3 - leaders[0][1] * lk}${leaders.slice(1).map(([at, v]) => `H${x(at)}V${ya - 3 - v * lk}`).join('')}H${x(measured)}` : '');

  const gone = $derived(alertsGone(live));
  const active = $derived(live.operation?.state === 'active');
  const held = $derived(planned ? [] : (live.held ?? []));
  // Held back until then: the bar of the late unit is amber, and turns red only from a sending that is known.
  const loss = $derived.by(() => {
    const l = lossAlert(live);
    const unit = l && l.state !== 'due' ? live.operation?.units?.find((u) => u.unit === l.unit) : undefined;
    if (!l || !unit?.down) return undefined;
    return { at: l.at, sent: l.state === 'sent', from: unit.down, name: unitName(live.operation?.defs?.find((d) => d.id === l.unit), l.unit, { t, tn }) };
  });
  const alerts = $derived.by(() => {
    if (planned) return { text: t('opb.burden.held.planned'), bad: false };
    const ringing = (live.seen_open ?? []).reduce((n, g) => n + g.alerts.open, 0);
    if (!active) return { text: tn('opb.burden.ringing', ringing), bad: ringing > 0 };
    if (gone && 'broker' in gone) return { text: t('opb.burden.held.outside', { name: t('opb.broker', { id: gone.broker }) }), bad: true };
    if (loss) return { text: t(loss.sent ? 'opb.burden.held.outside' : 'opb.burden.held.released', { name: loss.name }), bad: true };
    return { text: live.held ? tn('opb.burden.held', live.held.length) : t('opb.burden.held.unknown'), bad: false };
  });
  const leadersAway = $derived(live.now?.leaders_away);

  // Under the pointer, on the clock of the stairs.
  const COLS = 120;
  const stepMs = $derived(s ? (s.t1 - s.t0) / COLS : 0);
  const last = (list: number[][], at: number) => [...list].reverse().find((p) => p[0] <= at)?.[1];
  function read(i: number) {
    if (!s) return null;
    const from = s.t0 + i * stepMs;
    const at = from + stepMs / 2;
    const guess = at > measured;
    const gap = live.course?.gaps?.some(([a, b]) => at >= a && at <= b);
    const short = guess ? last(ahead, at) : gap ? undefined : last(past, at);
    const moved = guess || gap ? undefined : last(leaders, at);
    return {
      when: span(from, stepMs),
      lines: [
        { key: 'short', colour: 'var(--warn)', name: t('opb.burden.partitions'), value: short === undefined ? null : `${guess ? '≈ ' : ''}${count(short)}` },
        ...(planned ? [] : [{ key: 'leaders', colour: 'var(--accent)', name: t('opb.burden.leaders'), value: moved === undefined ? null : count(moved) }]),
      ],
    };
  }
</script>

{#if s && burdenHeight(live)}
  <g data-testid="operations-live-burden" use:reading={{ n: COLS, x0: s.x0, x1: s.x1, top: yp, bottom: ya, read }}>
    <rect class="zone" x="14" y={top + 8} width={w - 28} height={burdenHeight(live) - 8} rx="8" />
    <rect class="bar" x="14" y={top + 8} width="4" height={burdenHeight(live) - 8} rx="2" />
    <text class="b" x="26" y={top + size.line / 2 + 9}>{t(planned ? 'opb.burden.title.planned' : 'opb.burden.title')}</text>
    {#each [yp, yl, ya] as ry (ry)}<line class="rule" x1="24" x2={w - 16} y1={ry} y2={ry} />{/each}

    <DrawPicto name="copies" x={26} y={yp + size.curve / 2 - 8} />
    <text x="50" y={yp + size.curve / 2 + 4.5}>{t('opb.burden.partitions')}</text>
    {#each live.course?.gaps ?? [] as [from, to], i (i)}
      {#if !planned}<rect x={x(from)} y={yp + 4} width={Math.max(2, x(to) - x(from))} height={size.curve - 9} fill="url(#gd-missing)" />{/if}
    {/each}
    {#each pieces as l, i (i)}
      <path d="M{line(l)}L{x(l[l.length - 1][0])} {base}L{x(l[0][0])} {base}Z" fill="url(#op-warn)" />
      <path class="curve" data-curve="short" d="M{line(l)}" />
    {/each}
    {#if ahead.length > 1}<path class="curve ahead" data-curve="short" d="M{line(ahead)}" />{/if}
    <rect class="paper" x={saidX - 5} y={yp + 4} width={Math.max(wide(said.main), wide(said.more)) + 10} height={said.more ? 36 : 20} rx="6" />
    <text class="b" x={saidX} y={yp + 19}>{said.main}</text>
    {#if said.more}<text class={said.bad ? 'b bad' : 'm'} x={saidX} y={yp + 35}>{said.more}</text>{/if}

    <DrawPicto name="crown" x={26} y={yl + size.line / 2 - 8} />
    <text x="50" y={yl + size.line / 2 + 4.5}>{t('opb.burden.leaders')}</text>
    {#if steps}
      <path class="area" d="{steps}V{ya - 3}H{x(leaders[0][0])}Z" />
      <path class="steps" data-curve="leaders" d={steps} />
    {/if}
    <text x={planned ? s.x0 + 6 : after + 12} y={yl + size.line / 2 + 4.5}>
      {#if planned}
        <tspan class="m">{t('opb.burden.away.giveBack')}</tspan>
      {:else if leadersAway === undefined}
        <tspan class="m">{t('opb.burden.away.unknown')}</tspan>
      {:else}
        <tspan font-weight="600">{tn('opb.burden.away', leadersAway, { n: count(leadersAway) })}</tspan>{#if leadersAway}, {t(active ? 'opb.burden.away.giveBack' : 'opb.burden.away.gone')}{/if}
      {/if}
    </text>

    <DrawPicto name="bell" x={26} y={ya + size.line / 2 - 8} />
    <text x="50" y={ya + size.line / 2 + 4.5}>{t('opb.burden.alerts')}</text>
    {#each held as h, i (i)}
      <rect x={x(h.from)} y={ya + size.line / 2 - 6} width={Math.max(3, x(Math.min(measured, h.to || measured)) - x(h.from))} height="12" rx="3" fill="url(#op-warn)" />
    {/each}
    {#if loss}
      <rect x={x(loss.from)} y={ya + size.line / 2 - 6} width={Math.max(3, x(loss.at) - x(loss.from))} height="12" rx="3" fill="url(#op-warn)" />
      {#if loss.sent}<rect class="sent" data-testid="operations-live-alert-sent" x={x(loss.at)} y={ya + size.line / 2 - 6} width={Math.max(3, x(measured) - x(loss.at))} height="12" rx="3" />{/if}
    {/if}
    <text class={alerts.bad ? 'b bad' : ''} x={planned ? s.x0 + 6 : after + 12} y={ya + size.line / 2 + 4.5}>{alerts.text}</text>
  </g>
{/if}

<style>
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
  .curve {
    fill: none;
    stroke: var(--warn);
    stroke-width: 1.6;
    stroke-linejoin: round;
  }
  .curve.ahead {
    stroke-dasharray: 3 3;
  }
  .paper {
    fill: var(--surface);
    opacity: 0.9;
  }
  .sent {
    fill: color-mix(in srgb, var(--bad) 40%, var(--surface));
    stroke: var(--bad);
  }
  .area {
    fill: color-mix(in srgb, var(--accent) 18%, transparent);
  }
  .steps {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.4;
  }
</style>
