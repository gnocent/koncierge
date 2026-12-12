<script lang="ts">
  // The schemas that the headers of the messages went over: an identifier, how many, and (from the messages kept) its subject and version.
  import type { Message, ReadStats } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let { stats, items, onpick, full }: { stats: ReadStats; items: Message[]; onpick: (id: number | 'none') => void; full: boolean } = $props();

  // What the messages kept say of an identifier: where the registry places it. The others have the number alone.
  const known = $derived.by(() => {
    const by = new Map<number, { subject?: string; version?: number }>();
    for (const m of items) if (m.value.schema) by.set(m.value.schema.id, { subject: m.value.schema.subject, version: m.value.schema.version });
    return by;
  });
  const newest = $derived.by(() => {
    const top = new Map<string, number>();
    for (const v of known.values()) if (v.subject && v.version !== undefined) top.set(v.subject, Math.max(top.get(v.subject) ?? 0, v.version));
    return top;
  });
  const old = (id: number) => {
    const k = known.get(id);
    return !!k?.subject && k.version !== undefined && k.version < (newest.get(k.subject) ?? 0);
  };
  const invalid = $derived(items.filter((m) => m.invalid_json).length);
</script>

<div class="schemas" data-testid="schema-counts">
  {#if stats.schemas_masked || !stats.schemas}
    <p class="muted small" data-testid="schema-counts-masked">{t('messages.stats.schemas.masked')}</p>
  {:else}
    <ul>
      {#each stats.schemas.ids as s (s.id)}
        {@const k = known.get(s.id)}
        <li data-testid={`schema-count-${s.id}`}>
          <button type="button" disabled={full} onclick={() => onpick(s.id)} data-testid={`schema-pick-${s.id}`}>#{s.id}</button>
          <b>{num(s.count)}</b> {tn('messages.stats.schemas.messages', s.count)}
          {#if k?.subject}<span class="muted">· {t('messages.stats.schemas.subject', { subject: k.subject, version: k.version ?? '?' })}{old(s.id) ? `, ${t('messages.markOld')}` : ''}</span>{/if}
        </li>
      {/each}
      {#if stats.schemas.none > 0}
        <li data-testid="schema-none">
          <button type="button" disabled={full} onclick={() => onpick('none')} data-testid="schema-pick-none">{t('messages.stats.schemas.none')}</button>
          <b>{num(stats.schemas.none)}</b>
          {#if invalid > 0}<span class="muted">· {tn('messages.stats.schemas.invalid', invalid)}</span>{/if}
        </li>
      {/if}
      {#if (stats.schemas.other ?? 0) > 0}
        <li class="muted" data-testid="schema-other">{tn('messages.stats.schemas.other', stats.schemas.other ?? 0)}</li>
      {/if}
    </ul>
  {/if}
</div>

<style>
  ul {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
  }
  li button {
    padding: 0 var(--s2);
    font-weight: 600;
    font-size: var(--t1);
    font-family: var(--mono);
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
</style>
