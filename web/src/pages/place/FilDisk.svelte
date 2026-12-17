<script lang="ts">
  // The Réservoir lane of the thread of a rack or of a machine. Rack, or machine without agent: the disk of its live brokers summed, face
  // to their capacity, with the alert threshold and, at "Now" only, the projection of the fullest broker (named, with its link). Machine
  // with an agent: its fullest file system (a share of its capacity), the others in lines of text. A figure that is not known says "—".
  import LaneReservoir from '../../components/fil/LaneReservoir.svelte';
  import { daysLeftText } from '../../lib/brokerFil';
  import { bytes, bytesFit, num, pct } from '../../lib/format';
  import { middle } from '../../lib/moves';
  import { t } from '../../lib/i18n';
  import type { PlaceData } from '../../lib/placeData.svelte';
  import type { PlaceRef } from '../../lib/placeFil';

  let { ref, data, hrefOfBroker }: { ref: PlaceRef; data: PlaceData; hrefOfBroker: (id: number) => string } = $props();

  const disk = $derived(data.disk);
  const fs = $derived(ref.scope === 'machine' ? data.fs : null);
  const state = $derived(data.state.disk);
  const failed = $derived(state === 'failed' && !fs);
  // The share of the capacity at which a disk is alerted: the one the sum of the brokers was judged by.
  const thresholdRatio = $derived(disk?.total && disk.thresholdBytes ? disk.thresholdBytes / disk.total : null);
  const lastOf = (cells: (number | null)[]): number | null => { for (let i = cells.length - 1; i >= 0; i--) if (cells[i] !== null && cells[i] !== undefined) return cells[i]; return null; };

  // The projection of the fullest file system (a share per day) or of the fullest broker (the growth of that broker, in bytes per day).
  const fsProj = $derived.by(() => {
    if (!fs || fs.daysLeft === null || fs.usedRatio === null) return null;
    const n = daysLeftText(fs.daysLeft);
    return { perDayBytes: (1 - fs.usedRatio) / Math.max(fs.daysLeft, 0.01), daysLeft: fs.daysLeft, label: t('phys.place.disk.fullIn', { n }), n };
  });
  const brokerProj = $derived.by(() => {
    const f = disk?.fullest;
    if (!f || f.daysLeft === null) return null;
    const used = lastOf(f.cells);
    if (used === null || !f.ratioNow) return null;
    const room = used / f.ratioNow - used;
    const n = daysLeftText(f.daysLeft);
    return { perDayBytes: room / Math.max(f.daysLeft, 0.01), daysLeft: f.daysLeft, label: t('phys.place.disk.fullIn', { n }), n, note: t('phys.place.disk.ofBroker', { id: f.id }) };
  });
  const proj = $derived(fs ? fsProj : brokerProj);
  const thresholdPct = $derived(thresholdRatio === null ? '' : pct(thresholdRatio * 100));
  const others = $derived.by(() => {
    const all = data.fsOthers;
    const out = all.slice(0, 4).map((o) => ({ text: `${middle(o.mount, 18)} ${o.usedRatio === null ? '—' : pct(o.usedRatio * 100)}`, title: `${o.mount} ${o.usedRatio === null ? '—' : pct(o.usedRatio * 100)}` }));
    if (all.length > 4) out.push({ text: t('phys.place.disk.more', { n: num(all.length - 4) }), title: all.slice(4).map((o) => `${o.mount} ${o.usedRatio === null ? '—' : pct(o.usedRatio * 100)}`).join('\n') });
    return out;
  });
  const empty = $derived(!fs && (state === 'empty' || disk?.state === 'empty'));
  const sentence = $derived.by(() => {
    if (fs) return fsProj ? (thresholdPct ? t('phys.place.disk.fsAt', { n: fsProj.n, pct: thresholdPct }) : t('phys.place.disk.fullIn', { n: fsProj.n })) : t('phys.place.disk.noProjection');
    if (!disk || disk.state === 'empty') return '';
    if (disk.state === 'unknown_capacity') return t('phys.place.disk.unknown');
    return brokerProj ? t('phys.place.disk.fullInOf', { n: brokerProj.n, id: disk.fullest?.id ?? '' }) : t('phys.place.disk.noProjection');
  });
  const fullest = $derived(disk?.fullest ?? null);
</script>

{#if failed}
  <p class="muted note" data-testid="place-fil-disk-error">{t('phys.place.disk.error')} <button type="button" onclick={() => data.retry('disk')}>{t('phys.place.disk.retry')}</button></p>
{:else if empty}
  <p class="muted note" data-testid="place-fil-disk-empty">{t('phys.place.disk.empty')}</p>
{:else if fs || (disk && state !== 'loading')}
  {#if fs}
    <LaneReservoir
      cells={fs.cells}
      limitBytes={1}
      title={t('phys.place.disk.titleFs', { mount: fs.mount })}
      noData={t('phys.place.disk.noData')}
      limitLabel={t('phys.place.disk.fsLimit')}
      fillLabel={fs.usedRatio === null ? '—' : t('phys.place.disk.fillFs', { n: pct(fs.usedRatio * 100) })}
      sizeLabel={t('phys.place.disk.sizeFs')}
      fmt={(v) => pct(v * 100)}
      threshold={thresholdRatio === null ? undefined : { bytes: thresholdRatio, label: t('phys.place.disk.threshold', { pct: thresholdPct }), tone: (fs.usedRatio ?? 0) >= thresholdRatio ? 'bad' : 'warn' }}
      projection={fsProj}
      lines={others}
      order={3}
      testid="place-fil-disk"
    />
  {:else if disk}
    <LaneReservoir
      cells={disk.cells}
      limitBytes={disk.total}
      title={t(ref.scope === 'rack' ? 'phys.place.disk.titleRack' : 'phys.place.disk.titleMachine')}
      noData={t('phys.place.disk.noData')}
      limitLabel={disk.total ? t('phys.place.disk.limit', { limit: bytes(disk.total) }) : ''}
      fillLabel={disk.ratioNow !== null && disk.total ? t('phys.place.disk.fill', { n: pct(disk.ratioNow * 100), limit: bytes(disk.total) }) : ''}
      sizeLabel={t('phys.place.disk.size')}
      fmt={bytes}
      fit={bytesFit}
      threshold={disk.thresholdBytes ? { bytes: disk.thresholdBytes, label: t('phys.place.disk.threshold', { pct: thresholdPct }), tone: disk.over ? 'bad' : 'warn' } : undefined}
      projection={brokerProj}
      order={3}
      testid="place-fil-disk"
    />
  {/if}
  {#if sentence}
    <p class="muted note" data-testid="place-fil-disk-state">
      {sentence}
      {#if !fs && fullest}<a href={hrefOfBroker(fullest.id)} data-testid="place-fil-disk-fullest">{t('phys.place.disk.fullestLink', { id: fullest.id, pct: pct(fullest.ratioNow * 100) })} ↗</a>{/if}
    </p>
  {/if}
{:else}
  <p class="muted note" data-testid="place-fil-disk-loading">{t('phys.place.disk.loading')}</p>
{/if}

<style>
  .note { margin: 0 0 var(--s2); text-indent: var(--fil-left); }
</style>
