<script lang="ts">
  import Around from '../../../components/frame/Around.svelte';
  import See from '../../../components/frame/See.svelte';
  import Ways from '../../../components/frame/Ways.svelte';
  // What is chosen, at the right: a row of topics or another resource (who has what, with the ACL that decides), or the settings of the
  // authorizer. A right that is not read is said so: it is never told as none.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import SecurityState from '../../../components/SecurityState.svelte';
  import type { ACL, SecurityAccess, SecurityOverview, SecurityRights } from '../../../lib/api/security';
  import { t, tn, type Key } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import { keep } from '../../../lib/links';
  import { enc, href, router } from '../../../lib/router.svelte';
  import Mark from '../Mark.svelte';
  import { accountName, aclName, rowLines, rowName } from './model';
  import { noteWords, partWords } from './say';

  let {
    cluster,
    id,
    rights,
    access,
    overview,
    base,
    act,
  }: {
    cluster: string;
    /** `settings`, or `<type>:<pattern>:<name>`. */
    id: string;
    rights: SecurityRights | null;
    /** Who may reach the resource, read for one that no row of the rights draws. */
    access: SecurityAccess | null;
    overview: SecurityOverview;
    base: string;
    act: boolean;
  } = $props();

  const settings = $derived(overview.settings);
  const readable = $derived(overview.acls.state === 'ok');
  const tracking = $derived(overview.acls.tracking.state);

  const parts = $derived.by(() => {
    const [type, pattern, ...name] = id.split(':');
    return { type, pattern, name: name.join(':') };
  });
  const exact = $derived(parts.pattern === 'literal' && parts.name !== '*');
  const row = $derived(parts.type === 'topic' && rights?.state === 'ok' ? rights.rows?.find((r) => r.pattern === parts.pattern && r.name === parts.name) : undefined);
  // What was read for another resource is not this one's.
  const resource = $derived(!row && access?.resource?.name === parts.name && access.resource.resource_type === parts.type ? access.resource : undefined);
  const title = $derived(row ? rowName(row) : `${parts.type}:${parts.name}${parts.pattern === 'prefixed' ? '*' : ''}`);
  const PICTOS: Record<string, Picto> = { topic: 'queue', group: 'people', cluster: 'cluster', transactional_id: 'chain' };

  const who = (p: string) => (p === 'User:*' ? t('securityAcl.everyone') : accountName(p));
  const named = (a: ACL) => aclName(a, { deny: t('securityAcl.acl.deny'), everyone: t('securityAcl.acl.ofEveryone'), from: (host) => t('securityAcl.note.from', { hosts: host }) });
  const operation = (op: string) => {
    const said = t(`securityAcl.op.${op}` as Key);
    return said.charAt(0).toUpperCase() + said.slice(1);
  };
  const isSuper = (p: string) => !!settings.super_users?.includes(p);
  const toAccount = (p: string) => href(`${base}/security`, { ...Object.fromEntries(router.query), by: 'account', open: `p:${p}` });

  interface Line {
    key: string;
    state: 'allow' | 'deny' | 'partial';
    principal: string;
    said: string;
    everyone?: boolean;
  }

  const rowed = $derived.by(() => {
    if (!row) return { lines: [] as Line[], more: 0 };
    const { lines, more } = rowLines(row);
    const out = lines.map((l): Line => {
      const does = t(`securityAcl.line.${l.state === 'deny' ? 'cannot_' : ''}${l.side}` as Key);
      const acl = l.party?.acls.find((a) => a.principal === l.principal && a.permission === (l.state === 'deny' ? 'deny' : 'allow')) ?? l.party?.acls[0];
      const by = l.principal === 'User:*' ? t('securityAcl.line.everyone') : l.party?.super_user ? t('securityAcl.line.super') : acl ? `ACL ${named(acl)}${acl.pattern === 'prefixed' ? `, ${t('securityAcl.line.prefixed')}` : ''}` : '';
      const note = l.state === 'partial' ? partWords(l.party?.topics ?? row!.everyone?.[l.side]?.topics, row!.topics) : l.state === 'allow' ? noteWords(l.note) : '';
      const above = l.party?.super_user || isSuper(l.principal);
      return { key: l.side + l.principal, state: above ? 'allow' : l.state, principal: l.principal, everyone: l.principal === 'User:*', said: above ? t('securityAcl.line.superAll') : [does, by, note, noteWords(l.also)].filter(Boolean).join(', ') };
    });
    for (const r of row.refused ?? []) out.push({ key: `no:${r.operation}:${r.principal}`, state: 'deny', principal: r.principal, said: [t('securityAcl.refused', { op: operation(r.operation) }), r.hosts?.length ? t('securityAcl.note.from', { hosts: r.hosts.join(', ') }) : ''].filter(Boolean).join(', ') });
    // A super user holds one line, whatever its sides.
    return { lines: out.filter((l, i) => !isSuper(l.principal) || out.findIndex((o) => o.principal === l.principal) === i), more };
  });

  // A resource outside the rows: every operation that an ACL gives or takes.
  const reached = $derived(
    (resource?.principals ?? []).flatMap((p): Line[] =>
      p.super || isSuper(p.principal)
        ? [{ key: p.principal, state: 'allow', principal: p.principal, said: t('securityAcl.line.superAll') }]
        : p.rights
        .filter((r) => r.effect !== 'none' || r.hosts?.length)
        .map((r): Line => ({
          key: `${p.principal}:${r.operation}`,
          state: r.hosts?.length ? 'partial' : r.effect === 'deny' ? 'deny' : 'allow',
          principal: p.principal,
          everyone: p.principal === 'User:*',
          said: [r.effect === 'deny' ? t('securityAcl.refused', { op: operation(r.operation) }) : operation(r.operation), r.hosts?.length ? t('securityAcl.note.by_host') : '', r.acls[0] ? `ACL ${named(r.acls[0])}` : ''].filter(Boolean).join(', '),
        })),
    ),
  );
  const lines = $derived(row ? rowed.lines : reached);
  const unread = $derived(!row && ((rights && rights.state !== 'ok') || (access && access.state !== 'ok')));

  const sub = $derived.by(() => {
    if (!row) return undefined;
    if (row.topics === undefined) return t('securityAcl.beyond.topicsUnread');
    return row.topics === 1 && row.sample?.[0] !== row.name ? row.sample?.[0] : tn('securityAcl.topics', row.topics);
  });

  const links = $derived([
    ...(parts.type === 'topic'
      ? [
          ...(exact ? [{ href: href(`${base}/t/${enc(parts.name)}`, { tab: 'config' }), testid: 'resource-sheet-topic-settings' }] : []),
          { href: href(`${base}/org`, { tab: 'topics', q: exact ? parts.name : undefined }), testid: 'resource-sheet-topics' },
        ]
      : parts.type === 'group'
        ? [{ href: href(`${base}/org`, { tab: 'groups', q: exact ? parts.name : undefined }), testid: 'resource-sheet-groups' }]
        : parts.type === 'cluster'
          ? [{ href: base, testid: 'resource-sheet-brokers' }]
          : []),
    { href: `${base}/journal`, testid: 'resource-sheet-journal' },
  ]);
  /** Every ACL that reaches a named resource, by its prefix too; those of a prefix or of `*`, to the letter. */
  function tableHref() {
    return href(`${base}/security`, { as: 'table', by: 'account', type: parts.type, ...(exact ? { name: parts.name, match: 'resource' } : { exact: `${parts.pattern}:${parts.name}` }) });
  }
  // The table filtered on the resource, nothing ticked: what to remove is chosen there.
  const actions = $derived(act && lines.length ? [{ text: t('securityAcl.link.remove'), testid: 'resource-sheet-remove', onclick: () => router.set({ as: 'table', by: 'account', type: parts.type, exact: `${parts.pattern}:${parts.name}`, name: null, match: null, open: null }, false) }] : []);
</script>

{#snippet line(l: Line)}
  <li class="line" data-principal={l.principal} data-state={l.state}>
    <svg width="18" height="18" aria-hidden="true"><Mark x={1} y={1} state={l.state} /></svg>
    {#if l.everyone}
      <span><b class="warn">{who(l.principal)}</b><small>{l.said}</small></span>
    {:else}
      <See row href={toAccount(l.principal)} name={who(l.principal)} icon="person" under={[{ text: l.said, tone: l.state === 'deny' ? 'bad' : undefined }]} testid="resource-sheet-principal" />
    {/if}
  </li>
{/snippet}

{#if id === 'settings'}
  <div data-testid="security-settings-sheet">
    <ObjectDetail
      icon="shield"
      title={t('security.sheet.title')}
      rows={[
        { label: t('security.sheet.class'), value: overview.authorizer ?? t('security.sheet.noClass'), testid: 'security-class', whole: true },
        ...(readable
          ? [{ label: t('security.sheet.default'), value: settings.allow_everyone_if_no_acl === undefined ? t('security.settings.allowUnknown') : t('security.settings.allow', { value: String(settings.allow_everyone_if_no_acl) }), testid: 'security-allow', whole: true }]
          : []),
      ]}
      links={[
        { href: `${base}/journal`, testid: 'security-go-journal' },
        { href: base, testid: 'security-go-brokers' },
        { href: `${base}/approvals`, testid: 'security-go-approvals' },
      ]}
    >
      {#snippet below()}
        {#if readable && settings.allow_everyone_if_no_acl !== undefined}<p>{t(settings.allow_everyone_if_no_acl ? 'security.sheet.defaultAllow' : 'security.sheet.defaultDeny')}</p>{/if}
        <h5>{t('security.ind.supers')}</h5>
        {#if settings.super_users_known}
          <div data-testid="security-sheet-supers">
            {#if settings.super_users?.length}<Ways ways={settings.super_users.map((p) => ({ href: toAccount(p), name: p, icon: 'shield' as const }))} />{:else}<p>{t('security.settings.superNone')}</p>{/if}
          </div>
        {:else if readable}
          <p data-testid="security-sheet-supers-unknown">{t('security.settings.superUnknown')}</p>
        {:else}
          <p>{t('security.sheet.na')}</p>
        {/if}
        <h5>{t('security.sheet.tracking')}</h5>
        <p data-testid="security-sheet-tracking" data-state={tracking}>{t(`security.sheet.tracking.${tracking}` as Key)}</p>
      {/snippet}
    </ObjectDetail>
  </div>
{:else}
  <div data-testid="resource-sheet" data-resource={id}>
    <ObjectDetail icon={PICTOS[parts.type] ?? 'lock'} {title} titleTestid="resource-sheet-name" {sub} rows={[]} {links} {actions}>
      {#snippet below()}
        <p><a class="act" data-go href={tableHref()} data-testid="resource-sheet-table">{t('securityAcl.link.acls')}</a></p>
        {#if unread}
          <SecurityState state={(access && access.state !== 'ok' ? access : rights!).state} message={(access && access.state !== 'ok' ? access : rights!).message} />
          <p data-testid="resource-sheet-unread">{t('securityAcl.verdict.unread')}</p>
        {:else if resource?.no_acl}
          <p data-testid="resource-sheet-noacl">{t('security.resource.noAcl')}</p>
        {:else if lines.length}
          <ul class="box" data-ways data-testid="resource-sheet-principals">{#each lines as l (l.key)}{@render line(l)}{/each}</ul>
          {#if row && rowed.more}<p>{tn('securityAcl.line.more', rowed.more)}</p>{/if}
          {#if !row && access?.truncated}<p>{t('security.truncated', { n: resource!.principals.length, total: access.total })}</p>{/if}
        {:else if !row && !resource && parts.pattern === 'literal' && !access}
          <p class="loading">{t('common.loading')}</p>
        {/if}
      {/snippet}
    </ObjectDetail>
    {#if exact && (parts.type === 'topic' || parts.type === 'group')}
      <Around {cluster} target={{ kind: parts.type, name: parts.name }} {keep} at={undefined} />
    {/if}
  </div>
{/if}

<style>
  h5 {
    margin: var(--s3) 0 var(--s1);
    font-size: var(--t2);
  }
  p {
    margin: 0 0 var(--s2);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  ul {
    margin: var(--s2) 0;
    padding: 0;
    list-style: none;
  }
  .box {
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    overflow: hidden;
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding-left: var(--s2);
  }
  .line + .line {
    border-top: 1px solid var(--border);
  }
  .line svg {
    flex: none;
  }
  .line > :global(:not(svg)) {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .line b {
    display: block;
    font-weight: 600;
  }
  .line small {
    display: block;
    font-size: var(--t1);
    color: var(--muted);
  }
  .warn {
    color: var(--warn-ink);
  }
</style>
