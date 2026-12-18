<script lang="ts">
  // One cluster of the Compact view: a row. The environment, the name and the identifier, the four counts, the produced and read
  // micro-curves of the last 24 hours with their current value, aligned from row to row, and the way in. The detail is in the column on the right; a click on the row opens it.
  import Icon from '../Icon.svelte';
  import Spark from '../Spark.svelte';
  import type { FleetBlock as Body, FleetItem } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { fleetView } from '../../lib/fleetView.svelte';
  import { clusterLevel, isUnseen } from '../../lib/fleet';
  import { rate } from '../../lib/format';
  import { href, enc, router } from '../../lib/router.svelte';
  import { t, tn, type Key, type PluralKey } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { c, body }: { c: FleetItem; body?: Body } = $props();

  const open = $derived(fleetView.opened === c.id);
  const toggle = () => router.set({ cluster: open ? null : c.id });
  const env = $derived(c.environment || 'none');
  const levels = $derived(
    [
      { level: 'severe', n: c.counts.severe },
      { level: 'warn', n: c.counts.warn },
      { level: 'info', n: c.counts.info },
      { level: 'upcoming', n: c.counts.upcoming },
    ] as const,
  );
  // The 48 points of 30 min end now, as on the Control tile; one scale for both curves of the row.
  const from = Math.round(Date.now() / 1000) - 48 * 1800;
  const top = $derived(Math.max(0, ...(body?.rates?.produced ?? []).map((v) => v ?? 0), ...(body?.rates?.read ?? []).map((v) => v ?? 0)));
  const curves = $derived([
    { k: 'produced', label: 'fleet.fig.produced', v: c.summary.produce, series: body?.rates?.produced, color: 'var(--accent)' },
    { k: 'read', label: 'fleet.fig.read', v: c.summary.read, series: body?.rates?.read, color: 'var(--accent-2)' },
  ]);
  const lost = $derived(c.state === 'unreachable' || c.state === 'never');
</script>

<!-- A click on the row, outside its link and its buttons, opens its detail as the head does. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<article class="row" class:open class:unseen={isUnseen(c)} data-testid={`fleet-block-${c.id}`} data-state={c.state} data-level={clusterLevel(c).niveau} data-env={env} onclick={(e) => !(e.target as HTMLElement).closest('a, button') && toggle()}>
  <span class="who">
    <button type="button" class="cluster" aria-expanded={open} onclick={toggle} data-testid={`fleet-detail-toggle-${c.id}`}>
      <Icon name="cluster" size={16} />
      <span class="name" use:tip={c.name}>{c.name}</span>
    </button>
    <span class="sub"><span class="env" data-testid={`fleet-env-${c.id}`}>{t(`home.environment.${env}` as Key)}</span> <span class="id mono muted" use:tip={c.id}>{c.id}</span></span>
  </span>
  <span class="badges">
  {#if c.sim}<span class="badge">{t('home.sim')}</span>{/if}
  {#if c.state === 'failed'}<span class="badge" data-testid={`cluster-failed-${c.id}`}>{t('home.failed')}</span>{/if}
  {#if !clusters.byId(c.id)?.actions}<span class="badge" data-testid={`cluster-readonly-${c.id}`}>{t('cluster.readonly')}</span>{/if}
  </span>
  {#if c.state === 'ok'}
    <span class="counts" data-testid={`fleet-pills-${c.id}`}>
      {#each levels as l (l.level)}
        <span class="count" data-level={l.level} data-n={l.n} data-testid={`fleet-pill-${c.id}-${l.level}`} title={tn(`fleet.pill.${l.level}` as PluralKey, l.n)}>{l.n}</span>
      {/each}
    </span>
  {:else}
    <span class="state" data-testid={`fleet-state-${c.id}`}>{t(`fleet.state.${c.state}` as Key)}</span>
  {/if}
  <span class="curves">
    {#each curves as r (r.k)}
      <span class="met" title={`${t(r.label as Key)} (msg/s)`} data-testid={`fleet-row-rate-${c.id}-${r.k}`} style:--series-1={r.color}>
        {#if r.series}<Spark cells={r.series} {from} step={1800} max={top} w={44} h={18} fmt={rate} testid={`fleet-row-spark-${c.id}-${r.k}`} />{:else}<span class="ph"></span>{/if}
        <b>{r.v !== undefined ? rate(r.v) : '—'}</b>
      </span>
    {/each}
  </span>
  {#if lost}
    <a href={href(`/c/${enc(c.id)}`)} data-testid={`fleet-open-${c.id}`}>{t('fleet.openAnyway')}</a>
  {:else}
    <a class="btn enter" href={href(`/c/${enc(c.id)}`)} data-testid={`fleet-enter-${c.id}`}>{t('fleet.enter')}</a>
  {/if}
</article>

<style>
  .row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto auto auto;
    align-items: center;
    gap: var(--s2);
    min-height: 36px;
    padding: 0 var(--s2);
    font-size: var(--t1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--bg);
    cursor: pointer;
  }
  .row.open {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .unseen {
    border-style: dashed;
  }
  .who {
    display: flex;
    flex-direction: column;
    min-width: 0;
    line-height: 1.1;
  }
  .who .cluster {
    padding: 0;
    line-height: inherit;
  }
  .sub {
    padding-left: var(--s5);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .env {
    font-size: var(--t1);
    color: var(--muted);
  }
  [data-env='production'] .env {
    color: var(--text);
    font-weight: 600;
  }
  .cluster {
    display: flex;
    align-items: baseline;
    gap: var(--s2);
    min-width: 0;
    text-align: left;
    border: 0;
    background: none;
    color: var(--text);
    cursor: pointer;
  }
  .name {
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .id {
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .badge {
    font-size: var(--t1);
    padding: 0 var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    white-space: nowrap;
  }
  .badges {
    display: flex;
    gap: var(--s1);
    overflow: hidden;
  }
  .counts {
    display: inline-flex;
    gap: var(--s1);
  }
  .count {
    min-width: 2ch;
    padding: 0 var(--s1);
    border-radius: var(--r1);
    text-align: center;
    font-size: var(--t2);
    font-weight: 600;
    color: var(--muted);
  }
  .count[data-n]:not([data-n='0'])[data-level='severe'] {
    background: color-mix(in srgb, var(--bad) 22%, transparent);
    color: var(--bad-ink);
  }
  .count[data-n]:not([data-n='0'])[data-level='warn'] {
    background: color-mix(in srgb, var(--warn) 24%, transparent);
    color: var(--warn-ink);
  }
  .count[data-n]:not([data-n='0'])[data-level='info'],
  .count[data-n]:not([data-n='0'])[data-level='upcoming'] {
    background: var(--accent-soft);
    color: var(--text);
  }
  .state {
    font-size: var(--t2);
    color: var(--muted);
  }
  .curves {
    display: grid;
    grid-template-columns: repeat(2, 6rem);
    gap: var(--s2);
  }
  .met {
    display: grid;
    grid-template-columns: 44px minmax(0, 1fr);
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .met b {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .ph {
    height: 18px;
  }
  .enter {
    white-space: nowrap;
  }
  @media (max-width: 800px) {
    .row {
      grid-template-columns: minmax(0, 1fr) auto;
    }
    .badges {
      display: none;
    }
    .curves {
      display: none;
    }
  }
</style>
