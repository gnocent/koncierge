<script lang="ts">
  // One cluster of the Compact view: a row. The environment, the name and the identifier, the four counts, the band of the last
  // 24 hours aligned from row to row, and the way in. The detail is in the column on the right; a click on the row opens it.
  import Icon from '../Icon.svelte';
  import HealthBand from '../HealthBand.svelte';
  import type { FleetBlock as Body, FleetItem } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { fleetView } from '../../lib/fleetView.svelte';
  import { isUnseen } from '../../lib/fleet';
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
  const lost = $derived(c.state === 'unreachable' || c.state === 'never');
</script>

<!-- A click on the row, outside its link and its buttons, opens its detail as the head does. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<article class="row" class:open class:unseen={isUnseen(c)} data-testid={`fleet-block-${c.id}`} data-state={c.state} data-env={env} onclick={(e) => !(e.target as HTMLElement).closest('a, button') && toggle()}>
  <span class="env" data-testid={`fleet-env-${c.id}`}>{t(`home.environment.${env}` as Key)}</span>
  <button type="button" class="cluster" aria-expanded={open} onclick={toggle} data-testid={`fleet-detail-toggle-${c.id}`}>
    <Icon name="cluster" size={16} />
    <span class="name" use:tip={c.name}>{c.name}</span>
    <span class="id mono muted" use:tip={c.id}>{c.id}</span>
  </button>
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
  <span class="band">{#if body?.band.length}<HealthBand buckets={body.band} height={10} />{/if}</span>
  {#if lost}
    <a href={href(`/c/${enc(c.id)}`)} data-testid={`fleet-open-${c.id}`}>{t('fleet.openAnyway')}</a>
  {:else}
    <a class="btn enter" href={href(`/c/${enc(c.id)}`)} data-testid={`fleet-enter-${c.id}`}>{t('fleet.enter')}</a>
  {/if}
</article>

<style>
  .row {
    display: grid;
    grid-template-columns: 5rem minmax(0, 1fr) auto auto 3rem auto;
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
  .band {
    height: 10px;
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
    .band {
      display: none;
    }
  }
</style>
