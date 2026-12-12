<script lang="ts">
  // A change of the masking is put in force at once, and what a screen showed under the rules of before must not go on under the
  // rules of after: the live tails and the exports that are open are cut, and are started again. An exemption taken from a group
  // stops at the next request of each account (the directory is asked again then), or, if the directory does not answer, at the latest
  // an hour after its last answer. Said before the save (done = false) and after it; the server says the second part itself (`notice`).
  import { t } from '../lib/i18n';
  import { groupsTouched, type SectionDiff } from '../lib/settings';

  let { diff, done, notice }: { diff: SectionDiff[] | undefined; done: boolean; notice?: string } = $props();
</script>

<div class="bar warn" role="status" data-testid="settings-masking-note">
  <span>
    <b>{done ? t('settings.masking.cut.done') : t('settings.masking.cut')}</b>
    {#if notice}
      <br /><span data-testid="settings-masking-notice" lang="en">{notice}</span>
    {:else if groupsTouched(diff)}
      <br /><span data-testid="settings-masking-notice">{t('settings.masking.groups')}</span>
    {/if}
  </span>
</div>

<style>
  .bar {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--note-border);
    background: var(--note);
    color: var(--note-ink);
    font-size: var(--t1);
    overflow-wrap: anywhere;
    min-width: 0;
  }
</style>
