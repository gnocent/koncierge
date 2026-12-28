<script lang="ts">
  // The instances of an application: what each holds and when it ran. The geometry is `presence.ts`.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import { minutesAt } from '../../lib/localDate';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import TimeMarks from '../../components/group/draw/TimeMarks.svelte';
  import Seat from '../../components/streams/Seat.svelte';
  import type { StreamApp } from '../../lib/api/ecosystem';
  import { fitMiddle } from '../../lib/fitText';
  import { span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { prefs } from '../../lib/prefs.svelte';
  import { router } from '../../lib/router.svelte';
  import type { StreamPeriod } from '../../lib/streamsDraw';
  import { whyText } from '../../lib/streamsWhy';
  import Legend from './Legend.svelte';
  import { presence, type Line } from './presence';

  let { app, period, past }: { app: StreamApp; period: StreamPeriod; past: boolean } = $props();

  let width = $state(0);
  let innerHeight = $state(900);
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const fit = (text: string, w: number) => fitMiddle(text, w, `400 13px ${family}`);
  const draw = (w: number) => presence({ app, period, width: w, height: Math.max(360, innerHeight - 400), past: past && Date.now() / 1000, offsetMin: minutesAt });
  const f0 = $derived(draw(width));
  const lu = $derived(router.query.get('lu'));

  const tail = (id: string) => `…${id.slice(-7)}`;
  const under = (l: Line) => [tail(l.id), !l.here ? t('sapp.presence.gone') : l.threads === null ? '' : tn('sapp.presence.threads', l.threads)].filter(Boolean).join(', ');
  const holds = (l: Line) =>
    l.reads === null || l.reps === null ? t('sapp.presence.unheld') : l.here ? t('sapp.presence.holds', { reads: l.reads, reps: l.reps }) : tn('sapp.presence.held', l.reads + l.reps);
  const bubble = (l: Line) =>
    l.share === null ? t('sapp.presence.untold') : [t('sapp.presence.share', { p: l.share }), l.away ? t('sapp.presence.away', { d: span(l.away / 1000) }) : '', tn('sapp.presence.seen', f0.lines.length)].filter(Boolean).join(' · ');
  const nobody = $derived(app.instances?.known === false ? t('sapp.presence.unread', { why: whyText(app.instances.why) }) : t('sapp.presence.none'));
</script>

<svelte:window bind:innerHeight />

<Legend testid="stream-presence-card" items={f0.lines.length ? ['read', ...(app.repartitions.length ? ['repPart' as const] : []), ...(f0.lines.some((l) => l.squares?.some((s) => s.got)) ? ['got' as const] : []), 'present', 'gone'] : []}>
  <div class="presence" data-testid="stream-presence" bind:clientWidth={width}>
    <DrawDefs />
    {#if width}
      <DrawBox label={t('sapp.presence.draw')} h={f0.lines.length ? f0.height : 96} minW={900}>
        {#snippet children(w)}
          {@const f = draw(w)}
          {@const X = f.columns}
          {#if !f.lines.length}
            <text class="b bad" x={X.n} y="40" font-size="15">{nobody}</text>
            {#if app.instances?.known !== false}<text class="m" x={X.n} y="62">{t('sapp.presence.noMember')}</text>{/if}
          {:else}
            <text class="m" x={X.n} y="24">{t('sapp.presence.head.instance')}</text>
            <text class="m" x={X.p} y="24">{t('sapp.presence.head.holds')}</text>
            {#if f.rebalances}<text class="m" x={(X.a + X.b) / 2} y="24" text-anchor="middle">{tn(f.counts ? 'sapp.presence.turns' : 'sapp.presence.changes', f.rebalances)}</text>{/if}
            <text class="m" x={X.v} y="24" text-anchor="end">{t('sapp.presence.head.present')}</text>
            {#if f.folded}<TimeMarks axis={f.axis} y={f.end + 18} folded={f.folded} />{:else}<TimeMarks axis={f.axis} y={f.end + 18} />{/if}
            {#each f.lines as l, i (l.id)}
              {@const c = l.y + f.h / 2}
              {#if f.tall && i}<line class="rule" x1="14" x2={f.width - 14} y1={l.y} y2={l.y} />{/if}
              <DrawPick label={l.host || tail(l.id)} pressed={lu === `instance:${l.id}`} onpick={() => router.set({ lu: `instance:${l.id}` })} data-testid="stream-presence-instance" data-instance={l.id}>
                <g>
                  <rect class="hit" class:chosen={lu === `instance:${l.id}`} x="6" y={l.y + 2} width={X.p - 14} height={f.h - 4} rx="7" />
                  {#if f.tall}
                    <Seat x={X.n} y={c - 14} size={28} here={l.here} />
                    <text class="b" class:bad={!l.here} x={X.n + 40} y={c - 2} font-size="15">{fit(l.host || t('sapp.presence.noHost'), X.p - X.n - 50)}</text>
                    <text class="m" x={X.n + 40} y={c + 16}>{under(l)}</text>
                  {:else}
                    <Seat x={X.n} y={c - 7} size={14} here={l.here} />
                    <text class={l.here ? '' : 'bad'} x={X.n + 22} y={c + 4.5}>{fit(l.host || t('sapp.presence.noHost'), X.p - X.n - 90)}</text>
                    <text class="m" x={X.p - 16} y={c + 4.5} font-size="12" text-anchor="end">…{l.id.slice(-4)}</text>
                  {/if}
                </g>
              </DrawPick>
              {#if l.squares}
                {#each l.squares as s, j (j)}
                  <rect class="part" class:rep={s.rep} class:off={!l.here} x={s.x} y={s.y} width={s.s} height={s.s} rx="3" />
                  {#if s.got}<path class="got" d={`M${s.x + 2} ${s.y + s.s - 2}l${s.s - 4} ${4 - s.s}`} />{/if}
                {/each}
              {:else if l.bar}
                <rect class="part" class:off={!l.here} x={X.p} y={c - (f.tall ? 16 : 4)} width={l.bar.reads} height={f.tall ? 14 : 8} rx="3" />
                <rect class="part rep" class:off={!l.here} x={X.p + l.bar.reads + 1.5} y={c - (f.tall ? 16 : 4)} width={l.bar.reps} height={f.tall ? 14 : 8} rx="3" />
                {#if !f.tall}<text class="m" x={X.f - 12} y={c + 4.5} font-size="12" text-anchor="end">{l.reads! + l.reps!}</text>{/if}
              {/if}
              {#if f.tall}<text class="m" x={X.p} y={c + 16}>{holds(l)}</text>{:else if !l.bar}<text class="m" x={X.p} y={c + 4.5}>{t('sapp.presence.unheld')}</text>{/if}
              {@const bh = f.tall ? 20 : Math.min(11, f.h - 6)}
              <g>
                <title>{bubble(l)}</title>
                <rect class="track" class:off={!l.here} x={f.axis.x0} y={c - bh / 2} width={f.axis.x1 - f.axis.x0} height={bh} rx={Math.min(5, bh / 2)} fill={l.share === null ? 'url(#gd-missing)' : undefined} />
                {#each l.spans as s, j (j)}<rect class="span" x={s.x} y={c - bh / 2} width={s.w} height={bh} rx={Math.min(5, bh / 2)} />{/each}
              </g>
              {#if !l.here}<text class="b {app.instances?.before.state === 'dropped' && !app.instances.before.red ? 'm' : 'warn'}" x={X.v} y={c + 4.5} text-anchor="end">{t('sapp.presence.gone')}</text>
              {:else if f.tall}<text class="b" x={X.v} y={c + 5} font-size="15" text-anchor="end">{l.share === null ? '—' : `${l.share} %`}</text>{/if}
            {/each}
            <!-- No key: two rebalances may be read at the same date. -->
            {#each f.marks as m}
              {@const text = t(m.kind === 'departure' ? 'sapp.presence.mark.departure' : m.kind === 'arrival' ? 'sapp.presence.mark.arrival' : 'sapp.presence.mark.rebalance')}
              {@const mw = text.length * 6.9 + 12}
              <line class="mark" class:gone={m.kind === 'departure'} x1={m.x} x2={m.x} y1={f.top - 8} y2={f.end} />
              {#if m.said}
                <rect class="plate" class:gone={m.kind === 'departure'} x={m.x - mw / 2} y={f.top - 28} width={mw} height="20" rx="6" />
                <text class="b" class:warn={m.kind === 'departure'} x={m.x} y={f.top - 13.5} text-anchor="middle">{text}</text>
              {/if}
            {/each}
          {/if}
        {/snippet}
      </DrawBox>
    {/if}
  </div>
</Legend>

<style>
  .presence {
    min-width: 0;
    overflow-x: auto;
  }
  .rule {
    stroke: var(--border);
  }
  .hit {
    fill: transparent;
  }
  .chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .part {
    fill: color-mix(in srgb, var(--series-2) 30%, var(--surface));
    stroke: var(--series-2);
  }
  .part.rep {
    fill: color-mix(in srgb, var(--accent-2) 27%, var(--surface));
    stroke: var(--accent-2);
  }
  .part.off {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-dasharray: 2.5 2;
  }
  .got {
    stroke: var(--surface);
    stroke-width: 2;
  }
  .track {
    stroke: var(--border);
  }
  .track:not([fill]) {
    fill: var(--surface);
  }
  .track.off {
    stroke: var(--bad);
    stroke-dasharray: 4 3;
  }
  .span {
    fill: color-mix(in srgb, var(--ok) 25%, var(--surface));
    stroke: color-mix(in srgb, var(--ok) 60%, var(--surface));
  }
  .mark {
    stroke: var(--muted);
    stroke-width: 1.6;
  }
  .mark.gone {
    stroke: var(--warn);
  }
  .plate {
    fill: var(--layer);
  }
  .plate.gone {
    fill: color-mix(in srgb, var(--warn) 18%, var(--surface));
  }
</style>
