<script lang="ts">
  // The disks of a host, one gauge each; past six, one column per broker and one line per disk.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import Gauge from '../../../components/group/draw/Gauge.svelte';
  import { bytes, pct, shortDate } from '../../../lib/format';
  import { hour } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import { cut } from '../../../lib/lineLabels';
  import { hostDisk } from '../../../lib/limits';
  import { columnsPerRow, NARROW, perRow, shelfColumns, shelfHeight } from './shelf';
  import type { Disk } from './facts';
  import { fullDay } from '../../../lib/fullDay';

  let { disks, w, chosen, muteSince, rule, onpick }: { disks: Disk[]; w: number; chosen: string | null; muteSince: number | null; rule?: number; onpick: (item: string) => void } = $props();

  const PAD = 14;
  const GAP = 12;
  const many = $derived(disks.length > 6);
  const columns = $derived(many ? shelfColumns(disks) : []);
  const height = $derived(many ? shelfHeight(disks, w) : 88);
  // The system disk, one line, takes less than the column of a broker.
  const slim = $derived(w >= NARROW && columns.some((c) => c.broker === null) && columns.length > 1 ? (w < 900 ? 138 : 168) : 0);
  const row = $derived(many ? columnsPerRow(columns.length, w) : perRow(disks.length, w));
  const columnWidth = (broker: number | null) => (slim ? (broker === null ? slim : (w - 2 * PAD - slim - 10 * (columns.length - 1)) / (columns.length - 1)) : (w - 2 * PAD - 10 * (row - 1)) / row);
  const columnAt = (k: number) => ({
    x: PAD + (slim ? columns.slice(0, k).reduce((a, c) => a + columnWidth(c.broker) + 10, 0) : (k % row) * (columnWidth(null) + 10)),
    y: PAD + Math.floor(k / row) * (32 + Math.max(...columns.map((c) => c.disks.length)) * 23 + 10),
  });
  const share = (v: number) => pct(v * 100);
  const name = (d: Disk) => d.name ?? t('mhealth.disk.system');
  const taken = (d: Disk) => (d.takenDay !== null && d.takenDay > 0.004 ? d.takenDay : null);
  const next = (d: Disk) => (d.used === null || taken(d) === null ? undefined : Math.min(1, d.used + taken(d)!));
  const was = (d: Disk) => (d.used === null || taken(d) === null ? undefined : d.used - taken(d)!);
  const tone = (d: Disk) => (d.level === 'ok' || d.level === null ? '' : d.level);
  /** What the card of the disk says to who cannot see it. */
  const said = (d: Disk) => [name(d), d.used === null ? t('mhealth.disk.unknown') : share(d.used), d.free === null ? '' : t('mhealth.disk.free', { size: bytes(d.free) })].filter(Boolean).join(' · ');
</script>

{#if !many}
  {@const cw = (w - 2 * PAD - GAP * (row - 1)) / row}
  {#each disks as d, i (d.item)}
    {@const x = PAD + (i % row) * (cw + GAP)}
    {@const y = PAD + Math.floor(i / row) * 100}
    <DrawPick label={said(d)} pressed={chosen === d.item} onpick={() => onpick(d.item)} data-testid="machine-health-disk">
      <rect class="box {tone(d)}" class:on={chosen === d.item} {x} {y} width={cw} height={height} rx="9" />
      <DrawPicto name="disk" x={x + 11} y={y + 9} size={18} />
      <text class="b" x={x + 36} y={y + 23} font-size={cw < 180 ? 13 : 15}>{cut(name(d), cw < 180 ? Math.max(8, Math.floor((cw - 90) / 7)) : Math.max(6, Math.floor((cw - 100) / 8)))}</text>
      {#if d.used === null}
        <text class="m" x={x + cw - 12} y={y + 23} text-anchor="end">{t(cw > 200 ? 'mhealth.disk.notCollected' : 'mhealth.disk.unknown')}</text>
      {:else}
        <text class="b {tone(d)}" x={x + cw - 12} y={y + 23} font-size="18" text-anchor="end">{share(d.used)}</text>
      {/if}
      <Gauge x={x + 12} y={y + 38} w={Math.max(0, cw - 24)} v={d.used ?? 0} was={was(d)} next={next(d)} warn={hostDisk.warn} bad={hostDisk.bad} {rule} blind={d.used === null} />
      <text class="m" x={x + 12} y={y + 76}>{d.used !== null ? (d.free === null || (d.fullAt !== null && cw < 215) ? '' : t('mhealth.disk.free', { size: bytes(d.free) })) : d.last === null ? '' : muteSince === null ? share(d.last) : t('mhealth.disk.lastRead', { p: share(d.last), time: hour(muteSince / 1000) })}</text>
      {#if d.fullAt !== null}
        <text class="b {tone(d) || 'warn'}" x={x + cw - 12} y={y + 76} text-anchor="end">{t(cw > 235 ? 'mhealth.disk.pleinFrom' : 'mhealth.disk.plein', { day: fullDay(d.fullAt)! })}</text>
      {/if}
    </DrawPick>
  {/each}
{:else}
  {@const own = 32 + Math.max(...columns.map((c) => c.disks.length)) * 23}
  {#each columns as col, k (col.broker ?? 'other')}
    {@const cw = columnWidth(col.broker)}
    {@const x = columnAt(k).x}
    {@const top = columnAt(k).y}
    {@const worst = col.disks.find((d) => tone(d))}
    <rect class="box {worst ? tone(worst) : ''}" {x} y={top} width={cw} height={own} rx="9" />
    <DrawPicto name={col.broker === null ? 'disk' : 'broker'} x={x + 10} y={top + 7} size={16} />
    <text class="b" x={x + 32} y={top + 20}>{col.broker === null ? t('mhealth.disk.system') : `broker ${col.broker}`}</text>
    <text class={worst?.fullAt ? `b ${tone(worst)}` : 'm'} x={x + cw - 11} y={top + 20} text-anchor="end" font-size="12">{worst?.fullAt ? t('mhealth.disk.plein', { day: fullDay(worst.fullAt)! }) : col.disks.every((d) => d.free !== null) ? t('mhealth.disk.free', { size: bytes(col.disks.reduce((a, d) => a + d.free!, 0)) }) : ''}</text>
    {#each col.disks as d, i (d.item)}
      {@const y = top + 42 + i * 23}
      <DrawPick label={said(d)} pressed={chosen === d.item} onpick={() => onpick(d.item)} data-testid="machine-health-disk">
        <rect class="line" class:on={chosen === d.item} x={x + 4} y={y - 11} width={cw - 8} height="22" rx="6" />
        <text class={tone(d) ? `b ${tone(d)}` : 'm'} x={x + 12} y={y + 4.5} font-size="12">{cut(d.path.split('/').at(-1) || '/', 5)}</text>
        <Gauge x={x + 52} y={y - 5} w={Math.max(0, cw - 102)} h={10} v={d.used ?? 0} was={was(d)} next={next(d)} warn={hostDisk.warn} bad={hostDisk.bad} {rule} blind={d.used === null} />
        <text class="b {tone(d)}" x={x + cw - 11} y={y + 4.5} text-anchor="end">{d.used === null ? '–' : share(d.used)}</text>
      </DrawPick>
    {/each}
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
  .line {
    fill: transparent;
  }
</style>
