<script lang="ts">
  // The Ressources lane of the thread of a broker: six thin lines on the shared axis of time (CPU, memory, network in and out, requests,
  // queue), each cell tinted by its share of the threshold (CPU, memory) or its gap to the usual of the line (the others), the figure of
  // the moment on the right. Its own reads (the interfaces of the machine, the host and the broker series), only with an agent.
  // Not `LaneTapis`: its bars and its bubble know one unit and one reading for all the rows; here every row has its unit.
  import { onDestroy } from 'svelte';
  import { useFil } from '../../components/fil/context';
  import Lane from '../../components/fil/Lane.svelte';
  import { type BrokerResources, type ResourceRow } from '../../lib/brokerFil';
  import { LOAD_THRESHOLDS } from '../../lib/brokerHealth.svelte';
  import { bytesFit, pct, rate } from '../../lib/format';
  import { cruiseScale, percentScale } from '../../lib/heat';
  import { t } from '../../lib/i18n';

  let { model, failed, onretry }: {
    /** The model of the lane, read by the sheet (null while it is not known). */
    model: BrokerResources | null; failed: boolean; onretry: () => void;
  } = $props();

  const fil = useFil();
  const uid = `res${Math.random().toString(36).slice(2, 8)}`;
  const ROW = 14;
  const names: Record<ResourceRow['id'], () => string> = {
    cpu: () => t('phys.broker.fil.res.cpu'), ram: () => t('phys.broker.fil.res.ram'), net_in: () => t('phys.broker.fil.res.netIn'),
    net_out: () => t('phys.broker.fil.res.netOut'), requests: () => t('phys.broker.fil.res.requests'), queue: () => t('phys.broker.fil.res.queue'),
  };
  const fmtOf = (r: ResourceRow): ((v: number | null) => string) => {
    if (r.unit === 'ratio') return (v) => (v === null ? '—' : pct(v * 100));
    if (r.unit === 'bytes_per_s') { const f = bytesFit(r.cells, '/s'); return (v) => (v === null ? '—' : f(v)); }
    if (r.unit === 'per_s') return (v) => (v === null ? '—' : `${rate(v)}/s`);
    return (v) => (v === null ? '—' : rate(v));
  };
  const rows = $derived((model?.rows ?? []).map((r) => {
    // CPU and memory: the scale of the thresholds of the health pane, on the value itself; the other lines face their usual.
    const cls = (r.basis === 'threshold' ? percentScale(LOAD_THRESHOLDS) : cruiseScale(1, '')).cls;
    return { ...r, label: names[r.id](), fmt: fmtOf(r), cls, src: r.basis === 'threshold' ? r.cells : r.tone };
  }));
  const cw = $derived(fil.win.cols > 0 ? fil.width / fil.win.cols : 0);
  const runs = $derived(rows.map((r) => {
    const out: { from: number; to: number; cls: string | null }[] = [];
    for (let c = 0; c < fil.win.cols; c++) {
      const v = r.src[c] ?? null;
      const cls = v === null ? null : r.cls(v);
      const last = out[out.length - 1];
      if (last && last.cls === cls) last.to = c; else out.push({ from: c, to: c, cls });
    }
    return out;
  }));
  // A line with no column to tint is hatched, and says "—" at the end (a line that is drawn says its last value, 0 included).
  const nowOf = (r: ResourceRow & { fmt: (v: number | null) => string }) => (r.tone.every((v) => v === null) ? '—' : r.fmt(r.now));
  const drawn = $derived(model?.state === 'ok');
  const height = $derived(6 * ROW);

  const off = fil.register({
    id: 'broker-resources', order: 1,
    at: (col) => (drawn ? rows.flatMap((r) => (r.cells[col] == null ? [] : [{ label: r.label, value: r.fmt(r.cells[col]) }])) : []),
  });
  onDestroy(off);
  const placeholder = $derived(['cpu', 'ram', 'net_in', 'net_out', 'requests', 'queue'] as const);
</script>

<Lane title={t('phys.broker.fil.res.title')} testid="broker-fil-resources" {height}>
  {#snippet legend()}<span>{t('phys.broker.fil.res.legend')}</span>{/snippet}
  {#snippet left()}
    {#each drawn ? rows.map((r) => r.label) : placeholder.map((k) => names[k]()) as l, i (i)}<span class="lab" style:top="{i * ROW}px" style:line-height="{ROW}px" data-testid="broker-fil-resources-label">{l}</span>{/each}
  {/snippet}
  <svg width={fil.width} {height} role="img" aria-label={t('phys.broker.fil.res.title')}>
    <defs>
      <pattern id="{uid}-h" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="3" height="6" class="hatch" /></pattern>
      <linearGradient id="{uid}-s" x1="0" y1="0" x2="0" y2="1">
        <stop offset="0" class="lit" stop-opacity="0.28" /><stop offset="0.5" class="lit" stop-opacity="0" /><stop offset="1" class="shade" stop-opacity="0.16" />
      </linearGradient>
    </defs>
    {#if drawn}
      {#each rows as r, i (r.id)}
        <g data-testid="broker-fil-resources-row-{r.id}">
          {#each runs[i] as run (run.from)}
            <rect x={fil.x(run.from) - cw / 2} y={i * ROW} width={(run.to - run.from + 1) * cw + 0.4} height={ROW}
              fill={run.cls === null ? `url(#${uid}-h)` : undefined} style:fill={run.cls === null ? undefined : `var(--hm-${run.cls})`} />
          {/each}
          <rect x="0" y={i * ROW} width={fil.width} height={ROW} fill="url(#{uid}-s)" pointer-events="none" />
        </g>
      {/each}
    {:else}
      <rect x="0" y="0" width={fil.width} {height} fill="url(#{uid}-h)" class="void" />
    {/if}
  </svg>
  {#snippet present()}
    {#if drawn}
      <div class="vals" style:height="{height}px">
        {#each rows as r, i (r.id)}<span class="val" style:top="{i * ROW}px" style:line-height="{ROW}px" data-testid="broker-fil-resources-now-{r.id}">{nowOf(r)}</span>{/each}
      </div>
    {:else if !failed && !model}
      <span class="muted">{t('phys.broker.fil.flux.loading')}</span>
    {/if}
  {/snippet}
</Lane>
{#if model?.state === 'no_agent'}
  <p class="muted note" data-testid="broker-fil-resources-noagent">{t('phys.broker.fil.res.noAgent')}</p>
{:else if failed}
  <p class="muted note" data-testid="broker-fil-resources-error">{t('phys.broker.fil.res.error')} <button type="button" data-testid="broker-fil-resources-retry" onclick={onretry}>{t('phys.broker.fil.flux.retry')}</button></p>
{:else if model?.state === 'empty'}
  <p class="muted note" data-testid="broker-fil-resources-empty">{t('phys.broker.fil.res.empty')}</p>
{/if}

<style>
  svg { display: block; overflow: visible; }
  .lit { stop-color: var(--surface); }
  .shade { stop-color: var(--text); }
  .hatch { fill: color-mix(in srgb, var(--muted) 35%, transparent); }
  .void { stroke: var(--border-strong); stroke-dasharray: 4 3; }
  .lab { position: absolute; right: var(--s2); max-width: calc(var(--fil-left) - 2 * var(--s2)); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .vals { position: relative; }
  .val { position: absolute; left: 0; white-space: nowrap; color: var(--text); font-variant-numeric: tabular-nums; }
  .note { margin: 0 0 var(--s2); text-indent: var(--fil-left); }
</style>
