<script lang="ts">
  // The files of the transport of a client of an ecosystem REST API (the registry, Connect, the agents), over https: the CA, the client
  // certificate and its key, each chosen among the files of the folder of the secrets, and whether the name of the host is verified.
  import FormSecret from '../form/FormSecret.svelte';
  import FormToggle from '../form/FormToggle.svelte';
  import { t } from '../../lib/i18n';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';
  import { generic } from '../../lib/settingsForm.svelte';

  let { form, at }: { form: SettingsForm; at: string } = $props();
  const key = (k: string) => `${generic(at)}.${k}`;
</script>

<div class="two">
  <FormSecret {form} path="{at}.ca_file" label={t('settings.form.clusters.tls.ca')} yamlKey={key('ca_file')} />
  <FormSecret {form} path="{at}.cert_file" label={t('settings.form.clusters.tls.cert')} yamlKey={key('cert_file')} />
  <FormSecret {form} path="{at}.key_file" label={t('settings.form.clusters.tls.key')} yamlKey={key('key_file')} />
  <FormToggle
    {form}
    path="{at}.skip_hostname_verify"
    label={t('settings.form.clusters.tls.host')}
    yamlKey={key('skip_hostname_verify')}
    fallback={false}
    choices={[
      { value: false, text: t('settings.form.clusters.tls.hostChecked') },
      { value: true, text: t('settings.form.clusters.tls.hostSkipped'), warn: true },
    ]}
  />
</div>

<style>
  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr));
    gap: var(--s3);
  }
</style>
