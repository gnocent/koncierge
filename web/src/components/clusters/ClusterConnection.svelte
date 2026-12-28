<script lang="ts">
  // Two parts of the form of a cluster: who it is (identifier, name, environment, Kafka client, principal); and how it is reached: the brokers to
  // start from, the transport (TLS and the files of its certificates) and the SASL. The PKCS12 stores are not drawn: they stay in the text and are counted as advanced settings.
  import FormField from '../form/FormField.svelte';
  import FormList from '../form/FormList.svelte';
  import FormSecret from '../form/FormSecret.svelte';
  import FormToggle from '../form/FormToggle.svelte';
  import ClusterClientTls from './ClusterClientTls.svelte';
  import { t } from '../../lib/i18n';
  import { CLUSTER_ENVIRONMENTS } from '../../lib/api/home';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let { form, at, part }: { form: SettingsForm; at: string; part: 'identity' | 'connection' } = $props();

  const tlsOn = $derived(form.get(`${at}.tls.enabled`) === true);
  const tlsHeld = $derived(['ca_file', 'cert_file', 'key_file'].some((k) => form.get(`${at}.tls.${k}`) !== undefined));
  const mechanism = $derived(form.get(`${at}.sasl.mechanism`));
</script>

{#if part === 'identity'}
<div class="two">
  <FormField {form} path="{at}.id" label={t('settings.form.clusters.id')} yamlKey="id" hint={t('settings.form.clusters.idHint')} mono maxlength={63} />
  <FormField {form} path="{at}.name" label={t('settings.form.clusters.name')} yamlKey="name" hint={t('settings.form.clusters.nameHint')} />
  <FormField {form} path="{at}.client_id" label={t('settings.form.clusters.clientId')} yamlKey="client_id" hint={t('settings.form.clusters.clientIdHint')} mono />
  <FormField {form} path="{at}.principal" label={t('settings.form.clusters.principal')} yamlKey="principal" hint={t('settings.form.clusters.principalHint')} mono />
</div>
<FormToggle
  {form}
  path="{at}.environment"
  label={t('settings.form.clusters.environment')}
  yamlKey="environment"
  hint={t('settings.form.clusters.environmentHint')}
  fallback=""
  choices={[{ value: '', text: t('home.environment.none') }, ...CLUSTER_ENVIRONMENTS.map((e) => ({ value: e, text: t(`home.environment.${e}`) }))]}
/>
{:else}
<div class="brokers">
  <FormList {form} path="{at}.bootstrap" label={t('settings.form.clusters.bootstrap')} yamlKey="bootstrap" hint={t('settings.form.clusters.bootstrapHint')} addLabel={t('settings.form.clusters.addBroker')} placeholder="kafka-1.example:9093" />
</div>

<h5>{t('settings.form.clusters.transport')}</h5>
<FormToggle
  {form}
  path="{at}.tls.enabled"
  label={t('settings.form.clusters.tls')}
  yamlKey="tls.enabled"
  hint={t('settings.form.clusters.tlsHint')}
  fallback={false}
  choices={[
    { value: false, text: t('settings.form.clusters.tls.off') },
    { value: true, text: 'TLS' },
  ]}
/>
{#if tlsOn || tlsHeld}<ClusterClientTls {form} at="{at}.tls" />{/if}

<h5>SASL</h5>
<FormToggle
  {form}
  path="{at}.sasl.mechanism"
  label={t('settings.form.clusters.mechanism')}
  yamlKey="sasl.mechanism"
  hint={t('settings.form.clusters.mechanismHint')}
  fallback=""
  choices={[
    { value: '', text: t('settings.form.clusters.sasl.none') },
    { value: 'PLAIN', text: 'PLAIN' },
    { value: 'SCRAM-SHA-256', text: 'SCRAM-SHA-256' },
    { value: 'SCRAM-SHA-512', text: 'SCRAM-SHA-512' },
  ]}
/>
{#if mechanism}
  <div class="two">
    <FormField {form} path="{at}.sasl.username" label={t('settings.form.clusters.user')} yamlKey="sasl.username" />
    <FormSecret {form} path="{at}.sasl.password_file" label={t('settings.form.clusters.passwordFile')} yamlKey="sasl.password_file" />
  </div>
{/if}
{/if}

<style>
  h5 {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr));
    gap: var(--s3);
  }
  /* A long list of brokers is set in two columns. */
  .brokers :global([data-testid^='settings-list']) {
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 22rem), 1fr));
  }
</style>
