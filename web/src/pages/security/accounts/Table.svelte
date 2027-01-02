<script lang="ts">
  // The accounts as rows: what each reads and writes, its mechanisms and iterations, the ACLs that name it. The row chooses, the column acts.
  import Broken from '../../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import TeamBadge from '../../../components/TeamBadge.svelte';
  import type { AccountOrigin, SecurityListener } from '../../../lib/api/security';
  import { num } from '../../../lib/format';
  import { t } from '../../../lib/i18n';
  import { href, router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { rowName } from '../acl/model';
  import Mark from '../Mark.svelte';
  import { certLabels, type AccountCard, type Shared } from './model';
  import { endSaid, listenerCell, listenerSaid, withShared } from './say';

  let {
    cards,
    shared,
    chosen,
    base,
    origin = 'password',
    listeners = [],
    moreListeners = [],
    onchoose,
  }: { cards: AccountCard[]; shared: Shared; chosen: string; base: string; /** The block shown: SCRAM has its mechanisms and iterations, a certificate its listeners. */ origin?: AccountOrigin; /** The listeners of certificates that have a column (four at the most), and the names of those that have none. */ listeners?: SecurityListener[]; moreListeners?: string[]; onchoose: (name: string) => void } = $props();

  const password = $derived(origin === 'password');
  const certName = $derived(certLabels(cards));

  const row = { testid: 'user-row' };
  // None chosen: the order of what is to be looked at.
  // An older address asks for the weakest first (`sort=iterations`); a click on a head takes over.
  let sort = $state(router.query.get('sort') === 'iterations' ? 'iterations' : '');
  let down = $state(false);

  // A name that no listener gives is nobody's: what every account holds is not said of it.
  const sharedOf = (c: AccountCard): Shared => (c.user.never ? 'none' : shared);
  function said(c: AccountCard, side: 'reads' | 'writes') {
    const e = c[side];
    if (!('rows' in e)) return withShared(endSaid(c.user, e.state, side), e, sharedOf(c));
    const more = e.rows.length - 1 + e.more;
    return more > 0 ? `${rowName(e.rows[0])} +${num(more)}` : rowName(e.rows[0]);
  }
  const sha = (c: AccountCard) => c.user.mechanisms.map((m) => m.mechanism.replace('SCRAM-SHA-', '')).sort().join(' + ');
  const keys: Record<string, (c: AccountCard) => string | number> = {
    name: (c) => c.name,
    sha,
    iterations: (c) => c.iterations,
    acls: (c) => c.user.acl_count ?? -1,
    team: (c) => c.user.team ?? '',
  };
  const rows = $derived.by(() => {
    const key = keys[sort];
    if (!key) return cards;
    const by = (a: AccountCard, b: AccountCard) => {
      const [x, y] = [key(a), key(b)];
      // The accounts of a team stand before those of none, whichever the direction.
      if (sort === 'team' && !x !== !y) return (x ? -1 : 1) * (down ? -1 : 1);
      return (typeof x === 'number' ? x - (y as number) : x.localeCompare(y as string)) || a.name.localeCompare(b.name);
    };
    return [...cards].sort((a, b) => (down ? -1 : 1) * by(a, b));
  });
  const listenerColumns = $derived<Column<AccountCard>[]>([
    ...listeners.map((l, i) => ({ id: `listener-${l.name}`, label: l.name, help: listenerSaid(l), text: (c: AccountCard) => listenerCell(c.user, l.name).state, cell: [mark0, mark1, mark2, mark3][i] })),
    ...(moreListeners.length ? [{ id: 'listeners-more', label: `+ ${num(moreListeners.length)}`, help: moreListeners.join(', '), text: () => '' }] : []),
  ]);
  const columns = $derived<Column<AccountCard>[]>([
    { id: 'name', label: t(origin === 'certificate' ? 'securityAccounts.head.certificate' : 'securityAccounts.head.account'), sort: 'name', text: (c) => c.name },
    ...listenerColumns,
    { id: 'reads', label: t('securityAccounts.head.reads'), text: (c) => said(c, 'reads'), hint: (c) => ('rows' in c.reads ? withShared(c.reads.rows.map(rowName).join(', '), c.reads, sharedOf(c)) : undefined), fold: 'panel' },
    { id: 'writes', label: t('securityAccounts.head.writes'), text: (c) => said(c, 'writes'), hint: (c) => ('rows' in c.writes ? withShared(c.writes.rows.map(rowName).join(', '), c.writes, sharedOf(c)) : undefined), fold: 'panel' },
    ...(password
      ? [
          { id: 'sha', label: 'SHA', sort: 'sha', text: sha, cell: mechanisms, fold: 'wide' as const },
          { id: 'iterations', label: t('securityAccounts.detail.iterations'), sort: 'iterations', text: (c: AccountCard) => c.iterations, cell: iterations, num: true },
        ]
      : []),
    { id: 'acls', label: t('securityAccounts.detail.acls'), sort: 'acls', text: (c) => c.user.acl_count ?? '—', cell: acls, num: true },
    { id: 'team', label: t('securityAccounts.detail.team'), sort: 'team', text: (c) => c.user.team ?? '', cell: team, fold: true },
  ]);
</script>

{#snippet name(c: AccountCard)}
  {@const label = origin === 'certificate' ? certName(c) : { main: c.name, ou: undefined }}
  <span class="who" use:tip={label.main === c.name ? undefined : c.name}>
    <svg width="16" height="16" aria-hidden="true"><DrawPicto name={c.user.super_user ? 'shield' : 'person'} x={0} y={0} size={16} /></svg>
    <b><Broken text={label.main} /></b>
    {#if label.ou}<span class="ou" data-testid="user-ou">{label.ou}</span>{/if}
    {#if c.user.never}<span class="warn" data-testid="user-never">{t('securityAccounts.tag.never')}</span>{/if}
  </span>
{/snippet}
{#snippet mark(c: AccountCard, i: number)}
  {@const k = listenerCell(c.user, listeners[i].name)}
  <svg width="16" height="16" role="img" aria-label={k.bubble} data-testid="user-listener" data-listener={listeners[i].name}><Mark x={0} y={0} state={k.state} bubble={k.bubble} /></svg>
{/snippet}
{#snippet mark0(c: AccountCard)}{@render mark(c, 0)}{/snippet}
{#snippet mark1(c: AccountCard)}{@render mark(c, 1)}{/snippet}
{#snippet mark2(c: AccountCard)}{@render mark(c, 2)}{/snippet}
{#snippet mark3(c: AccountCard)}{@render mark(c, 3)}{/snippet}
{#snippet mechanisms(c: AccountCard)}<span data-testid="user-mechanism" title={c.user.mechanisms.map((m) => `${m.mechanism}, ${num(m.iterations)}`).join(' ; ')}>{sha(c)}</span>{/snippet}
{#snippet iterations(c: AccountCard)}<span class:warn={!!c.user.weak?.length} data-testid="user-iterations">{num(c.iterations)}</span>{/snippet}
{#snippet acls(c: AccountCard)}
  <span class:warn={c.tag === 'no_acl'} data-testid="user-acls">{c.user.super_user ? t('securityAccounts.tag.super') : c.user.acl_count === undefined ? t('securityAccounts.end.unread') : c.user.acl_count === 0 ? t('securityAccounts.detail.aclsNone') : num(c.user.acl_count)}</span>
{/snippet}
{#snippet team(c: AccountCard)}
  {#if c.user.team}<TeamBadge team={c.user.team} href={href(`${base}/security`, { tab: 'users', team: c.user.team })} testid="user-team" />{:else}<span class="muted" data-testid="user-team-none">{t('securityAccounts.detail.noTeam')}</span>{/if}
{/snippet}

<div class="wrap">
  <DataTable
    {columns}
    {rows}
    cle={(c: AccountCard) => c.name}
    {name}
    {sort}
    {down}
    onsort={(k, d) => {
      sort = k;
      down = d;
      if (router.query.has('sort')) router.set({ sort: null }, false);
    }}
    testid="security-users"
    rowAttrs={(c: AccountCard) => ({ 'data-testid': row.testid, 'data-user': c.name })}
    choisi={chosen}
    onchoisi={onchoose}
  />
</div>

<style>
  .wrap {
    flex: 1 1 0;
    min-height: 240px;
    min-width: 0;
    overflow: auto;
  }
  .who {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .who svg {
    flex: none;
  }
  .warn {
    color: var(--warn-ink);
    font-weight: 700;
  }
  .ou {
    color: var(--muted);
    font-size: var(--t1);
  }
</style>
