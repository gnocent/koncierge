<script lang="ts">
  // The fields of the messages judged: each with its type, how many messages have it (a bar), the partial ones in blue unless the documents vary by nature.
  import type { Message, Structure } from '../../lib/api/messages';
  import { num } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { FIELDS_SHOWN, formFields } from '../../pages/messages/read/formFields';

  let { items, structure, unreadable }: { items: Message[]; structure: Structure | undefined; unreadable: (m: Message) => boolean } = $props();

  const all = $derived(formFields(items, structure, unreadable));
  const shown = $derived(all.fields.slice(0, FIELDS_SHOWN));
  const more = $derived(all.fields.length - shown.length);
  const genre = (g: string) => t(`mread.genre.${g}` as Key);
  const types = (f: (typeof shown)[number]) => (f.types.length === 1 ? genre(f.types[0].genre) : f.types.map((x) => t('mread.form.type', { genre: genre(x.genre), n: num(x.n) })).join(', '));
</script>

{#if shown.length}
  <ul class="fields" data-testid="messages-form-fields">
    {#each shown as f (f.field)}
      {@const partial = f.present < all.total}
      <li data-testid="messages-form-field" class:partial={partial && !all.varied}>
        <span class="head"><b class="name">{f.field}</b><span class="n">{partial ? t('mread.form.of', { n: num(f.present), total: num(all.total) }) : num(f.present)}</span></span>
        <span class="bar" role="img" aria-label={t('mread.form.of', { n: f.present, total: all.total })}><i style:width={`${(f.present / all.total) * 100}%`}></i></span>
        <span class="type muted">{types(f)}</span>
      </li>
    {/each}
  </ul>
  {#if more > 0}<p class="muted more" data-testid="messages-form-more">{tn('mread.form.more', more)}</p>{/if}
{/if}

<style>
  .fields {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(13rem, 1fr));
    gap: var(--s2) var(--s4);
    margin: var(--s2) 0 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  .head {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .n {
    white-space: nowrap;
  }
  .partial .n {
    color: var(--accent);
    font-weight: 600;
  }
  .bar {
    display: block;
    height: 6px;
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--muted) 22%, transparent);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
    background: linear-gradient(90deg, color-mix(in srgb, var(--muted) 70%, transparent), var(--muted));
  }
  .partial .bar i {
    background: linear-gradient(90deg, color-mix(in srgb, var(--accent) 60%, transparent), var(--accent));
  }
  .type,
  .more {
    margin: 0;
    font-size: var(--t1);
  }
  .more {
    margin-top: var(--s2);
  }
</style>
