<script lang="ts">
  // The authentication of a registry or of a Connect cluster: none, basic (a user and the file of its password) or a Bearer token (a file).
  // The mode is not a key of the YAML text: it is deduced from the keys that are there, and choosing another takes the keys of the first away.
  import FormField from '../form/FormField.svelte';
  import FormSecret from '../form/FormSecret.svelte';
  import FormToggle from '../form/FormToggle.svelte';
  import { t } from '../../lib/i18n';
  import { authModeOf, type AuthMode } from '../../lib/clusterForm';
  import { generic, type SettingsForm } from '../../lib/settingsForm.svelte';

  let { form, at }: { form: SettingsForm; at: string } = $props();

  const key = (k: string) => `${generic(at)}.${k}`;
  const held = $derived(authModeOf(form.get(at)));
  // A mode chosen but with no key yet is not in the draft: it is kept here until a key says it.
  let chosen = $state<AuthMode | null>(null);
  const mode = $derived(held !== 'none' ? held : (chosen ?? 'none'));

  function pick(v: string | number | boolean) {
    const next = v as AuthMode;
    chosen = next;
    if (next !== 'basic') for (const k of ['username', 'password_file']) form.set(`${at}.${k}`, undefined);
    if (next !== 'bearer') form.set(`${at}.token_file`, undefined);
  }
</script>

<FormToggle
  {form}
  path={at}
  label={t('settings.form.clusters.auth')}
  yamlKey="{key('username')}, {key('token_file')}"
  hint={t('settings.form.clusters.authHint')}
  current={mode}
  onpick={pick}
  choices={[
    { value: 'none', text: t('settings.form.clusters.auth.none') },
    { value: 'basic', text: t('settings.form.clusters.auth.basic') },
    { value: 'bearer', text: t('settings.form.clusters.auth.bearer') },
  ]}
/>
{#if mode === 'basic'}
  <div class="two">
    <FormField {form} path="{at}.username" label={t('settings.form.clusters.user')} yamlKey={key('username')} />
    <FormSecret {form} path="{at}.password_file" label={t('settings.form.clusters.passwordFile')} yamlKey={key('password_file')} />
  </div>
{:else if mode === 'bearer'}
  <FormSecret {form} path="{at}.token_file" label={t('settings.form.clusters.tokenFile')} yamlKey={key('token_file')} />
{/if}

<style>
  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr));
    gap: var(--s3);
  }
</style>
