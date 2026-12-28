<script lang="ts">
  // The text of a schema: line by line between two versions, else laid out, with a button that copies it. The arrows step each side.
  import SchemaDiff from '../../components/SchemaDiff.svelte';
  import type { SchemaVersion } from '../../lib/api';
  import { copyText } from '../../lib/clipboard';
  import { t } from '../../lib/i18n';
  import type { Compared } from './fields';

  let { version, older, lines, deleted, error, pair, onside }: {
    /** Null until it is read. */
    version: SchemaVersion | null;
    older: SchemaVersion | null;
    /** The two versions are compared, not one read. */
    lines: boolean;
    deleted: boolean;
    error: string;
    pair: Compared;
    onside: (side: 'old' | 'new', version: number) => void;
  } = $props();

  let copied = $state(0);
  const sides = $derived(pair.from === undefined ? [] : ([['old', pair.from, pair.older], ['new', pair.to, pair.newer]] as const));
  async function copy() {
    if (version && (await copyText(version.formatted))) copied = version.version;
  }
</script>

<div class="text">
  <div class="bar">
    {#each sides as [side, n, step] (side)}
      <span>
        <button type="button" class="step" disabled={step.prev === undefined} aria-label={t(side === 'old' ? 'sch.diff.older' : 'sch.diff.newer')} data-testid={`schema-${side}-prev`} onclick={() => step.prev !== undefined && onside(side, step.prev)}>‹</button>
        <b>v{n}</b>
        <button type="button" class="step" disabled={step.next === undefined} aria-label={t(side === 'old' ? 'sch.diff.olderNext' : 'sch.diff.newerNext')} data-testid={`schema-${side}-next`} onclick={() => step.next !== undefined && onside(side, step.next)}>›</button>
      </span>
    {/each}
    {#if version}
      <span class="muted small">{t('schemas.id', { id: version.id })}</span>
      {#if deleted}<span class="badge off">{t('schemas.deleted.version')}</span>{/if}
      <button type="button" class="act sm copy" onclick={copy}>{t(copied === version.version ? 'sch.text.copied' : 'sch.text.copy')}</button>
    {/if}
  </div>
  {#if error && !version}
    <p data-testid="schema-error"><strong>{t('common.error', { msg: error })}</strong></p>
  {:else if !version || (lines && !older)}
    <p class="muted loading">{t('common.loading')}</p>
  {:else if lines && older}
    <SchemaDiff from={older} to={version} />
  {:else}
    <pre class="mono" data-testid="schema-text">{version.formatted}</pre>
  {/if}
</div>

<style>
  .text {
    padding: var(--s2) var(--s3);
  }
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s4);
  }
  .bar span {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .step {
    min-width: 32px;
    min-height: 32px;
  }
  .copy {
    margin-left: auto;
  }
  .small {
    font-size: var(--t1);
  }
  .badge.off {
    border-style: dashed;
    color: var(--muted);
  }
  pre {
    max-height: 34rem;
    margin: var(--s2) 0 0;
    overflow: auto;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well);
    font-size: var(--t1);
    line-height: 1.45;
  }
</style>
