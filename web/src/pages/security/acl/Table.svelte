<script lang="ts">
  // The ACLs as a table: a line an account, the chosen one opened into its ACLs. A box ticks what the filters let through, never more.
  import Broken from '../../../components/frame/Broken.svelte';
  import { untrack, type Snippet } from 'svelte';
  import TeamBadge from '../../../components/TeamBadge.svelte';
  import { api } from '../../../lib/api';
  import type { ACL, Account, ACLQuery, RowKey, SecurityPage, SecurityRights } from '../../../lib/api/security';
  import { num } from '../../../lib/format';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { aclKey } from '../../../lib/security';
  import { accountName, rowName, tableAccounts, tickState } from './model';
  import { secPick } from '../pick';

  let {
    cluster,
    base,
    query,
    at,
    total,
    rights,
    chosen,
    act,
    selection,
    teamHref,
    topicOrGroup,
    ontick,
    ontickAll,
    onremove,
    filters,
  }: {
    cluster: string;
    base: string;
    query: Omit<ACLQuery, 'limit' | 'offset'>;
    /** When the rights were read: the table follows them. */
    at?: number;
    /** All the ACLs of the cluster. */
    total: number;
    rights: SecurityRights | null;
    chosen: string;
    act: boolean;
    selection: ACL[];
    teamHref: (team: string) => string;
    topicOrGroup: (a: ACL) => string | null;
    ontick: (a: ACL) => void;
    ontickAll: (list: ACL[]) => void;
    onremove: () => void;
    filters: Snippet;
  } = $props();

  const LIMIT = 500;
  let kept = $state.raw<SecurityRights | null>(null);
  let list = $state.raw<SecurityPage<ACL> | null>(null);
  let opened = $state.raw<SecurityPage<ACL> | null>(null);
  let failed = $state(false);

  const filtered = $derived(Object.values(query).some((v) => v !== undefined));
  const asked = $derived(JSON.stringify(query));
  $effect(() => {
    const [c, q] = [cluster, JSON.parse(asked)];
    void at;
    const some = untrack(() => filtered);
    const stop = new AbortController();
    Promise.all([some ? api.securityRights(c, q, stop.signal) : null, api.securityACLs(c, { ...q, limit: LIMIT, offset: 0 }, stop.signal)])
      .then(([r, l]) => {
        kept = r;
        list = l;
        failed = false;
      })
      .catch(() => (failed = !stop.signal.aborted));
    return () => stop.abort();
  });
  $effect(() => {
    const [c, q, p] = [cluster, JSON.parse(asked), chosen];
    void at;
    if (untrack(() => opened?.items[0]?.principal) !== p) opened = null;
    if (!p) return;
    const stop = new AbortController();
    api
      .securityACLs(c, { ...q, account: p, limit: LIMIT, offset: 0 }, stop.signal)
      .then((l) => (opened = l))
      .catch(() => (failed = !stop.signal.aborted));
    return () => stop.abort();
  });

  const shown = $derived(filtered ? kept : rights);
  const count = (a: Account) => (filtered ? a.acls_kept : a.acls);
  const accounts = $derived(tableAccounts(shown, filtered));
  const ticked = $derived(new Set(selection.map(aclKey)));
  const perAccount = $derived(selection.reduce((n, a) => n.set(a.principal, [...(n.get(a.principal) ?? []), aclKey(a)]), new Map<string, string[]>()));
  const cut = $derived(!!list && list.total > list.items.length);
  const every = $derived(!!list?.items.length && list.items.every((a) => ticked.has(aclKey(a))));
  // Those of an account read when its box was ticked: they pass the filters too.
  let fetched = $state.raw<ACL[]>([]);
  $effect(() => {
    void asked;
    fetched = [];
  });
  const passing = $derived(filtered ? new Set([...(list?.items ?? []), ...(opened?.items ?? []), ...fetched].map(aclKey)) : null);
  // Only told when the whole of what passes the filters is read.
  const outside = $derived.by(() => {
    if (!list || list.total > list.items.length) return 0;
    const through = new Set(list.items.map(aclKey));
    return selection.filter((a) => !through.has(aclKey(a))).length;
  });

  const who = (p: string) => (p === 'User:*' ? t('securityAcl.everyone') : accountName(p));
  const names = (rows: RowKey[], more = 0) => (rows.length ? `${rowName(rows[0])}${rows.length + more > 1 ? ` ${t('securityAcl.table.and', { n: rows.length + more - 1 })}` : ''}` : '');
  const ops = (list: string[]) => list.map((o) => t(`securityAcl.op.${o}` as Key)).join(', ');
  const open = (p: string) => secPick.pick(`p:${p}`);

  // The box of an account takes its ACLs that pass the filters, read when asked.
  async function tickAccount(p: string) {
    const l = p === chosen && opened ? opened : await api.securityACLs(cluster, { ...query, account: p, limit: LIMIT, offset: 0 });
    fetched = [...fetched, ...l.items];
    ontickAll(l.items);
  }
</script>

<div class="held">
{@render filters()}
{#if failed}<p class="muted" data-testid="security-table-failed">{t('securityAcl.verdict.unread')}</p>{/if}
{#if shown?.state === 'ok' && list}
  <div class="wrap">
    <table class="data dense" data-testid="security-acls">
      <thead>
        <tr>
          {#if act}<th class="tick"><input type="checkbox" checked={every && !cut} indeterminate={!(every && !cut) && !!list?.items.some((a) => ticked.has(aclKey(a)))} onchange={() => ontickAll(list!.items)} aria-label={t('acl.selectAll')} data-testid="acl-select-all" /></th>{/if}
          <th>{t('securityAcl.table.account')}</th>
          <th>{t('securityAcl.table.writes')}</th>
          <th>{t('securityAcl.table.reads')}</th>
          <th class="extra">{t('securityAcl.table.other')}</th>
          <th class="extra">{t('securityAcl.table.denies')}</th>
          <th class="num">ACL</th>
        </tr>
      </thead>
      <tbody>
        {#each accounts as a (a.principal)}
          {@const box = tickState(perAccount.get(a.principal) ?? [], passing, count(a), cut)}
          {@const n = box.n}
          <tr class="account" class:on={a.principal === chosen} data-testid="acl-account-row" data-principal={a.principal}>
            {#if act}<td class="tick"><input type="checkbox" checked={box.checked} indeterminate={box.indeterminate} onchange={() => tickAccount(a.principal)} aria-label={t('securityAcl.table.tick', { name: who(a.principal) })} data-testid="acl-account-select" /></td>{/if}
            <td class="name"><button type="button" class="link" class:zoom={secPick.opens(`p:${a.principal}`)} aria-expanded={a.principal === chosen} title={secPick.opens(`p:${a.principal}`) ? t('again.again', { name: who(a.principal) }) : undefined} onclick={() => open(a.principal)} data-testid="acl-principal"><Broken text={who(a.principal)} /></button></td>
            <td class="name"><Broken text={a.everywhere?.write ? '*' : names(a.writes, a.writes_more)} /></td>
            <td class="name"><Broken text={a.everywhere?.read ? '*' : names(a.reads, a.reads_more)} /></td>
            <td class="extra">{ops(a.other)}</td>
            <td class="extra bad">{ops(a.refused)}</td>
            <td class="num" data-testid="acl-account-count">{count(a) < a.acls || n ? t('securityAcl.table.of', { n: num(n || count(a)), total: num(a.acls) }) : num(a.acls)}</td>
          </tr>
          {#if a.principal === chosen}
            {#each opened?.items ?? [] as x, i (i)}
              {@const page = topicOrGroup(x)}
              <tr class="sub" data-testid="acl-row" data-permission={x.permission} data-principal={x.principal} data-resource={x.resource_type} data-name={x.name} data-operation={x.operation}>
                {#if act}<td class="tick"><input type="checkbox" checked={ticked.has(aclKey(x))} onchange={() => ontick(x)} aria-label={t('acl.select')} data-testid="acl-select" /></td>{/if}
                <td class="indent line" colspan="6">
                  <span class:bad={x.permission === 'deny'}>{t(`securityAcl.line.${x.permission}`, { op: x.operation })}</span>
                  {x.resource_type}
                  {#if page}<a href={page} data-testid="acl-resource">{x.name}</a>{:else}<span class="mono">{x.name}</span>{/if}
                  ({t(x.pattern === 'prefixed' ? 'securityAcl.table.prefixed' : 'securityAcl.line.literal')}){x.host === '*' ? '' : `, ${t('securityAcl.note.from', { hosts: x.host })}`}
                  {#if x.team}<TeamBadge team={x.team} href={teamHref(x.team)} testid="acl-team" />{/if}
                </td>
              </tr>
            {/each}
            {#if opened && opened.total > opened.items.length}<tr class="sub"><td colspan={act ? 7 : 6} class="muted">{t('security.truncated', { n: opened.items.length, total: opened.total })}</td></tr>{/if}
          {/if}
        {:else}
          <tr><td colspan={act ? 7 : 6} class="muted none" data-testid="security-none">{t(total ? 'security.acls.none' : 'securityAcl.verdict.empty_unknown')}</td></tr>
        {/each}
      </tbody>
    </table>
    {#if cut}<p class="muted" data-testid="acl-table-cut">{t('security.truncated', { n: num(list.items.length), total: num(list.total) })}</p>{/if}
  </div>
  {#if shown.accounts_more}<p class="muted">{tn('securityAcl.accounts.more', shown.accounts_more)}</p>{/if}
  {#if act}
    <div class="foot">
      <span title={selection.length ? undefined : t('acl.deleteNone')}><button type="button" class="danger" disabled={!selection.length} onclick={onremove} data-testid="acls-delete">{t('acl.deleteSelected', { n: selection.length })}</button></span>
      {#if outside}<span class="muted" data-testid="acls-outside">{tn('securityAcl.table.outside', outside)}</span>{/if}
    </div>
  {/if}
{:else if !failed}
  <p class="muted loading">{t('common.loading')}</p>
{/if}
</div>

<style>
  .zoom {
    cursor: zoom-in;
  }
  /* The last box of the screen: it takes the height left, the table scrolls inside and the foot stays in sight. */
  .held {
    display: flex;
    flex-direction: column;
    flex: 1 1 auto;
    gap: var(--s2);
    min-width: 0;
    min-height: 0;
  }
  .wrap {
    flex: 1 1 0;
    min-height: 200px;
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--surface);
    min-width: 0;
    overflow: auto;
  }
  .wrap th {
    position: sticky;
    top: 0;
    background: var(--surface);
    font-size: var(--t1);
  }
  .wrap td {
    padding-top: var(--s1);
    padding-bottom: var(--s1);
  }
  .account .link {
    font-weight: 700;
  }
  .account.on td {
    background: var(--well);
  }
  .indent {
    padding-left: var(--s4);
  }
  .name,
  .line {
    overflow-wrap: anywhere;
  }
  .bad {
    color: var(--bad-ink);
  }
  .link {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font-family: inherit;
    font-size: var(--t2);
    font-weight: inherit;
    text-align: left;
    cursor: pointer;
  }
  /* A phone keeps who writes and reads what: the rest is in the detail of the account. */
  @media (max-width: 700px) {
    .extra {
      display: none;
    }
    .wrap th,
    .wrap td {
      padding-inline: var(--s1);
    }
  }
  .foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
  }
</style>
