<script lang="ts">
  // The group Approbations: the families of actions that wait for the agreement of a second operator instead of running, as blocks to tick.
  import FormMulti from '../form/FormMulti.svelte';
  import { t } from '../../lib/i18n';
  import { APPROVAL_FAMILIES } from '../../lib/clusterForm';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let { form, at }: { form: SettingsForm; at: string } = $props();
  const choices = $derived(APPROVAL_FAMILIES.map((f) => ({ value: f, key: f, text: t(`settings.form.clusters.family.${f}`), hint: t(`settings.form.clusters.family.${f}.hint`) })));
</script>

<FormMulti {form} path="{at}.actions.approval" label={t('settings.form.clusters.families')} yamlKey="actions.approval" hint={t('settings.form.clusters.familiesHint')} {choices} />
