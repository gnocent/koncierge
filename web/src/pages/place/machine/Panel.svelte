<script lang="ts">
  // « The machine »: its processor, cores and memory as its agent says them, and the mount points that no broker draws.
  import { bytes, pct } from '../../../lib/format';
  import { t, tnk, type Key } from '../../../lib/i18n';
  import Dial from '../board/Dial.svelte';
  import { fitMiddle } from '../../../lib/fitText';
  import { when } from '../../../lib/groupSay';
  import { clusters } from '../../../lib/clusters.svelte';
  import { level, mountDisk } from '../../../lib/limits';
  import { tip } from '../../../lib/tip';
  import type { Box } from '../board/plan';
  import { mountRows, type HostFacts } from './disks';

  let { at, host, now, healthHref }: { at: Box; host: HostFacts | null; /** The present of the view (ms). */ now: number; /** The Health of the machine, which draws every mount point. */ healthHref: string } = $props();

  const mid = $derived(at.x + at.w / 2);
  const part = (v: number | null) => (v === null ? '–' : pct(v * 100));
  const rows = $derived(host ? mountRows(host.mounts.length, at.h) : { shown: 0, rest: 0 });
  const left = $derived(at.x + 12);
  const right = $derived(at.x + at.w - 12);
  // The capacity stands at the end of the bar, on its line.
  const SIZE = 58;
</script>

<g data-testid="board-machine-panel">
  <rect class="ground" x={at.x} y={at.y} width={at.w} height={at.h} rx="8" />
  <text class="b" x={at.x + 12} y={at.y + 22}>{t('pb.machine.panel' as Key)}</text>
  {#if host && host.agent !== 'ok'}
    <text class="m" x={mid} y={at.y + 70} text-anchor="middle">{t(`pb.machine.agent.${host.agent}` as Key)}</text>
    {#if host.agent === 'mute' && host.since !== null}<text class="m" x={mid} y={at.y + 90} text-anchor="middle">{t('pb.tile.since' as Key, { time: when(host.since / 1000, now / 1000) })}</text>{/if}
  {:else if host}
    <Dial cx={mid} cy={at.y + 90} r={42} cpu={host.cpu} mem={host.memory} />
    <text class="b" x={mid} y={at.y + 90} text-anchor="middle">{part(host.cpu)}</text>
    <text class="m" x={mid} y={at.y + 108} text-anchor="middle">{host.cores === null ? t('pb.legend.cpu' as Key) : tnk('pb.machine.cores', host.cores, { n: host.cores })}</text>
    <text class="m" x={mid} y={at.y + 126} text-anchor="middle">{t('pb.machine.memory' as Key, { p: part(host.memory) })}{host.memoryTotal === null ? '' : ` / ${bytes(host.memoryTotal)}`}</text>
    {#each host.mounts.slice(0, rows.shown) as m, i (m.mount)}
      {@const y = at.y + 150 + i * 36}
      {@const tone = level(m.v, mountDisk(m.logs, clusters.diskTarget()))}
      {@const said = `${m.mount}, ${part(m.v)}${m.size === null ? '' : ` / ${bytes(m.size)}`}`}
      {@const rail = at.w - 24 - (m.size === null ? 0 : SIZE)}
      <g data-testid="board-machine-mount" use:tip={said} role="img" aria-label={said}>
        <text class="n" x={left} y={y + 12}>{fitMiddle(m.mount, at.w - 24 - 56, '13px sans-serif')}</text>
        <text class="b {tone}" x={right} y={y + 12} text-anchor="end">{part(m.v)}</text>
        <rect class="rail" x={left} y={y + 21} width={rail} height="6" rx="3" />
        <rect x={left} y={y + 21} width={Math.max(3, rail * Math.min(1, m.v))} height="6" rx="3" fill="url(#pb-tank{tone === 'ok' ? '' : `-${tone}`})" />
        {#if m.size !== null}<text class="m" x={right} y={y + 28.5} text-anchor="end">{bytes(m.size)}</text>{/if}
      </g>
    {/each}
    {#if rows.rest > 0}
      <a href={healthHref} data-testid="board-machine-others">
        <text class="more" x={left} y={at.y + 150 + rows.shown * 36 + 18}>{tnk('pb.machine.others', rows.rest, { n: rows.rest })} ↗</text>
      </a>
    {:else if host.mounts.length === 0}
      {@const none = t((host.read === 0 ? 'pb.machine.noMount' : 'pb.machine.noOther') as Key)}
      {@const words = none.split(' ')}
      {@const cut = Math.ceil(words.length / 2)}
      <text class="m" x={mid} y={at.y + 160} text-anchor="middle" data-testid="board-machine-nomount">{words.slice(0, cut).join(' ')}</text>
      <text class="m" x={mid} y={at.y + 178} text-anchor="middle">{words.slice(cut).join(' ')}</text>
    {/if}
  {/if}
</g>

<style>
  .rail {
    fill: color-mix(in srgb, var(--muted) 18%, var(--surface));
  }
  .more {
    fill: var(--accent);
  }
  .b.warn {
    fill: var(--warn-ink);
  }
  .b.bad {
    fill: var(--bad);
  }
  .ground {
    fill: color-mix(in srgb, var(--muted) 7%, var(--surface));
  }
  text {
    font-size: var(--t2);
    fill: var(--text);
  }
  .b {
    font-weight: 600;
  }
  .m {
    fill: var(--muted);
  }
</style>
