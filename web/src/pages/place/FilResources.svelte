<script lang="ts">
  // The Ressources lane of the thread of a machine: six thin lines on the shared axis of time (CPU, memory, network in and out, disk
  // written and read), each cell tinted by its share of the threshold (CPU, memory) or its gap to the usual of the line (the others).
  // The figures of the moment are said on the right, with a link to the health pane. Without agent: a hatched lane and a sentence.
  import { useFil } from '../../components/fil/context';
  import Lane from '../../components/fil/Lane.svelte';
  import LaneTapis from '../../components/fil/LaneTapis.svelte';
  import { LOAD_THRESHOLDS } from '../../lib/brokerHealth.svelte';
  import { bytesFit, pct } from '../../lib/format';
  import { cruiseScale, median, percentScale } from '../../lib/heat';
  import { t } from '../../lib/i18n';
  import type { PlaceData } from '../../lib/placeData.svelte';
  import type { PlaceRef } from '../../lib/placeFil';
  import type { PlaceResourceRow } from '../../lib/placeResources';

  let { ref, data, healthHref }: { ref: PlaceRef; data: PlaceData; healthHref: string } = $props();

  const fil = useFil();
  const uid = `res${Math.random().toString(36).slice(2, 8)}`;
  const lanes = $derived(data.lanes);
  const state = $derived(data.state.resources);
  const failed = $derived(state === 'failed');
  const noAgent = $derived(!failed && lanes?.state === 'no_agent');
  const drawn = $derived(!failed && lanes?.state === 'ok');
  const empty = $derived(!failed && !noAgent && (lanes?.state === 'empty' || (state === 'empty' && !!lanes)));
  const names: Record<PlaceResourceRow['id'], () => string> = {
    cpu: () => t('phys.place.resources.cpu'), ram: () => t('phys.place.resources.ram'), net_in: () => t('phys.place.resources.netIn'),
    net_out: () => t('phys.place.resources.netOut'), disk_written: () => t('phys.place.resources.diskWritten'), disk_read: () => t('phys.place.resources.diskRead'),
  };
  // Each line says its figures in its unit: a share, or a rate of bytes (one scale for the cells of the line).
  const fmtOf = (r: PlaceResourceRow): ((v: number | null) => string) => {
    if (r.unit === 'ratio') return (v) => (v === null ? '—' : pct(v * 100));
    const f = bytesFit(r.cells, '/s');
    return (v) => (v === null ? '—' : f(v));
  };
  const rows = $derived((lanes?.rows ?? []).map((r) => ({
    r, fmt: fmtOf(r),
    // CPU and memory: the scale of the thresholds of the health pane, on the value; the others face the median of their own line.
    cls: r.basis === 'threshold' ? percentScale(LOAD_THRESHOLDS).cls : cruiseScale(median(r.cells), '').cls,
  })));
  const byId = $derived(new Map(rows.map((x) => [x.r.id, x])));
  const tapis = $derived(rows.map((x) => ({ id: x.r.id, label: names[x.r.id](), cells: x.r.cells, now: null, cls: x.cls })));
  const nowOf = (id: PlaceResourceRow['id']) => { const x = byId.get(id); return x ? x.fmt(x.r.now) : '—'; };
  const cpuNow = $derived(byId.get('cpu')?.r.now ?? null);
  const ramNow = $derived(byId.get('ram')?.r.now ?? null);
  const worst = $derived(Math.max(cpuNow ?? 0, ramNow ?? 0));
  const side = $derived({
    text: `${names.cpu()} ${nowOf('cpu')} · ${names.ram()} ${nowOf('ram')}`,
    sub: `${t('phys.place.resources.network', { in: nowOf('net_in'), out: nowOf('net_out') })} · ${t('phys.place.resources.disks', { w: nowOf('disk_written'), r: nowOf('disk_read') })}`,
    tone: (worst >= LOAD_THRESHOLDS.bad ? 'bad' : worst >= LOAD_THRESHOLDS.warn ? 'warn' : 'ok') as 'ok' | 'warn' | 'bad',
  });
  const title = $derived(t('phys.place.resources.title', { name: ref.name }));
</script>

{#if ref.scope === 'machine'}
  {#if drawn}
    <LaneTapis
      rows={tapis}
      {title}
      barsLabel=""
      {side}
      noData={t('phys.place.resources.noData')}
      tintLabel={t('phys.place.resources.legend')}
      fmt={(v) => String(v)}
      fmtCell={(v, row) => `${byId.get(row.id as PlaceResourceRow['id'])?.fmt(v) ?? '—'}`}
      rowHeight={14}
      labelAll
      order={1}
      testid="place-fil-resources"
      rowTestid="place-fil-resources-row"
    />
    <p class="muted note"><a href={healthHref} data-testid="place-fil-resources-health">{t('phys.place.resources.health')} ↗</a></p>
  {:else if noAgent}
    <Lane {title} testid="place-fil-resources" height={28}>
      <svg width={fil.width} height={28} role="img" aria-label={title}>
        <defs><pattern id="{uid}-h" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="3" height="6" class="hatch" /></pattern></defs>
        <rect x="0" y="0" width={fil.width} height="28" fill="url(#{uid}-h)" class="void" />
      </svg>
    </Lane>
    <p class="muted note" data-testid="place-fil-resources-no-agent">{t('phys.place.resources.noAgent')}</p>
  {:else if failed}
    <p class="muted note" data-testid="place-fil-resources-error">{t('phys.place.resources.error')} <button type="button" onclick={() => data.retry('resources')}>{t('phys.place.resources.retry')}</button></p>
  {:else if empty}
    <p class="muted note" data-testid="place-fil-resources-empty">{t('phys.place.resources.empty')}</p>
  {:else}
    <p class="muted note" data-testid="place-fil-resources-loading">{t('phys.place.resources.loading')}</p>
  {/if}
{/if}

<style>
  svg { display: block; overflow: visible; }
  .hatch { fill: color-mix(in srgb, var(--muted) 35%, transparent); }
  .void { stroke: var(--border-strong); stroke-dasharray: 4 3; }
  .note { margin: 0 0 var(--s2); text-indent: var(--fil-left); }
</style>
