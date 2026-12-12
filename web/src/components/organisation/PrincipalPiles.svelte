<script lang="ts">
  // The rights of a principal as piles (v34, SE-5): one chip per pattern of resource, with what it may do there, what is denied
  // (here or by another pattern) and what the pattern covers; above, the split of the patterns by type of resource. The table is the other view.
  import type { PatternAccess } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { principalPiles } from '../../lib/principalPiles';

  let { patterns, topicOrGroup }: { patterns: PatternAccess[]; topicOrGroup: (a: { resource_type: string; pattern: string; name: string }) => string | null } = $props();

  const piles = $derived(principalPiles(patterns));
  const coversWords = (type: string, n: number) => (type === 'group' ? tn('security.covers.group', n) : tn('security.covers.topic', n));
  const pageOf = (id: string) => {
    const p = patterns.find((x) => `${x.resource_type}:${x.pattern}:${x.name}` === id);
    return p ? topicOrGroup(p) : null;
  };
</script>

<div data-testid="principal-piles">
  {#if piles.piles.length === 0}
    <p class="muted none" data-testid="principal-piles-none">{t('security.principal.none')}</p>
  {:else}
    <ul class="types" data-testid="principal-piles-types">
      {#each piles.byType as s (s.type)}
        <li data-type={s.type} data-piles={s.piles} data-denied={s.denied}>
          <span class="mono">{s.type}</span>
          <span class="bar"><i style:width="{Math.max(3, s.share)}%"></i></span>
          <b>{s.piles}</b>
          {#if s.denied}<span class="no">✕ {s.denied}</span>{/if}
        </li>
      {/each}
    </ul>
    <ul class="piles">
      {#each piles.piles as p (p.id)}
        {@const page = pageOf(p.id)}
        <li class="pile" class:cut={p.denied.length > 0 || p.deniedElsewhere > 0} data-testid="principal-pile" data-id={p.id} data-resource={p.type} data-pattern={p.pattern} data-name={p.name}>
          <span class="top">
            <span class="mono type">{p.type}</span>
            {#if page}<a class="mono name" href={page} data-testid="principal-pile-resource">{p.name}</a>{:else}<span class="mono name">{p.name}</span>{/if}
            {#if p.pattern === 'prefixed'}<span class="badge">{t('security.prefixed')}</span>{/if}
          </span>
          <span class="ops">
            {#each p.allowed as o (o)}<span class="chip ok" data-op={o} data-effect="allow">✓ {o}</span>{/each}
            {#each p.denied as o (o)}<span class="chip bad" data-op={o} data-effect="deny" data-testid="principal-pile-denied">✕ {o}</span>{/each}
          </span>
          {#if p.deniedElsewhere > 0}<span class="small bad-ink" data-testid="principal-pile-elsewhere" data-count={p.deniedElsewhere}>{t('security.principal.piles.elsewhere', { n: num(p.deniedElsewhere) })}</span>{/if}
          {#if p.covers !== null}<span class="small muted" data-testid="principal-pile-covers" data-count={p.covers}>{p.covers ? coversWords(p.type, p.covers) : t('security.principal.coversNone')}</span>{/if}
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .small {
    font-size: var(--t1);
  }
  .none {
    padding: var(--s2);
  }
  .types,
  .piles {
    margin: var(--s2) 0;
    padding: 0;
    list-style: none;
  }
  .types li {
    display: flex;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .types .mono {
    width: 9ch;
    flex: none;
  }
  .bar {
    display: block;
    flex: 1;
    height: 6px;
    border-radius: var(--r1);
    background: var(--border);
  }
  .bar i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
    background: var(--accent);
  }
  .no,
  .bad-ink {
    color: var(--bad-ink);
  }
  .piles {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .pile {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s2);
    border: 1px solid var(--border);
    border-left: 3px solid var(--ok);
    border-radius: var(--r1);
  }
  .pile.cut {
    border-left-color: var(--bad);
  }
  .top {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s2);
  }
  .type {
    color: var(--muted);
    font-size: var(--t1);
  }
  .name {
    overflow-wrap: anywhere;
  }
  .ops {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .chip {
    padding: 0 var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    font-size: var(--t1);
  }
  .chip.ok {
    color: var(--ok-ink);
  }
  .chip.bad {
    color: var(--bad-ink);
  }
</style>
