<script lang="ts">
  // The group Gestes: what the operators may change on the cluster. Each gesture is a toggle Fermé / Ouvert; opening one is orange, and the
  // server asks to confirm it at the diff (a weakening).
  import FormToggle from '../form/FormToggle.svelte';
  import { t } from '../../lib/i18n';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let { form, at }: { form: SettingsForm; at: string } = $props();

  const gestures = ['enabled', 'security', 'produce'] as const;
  const choices = (g: (typeof gestures)[number]) => [
    { value: false, text: t('settings.form.clusters.closed'), hint: t(`settings.form.clusters.gesture.${g}.closed`) },
    { value: true, text: t('settings.form.clusters.opened'), warn: true, hint: `${t(`settings.form.clusters.gesture.${g}.opened`)} ${t('settings.form.clusters.toConfirm')}` },
  ];
</script>

{#each gestures as g (g)}
  <FormToggle {form} path="{at}.actions.{g}" label={t(`settings.form.clusters.gesture.${g}`)} yamlKey="actions.{g}" fallback={false} choices={choices(g)} />
{/each}
