<script lang="ts">
  // The group Agents: the agent of the JVM of each broker (the jmx_exporter or Jolokia), read over HTTP for the internal metrics. The agents
  // of the machines (hosts), the listener of the KRaft controllers and the addresses broker by broker are not drawn: they stay as advanced settings.
  import FormField from '../form/FormField.svelte';
  import FormSecret from '../form/FormSecret.svelte';
  import FormToggle from '../form/FormToggle.svelte';
  import ClusterClientTls from './ClusterClientTls.svelte';
  import { t } from '../../lib/i18n';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let { form, at }: { form: SettingsForm; at: string } = $props();
  const m = $derived(`${at}.metrics`);
  const set = $derived(form.get(m) !== undefined);
</script>

<FormToggle
  {form}
  path="{m}.source"
  label={t('settings.form.clusters.agents')}
  yamlKey="metrics.source"
  hint={t('settings.form.clusters.agentsHint')}
  fallback=""
  choices={[
    { value: '', text: t('settings.form.clusters.agents.none') },
    { value: 'prometheus', text: 'prometheus (jmx_exporter)' },
    { value: 'jolokia', text: 'jolokia' },
  ]}
/>
{#if set}
  <div class="two">
    <FormField {form} path="{m}.port" label={t('settings.form.clusters.agentPort')} yamlKey="metrics.port" hint={t('settings.form.clusters.agentPortHint')} type="number" min={1} max={65535} />
    <FormField {form} path="{m}.path" label={t('settings.form.clusters.agentPath')} yamlKey="metrics.path" hint={t('settings.form.clusters.agentPathHint')} mono placeholder="/metrics" />
    <FormToggle
      {form}
      path="{m}.scheme"
      label={t('settings.form.clusters.agentScheme')}
      yamlKey="metrics.scheme"
      fallback="http"
      choices={[
        { value: 'http', text: 'http' },
        { value: 'https', text: 'https' },
      ]}
    />
    <FormField {form} path="{m}.username" label={t('settings.form.clusters.user')} yamlKey="metrics.username" />
    <FormSecret {form} path="{m}.password_file" label={t('settings.form.clusters.passwordFile')} yamlKey="metrics.password_file" />
  </div>
  <ClusterClientTls {form} at="{m}.tls" />
{/if}

<style>
  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr));
    gap: var(--s3);
  }
</style>
