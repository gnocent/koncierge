<script lang="ts">
  // The body of a block: what is to come, what is being absorbed, what is under way, the health of the last 24 hours and the
  // summary of the cluster. Risks and resorptions are not problems: they have their own lines, outside the counts.
  import CurveIcon from '../CurveIcon.svelte';
  import HealthBand from '../HealthBand.svelte';
  import type { FleetBlock, FleetItem } from '../../lib/api';
  import { dateTime, duration } from '../../lib/format';
  import { issueTitle } from '../../lib/issues';
  import { t } from '../../lib/i18n';
  import Ecosystem from './Ecosystem.svelte';
  import FleetFigures from './FleetFigures.svelte';
  import FleetOps from './FleetOps.svelte';

  // `notes`: only what is to come, absorbed or under way (the control tile draws the rest itself).
  let { c, body, notes = false }: { c: FleetItem; body: FleetBlock; notes?: boolean } = $props();

  const s = $derived(body.summary);
  const risks = $derived(body.lines.filter((l) => l.class === 'risk'));
  const resorbing = $derived(s.resorbing ?? []);
  const shown = 3;
</script>

<div class="body" data-testid={`fleet-body-${c.id}`}>
  {#if c.state === 'ok'}
    {#if risks.length}
      <div class="sect" data-testid={`fleet-upcoming-${c.id}`}>
        <span class="lbl"><CurveIcon name="hourglass" size={13} testid="fleet-mark-upcoming" /> {t('fleet.upcoming')}</span>
        {#each risks.slice(0, shown) as l (l.id)}<span class="row">{issueTitle(l)}</span>{/each}
        {#if risks.length > shown}<span class="row muted">{t('fleet.more', { n: risks.length - shown })}</span>{/if}
      </div>
    {/if}
    {#if resorbing.length}
      <div class="sect" data-testid={`fleet-resorbing-${c.id}`}>
        <span class="lbl"><CurveIcon name="flow" size={13} testid="fleet-mark-resorbing" /> {t('fleet.resorbing')}</span>
        {#each resorbing as r (r.group)}<span class="row">{t('fleet.resorbingRow', { group: r.group, eta: duration(r.eta_ms) })}</span>{/each}
        {#if s.resorbing_more}<span class="row muted">{t('fleet.more', { n: s.resorbing_more })}</span>{/if}
      </div>
    {/if}
    {#if body.operations.length || s.leaders_off}
      <div class="sect" data-testid={`fleet-operations-${c.id}`}>
        <FleetOps {c} operations={body.operations} leadersOff={s.leaders_off} />
      </div>
    {/if}
  {/if}
  {#if !notes && body.band.length}
    <div class="band" data-testid={`fleet-band-${c.id}`}><HealthBand buckets={body.band} height={14} /></div>
  {/if}
  {#if !notes && c.state !== 'ok' && c.totals.brokers}
    <!-- Unreachable: what the last capture knew, dimmed, and said so. -->
    <p class="stale-t muted" data-testid={`fleet-stale-${c.id}`}><CurveIcon name="hourglass" size={14} testid="fleet-stale-picto" /> {t('fleet.stale', { at: dateTime(c.last_contact) })}</p>
  {/if}
  {#if !notes && (c.state === 'ok' || c.totals.brokers)}
    <p class="sum muted" class:stale={c.state !== 'ok'} data-testid={`fleet-summary-${c.id}`}><FleetFigures {c} {s} /></p>
  {/if}
  {#if !notes && c.state === 'ok'}<Ecosystem {c} {s} />{/if}
</div>

<style>
  .body {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: 0 var(--s1);
    font-size: var(--t1);
  }
  .sect {
    display: flex;
    flex-direction: column;
    gap: 0;
  }
  .lbl {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--muted);
  }
  .row {
    overflow-wrap: anywhere;
  }
  /* The drawing of HealthBand is its height + 8 (the density of events below the colours): the box holds all of it, so that it never covers the figures. */
  .band {
    height: 22px;
    flex: none;
  }
  .sum {
    margin: 0;
    font-size: var(--t1);
  }
  .stale {
    opacity: 0.6;
  }
  .stale-t {
    display: flex;
    align-items: center;
    gap: var(--s1);
    margin: 0;
    font-size: var(--t1);
  }
</style>
