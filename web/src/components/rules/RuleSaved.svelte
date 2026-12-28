<script lang="ts">
  import See from '../frame/See.svelte';
  // What a write of the rules came to, in words: in force (with its version and a way to its difference), written but not in force, a conflict,
  // a section kept by the file, the repair mode, a refusal. Used by the editor and by the panel of a shipped problem.
  import { fieldMessage, type Outcome } from '../../lib/ruleSave';
  import { dateTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';

  let { outcome, ontake }: { outcome: Outcome; /** A conflict: take what was typed up on the version of the other. */ ontake?: () => void } = $props();
</script>

<div class="out {outcome.kind === 'saved' ? 'ok' : outcome.kind === 'conflict' || outcome.kind === 'not_applied' ? 'warn' : 'bad'}" role="status" data-testid="rule-outcome" data-kind={outcome.kind}>
  {#if outcome.kind === 'saved'}
    <span data-testid="rule-saved">{outcome.unchanged ? t('rules.saved.unchanged') : t(outcome.hot ? 'rules.saved.inForce' : 'rules.saved.restart', { n: outcome.version ?? '' })}</span>
    {#if outcome.version && !outcome.unchanged}
      <See href={href('/settings', { view: 'versions', version: outcome.version })} more={t('xway.diff')} testid="rule-saved-diff" />
      <span class="muted small" data-testid="rule-saved-scope">{t('rules.saved.scope')}</span>
    {/if}
  {:else if outcome.kind === 'not_applied'}
    <span>{t('rules.saved.notApplied', { n: outcome.version ?? '' })}</span>
  {:else if outcome.kind === 'conflict'}
    <span>{t('rules.refused.conflict', { n: outcome.current ?? '', by: outcome.by ? t('rules.refused.conflictBy', { name: outcome.by }) : '' })}{outcome.ts ? ` (${dateTime(outcome.ts)})` : ''}</span>
    {#if outcome.current}<See href={href('/settings', { view: 'versions', version: outcome.current })} more={t('xway.diff')} testid="rule-conflict-diff" />{/if}
    {#if ontake && outcome.current}<button type="button" onclick={ontake} data-testid="rule-take">{t('rules.refused.take', { n: outcome.current })}</button>{/if}
  {:else if outcome.kind === 'file'}
    <span data-testid="rule-file">{t('rules.refused.file')}</span>
  {:else if outcome.kind === 'repair'}
    <span data-testid="rule-repair">{t('rules.refused.repair')}</span>
  {:else if outcome.kind === 'forbidden'}
    <span>{t('rules.refused.forbidden')}</span>
  {:else if outcome.kind === 'refused'}
    <span data-testid="rule-refused">{t('rules.refused.field', { why: fieldMessage(outcome.field, outcome.code) })}</span>
  {:else}
    <span>{t('rules.refused.other', { why: outcome.why })}</span>
  {/if}
</div>

<style>
  .out {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0 0;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    font-size: var(--t1);
  }
  .out.ok {
    border-color: var(--ok);
    background: color-mix(in srgb, var(--ok) 8%, var(--surface));
  }
  .out.warn {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 9%, var(--surface));
  }
  .out.bad {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .small {
    font-size: var(--t1);
  }
</style>
