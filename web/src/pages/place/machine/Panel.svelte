<script lang="ts">
  // « The machine »: its processor, cores and memory as its agent says them, and its system disk.
  import { bytes, pct } from '../../../lib/format';
  import { t, tnk, type Key } from '../../../lib/i18n';
  import Dial from '../board/Dial.svelte';
  import Tank from '../board/Tank.svelte';
  import type { Box } from '../board/plan';
  import type { HostFacts } from './disks';

  let { at, host }: { at: Box; host: HostFacts | null } = $props();

  const mid = $derived(at.x + at.w / 2);
  const part = (v: number | null) => (v === null ? '–' : pct(v * 100));
  const tank = $derived(Math.min(110, at.h - 200));
</script>

<g data-testid="board-machine-panel">
  <rect class="ground" x={at.x} y={at.y} width={at.w} height={at.h} rx="8" />
  <text class="b" x={at.x + 12} y={at.y + 22}>{t('pb.machine.panel' as Key)}</text>
  {#if host && host.agent !== 'ok'}
    <text class="m" x={mid} y={at.y + 70} text-anchor="middle">{t(`pb.machine.agent.${host.agent}` as Key)}</text>
  {:else if host}
    <Dial cx={mid} cy={at.y + 90} r={42} cpu={host.cpu} mem={host.memory} />
    <text class="b" x={mid} y={at.y + 90} text-anchor="middle">{part(host.cpu)}</text>
    <text class="m" x={mid} y={at.y + 108} text-anchor="middle">{host.cores === null ? t('pb.legend.cpu' as Key) : tnk('pb.machine.cores', host.cores, { n: host.cores })}</text>
    <text class="m" x={mid} y={at.y + 126} text-anchor="middle">{t('pb.machine.memory' as Key, { p: part(host.memory) })}{host.memoryTotal === null ? '' : ` / ${bytes(host.memoryTotal)}`}</text>
    {#if host.system}
      {#if tank >= 30}<Tank x={mid - 24} y={at.y + at.h - 46 - tank} w={48} h={tank} v={host.system.v} mark />{/if}
      <text class="b" x={mid} y={at.y + at.h - 26} text-anchor="middle">{part(host.system.v)}{host.system.size === null ? '' : ` / ${bytes(host.system.size)}`}</text>
      <text class="m" x={mid} y={at.y + at.h - 9} text-anchor="middle">{t('pb.machine.system' as Key, { mount: host.system.mount })}</text>
    {/if}
  {/if}
</g>

<style>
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
