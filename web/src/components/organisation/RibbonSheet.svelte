<script lang="ts">
  // The sheet of a ribbon of the flow, in the column of the right of Security: the ACLs that go through it, gathered by what is at the
  // other end (the resource for a principal's ribbon, the principal for a resource's), and the way to see them in the table. Without
  // `link`, the sheet of the principals the flow folds in "N other principals".
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import SecurityState from '../SecurityState.svelte';
  import type { ACL, SecurityFlow, SecurityPage } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { aclText } from '../../lib/security';

  let {
    link,
    flow,
    acls,
    tableHref,
    principalHref,
  }: {
    /** `<from>|<to>`: the identifiers of the two nodes; null for the folded principals. */
    link: string | null;
    flow: SecurityFlow | null;
    /** The ACLs of the ribbon, as the server reads them (null: not read yet). */
    acls: SecurityPage<ACL> | null;
    tableHref: string;
    principalHref: (p: string) => string;
  } = $props();

  const ends = $derived(link === null ? null : { from: link.slice(0, link.indexOf('|')), to: link.slice(link.indexOf('|') + 1) });
  const found = $derived(ends && flow ? flow.links.find((l) => l.from === ends.from && l.to === ends.to) : undefined);
  const nameOf = (id: string) => {
    const n = [...(flow?.principals ?? []), ...(flow?.operations ?? []), ...(flow?.resources ?? [])].find((x) => x.id === id);
    if (n?.kind === 'others') return t('security.flow.others', { n: num(n.names ?? 0) });
    if (n?.kind === 'named') return `${n.resource_type}: ${tn('security.resource.names', n.names ?? 0)}`;
    if (n?.kind === 'resource') return `${n.resource_type}:${n.name}`;
    return n?.name ?? id;
  };
  const others = $derived(flow?.principals.find((p) => p.id === 'p:others'));
  // Gathered by the other end of the ribbon: what a principal's ribbon reaches, who a resource's ribbon is for.
  const groups = $derived.by(() => {
    const by = new Map<string, { key: string; principal: string | null; allow: number; deny: number; acls: ACL[] }>();
    for (const a of acls?.items ?? []) {
      const byResource = ends?.from.startsWith('p:');
      const key = byResource ? `${a.resource_type}:${a.pattern === 'prefixed' ? `${a.name}*` : a.name}` : a.principal;
      const g = by.get(key) ?? { key, principal: byResource ? null : a.principal, allow: 0, deny: 0, acls: [] };
      g[a.permission]++;
      g.acls.push(a);
      by.set(key, g);
    }
    return [...by.values()];
  });

  // The table of its ACLs stays on the screen of Security (« In this screen »); the ribbon has no key; the sheet of the folded principals is the node p:others.
  const ici = $derived<Entree[]>([{ key: 'table', picto: 'configuration', label: t('security.ribbon.table'), href: tableHref, testid: 'ribbon-sheet-table' }]);
</script>

<div data-testid="ribbon-sheet" data-link={link ?? 'others'}>
  {#if ends}
    <h2 class="head" data-testid="ribbon-sheet-title"><span class="mono">{nameOf(ends.from)}</span> → <span class="mono">{nameOf(ends.to)}</span></h2>
    {#if found}
      <p class="muted small" data-testid="ribbon-sheet-facts">{tn('security.resource.acls', found.count)}{#if found.denies} · {t('security.flow.denies', { n: num(found.denies) })}{/if}{#if found.broad} · {t('security.flow.broad', { n: num(found.broad) })}{/if}</p>
    {:else}
      <p class="muted" data-testid="ribbon-sheet-gone">{t('security.ribbon.gone')}</p>
    {/if}
    {#if acls}
      <SecurityState state={acls.state} message={acls.message} />
      <h3>{t('security.ribbon.groups')}</h3>
      <ul class="groups" data-testid="ribbon-sheet-groups">
        {#each groups as g (g.key)}
          <li data-group={g.key}>
            {#if g.principal}<a class="mono" href={principalHref(g.principal)}>{g.key}</a>{:else}<span class="mono">{g.key}</span>{/if}
            <span class="muted small">{#if g.allow}{t('security.ribbon.allow', { n: num(g.allow) })}{/if}{#if g.allow && g.deny} · {/if}{#if g.deny}{t('security.flow.denies', { n: num(g.deny) })}{/if}</span>
            <ul>
              {#each g.acls.slice(0, 5) as a, i (i)}<li class="small mono">{aclText(a)}</li>{/each}
              {#if g.acls.length > 5}<li class="muted small">{t('security.covers.more', { n: num(g.acls.length - 5) })}</li>{/if}
            </ul>
          </li>
        {/each}
      </ul>
      {#if acls.total > acls.items.length}<p class="muted small">{t('security.truncated', { n: acls.items.length, total: num(acls.total) })}</p>{/if}
    {/if}
  {:else}
    <h2 class="head" data-testid="ribbon-sheet-title">{t('security.flow.others', { n: num(others?.names ?? 0) })}</h2>
    <p class="muted small" data-testid="ribbon-sheet-others">{t('security.ribbon.others', { n: num(others?.names ?? 0), acls: num(others?.count ?? 0) })}</p>
  {/if}
  <div class="go"><ObjectMenu {ici} cle={link === null ? 'p:others' : undefined} titre={ends ? `${nameOf(ends.from)} → ${nameOf(ends.to)} · ${t('security.menu.ribbon')}` : t('security.flow.others', { n: num(others?.names ?? 0) })} testid="ribbon-sheet-menu" /></div>
</div>

<style>
  .head {
    margin: var(--s2) 0;
    font-size: var(--t3);
    overflow-wrap: anywhere;
  }
  h3 {
    margin: var(--s3) 0 var(--s1);
    font-size: var(--t2);
  }
  .small {
    font-size: var(--t1);
  }
  .groups,
  .groups ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .groups > li {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s2) 0;
    border-bottom: 1px solid var(--border);
    overflow-wrap: anywhere;
  }
  .go {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-top: var(--s3);
  }
</style>
