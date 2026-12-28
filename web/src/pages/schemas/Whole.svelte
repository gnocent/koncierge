<script lang="ts">
  // The whole of one version: its fields in the order of the schema, and beside them who uses the subject and what it imports.
  import SchemaUsageView from '../../components/schemas/SchemaUsage.svelte';
  import UsageFlow from '../../components/schemas/UsageFlow.svelte';
  import type { SchemaUsage, SchemaVersion } from '../../lib/api';
  import { t } from '../../lib/i18n';

  let { version, deleted, error, usage, usageError, base, referenceHref }: {
    /** Null until it is read. */
    version: SchemaVersion | null;
    deleted: boolean;
    error: string;
    usage?: SchemaUsage;
    usageError?: string;
    base: string;
    referenceHref: (subject: string, version: number) => string;
  } = $props();
</script>

<div class="whole">
  <section class="fields">
    {#if error && !version}
      <p data-testid="schema-error"><strong>{t('common.error', { msg: error })}</strong></p>
    {:else if !version}
      <p class="muted loading">{t('common.loading')}</p>
    {:else}
      <h3>v{version.version} <span class="muted">{t('schemas.id', { id: version.id })}</span>{#if deleted}<span class="badge off">{t('schemas.deleted.version')}</span>{/if}</h3>
      {#if version.fields?.length}
        <ul>
          {#each version.fields as f (f.path)}
            <li><b>{f.path}</b><span class="type">{f.type}</span>{#if f.default !== undefined}<span class="muted">= {f.default}</span>{/if}</li>
          {/each}
        </ul>
      {:else}
        <p class="muted">{t('sch.whole.noFields')}</p>
      {/if}
      <div data-testid="schema-refs">
        <h3>{t('sch.whole.imports')}</h3>
        {#if version.references?.length}
          <ul class="refs">
            {#each version.references as ref (ref.name)}
              <li data-testid="schema-ref">
                <span class="mono">{ref.name}</span> →
                <a class="mono" href={referenceHref(ref.subject, ref.version)} data-testid="schema-ref-open">{ref.subject}</a>
                <span class="muted">{t('schemas.refs.at', { v: ref.version })}</span>
              </li>
            {/each}
          </ul>
        {:else}
          <p class="muted">{t('schemas.refs.none')}</p>
        {/if}
      </div>
    {/if}
  </section>
  <section>
    {#if usage}
      <UsageFlow {usage} {base} />
      <SchemaUsageView {usage} {base} />
    {:else if usageError}
      <p data-testid="schema-error"><strong>{t('common.error', { msg: usageError })}</strong></p>
    {:else}
      <p class="muted loading">{t('common.loading')}</p>
    {/if}
  </section>
</div>

<style>
  .whole {
    display: grid;
    grid-template-columns: minmax(0, 2fr) minmax(0, 3fr);
    gap: var(--s4);
    padding: var(--s2) var(--s3);
  }
  @media (max-width: 900px) {
    .whole {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  section {
    min-width: 0;
  }
  h3 {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s2);
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t3);
    font-weight: 600;
  }
  h3 .muted {
    font-size: var(--t1);
    font-weight: 400;
  }
  .badge.off {
    border-style: dashed;
    color: var(--muted);
    font-size: var(--t1);
  }
  ul {
    max-height: 30rem;
    margin: 0 0 var(--s2);
    padding: 0;
    overflow: auto;
    list-style: none;
    font-size: var(--t1);
  }
  li {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s2);
    padding: var(--s1) 0;
    border-bottom: 1px solid var(--border);
    overflow-wrap: anywhere;
  }
  .type {
    margin-left: auto;
    color: var(--muted);
    text-align: right;
  }
  .refs {
    max-height: none;
  }
  p {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
</style>
