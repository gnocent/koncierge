<script lang="ts">
  // The sheet of a resource of the flow, in the column of the right of Security: who may reach it (the principals and their rights),
  // through which operations (the flow, already read) and with how many denials, and the ways to the screens of that resource.
  // `id` is what follows `r:` in the address: `<type>:<pattern>:<name>`, or `<type>:named` for the exact names the flow folds.
  import Rights from '../Rights.svelte';
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import SecurityState from '../SecurityState.svelte';
  import type { SecurityAccess, SecurityFlow } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tk, tn } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';

  let {
    id,
    flow,
    access,
    base,
    principalHref,
    filteredHref,
  }: {
    id: string;
    flow: SecurityFlow | null;
    access: SecurityAccess | null;
    base: string;
    principalHref: (p: string) => string;
    /** The table of the ACLs of this resource. */
    filteredHref: string;
  } = $props();

  const parts = $derived.by(() => {
    const [type = '', rest = ''] = [id.slice(0, id.indexOf(':')), id.slice(id.indexOf(':') + 1)];
    if (rest === 'named') return { type, pattern: 'named', name: '' };
    const i = rest.indexOf(':');
    return { type, pattern: rest.slice(0, i), name: rest.slice(i + 1) };
  });
  const named = $derived(parts.pattern === 'named');
  const title = $derived(named ? tk(`security.flow.named.${parts.type}`, { n: flow?.resources.find((r) => r.id === `r:${id}`)?.names ?? 0, type: parts.type }, t('security.flow.named.other', { n: flow?.resources.find((r) => r.id === `r:${id}`)?.names ?? 0, type: parts.type })) : `${parts.type}:${parts.name}${parts.pattern === 'prefixed' ? '*' : ''}`);
  const node = $derived(flow?.resources.find((r) => r.id === `r:${id}`));
  // The operations that reach it, from the ribbons already read.
  const ops = $derived((flow?.links ?? []).filter((l) => l.to === `r:${id}`).sort((a, b) => b.count - a.count));
  const exact = $derived(!named && parts.pattern === 'literal' && parts.name !== '*');
  const resource = $derived(access?.resource);

  // The table of the ACLs stays on the screen of Security (« In this screen »); the other ways leave it (« Open »).
  const ici = $derived<Entree[]>([{ key: 'table', picto: 'configuration', label: t('security.ribbon.table'), href: filteredHref, testid: 'resource-sheet-table' }]);
  const ouvrir = $derived<Entree[]>([
    ...(parts.type === 'topic'
      ? [
          { key: 'topics', picto: 'cylinder' as const, label: t('security.resource.topics'), href: href(`${base}/org`, { tab: 'topics', q: exact ? parts.name : undefined }), testid: 'resource-sheet-topics' },
          ...(exact ? [{ key: 'topic-settings', picto: 'cylinder' as const, label: t('security.resource.topicSettings'), href: href(`${base}/t/${enc(parts.name)}`, { tab: 'config' }), testid: 'resource-sheet-topic-settings' }] : []),
        ]
      : parts.type === 'group'
        ? [{ key: 'groups', picto: 'people' as const, label: t('security.resource.groups'), href: href(`${base}/org`, { tab: 'groups', q: exact ? parts.name : undefined }), testid: 'resource-sheet-groups' }]
        : parts.type === 'cluster'
          ? [{ key: 'brokers', picto: 'broker' as const, label: t('security.sheet.brokers'), href: base, testid: 'resource-sheet-brokers' }]
          : []),
    { key: 'journal', picto: 'journal', label: t('security.sheet.journal'), href: `${base}/journal`, testid: 'resource-sheet-journal' },
  ]);
</script>

<div data-testid="resource-sheet" data-resource={id}>
  <h2 class="head mono" data-testid="resource-sheet-name">{title}</h2>
  {#if node}
    <p class="muted small" data-testid="resource-sheet-facts">{tn('security.resource.acls', node.count)}{#if node.denies} · {t('security.flow.denies', { n: num(node.denies) })}{/if}{#if node.broad} · {t('security.flow.broad', { n: num(node.broad) })}{/if}</p>
  {/if}
  <h3>{t('security.resource.operations')}</h3>
  <ul class="ops" data-testid="resource-sheet-operations">
    {#each ops as l (l.from)}
      <li data-op={l.from.slice(2)}><span class="mono">{l.from.slice(2)}</span> <span class="muted small">{tn('security.resource.acls', l.count)}{#if l.denies} · {t('security.flow.denies', { n: num(l.denies) })}{/if}</span></li>
    {:else}
      <li class="muted">{t('security.resource.noOperation')}</li>
    {/each}
  </ul>
  <h3>{t('security.resource.who')}</h3>
  {#if named}
    <p class="muted small" data-testid="resource-sheet-named">{t('security.resource.named')}</p>
  {:else if access}
    <SecurityState state={access.state} message={access.message} />
    {#if resource}
      {#if resource.no_acl}
        <p class="muted small" data-testid="resource-sheet-noacl">{t('security.resource.noAcl')}</p>
      {:else}
        <ul class="who" data-testid="resource-sheet-principals">
          {#each resource.principals as p (p.principal)}
            <li data-principal={p.principal}>
              <a class="mono" href={principalHref(p.principal)} data-testid="resource-sheet-principal">{p.principal}</a>
              <Rights rights={p.rights} />
            </li>
          {/each}
        </ul>
        {#if access.truncated}<p class="muted small">{t('security.truncated', { n: resource.principals.length, total: access.total })}</p>{/if}
      {/if}
    {/if}
  {/if}
  <div class="go"><ObjectMenu {ici} {ouvrir} cle={`r:${id}`} titre={`${title} · ${t('security.menu.resource')}`} testid="resource-sheet-menu" /></div>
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
  .ops,
  .who {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .who li {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s1) 0;
    overflow-wrap: anywhere;
  }
  .go {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-top: var(--s3);
  }
</style>
