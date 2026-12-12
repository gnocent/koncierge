<script lang="ts">
  // The two sub-views of a subject that show its schema: Version (the text of the one chosen, and the schemas it refers to) and
  // Difference (the same blocks, plus the one to compare it with: what changed in the content, then the text line by line).
  // With "aucune", the Difference shows the text. The versions are chosen by blocks; the ones deleted softly stay in view.
  import Blocks, { type Choice } from '../Blocks.svelte';
  import SchemaDiff from '../SchemaDiff.svelte';
  import SchemaChanges from './SchemaChanges.svelte';
  import type { SchemaSubject, SchemaVersion } from '../../lib/api';
  import { t } from '../../lib/i18n';

  let {
    cluster,
    detail,
    view,
    choices,
    compares,
    current,
    comparing,
    here,
    there,
    softly,
    error,
    referenceHref,
    onpick,
    oncompare,
    ontest,
  }: {
    cluster: string;
    detail: SchemaSubject;
    view: 'version' | 'diff';
    choices: Choice<number>[];
    compares: Choice<number>[];
    current: number | undefined;
    comparing: number | undefined;
    here: SchemaVersion | null;
    there: SchemaVersion | null;
    softly: Set<number>;
    error: string;
    referenceHref: (subject: string, version: number) => string;
    onpick: (n: number) => void;
    oncompare: (n: number) => void;
    ontest: () => void;
  } = $props();

  // One version only: there is nothing to compare, and the sub-view says why.
  const single = $derived(detail.versions.length <= 1);
</script>

<div class="choices">
  <Blocks label={t('schemas.versions')} {choices} value={current} onchange={onpick} name="schema-version" />
  {#if view === 'diff' && !single}
    <Blocks label={t('schemas.compare')} choices={compares} value={comparing ?? 0} onchange={oncompare} name="schema-compare" />
  {/if}
</div>
{#if view === 'diff' && single}
  <p class="muted" data-testid="schema-single">{t('sreg.single')}</p>
{/if}

{#if error && !here}
  <p data-testid="schema-error"><strong>{t('common.error', { msg: error })}</strong></p>
{:else if !here}
  <p class="muted loading">{t('common.loading')}</p>
{:else}
  <p class="muted small" data-testid="schema-id">{t('schemas.id', { id: here.id })}{#if softly.has(here.version)}<span class="badge off" data-testid="schema-version-deleted">{t('schemas.deleted.version')}</span>{/if}</p>
  <div class="refs" data-testid="schema-refs">
    <h3>{t('schemas.refs')}</h3>
    {#if here.references?.length}
      <ul>
        {#each here.references as ref (ref.name)}
          <li data-testid="schema-ref">
            <span class="mono">{ref.name}</span> →
            <a class="mono" href={referenceHref(ref.subject, ref.version)} data-testid="schema-ref-open">{ref.subject}</a>
            <span class="muted">{t('schemas.refs.at', { v: ref.version })}</span>
          </li>
        {/each}
      </ul>
    {:else}
      <p class="muted small">{t('schemas.refs.none')}</p>
    {/if}
  </div>
  {#if comparing !== undefined}
    <SchemaChanges {cluster} subject={detail.subject} from={comparing} to={here.version} level={detail.level.effective} {ontest} />
    <h3 class="lines">{t('sreg.diff.lines')}</h3>
    {#if there}<SchemaDiff from={there} to={here} />{:else}<p class="muted loading">{t('common.loading')}</p>{/if}
  {:else}
    {#if view === 'diff' && !single}<p class="muted small" data-testid="schema-compare-pick">{t('sreg.compare.pick', { v: here.version })}</p>{/if}
    <pre class="code mono" data-testid="schema-text">{here.formatted}</pre>
  {/if}
{/if}

<style>
  .small {
    font-size: var(--t1);
  }
  .badge.off {
    margin-left: var(--s1);
    border-style: dashed;
    color: var(--muted);
  }
  .choices {
    display: grid;
    gap: var(--s2);
    margin-bottom: var(--s2);
  }
  .lines {
    margin: var(--s3) 0 0;
    font-size: var(--t1);
  }
  .refs h3 {
    margin: var(--s1) 0 var(--s1);
    font-size: var(--t1);
  }
  .refs ul {
    margin: 0 0 var(--s1);
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  .refs p {
    margin: 0 0 var(--s1);
  }
  .code {
    max-height: 34rem;
    margin: var(--s1) 0 0;
    overflow: auto;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well);
    font-size: var(--t1);
    line-height: 1.45;
    white-space: pre;
  }
</style>
