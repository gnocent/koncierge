<script module lang="ts">
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { Disk } from './facts';

  export const disksHeight = (disks: Disk[], cols = 1): number => 24 + (disks.length < 2 ? 88 : 46 + Math.ceil(disks.length / cols) * 21);
</script>

<script lang="ts">
  // The disks of a broker in one card: a large gauge when it has one, a line per log directory otherwise.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import Gauge from '../../../components/group/draw/Gauge.svelte';
  import { bytes, pct, shortDate } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { cut } from '../../../lib/lineLabels';
  import type { Thresholds } from '../../../lib/limits';
  import { fullDay } from '../../../lib/fullDay';

  let { disks, cw, limits, chosen, lost, onpick, cols = 1 }: { disks: Disk[]; cols?: number; /** The width of the box. */ cw: number; limits: Thresholds; chosen: string | null; lost: boolean; onpick: (dir: string) => void } = $props();

  const PAD = 12;
  const height = $derived(disksHeight(disks, cols) - 24);
  const colW = $derived(cw / cols);
  const per = $derived(Math.ceil(disks.length / cols));
  const share = (v: number) => pct(v * 100);
  const tone = (d: Disk) => (d.level === 'ok' || d.level === null ? '' : d.level);
  const worst = $derived(disks.map(tone).includes('bad') ? 'bad' : disks.map(tone).includes('warn') ? 'warn' : '');
  const taken = (d: Disk) => (d.takenDay !== null && d.takenDay > 0.004 && d.used !== null ? d.takenDay : null);
  const next = (d: Disk) => (taken(d) === null ? undefined : Math.min(1, d.used! + taken(d)!));
  const was = (d: Disk) => (taken(d) === null ? undefined : d.used! - taken(d)!);
  const soonest = $derived(disks.filter((d) => d.fullAt !== null).sort((a, b) => a.fullAt! - b.fullAt!)[0]);
  const free = $derived(disks.every((d) => d.free !== null) ? disks.reduce((a, d) => a + d.free!, 0) : null);
  const said = (d: Disk) => [d.name ?? t('mhealth.band.disk.one'), d.used === null || lost ? t('mhealth.disk.unknown') : share(d.used), d.free === null ? '' : t('mhealth.disk.free', { size: bytes(d.free) }), d.offline ? t('disks.offline') : ''].filter(Boolean).join(' · ');
</script>

{#snippet head(title: string)}
  <DrawPicto name="disk" x={PAD + 11} y={21} size={18} />
  <text class="b" x={PAD + 36} y="35" font-size="15">{title}</text>
{/snippet}

<rect class="box {worst}" class:on={chosen !== null && disks.length < 2} x={PAD} y={PAD} width={cw} {height} rx="9" />
{#if disks.length < 2}
  {@const d = disks[0]}
  <DrawPick label={said(d)} pressed={chosen !== null} onpick={() => onpick(d.dir)} data-testid="broker-health-disk">
    <rect class="hit" x={PAD} y={PAD} width={cw} {height} rx="9" />
    {@render head(t('mhealth.band.disk.one'))}
    <text class="b {tone(d)}" x={PAD + cw - 12} y="35" font-size="18" text-anchor="end">{d.used === null || lost ? t('mhealth.disk.unknown') : share(d.used)}</text>
    <Gauge x={PAD + 12} y={50} w={Math.max(0, cw - 24)} v={d.used ?? 0} was={was(d)} next={next(d)} warn={limits.warn} bad={limits.bad} blind={d.used === null || lost} />
    <text class="m" x={PAD + 12} y="88">{d.free === null || lost ? '' : t('mhealth.disk.free', { size: bytes(d.free) })}</text>
    {#if d.fullAt !== null && !lost}
      <text class="b {tone(d) || 'warn'}" x={PAD + cw - 12} y="88" text-anchor="end">{t('mhealth.disk.pleinFrom', { day: fullDay(d.fullAt)! })}</text>
    {:else if d.takenDay !== null && d.takenDay <= 0.004 && !lost}
      <text class="m" x={PAD + cw - 12} y="88" text-anchor="end">{t('hbroker.disk.still')}</text>
    {/if}
  </DrawPick>
{:else}
  {@render head(tn('mhealth.band.disks', disks.length))}
  <text class={soonest ? `b ${tone(soonest) || 'warn'}` : 'm'} x={PAD + cw - 12} y="35" text-anchor="end">{soonest ? t('mhealth.disk.plein', { day: fullDay(soonest.fullAt)! }) : free === null ? '' : t('mhealth.disk.free', { size: bytes(free) })}</text>
  {#each disks as d, i (d.dir)}
    {@const y = 56 + (i % per) * 21}
    {@const x = PAD + Math.floor(i / per) * colW}
    <DrawPick label={said(d)} pressed={chosen === d.dir} onpick={() => onpick(d.dir)} data-testid="broker-health-disk">
      <rect class="line" class:on={chosen === d.dir} x={x + 4} y={y - 10} width={colW - 8} height="20" rx="6" />
      <text class={tone(d) ? `b ${tone(d)}` : 'm'} x={x + 12} y={y + 4.5} font-size="12">{cut(d.name ?? '', 12)}</text>
      <Gauge x={x + 110} y={y - 5} w={Math.max(0, colW - 162)} h={10} v={d.used ?? 0} was={was(d)} next={next(d)} warn={limits.warn} bad={limits.bad} blind={d.used === null || lost} />
      <text class="b {tone(d)}" x={x + colW - 12} y={y + 4.5} text-anchor="end">{d.used === null || lost ? '–' : share(d.used)}</text>
    </DrawPick>
  {/each}
{/if}

<style>
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.warn {
    fill: color-mix(in srgb, var(--warn) 8%, var(--surface));
    stroke: var(--warn);
    stroke-width: 1.5;
  }
  .box.bad {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 1.5;
  }
  .box.on,
  .line.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .hit,
  .line {
    fill: transparent;
  }
</style>
