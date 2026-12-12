<script lang="ts">
  // The group Registre de schémas: its addresses, its authentication and, for https, the files of its transport. Without an address the
  // block is not in the text (a registry simulated, `sim: true`, stays as advanced).
  import FormField from '../form/FormField.svelte';
  import FormList from '../form/FormList.svelte';
  import FormToggle from '../form/FormToggle.svelte';
  import ClusterAuth from './ClusterAuth.svelte';
  import ClusterClientTls from './ClusterClientTls.svelte';
  import { api, type SchemaTopicReading } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { num, timeOfDay } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let { form, at }: { form: SettingsForm; at: string } = $props();
  const reg = $derived(`${at}.schema_registry`);
  const set = $derived(form.get(reg) !== undefined);

  // The topic where the registry keeps its schemas, which Koncierge reads to date the versions: absent = _schemas, empty = none, else its name.
  const topicPath = $derived(`${reg}.history_topic`);
  const topicNow = $derived(form.get(topicPath));
  const topicMode = $derived(topicNow === undefined ? 'default' : topicNow === '' ? 'none' : 'other');
  function pickTopic(v: string | number | boolean) {
    if (v === 'default') form.set(topicPath, undefined);
    else if (v === 'none') form.setKept(topicPath, '');
    else form.set(topicPath, '_schemas');
  }
  // The cluster that holds the topic: this one (absent), or another that the file declares.
  const own = $derived(String(form.get(`${at}.id`) ?? ''));
  const hostPath = $derived(`${reg}.history_cluster`);
  const others = $derived(clusters.list.filter((c) => c.id !== own));

  // Where the reading of the topic stands, as the history of the first subject of the registry says it (the cluster is saved and read).
  let reading = $state<SchemaTopicReading | null>(null);
  $effect(() => {
    const id = own;
    reading = null;
    if (!id || !clusters.byId(id)?.schema_registry) return;
    const ctrl = new AbortController();
    api
      .schemas(id, { limit: 1, offset: 0 }, ctrl.signal)
      .then((p) => (p.items?.[0] ? api.schemaHistory(id, p.items[0].subject, ctrl.signal) : null))
      .then((h) => {
        if (!ctrl.signal.aborted) reading = h?.topic ?? null;
      })
      .catch(() => {});
    return () => ctrl.abort();
  });
</script>

<FormList {form} path="{reg}.urls" label={t('settings.form.clusters.urlsLabel')} yamlKey="schema_registry.urls" hint={t('settings.form.clusters.registryHint')} addLabel={t('settings.form.clusters.addAddress')} placeholder="https://registry.example:8081" />
{#if set}
  <ClusterAuth {form} at={reg} />
  <h5>{t('sreg.form.history')}</h5>
  <FormToggle
    {form}
    path={topicPath}
    label={t('sreg.form.topic')}
    yamlKey="schema_registry.history_topic"
    hint={t('sreg.form.topicHint')}
    current={topicMode}
    onpick={pickTopic}
    choices={[
      { value: 'default', text: t('sreg.form.topic.default') },
      { value: 'other', text: t('sreg.form.topic.other') },
      { value: 'none', text: t('sreg.form.topic.none') },
    ]}
  />
  {#if topicMode === 'other'}
    <FormField {form} path={topicPath} label={t('sreg.form.topic.name')} yamlKey="schema_registry.history_topic" type="text" mono placeholder="_schemas" />
  {/if}
  {#if topicMode !== 'none' && others.length}
    <FormToggle
      {form}
      path={hostPath}
      label={t('sreg.form.host')}
      yamlKey="schema_registry.history_cluster"
      hint={t('sreg.form.hostHint')}
      fallback=""
      choices={[{ value: '', text: t('sreg.form.host.own') }, ...others.map((c) => ({ value: c.id, text: c.name || c.id }))]}
    />
  {/if}
  {#if reading}
    <p class="muted state" data-testid="settings-registry-state" data-state={reading.state}>
      <b>{t('sreg.form.state')}</b> {t(`sreg.form.state.${reading.state}` as Key, { at: reading.read_to ? timeOfDay(reading.read_to, true) : '—', n: num(reading.end - reading.start), topic: reading.topic ?? '' })}
    </p>
  {/if}
  <h5>{t('settings.form.clusters.registryTls')}</h5>
  <ClusterClientTls {form} at="{reg}.tls" />
{/if}

<style>
  .state {
    margin: var(--s1) 0;
    font-size: var(--t1);
  }
  h5 {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
</style>
