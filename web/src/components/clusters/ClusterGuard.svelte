<script lang="ts">
  // The group Garde: the bounds that the forms of the actions propose within, and what happens beyond one (a warning, or a refusal when strict).
  import FormField from '../form/FormField.svelte';
  import FormToggle from '../form/FormToggle.svelte';
  import { t } from '../../lib/i18n';
  import { GUARD_DEFAULTS } from '../../lib/clusterForm';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let { form, at }: { form: SettingsForm; at: string } = $props();
  const g = $derived(`${at}.actions.guardrails`);
  const bounds = ['max_partitions', 'max_replication', 'min_throttle_mib', 'max_throttle_mib', 'max_replay_messages'] as const;
  const hint = (k: (typeof bounds)[number]) => (k === 'max_replay_messages' ? t('settings.form.clusters.guard.replayHint') : t('settings.form.clusters.guard.default', { n: GUARD_DEFAULTS[k] }));
</script>

<div class="two">
  {#each bounds as k (k)}
    <FormField {form} path="{g}.{k}" label={t(`settings.form.clusters.guard.${k}`)} yamlKey="actions.guardrails.{k}" hint={hint(k)} type="number" min={0} placeholder={String(GUARD_DEFAULTS[k])} />
  {/each}
  <FormToggle
    {form}
    path="{g}.strict"
    label={t('settings.form.clusters.guard.beyond')}
    yamlKey="actions.guardrails.strict"
    fallback={false}
    choices={[
      { value: false, text: t('settings.form.clusters.guard.warns') },
      { value: true, text: t('settings.form.clusters.guard.blocks') },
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
