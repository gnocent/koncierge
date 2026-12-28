<script lang="ts">
  // The form of one cluster: its rights, what waits for a second agreement and its guard rails, always open; then what is left, folded in
  // boxes. A box that holds an error opens; a closed one says in a line what it holds. The other settings of the cluster are not drawn: they
  // are kept and counted below the form (advanced settings).
  import ClusterAgents from './ClusterAgents.svelte';
  import ClusterApprovals from './ClusterApprovals.svelte';
  import ClusterConnect from './ClusterConnect.svelte';
  import ClusterConnection from './ClusterConnection.svelte';
  import ClusterGestures from './ClusterGestures.svelte';
  import ClusterGuard from './ClusterGuard.svelte';
  import ClusterRegistry from './ClusterRegistry.svelte';
  import FormGroup from '../form/FormGroup.svelte';
  import { FORM_PARTS, REST_PARTS } from '../../pages/settings/facts';
  import { t } from '../../lib/i18n';
  import * as sum from '../../lib/clusterForm';
  import type { Picto } from '../../lib/pictos';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let {
    form,
    at,
  }: {
    form: SettingsForm;
    /** The path of the cluster in the draft (`[2]`). */
    at: string;
  } = $props();

  type Rest = (typeof REST_PARTS)[number];
  const c = $derived((form.get(at) ?? {}) as Record<string, unknown>);
  const under = (part: keyof typeof FORM_PARTS) => FORM_PARTS[part].reduce((n, k) => n + form.errorsUnder(`${at}.${k}`), 0);
  let open = $state<Record<Rest, boolean>>({ identity: false, connection: false, agents: false, registry: false, connect: false });

  const BOXES: Record<Rest, { picto: Picto; testid: string }> = {
    identity: { picto: 'configuration', testid: 'settings-cluster-group:identity' },
    connection: { picto: 'lock', testid: 'settings-cluster-group:connection' },
    agents: { picto: 'cible', testid: 'settings-cluster-group:agents' },
    registry: { picto: 'schema', testid: 'settings-cluster-group:registry' },
    connect: { picto: 'plug', testid: 'settings-cluster-group:connect' },
  };
  const titles = (p: Rest) => (p === 'identity' ? t('settings.form.clusters.identity') : p === 'registry' ? t('settingsForms.registry') : t(`settings.form.clusters.group.${p}`));
  // A simulated part has no address to sum up: it says that it is simulated.
  const simulated = (v: unknown) => !!v && typeof v === 'object' && !!(v as { sim?: unknown }).sim;
  const summaries: Record<Rest, (c: Record<string, unknown>) => string> = {
    identity: (c) => t(`home.environment.${(c.environment as 'production') || 'none'}`).toLowerCase(),
    connection: (c) => (c.sim && !c.bootstrap ? t('settingsForms.simulated.connection', { tls: sum.transportOf(c) }) : sum.connectionSummary(c)),
    agents: (c) => (simulated(c.metrics) ? t('settingsFrame.side.simulated') : sum.agentsSummary(c)),
    registry: (c) => (simulated(c.schema_registry) ? t('settingsForms.simulated') : sum.registrySummary(c)),
    connect: sum.connectSummary,
  };
</script>

<div class="solo" data-testid="settings-cluster:{at}">
  <span class="muted">{t('settingsForms.rights')}</span>
  <div data-testid="settings-cluster-group:gestures"><ClusterGestures {form} {at} /></div>
  <div data-testid="settings-cluster-group:approvals"><ClusterApprovals {form} {at} /></div>
  <div class="guard" data-testid="settings-cluster-group:guard"><ClusterGuard {form} {at} /></div>

  <span class="muted">{t('settingsForms.rest')}</span>
  <div class="rest">
    {#each REST_PARTS as p (p)}
      <FormGroup picto={BOXES[p].picto} title={titles(p)} summary={summaries[p](c)} errors={under(p)} bind:open={open[p]} testid={BOXES[p].testid}>
        {#if p === 'identity' || p === 'connection'}<ClusterConnection {form} {at} part={p} />
        {:else if p === 'agents'}<ClusterAgents {form} {at} />
        {:else if p === 'registry'}<ClusterRegistry {form} {at} />
        {:else}<ClusterConnect {form} {at} />{/if}
      </FormGroup>
    {/each}
  </div>
</div>

<style>
  .solo {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .muted {
    font-size: var(--t1);
    color: var(--muted);
  }
  .guard {
    display: grid;
    gap: var(--s2);
  }
  .rest {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    align-items: start;
  }
  .rest > :global(*) {
    flex: 1 1 auto;
  }
  /* An open box takes the line. */
  .rest > :global([open]) {
    flex-basis: 100%;
  }
</style>
