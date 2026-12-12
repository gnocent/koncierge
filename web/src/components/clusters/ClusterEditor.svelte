<script lang="ts">
  // The form of one cluster, in foldable groups: Connexion, Registre de schémas, Connect, Agents, Gestes, Approbations, Garde. A group that holds
  // an error opens; a closed group says in a line what it holds. The other settings of the cluster are not drawn: they are kept and counted
  // below the form (advanced settings).
  import ClusterAgents from './ClusterAgents.svelte';
  import ClusterApprovals from './ClusterApprovals.svelte';
  import ClusterConnect from './ClusterConnect.svelte';
  import ClusterConnection from './ClusterConnection.svelte';
  import ClusterGestures from './ClusterGestures.svelte';
  import ClusterGuard from './ClusterGuard.svelte';
  import ClusterRegistry from './ClusterRegistry.svelte';
  import FormGroup from '../form/FormGroup.svelte';
  import { t } from '../../lib/i18n';
  import * as sum from '../../lib/clusterForm';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let {
    form,
    at,
    onback,
    onremove,
  }: {
    form: SettingsForm;
    /** The path of the cluster in the draft (`[2]`). */
    at: string;
    onback: () => void;
    onremove: () => void;
  } = $props();

  const c = $derived((form.get(at) ?? {}) as Record<string, unknown>);
  const under = (...keys: string[]) => keys.reduce((n, k) => n + form.errorsUnder(`${at}.${k}`), 0);
  let open = $state({ connection: true, registry: false, connect: false, agents: false, gestures: false, approvals: false, guard: false });
</script>

<div class="solo" data-testid="settings-cluster:{at}">
  <div class="crumb">
    <button type="button" class="link" onclick={onback} data-testid="settings-cluster-back">{t('settings.form.clusters.title')}</button>
    <span aria-hidden="true">›</span>
    <b class="cn">{(c.name as string) || (c.id as string) || t('settings.form.clusters.newOne')}</b>
  </div>

  <FormGroup title={t('settings.form.clusters.group.connection')} summary={sum.connectionSummary(c)} errors={under('id', 'name', 'client_id', 'principal', 'bootstrap', 'tls', 'sasl')} bind:open={open.connection} testid="settings-cluster-group:connection">
    <ClusterConnection {form} {at} />
  </FormGroup>
  <FormGroup title={t('settings.form.clusters.group.registry')} summary={sum.registrySummary(c)} errors={under('schema_registry')} bind:open={open.registry} testid="settings-cluster-group:registry">
    <ClusterRegistry {form} {at} />
  </FormGroup>
  <FormGroup title={t('settings.form.clusters.group.connect')} summary={sum.connectSummary(c)} errors={under('connect')} bind:open={open.connect} testid="settings-cluster-group:connect">
    <ClusterConnect {form} {at} />
  </FormGroup>
  <FormGroup title={t('settings.form.clusters.group.agents')} summary={sum.agentsSummary(c)} errors={under('metrics')} bind:open={open.agents} testid="settings-cluster-group:agents">
    <ClusterAgents {form} {at} />
  </FormGroup>
  <FormGroup title={t('settings.form.clusters.group.gestures')} summary={sum.gesturesSummary(c)} errors={under('actions.enabled', 'actions.security', 'actions.produce')} bind:open={open.gestures} testid="settings-cluster-group:gestures">
    <ClusterGestures {form} {at} />
  </FormGroup>
  <FormGroup title={t('settings.form.clusters.group.approvals')} summary={sum.approvalsSummary(c)} errors={under('actions.approval')} bind:open={open.approvals} testid="settings-cluster-group:approvals">
    <ClusterApprovals {form} {at} />
  </FormGroup>
  <FormGroup title={t('settings.form.clusters.group.guard')} summary={sum.guardSummary(c)} errors={under('actions.guardrails')} bind:open={open.guard} testid="settings-cluster-group:guard">
    <ClusterGuard {form} {at} />
  </FormGroup>

  <div class="row foot">
    <button type="button" onclick={onremove} data-testid="settings-cluster-remove">{t('settings.form.clusters.remove')}</button>
    <span class="muted small">{t('settings.form.clusters.removeNote')}</span>
  </div>
</div>

<style>
  .solo {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .crumb {
    display: flex;
    align-items: baseline;
    gap: var(--s1);
    font-size: var(--t2);
    min-width: 0;
  }
  /* A long name goes to the next line. */
  .cn {
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .link {
    border: none;
    background: none;
    padding: 0;
    color: var(--accent);
    box-shadow: none;
    cursor: pointer;
  }
  .foot {
    gap: var(--s2);
    align-items: center;
  }
  .small {
    font-size: var(--t1);
  }
</style>
