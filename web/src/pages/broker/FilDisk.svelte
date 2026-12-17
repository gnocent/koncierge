<script lang="ts">
  // The Réservoir lane of the thread of a broker: the disk it uses on the shared axis of time, face to its capacity, with the alert
  // threshold of the disks and, at "Now" only, the projection of the saturation (when the disk is full). Its own reads, independent of the Flux.
  import LaneReservoir from '../../components/fil/LaneReservoir.svelte';
  import { api, type Grid, type LogDir, type SaturationItem } from '../../lib/api';
  import { brokerDisk, daysLeftText, diskOver, type BrokerDisk } from '../../lib/brokerFil';
  import { bytes, bytesFit, num, pct, shortDate } from '../../lib/format';
  import { middle } from '../../lib/moves';
  import type { Win } from '../../lib/fil';
  import { t } from '../../lib/i18n';

  let { cluster, id, total, dirs = null, threshold, frame, at, onmodel }: {
    cluster: string; id: number;
    /** disk_total of the broker, bytes; -1 or absent when unknown. */
    total?: number | null;
    /** The log directories of the broker; with two or more the lane says the fill of each. */
    dirs?: LogDir[] | null;
    /** The alert threshold of the disks, as a share of the capacity (0 to 1). */
    threshold: number; frame: Win; at: number | undefined;
    /** Told the model of the lane each time it changes (null while it is not known). */
    onmodel?: (m: BrokerDisk | null) => void;
  } = $props();

  let disk = $state.raw<Grid | null>(null);
  let item = $state.raw<SaturationItem | null>(null);
  let loaded = $state(false);
  let failed = $state(false);
  let attempt = $state(0);
  $effect(() => {
    const [c, d, w, b] = [cluster, at, frame, id];
    void attempt;
    failed = false;
    loaded = false;
    const [from, to] = [w.from * 1000, (w.from + w.cols * w.step) * 1000];
    const ctl = new AbortController();
    // The projection is for the live view only; "no projection" (a threshold of 0 days) and a failed read leave the line without it.
    const sat = d === undefined
      ? api.saturation(c, ctl.signal).then((s) => s.items.find((i) => i.scope === 'broker' && i.name === String(b)) ?? null).catch(() => null)
      : Promise.resolve(null);
    Promise.all([api.grid(c, 'broker_disk', { keys: [String(b)] }, from, to, w.cols, d, ctl.signal), sat])
      .then(([g, s]) => { if (!ctl.signal.aborted) { disk = g; item = s; loaded = true; } })
      .catch(() => { if (!ctl.signal.aborted) { disk = null; item = null; failed = true; } });
    return () => ctl.abort();
  });

  const model = $derived(loaded ? brokerDisk({ disk, id, total, dirs, threshold, item, live: at === undefined, now: at ?? Date.now() }) : null);
  $effect(() => { onmodel?.(model); });
  const empty = $derived(!!model && !model.cells.some((v) => v !== null));
  const leaf = (p: string) => p.replace(/\/+$/, '').split('/').pop() || p;
  // One line per log directory (the fullest first), four at most and "n others"; the whole path in the bubble.
  const dirLines = $derived.by(() => {
    const all = model?.dirs ?? [];
    const out = all.slice(0, 4).map((d) => ({ text: `${middle(leaf(d.dir), 18)} ${pct(d.ratio * 100)}`, title: `${d.dir} ${pct(d.ratio * 100)}` }));
    if (all.length > 4) out.push({ text: t('phys.broker.fil.disk.dirsMore', { n: num(all.length - 4) }), title: all.slice(4).map((d) => `${d.dir} ${pct(d.ratio * 100)}`).join('\n') });
    return out;
  });
  const thresholdPct = $derived(pct(threshold * 100));
  const proj = $derived.by(() => {
    const p = model?.projection;
    if (!p || p.daysLeft === null) return null;
    const n = daysLeftText(p.daysLeft);
    const note = model?.fullest ? t('phys.broker.fil.disk.fullestDir', { dir: leaf(model.fullest.dir) }) : undefined;
    return { perDayBytes: p.perDayBytes, daysLeft: p.daysLeft, label: t('phys.broker.fil.disk.ok', { n }), n, note };
  });
  const sentence = $derived.by(() => {
    if (!model || (empty && model.projectionState !== 'past')) return '';
    switch (model.projectionState) {
      case 'ok': return proj ? (model.projection?.thresholdAt ? t('phys.broker.fil.disk.okAt', { n: proj.n, pct: thresholdPct, date: shortDate(model.projection.thresholdAt) }) : t('phys.broker.fil.disk.ok', { n: proj.n })) : t('phys.broker.fil.disk.none');
      case 'past': return t('phys.broker.fil.disk.past');
      case 'short': return t('phys.broker.fil.disk.short');
      case 'unknown_capacity': return t('phys.broker.fil.disk.unknown');
      default: return t('phys.broker.fil.disk.none');
    }
  });
</script>

{#if failed || model}
  <LaneReservoir
    cells={model?.cells ?? []}
    limitBytes={model?.total ?? null}
    title={t('phys.broker.fil.disk.title')}
    noData={t('phys.broker.fil.disk.empty')}
    error={failed ? t('phys.broker.fil.disk.error') : undefined}
    onretry={() => attempt++}
    retryLabel={t('phys.broker.fil.flux.retry')}
    limitLabel={model?.total ? t('phys.broker.fil.disk.limit', { limit: bytes(model.total) }) : ''}
    fillLabel={model?.ratioNow != null && model.total ? t('phys.broker.fil.disk.fill', { n: pct(model.ratioNow * 100), limit: bytes(model.total) }) : ''}
    sizeLabel={t('phys.broker.fil.disk.size')}
    fmt={bytes}
    fit={bytesFit}
    threshold={model?.thresholdBytes ? { bytes: model.thresholdBytes, label: t('phys.broker.fil.disk.threshold', { pct: thresholdPct }), tone: diskOver(model) ? 'bad' : 'warn' } : undefined}
    projection={proj}
    lines={dirLines}
    order={3}
    testid="broker-fil-disk"
  />
  {#if sentence}<p class="muted note" data-testid="broker-fil-disk-state" data-state={model?.projectionState}>{sentence}</p>{/if}
{:else}
  <p class="muted note" data-testid="broker-fil-disk-loading">{t('phys.broker.fil.flux.loading')}</p>
{/if}

<style>
  .note { margin: 0 0 var(--s2); text-indent: var(--fil-left); }
</style>
