<script lang="ts">
  // The group Connect: one Kafka Connect cluster per foldable line (its name, its workers, its authentication, its transport and the
  // names of the settings of a connector that are secrets besides those that the name or the plugin already say).
  import FormField from '../form/FormField.svelte';
  import FormList from '../form/FormList.svelte';
  import FormRules from '../form/FormRules.svelte';
  import FormToggle from '../form/FormToggle.svelte';
  import ClusterAuth from './ClusterAuth.svelte';
  import ClusterClientTls from './ClusterClientTls.svelte';
  import { t, tn } from '../../lib/i18n';
  import { authModeOf } from '../../lib/clusterForm';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let { form, at }: { form: SettingsForm; at: string } = $props();

  interface Connect {
    name?: string;
    urls?: string[];
    sim?: boolean;
  }
  const summary = (item: unknown) => {
    const c = item as Connect;
    // A simulated Connect (sim, which the form keeps without drawing it) has no worker.
    if (c.sim === true) return t('settings.form.clusters.simulatedShort');
    const mode = authModeOf(c);
    return [tn('settings.form.clusters.workers', c.urls?.length ?? 0), mode === 'none' ? '' : t(mode === 'basic' ? 'settings.form.clusters.auth.basicShort' : 'settings.form.clusters.auth.bearerShort')].filter(Boolean).join(' · ');
  };
</script>

<FormRules
  {form}
  path="{at}.connect"
  title={(item, i) => (item as Connect).name || t('settings.form.clusters.connectNew', { n: i + 1 })}
  {summary}
  blank={() => ({ name: '' })}
  addLabel={t('settings.form.clusters.addConnect')}
  emptyTitle={t('settings.form.clusters.connectEmpty')}
  emptyBody={t('settings.form.clusters.connectEmptyBody')}
>
  {#snippet rule(c)}
    <FormField {form} path="{c}.name" label={t('settings.form.clusters.connectName')} yamlKey="connect[].name" hint={t('settings.form.clusters.connectNameHint')} mono />
    <FormList {form} path="{c}.urls" label={t('settings.form.clusters.workersLabel')} yamlKey="connect[].urls" hint={t('settings.form.clusters.workersHint')} addLabel={t('settings.form.clusters.addWorker')} placeholder="https://connect.example:8083" />
    <ClusterAuth {form} at={c} />
    <ClusterClientTls {form} at="{c}.tls" />
    <FormToggle
      {form}
      path="{c}.managed"
      label={t('settings.form.clusters.managed')}
      yamlKey="connect[].managed"
      hint={t('settings.form.clusters.managedHint')}
      fallback=""
      onpick={(v) => form.set(`${c}.managed`, v === '' ? undefined : v)}
      choices={[
        { value: '', text: t('settings.form.clusters.managed.unknown'), hint: t('settings.form.clusters.managed.unknownHint') },
        { value: 'repository', text: t('settings.form.clusters.managed.repository'), hint: t('settings.form.clusters.managed.repositoryHint'), warn: true },
        { value: 'none', text: t('settings.form.clusters.managed.none'), hint: t('settings.form.clusters.managed.noneHint') },
      ]}
    />
    <FormToggle
      {form}
      path="{c}.internal_topics"
      label={t('settings.form.clusters.internalTopics')}
      yamlKey="connect[].internal_topics"
      hint={t('settings.form.clusters.internalTopicsHint')}
      current={form.get(`${c}.internal_topics`) ? 'declared' : 'name'}
      onpick={(v) => form.set(`${c}.internal_topics`, v === 'declared' ? { config: '', offsets: '', status: '' } : undefined)}
      choices={[
        { value: 'name', text: t('settings.form.clusters.internalTopics.name') },
        { value: 'declared', text: t('settings.form.clusters.internalTopics.declared') },
      ]}
    />
    {#if form.get(`${c}.internal_topics`)}
      <FormField {form} path="{c}.internal_topics.config" label={t('settings.form.clusters.internalTopics.config')} yamlKey="connect[].internal_topics.config" hint={t('settings.form.clusters.internalTopics.hint')} mono />
      <FormField {form} path="{c}.internal_topics.offsets" label={t('settings.form.clusters.internalTopics.offsets')} yamlKey="connect[].internal_topics.offsets" mono />
      <FormField {form} path="{c}.internal_topics.status" label={t('settings.form.clusters.internalTopics.status')} yamlKey="connect[].internal_topics.status" mono />
    {/if}
    <FormList {form} path="{c}.secret_settings" label={t('settings.form.clusters.secretSettings')} yamlKey="connect[].secret_settings" hint={t('settings.form.clusters.secretSettingsHint')} addLabel={t('settings.form.clusters.addName')} />
  {/snippet}
</FormRules>
