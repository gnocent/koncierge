<script lang="ts">
  // What is said of a topic in Koncierge, not by Kafka: a description and tags.
  // The operators of the cluster edit them, everybody else reads. The tags take
  // you to the topics that carry them.
  import { untrack } from 'svelte';
  import { api } from '../lib/api';
  import { t } from '../lib/i18n';

  let {
    cluster,
    topic,
    description,
    tags,
    editable,
    tagHref,
    onsaved,
    begun = false,
    onclose,
  }: {
    cluster: string;
    topic: string;
    description: string;
    tags: string[];
    editable: boolean;
    tagHref: (tag: string) => string;
    /** The entry as the server kept it. */
    onsaved: (e: { description: string; tags: string[] }) => void;
    /** The form is open from the start: the caller has its own link to write. */
    begun?: boolean;
    /** The form is left, saved or not. */
    onclose?: () => void;
  } = $props();

  let editing = $state(false);
  let draft = $state('');
  let draftTags = $state('');
  let busy = $state(false);
  let failure = $state('');

  function begin() {
    draft = description;
    draftTags = tags.join(' ');
    failure = '';
    editing = true;
  }

  if (untrack(() => begun)) begin();

  async function save(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    failure = '';
    try {
      const kept = await api.saveCatalog(cluster, topic, { description: draft, tags: draftTags.split(/[\s,]+/).filter(Boolean) });
      onsaved({ description: kept.description, tags: kept.tags });
      editing = false;
      onclose?.();
    } catch (err) {
      failure = (err as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<section class="panel catalog" aria-label={t('catalog.title')} data-testid="topic-catalog">
  {#if editing}
    <form onsubmit={save} data-testid="catalog-form">
      <label>
        {t('catalog.description')}
        <textarea rows="3" maxlength="2000" bind:value={draft} data-testid="catalog-description-input"></textarea>
      </label>
      <label>
        {t('catalog.tags')}
        <input type="text" autocomplete="off" spellcheck="false" placeholder="pii sales" bind:value={draftTags} data-testid="catalog-tags-input" />
        <span class="hint">{t('catalog.tagsHelp')}</span>
      </label>
      <div class="buttons">
        <button type="submit" disabled={busy} data-testid="catalog-save">{t('common.save')}</button>
        <button type="button" disabled={busy} onclick={() => { editing = false; onclose?.(); }} data-testid="catalog-cancel">{t('catalog.cancel')}</button>
      </div>
      {#if failure}<p class="banner warn" role="alert" data-testid="catalog-error">{failure}</p>{/if}
    </form>
  {:else}
    <div class="read">
      {#if description}
        <p class="desc" data-testid="catalog-description">{description}</p>
      {:else}
        <p class="desc muted" data-testid="catalog-empty">{t('catalog.empty')}</p>
      {/if}
      {#if tags.length}
        <ul class="tags" aria-label={t('catalog.tags')} data-testid="catalog-tags">
          {#each tags as tag (tag)}
            <li><a href={tagHref(tag)} data-testid={`catalog-tag-${tag}`}>{tag}</a></li>
          {/each}
        </ul>
      {/if}
      {#if editable}
        <button type="button" class="act" onclick={begin} data-testid="catalog-edit">{description || tags.length ? t('catalog.edit') : t('catalog.describe')}</button>
      {/if}
    </div>
  {/if}
</section>

<style>
  .catalog {
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
  }
  .read {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
  }
  .desc {
    flex: 1 1 24rem;
    margin: 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .tags {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .tags a {
    display: inline-block;
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    font-size: var(--t1);
  }
  form {
    display: grid;
    gap: var(--s2);
  }
  label {
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  textarea,
  input {
    width: 100%;
    font-family: inherit;
    font-size: var(--t2);
    color: var(--text);
  }
  .hint {
    font-size: var(--t1);
  }
  .buttons {
    display: flex;
    gap: var(--s2);
  }
</style>
