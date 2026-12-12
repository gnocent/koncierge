<script lang="ts">
  // A list of rules (a team, a masking rule, a cluster), each one a group that folds: add one, remove one, move one up or down. The order is
  // the one of the list, which counts where the first rule that matches wins. The fields of a rule are those of the `rule` snippet, given the
  // path of the rule in the draft. A list with no rule says what that means and offers to add one.
  import type { Snippet } from 'svelte';
  import FormGroup from './FormGroup.svelte';
  import { itemPath, type SettingsForm } from '../../lib/settingsForm.svelte';
  import { t } from '../../lib/i18n';

  let {
    form,
    path = '',
    title,
    summary,
    blank,
    addLabel,
    emptyTitle,
    emptyBody,
    openFirst = false,
    rule,
  }: {
    form: SettingsForm;
    /** Where the list is in the draft: the root of the value when empty (`''`), else `rules`, `[2].rules`. */
    path?: string;
    /** The title of a rule (its name; what stands for it while it has none). */
    title: (item: unknown, i: number) => string;
    /** What a rule holds, in a line, beside its title. */
    summary?: (item: unknown, i: number) => string;
    /** A new rule. */
    blank: () => unknown;
    /** The button that adds one (`Add a team`). */
    addLabel: string;
    /** The list is empty: what it is, and what it means. */
    emptyTitle: string;
    emptyBody: string;
    /** The first rule is open when the list is shown. */
    openFirst?: boolean;
    /** The fields of one rule, given its path (`[2]`) and its place. */
    rule: Snippet<[string, number]>;
  } = $props();

  const items = $derived(form.list(path));
  // The rule that was just added opens: what it holds is to be written.
  let fresh = $state.raw<unknown>(null);

  function add() {
    form.insert(path, blank());
    fresh = form.list(path).at(-1);
  }
</script>

<div class="rules" data-testid="settings-rules:{path}">
  {#if items.length === 0}
    <div class="empty" data-testid="settings-rules-empty">
      <b>{emptyTitle}</b>
      <span class="muted">{emptyBody}</span>
    </div>
  {/if}
  {#each items as item, i (item)}
    {@const at = itemPath(path, i)}
    <FormGroup title={title(item, i)} summary={summary?.(item, i)} errors={form.errorsUnder(at)} open={item === fresh || (openFirst && i === 0)} testid="settings-rule:{at}">
      {#if form.error(at)}<span class="ferr" role="alert" data-testid="settings-field-error">{form.error(at)}</span>{/if}
      {@render rule(at, i)}
      <div class="row foot">
        <button type="button" onclick={() => form.move(path, i, -1)} disabled={i === 0} data-testid="settings-rule-up:{at}">{t('settings.form.up')}</button>
        <button type="button" onclick={() => form.move(path, i, 1)} disabled={i === items.length - 1} data-testid="settings-rule-down:{at}">{t('settings.form.down')}</button>
        <span class="spacer"></span>
        <button type="button" onclick={() => form.remove(path, i)} data-testid="settings-rule-remove:{at}">{t('settings.form.removeRule')}</button>
      </div>
    </FormGroup>
  {/each}
  <button type="button" class="addb" class:go={items.length === 0} onclick={add} data-testid="settings-add:{path}">{addLabel}</button>
</div>

<style>
  .rules {
    display: grid;
    gap: var(--s2);
    justify-items: start;
  }
  .rules > :global(details) {
    width: 100%;
  }
  .empty {
    display: grid;
    gap: var(--s1);
    padding: var(--s2) var(--s3);
    border: 1px dashed var(--border-strong);
    border-radius: var(--r1);
    width: 100%;
    font-size: var(--t1);
  }
  .foot {
    gap: var(--s1);
  }
  .ferr {
    font-size: var(--t1);
    color: var(--bad-ink);
    overflow-wrap: anywhere;
  }
  .go {
    background: var(--go-bg);
    color: var(--go-ink);
    border-color: var(--go-border);
    font-weight: 600;
    box-shadow: var(--go-shadow);
  }
</style>
