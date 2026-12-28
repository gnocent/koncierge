<script lang="ts">
  // The account chosen, at the right: what it is, where to look next and what can be changed. Its secret is never read.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { api } from '../../../lib/api';
  import type { RowKey, SCRAMUser } from '../../../lib/api/security';
  import { num } from '../../../lib/format';
  import { tip } from '../../../lib/tip';
  import { t, tk, type Key } from '../../../lib/i18n';
  import { enc, href } from '../../../lib/router.svelte';
  import { appliedQuotaWords, entityWords, limitText } from '../../../lib/security';
  import { rowName } from '../acl/model';
  import type { AccountCard, Ends, Shared } from './model';
  import { quotaValue } from './quota';
  import { withShared } from './say';

  let { card, shared, cluster, base, act, onchange, onremove }: { card: AccountCard; shared: Shared; cluster: string; base: string; act: boolean; onchange: (mechanism?: string) => void; onremove: () => void } = $props();

  const user = $derived(card.user);
  const principal = $derived(`User:${card.name}`);

  // The quotas are computed for the account asked for only.
  // `values` absent: not read, which is not « no quota ».
  let quotas = $state.raw<{ name: string; values: SCRAMUser['quotas'] } | null>(null);
  $effect(() => {
    const [c, name] = [cluster, card.name];
    const gone = new AbortController();
    api.securityUsers(c, { account: name, limit: 1, offset: 0 }, gone.signal).then(
      (p) => (quotas = { name, values: p.items[0]?.quotas }),
      () => {
        if (!gone.signal.aborted) quotas = { name, values: undefined };
      },
    );
    return () => gone.abort();
  });

  const named = (rows: RowKey[], more: number) => {
    const names = rows.map(rowName).join(', ');
    return more ? t('securityAccounts.detail.more', { names, n: num(more) }) : names;
  };
  const ends = (e: Ends) => withShared(e.state === 'rows' ? named(e.rows, e.more) : t(`securityAccounts.end.${e.state}` as Key), e, shared);

  // One line per limit: a rule that is not the account's own says whose it is beside the figure.
  // The limits stand in their own list, under one word « Quota »: beside the longer labels of the figures, a limit took two lines.
  function quotaLines(q: SCRAMUser['quotas']) {
    const words = appliedQuotaWords({ quotas: q });
    return Object.keys(q ?? {})
      .sort()
      .map((k, i) => ({
        label: tk(`security.users.quotaKey.${k}`, {}, k),
        value: quotaValue(limitText(k, q![k].value), q![k], card.name, (e) => entityWords(e as Parameters<typeof entityWords>[0]), t('securityAccounts.detail.byDefault')),
        title: words[i],
      }));
  }
  const read = $derived(quotas?.name === card.name ? quotas : null);
  const limits = $derived(read ? quotaLines(read.values) : []);

  const rows = $derived([
    ...user.mechanisms.map((m) => ({ label: m.mechanism, value: num(m.iterations), tone: user.weak?.includes(m.mechanism) ? ('warn' as const) : undefined, testid: 'account-detail-mechanism' })),
    {
      label: t('securityAccounts.detail.acls'),
      value: user.acl_count === undefined ? t('securityAccounts.detail.unknown') : user.acl_count ? num(user.acl_count) : t(user.super_user ? 'securityAccounts.detail.aclsNormal' : 'securityAccounts.detail.aclsNone'),
      tone: card.tag === 'no_acl' ? ('warn' as const) : undefined,
      testid: 'account-detail-acls',
    },
    { label: t('securityAccounts.detail.super'), value: t(user.super_user === undefined ? 'securityAccounts.detail.unknown' : user.super_user ? 'securityAccounts.detail.yes' : 'securityAccounts.detail.no'), testid: 'account-detail-super' },
    { label: t('securityAccounts.detail.reads'), value: ends(card.reads), tone: card.reads.state === 'all' && !user.super_user ? ('warn' as const) : undefined, testid: 'account-detail-reads', whole: true },
    { label: t('securityAccounts.detail.writes'), value: ends(card.writes), tone: card.writes.state === 'all' && !user.super_user ? ('warn' as const) : undefined, testid: 'account-detail-writes', whole: true },
    ...(card.gone !== undefined ? [{ label: t('securityAccounts.detail.gone'), value: card.gone, tone: 'warn' as const, testid: 'account-detail-gone', whole: true }] : []),
    { label: t('securityAccounts.detail.team'), value: user.team ?? t('securityAccounts.detail.noTeam'), testid: 'account-detail-team' },
    // No limit, or limits not read: one line says it, among the figures.
    ...(read && !limits.length ? appliedQuotaWords({ quotas: read.values }).map((value) => ({ label: t('securityAccounts.detail.quota'), value, testid: 'account-detail-quota' })) : []),
  ]);

  const links = $derived([
    { href: href(`${base}/security`, { by: 'account', open: `p:${principal}` }), more: t('securityAccounts.detail.rights'), testid: 'principal-sheet-filter' },
    ...(user.team ? [{ href: href(`${base}/org`, { tab: 'teams' }), testid: 'principal-sheet-team' }] : []),
    { href: href(`${base}/org`, { tab: 'topics' }), testid: 'principal-sheet-topics' },
    { href: href(`${base}/org`, { tab: 'groups' }), testid: 'principal-sheet-groups' },
    { href: href(`${base}/org`, { tab: 'notes', q: principal }), testid: 'principal-sheet-notes' },
    { href: `${base}/journal`, testid: 'principal-sheet-journal' },
  ]);

  const actions = $derived(
    act
      ? [
          { text: t('securityAccounts.detail.change'), testid: 'user-password', onclick: () => onchange() },
          ...(user.weak ?? []).map((m) => ({ text: t('securityAccounts.detail.raise', { mechanism: m }), testid: 'user-password-raise', onclick: () => onchange(m) })),
          { text: t('securityAccounts.detail.remove'), testid: 'user-delete', danger: true, onclick: onremove },
        ]
      : [],
  );
  // One mechanism raised leaves the others as they were.
  const stays = $derived((user.weak?.length ?? 0) < user.mechanisms.length ? (user.weak ?? []) : []);
</script>

<div data-testid="account-detail" data-user={card.name}>
  <ObjectDetail icon={user.super_user ? 'shield' : 'person'} title={card.name} titleTestid="security-principal-name" {rows} {links} {actions}>
    {#snippet below()}
      {#if limits.length}
        <p class="quota">{t('securityAccounts.detail.quota')}</p>
        <dl>
          {#each limits as l (l.label)}
            <dt>{l.label}</dt>
            <dd data-testid="account-detail-quota" use:tip={l.title}>{l.value}</dd>
          {/each}
        </dl>
      {/if}
      {#if act && user.weak?.length}<p class="warn">{t('securityAccounts.detail.raiseHelp')}</p>{/if}
      {#each stays as m (m)}<p data-testid="account-detail-stays">{t('securityAccounts.detail.stays', { mechanism: m, n: num(user.mechanisms.find((x) => x.mechanism === m)!.iterations) })}</p>{/each}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  /* The ways out side by side: one a line pushes the gestures under the fold at 900 pixels of height. */
  div :global(.detail .links) {
    display: flex;
    flex-wrap: wrap;
    column-gap: var(--s3);
  }
  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: var(--s1) var(--s3);
    margin: 0 0 var(--s2);
  }
  dt {
    color: var(--muted);
    white-space: nowrap;
  }
  dd {
    min-width: 0;
    margin: 0;
    text-align: right;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  p.quota {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  p {
    margin: 0 0 var(--s2);
    color: var(--muted);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .warn {
    color: var(--warn-ink);
  }
</style>
