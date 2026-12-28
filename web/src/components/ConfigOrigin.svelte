<script lang="ts">
  // What a line of the configuration unfolds: the description of the setting and where its value comes from, the chain
  // that Kafka applies from the override to the default, and what the value would be without the override.
  import type { ConfigEntry, ConfigLink } from '../lib/api';
  import { t, tk } from '../lib/i18n';
  import { readableText } from '../lib/configReadable';

  let { entry, stale = false, bare = false, nodoc = false }: { entry: ConfigEntry; stale?: boolean; /** Its own identifier is left to the table that shows it beside. */ bare?: boolean; /** The description is said elsewhere. */ nodoc?: boolean } = $props();

  const doc = $derived(nodoc ? '' : tk(`configdoc.${entry.key}`, {}, ''));
  const chain = $derived(entry.synonyms ?? []);
  const label = (s: string) => tk(`config.source.${s}`, {}, s);
  const shown = (l: ConfigLink) => readableText(l.readable, l.name) || l.value;
  const inherited = $derived(entry.inherited);
</script>

<div class="origin" class:bare data-testid={bare ? undefined : `config-origin-${entry.key}`}>
  {#if doc}<p class="doc" data-testid={`config-doc-${entry.key}`}>{doc}</p>{/if}
  {#if entry.sensitive}
    <p class="muted">{t('config.origin.sensitive')}</p>
  {:else if chain.length}
    <ol class="chain" aria-label={t('config.origin.title')}>
      {#each chain as l, i (i)}
        <li data-testid={`config-chain-${entry.key}-${i + 1}`}>
          <span class="n">{i + 1}</span>
          {#if bare}
            <!-- In the narrow column: who says it and what it gives on one line, what is written under it. -->
            <span class="what">{label(l.source)}</span>
            <span class="val">{shown(l)}{i === 0 ? ` · ${t('config.origin.inForce')}` : ''}</span>
            <code class="raw">{l.name} = {l.value}</code>
          {:else}
            <span class="what">{label(l.source)} · <code>{l.name} = {l.value}</code></span>
            <span class="val">{shown(l)}{i === 0 ? ` · ${t('config.origin.inForce')}` : ''}</span>
          {/if}
        </li>
      {/each}
    </ol>
    {#if inherited}
      <p class="without" data-testid={`config-without-${entry.key}`}>{t('config.origin.without', { value: shown(inherited), name: inherited.name, raw: inherited.value, source: label(inherited.source) })}</p>
    {/if}
  {:else if stale}
    <p class="muted" data-testid={`config-origin-later-${entry.key}`}>{t('config.origin.later')}</p>
  {:else}
    <p class="muted">{t('config.origin.none')}</p>
  {/if}
</div>

<style>
  .origin {
    display: grid;
    gap: var(--s1);
    padding: var(--s1) var(--s2) var(--s2) var(--s3);
    border-bottom: 1px solid var(--tile-border);
    background: var(--layer);
    font-size: var(--t1);
    font-weight: 400;
    color: var(--text);
    min-width: 0;
  }
  p {
    margin: 0;
    line-height: 1.4;
    overflow-wrap: anywhere;
  }
  .chain {
    display: grid;
    gap: var(--s1);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: grid;
    grid-template-columns: 1.2rem minmax(0, 2fr) minmax(0, 1fr);
    gap: 0 var(--s2);
    align-items: baseline;
  }
  .n {
    color: var(--muted);
    text-align: right;
  }
  .what,
  .val {
    overflow-wrap: anywhere;
  }
  code {
    font-family: var(--mono);
    font-size: var(--t1);
  }
  /* The column is already a box of its own: no grey one inside it. */
  .origin.bare {
    padding: 0;
    border: none;
    background: none;
  }
  .bare li {
    grid-template-columns: 1.2rem minmax(0, 1fr) auto;
  }
  .bare .val {
    text-align: right;
  }
  .raw {
    grid-column: 2 / -1;
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .without {
    color: var(--muted);
  }
</style>
