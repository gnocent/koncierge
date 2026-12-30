<script lang="ts">
  // What the page of a machine adds to the drawing of its brokers: their disks, linked to them, and « the machine ».
  import { untrack } from 'svelte';
  import { api } from '../../../lib/api';
  import { healthApi, type DiskItem } from '../../../lib/api/health';
  import { bytes, pct } from '../../../lib/format';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { t, type Key } from '../../../lib/i18n';
  import { Poll } from '../../../lib/poll.svelte';
  import { tip } from '../../../lib/tip';
  import { clusters } from '../../../lib/clusters.svelte';
  import { diskTone } from '../../../lib/limits';
  import type { Facts } from '../board/facts';
  import Tank from '../board/Tank.svelte';
  import { brokerDisks, hostFacts, type MachineRoom } from './disks';
  import Panel from './Panel.svelte';
  import { fullDay } from '../../../lib/fullDay';

  let { cluster, at, name, facts, room, healthHref, machineHealth, onhost }: { cluster: string; at: number | undefined; name: string; facts: Facts; room: MachineRoom; healthHref: (id: number) => string; machineHealth: string; onhost: (agent: 'ok' | 'mute' | 'none') => void } = $props();

  let answer = $state.raw<Awaited<ReturnType<typeof api.hostMetrics>> | null | undefined>(undefined);
  const poll = new Poll();
  $effect(() => {
    const [c, m, d] = [cluster, name, at];
    answer = undefined;
    return untrack(() => {
      poll.start(async (s) => void (answer = await api.hostMetrics(c, m, d, s).catch(() => null)), d === undefined);
      return () => poll.stop();
    });
  });
  const brokerOf = $derived(new Map(facts.brokers.map((b) => [b.id, b])));
  // Only the directories that are read, of a broker that is there, are drawn under it: the others keep their mount point in the panel.
  const dirs = $derived(facts.machines.find((m) => m.name === name)?.brokers.filter((b) => !b.lost).flatMap((b) => (b.map.dirs ?? []).filter((d) => !d.offline && d.total > 0).map((d) => ({ dir: d.dir, total: d.total, usable: d.total - d.used }))) ?? []);
  const host = $derived(answer === undefined ? null : hostFacts(answer, dirs));
  $effect(() => void (host && onhost(host.agent)));
  const part = (v: number) => pct(v * 100);

  // The day each broker's disk is full if it keeps filling: live only, and nothing is said without a date.
  let trend = $state.raw<DiskItem[]>([]);
  const trends = new Poll();
  $effect(() => {
    const [c, d] = [cluster, at];
    trend = [];
    if (d !== undefined) return;
    return untrack(() => {
      trends.start(async (s) => void (trend = (await healthApi.disks(c, s)).items), false);
      return () => trends.stop();
    });
  });
  const fullOn = (id: number) => {
    const i = trend.find((x) => x.scope === 'broker' && x.name === String(id));
    const date = fullDay(i?.full_on);
    return date === undefined ? '' : t('pb.machine.fullOn' as Key, { date });
  };
  const all = $derived(room.disks.flatMap((box) => brokerDisks(brokerOf.get(box.id)!.map).flatMap((d) => (d.v === null ? [] : [d.v]))));
  const top = $derived(all.length > 1 ? Math.max(...all) : null);
</script>

{#each room.disks as box (box.id)}
  {@const disks = brokerDisks(brokerOf.get(box.id)!.map)}
  {@const each = box.w / disks.length}
  {@const w = Math.min(64, each - 6)}
  {@const h = box.h - 58}
  {@const mid = box.x + box.w / 2}
  <g data-testid={`board-disks-${box.id}`}>
    <path class="link" d="M{mid} {box.y}v8M{box.x + each / 2} {box.y + 8}H{box.x + box.w - each / 2}{disks.map((_, i) => `M${box.x + each * (i + 0.5)} ${box.y + 8}v8`).join('')}" />
    {#each disks as d, i (i)}
      {@const cx = box.x + each * (i + 0.5)}
      {@const said = d.offline ? t('pb.machine.offline' as Key) : d.v === null ? '–' : part(d.v)}
      {@const held = d.used === null || d.total === null ? '' : t('pb.tile.held' as Key, { v: bytes(d.used), total: bytes(d.total) })}
      {@const aside = each >= 170}
      <!-- What does not fit beside the cylinder takes a second line: a capacity is never cut. -->
      {@const sizes = held && aside && textWidth(held, '13px sans-serif') > each - w - 26 ? [bytes(d.used!), `/ ${bytes(d.total!)}`] : [held]}
      {@const lines = [d.name, said, ...sizes, top !== null && d.v === top ? t('pb.machine.fullest' as Key) : '', fullOn(box.id)]}
      {@const full = lines.filter(Boolean).join(', ')}
      <a href={healthHref(box.id)} use:tip={full} aria-label={full}>
        <rect class="hit" x={cx - each / 2} y={box.y + 14} width={each} height={box.h - 14} />
        {#if aside}
          {@const left = cx - each / 2 + 8}
          <Tank x={left} y={box.y + 24} {w} h={box.h - 32} v={d.v} warn={clusters.diskTarget(cluster)} mark />
          {#each lines.map((text, n) => ({ text, n })).filter((l) => l.text) as l, row (l.n)}
            <text class={l.n === 1 ? `b ${d.offline ? 'bad' : d.v === null ? '' : diskTone(d.v, facts.objective)}` : l.n === 0 ? 'b' : 'm'} x={left + w + 10} y={box.y + 38 + row * 18}>{fitMiddle(l.text, each - w - 26, '600 13px sans-serif')}</text>
          {/each}
        {:else}
          <Tank x={cx - w / 2} y={box.y + 20} {w} {h} v={d.v} warn={clusters.diskTarget(cluster)} mark />
          <text class="b {d.offline ? 'bad' : d.v === null ? '' : diskTone(d.v, facts.objective)}" x={cx} y={box.y + box.h - 22} text-anchor="middle">{fitMiddle(said, each - 2, '600 13px sans-serif')}</text>
          {#if d.name}<text class="m" x={cx} y={box.y + box.h - 6} text-anchor="middle">{fitMiddle(d.name, each - 2, '13px sans-serif')}</text>{/if}
        {/if}
      </a>
    {/each}
  </g>
{/each}
<Panel at={room.panel} {host} now={at ?? Date.now()} healthHref={machineHealth} />

<style>
  .link {
    fill: none;
    stroke: color-mix(in srgb, var(--disk) 60%, var(--surface));
    stroke-width: 3;
    stroke-linecap: round;
  }
  .hit {
    fill: transparent;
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
  .warn {
    fill: var(--warn-ink);
  }
  .bad {
    fill: var(--bad);
  }
</style>
