<script lang="ts">
  // The context of the schema registry that the identifiers of a reading follow: blocks, "Par défaut" first. A registry with one context
  // only (or none, as Karapace) has nothing to choose: nothing is drawn. It is a parameter of the reading: a change waits for « Lire ».
  import { t } from '../../lib/i18n';
  import Blocks, { type Choice } from '../Blocks.svelte';

  /** `contexts` are the ones the registry lists (the default one "." included); `value` is the one chosen, "" for the default. */
  let { contexts, value, onchange }: { contexts: string[]; value: string; onchange: (c: string) => void } = $props();

  const named = $derived(contexts.filter((c) => c !== '.'));
  const choices = $derived<Choice<string>[]>([{ value: '', key: 'default', text: t('messages.schemaContext.default') }, ...named.map((c) => ({ value: c, key: c, text: c }))]);
</script>

{#if named.length > 0}
  <div data-testid="messages-schema-context">
    <Blocks label={t('messages.schemaContext.label')} name="messages-schemactx" {choices} {value} {onchange} />
    <p class="muted small">{t('messages.schemaContext.hint')}</p>
  </div>
{/if}
