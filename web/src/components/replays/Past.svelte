<script lang="ts">
  // The past replays of the cluster: a line for each way, the replays on their date, as big as what they copied. A click opens one.
  import DrawBox from '../group/draw/DrawBox.svelte';
  import DrawObject from '../group/draw/DrawObject.svelte';
  import type { ReplayJob } from '../../lib/api/actions';
  import { replayTarget } from '../../lib/actions';
  import { count, date, when } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { axis, ways } from '../../pages/replays/past';

  let { jobs, now, href }: { jobs: ReplayJob[]; now: number; href: (id: number) => string } = $props();

  const TOP = 38;
  const lines = $derived(ways(jobs));
  const first = $derived(Math.min(...jobs.map((j) => j.created)));
  const most = $derived(Math.max(1, ...jobs.map((j) => j.messages)));
  const said = (p: ReplayJob) =>
    [
      t('rps.past.dot', { time: when(p.created / 1000, now / 1000), done: count(p.done_messages), total: count(p.messages), actor: p.actor }),
      p.state === 'cancelled' ? t('replay.state.cancelled') : t('replay.state.done'),
      p.lost ? t('rps.past.lost', { n: count(p.lost) }) : '',
    ].filter(Boolean).join(' · ');
</script>

<div class="past" data-testid="replays-past">
  <DrawBox label={t('rps.past.label')} minW={720} minH={Math.max(200, TOP + lines.length * 34 + 8)}>
    {#snippet children(w, h)}
      {@const bw = w > 1300 ? 330 : w > 900 ? 270 : 210}
      {@const x0 = 14 + bw + 26}
      {@const x1 = w - 14 - bw - 26}
      {@const rh = Math.min(76, (h - TOP) / lines.length)}
      {@const bh = Math.min(46, rh - 6)}
      {@const at = axis(first, now, x0, x1)}
      <defs>
        <linearGradient id="rp-way" x1="0" x2="1"><stop offset="0" class="from" /><stop offset="1" class="to" /></linearGradient>
      </defs>
      <text class="m" x="14" y="24">{t('rps.past.read')}</text>
      <text class="m" x={w - 14} y="24" text-anchor="end">{t('rps.past.written')}</text>
      {#each at.ticks as tick (tick)}
        <path class="tick" d={`M${at.x(tick)} ${TOP}V${TOP + lines.length * rh}`} />
        {#if at.x(tick) < x1 - 24}<text class="m" x={at.x(tick)} y="24" text-anchor="middle">{date(tick / 1000)}</text>{/if}
      {/each}
      {#each lines as way, k (way.key)}
        {@const y = TOP + (k + 0.5) * rh}
        <path fill="url(#rp-way)" d={`M${14 + bw} ${y - 5}H${w - 14 - bw - 12}v-6l12 11l-12 11v-6H${14 + bw}Z`} />
        <DrawObject x={14} y={y - bh / 2} w={bw} h={bh} icon="messages" size={13} title={way.source} sub={bh > 36 ? tn('rps.past.count', way.jobs.length) : undefined} />
        <DrawObject x={w - 14 - bw} y={y - bh / 2} w={bw} h={bh} icon="messages" size={13} title={replayTarget(way.target, way.cluster)} sub={bh > 36 ? tn('rps.past.messages', way.done, { n: count(way.done) }) : undefined} />
        {#each way.jobs as p (p.id)}
          {@const r = 5 + 11 * Math.sqrt(p.messages / most) * Math.min(1, rh / 44)}
          {@const x = Math.min(x1 - 8, Math.max(x0 + 8, at.x(p.created)))}
          <a href={href(p.id)} aria-label={said(p)} data-testid="replays-past-dot" data-job={p.id} data-state={p.state}>
            <title>{said(p)}</title>
            <circle class="under" cx={x} cy={y} {r} />
            <circle class="dot {p.lost ? 'lost' : p.state}" fill={p.state !== 'cancelled' && !p.lost ? 'url(#gd-ok)' : undefined} cx={x} cy={y} {r} />
          </a>
          {#if p.lost}<text class="b bad halo" x={x + r + 5} y={y + 4.5}>−{count(p.lost)}</text>{/if}
        {/each}
      {/each}
    {/snippet}
  </DrawBox>
</div>

<style>
  .past {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
  }
  .from {
    stop-color: var(--role-read, var(--accent));
    stop-opacity: 0.16;
  }
  .to {
    stop-color: var(--role-moving, var(--accent));
    stop-opacity: 0.22;
  }
  .tick {
    stroke: var(--border);
  }
  .under {
    fill: var(--surface);
  }
  .dot {
    stroke: var(--ok);
    stroke-width: 1.4;
  }
  .dot.cancelled {
    fill: var(--surface);
    stroke: var(--muted);
    stroke-dasharray: 3 2.5;
  }
  .dot.lost {
    fill: color-mix(in srgb, var(--bad) 10%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2.2;
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 5;
  }
</style>
