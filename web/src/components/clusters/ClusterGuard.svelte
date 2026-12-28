<script lang="ts">
  // The group Garde: the bounds that the forms of the actions propose within, and what happens beyond one (a warning, or a refusal when strict).
  import FormField from '../form/FormField.svelte';
  import FormToggle from '../form/FormToggle.svelte';
  import { t } from '../../lib/i18n';
  import { GUARD_DEFAULTS } from '../../lib/clusterForm';
  import type { SettingsForm } from '../../lib/settingsForm.svelte';

  let { form, at }: { form: SettingsForm; at: string } = $props();
  const g = $derived(`${at}.actions.guardrails`);
  type Bound = keyof typeof GUARD_DEFAULTS;
  const boxes = [
    { name: 'partitions', keys: ['max_partitions'] },
    { name: 'replicas', keys: ['max_replication'] },
    { name: 'move', keys: ['min_throttle_mib', 'max_throttle_mib'] },
    { name: 'replay', keys: ['max_replay_messages'] },
  ] as const;
  const hint = (k: Bound) => (k === 'max_replay_messages' ? t('settings.form.clusters.guard.replayHint') : t('settings.form.clusters.guard.default', { n: GUARD_DEFAULTS[k] }));
</script>

<h5>{t('settingsForms.guard')}</h5>
<div class="boxes">
  {#each boxes as b (b.name)}
    <div class="box" title={b.keys.map((k) => `actions.guardrails.${k} · ${hint(k)}`).join('\n')}>
      <span class="name" aria-hidden="true">{t(`settingsForms.guard.${b.name}`)}</span>
      <div class="line">
        {#each b.keys as k, i (k)}
          {#if i}<span class="unit">{t('settingsForms.guard.to')}</span>{/if}
          <FormField {form} path="{g}.{k}" label={t(`settings.form.clusters.guard.${k}`)} type="number" min={0} placeholder={String(GUARD_DEFAULTS[k])} />
        {/each}
        <span class="unit">{t(`settingsForms.guard.unit.${b.name}`)}</span>
      </div>
    </div>
  {/each}
  <div class="box" title="actions.guardrails.strict">
    <span class="name" aria-hidden="true">{t('settingsForms.guard.beyond')}</span>
    <FormToggle
      {form}
      path="{g}.strict"
      label={t('settings.form.clusters.guard.beyond')}
      fallback={false}
      choices={[
        { value: false, text: t('settings.form.clusters.guard.warns') },
        { value: true, text: t('settings.form.clusters.guard.blocks') },
      ]}
    />
  </div>
</div>

<style>
  h5 {
    margin: 0;
    font-size: var(--t1);
    font-weight: 400;
    color: var(--muted);
  }
  .boxes {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .box {
    display: grid;
    flex: 1 1 7rem;
    align-content: space-between;
    gap: var(--s1);
    min-width: 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
  }
  .box:has(:global(.opt)) {
    flex-basis: 9rem;
  }
  .box:has(:global([data-path$='throttle_mib'])) {
    flex-grow: 2;
    flex-basis: 10rem;
  }
  .name,
  .unit {
    font-size: var(--t1);
    color: var(--muted);
  }
  .unit {
    white-space: nowrap;
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .line > :global(.fld) {
    flex: 0 1 auto;
  }
  .box :global(.changed) {
    padding: 0;
    border: none;
  }
  .box:has(:global(.changed)) {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  /* The box carries the short name: the label of the field stays for a screen reader. */
  .box :global(.l) {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .box :global(.head:not(:has(s))) {
    position: absolute;
  }
  .box :global(input) {
    width: calc(5ch + 2 * var(--s2));
    max-width: 100%;
    min-width: 0;
    padding-inline: var(--s1);
    appearance: textfield;
  }
  .box :global([data-path$='replay_messages'] input) {
    width: calc(7ch + 2 * var(--s2));
  }
  .box :global(.opt) {
    flex-wrap: nowrap;
    text-transform: lowercase;
  }
</style>
