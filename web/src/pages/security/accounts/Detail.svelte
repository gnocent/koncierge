<script lang="ts">
  // The account chosen, at the right: what it is, where to look next and what can be changed. Its secret is never read.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { api } from '../../../lib/api';
  import type { ACL, AccountOrigin, RowKey, SCRAMUser, SecurityListener } from '../../../lib/api/security';
  import { num } from '../../../lib/format';
  import { tip } from '../../../lib/tip';
  import { fitMiddle } from '../../../lib/fitText';
  import { t, tk, tn, type PluralKey } from '../../../lib/i18n';
  import { enc, href } from '../../../lib/router.svelte';
  import { appliedQuotaWords, entityWords, limitText } from '../../../lib/security';
  import { rowName } from '../acl/model';
  import { firstAttribute, listenerNames, type AccountCard, type Shared } from './model';
  import { quotaValue } from './quota';
  import { endSaid, unknownWhy, withShared } from './say';

  let {
    card,
    shared,
    cluster,
    base,
    act,
    origin = 'password',
    listeners = [],
    onchange,
    onremove,
    oncopy,
    onremoveacls,
    ontry,
    declared = false,
  }: {
    card: AccountCard;
    shared: Shared;
    cluster: string;
    base: string;
    act: boolean;
    /** The block the account belongs to: a certificate has no secret, no iterations and no account to remove, but the name each listener gives it. */
    origin?: AccountOrigin;
    /** The listeners of certificates. */
    listeners?: SecurityListener[];
    onchange: (mechanism?: string) => void;
    onremove: () => void;
    oncopy: () => void;
    /** The removal of these ACLs: its preview. */
    onremoveacls?: (list: ACL[]) => void;
    /** Tries its certificate: for a reader too. */
    ontry?: () => void;
    /** The super.users come from a declaration, not from the brokers. */
    declared?: boolean;
  } = $props();

  const password = $derived(origin === 'password');
  const cert = $derived(origin === 'certificate');
  const user = $derived(card.user);
  const principal = $derived(`User:${card.name}`);
  const isSuper = $derived.by(() => {
    if (user.super_user === undefined) return t('securityAccounts.detail.unknown');
    const value = t(user.super_user ? 'securityAccounts.detail.yes' : 'securityAccounts.detail.no');
    return declared ? t('securityAcl.sheet.declaredShort', { value }) : value;
  });

  // The quotas are computed for the account asked for only.
  // `values` absent: not read, which is not « no quota ».
  let quotas = $state.raw<{ name: string; values: SCRAMUser['quotas'] } | null>(null);
  $effect(() => {
    const [c, name, o] = [cluster, card.name, origin];
    const gone = new AbortController();
    api.securityUsers(c, { account: name, origin: o === 'password' ? undefined : o, limit: 1, offset: 0 }, gone.signal).then(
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
  const ends = (side: 'reads' | 'writes') => {
    const e = card[side];
    return withShared(e.state === 'rows' ? named(e.rows, e.more) : endSaid(user, e.state, side), e, user.never ? 'none' : shared);
  };

  // One line per limit: a rule that is not the account's own says whose it is beside the figure.
  // The limits stand in their own list, under one word « Quota »: beside the longer labels of the figures, a limit took two lines.
  function quotaLines(q: SCRAMUser['quotas']) {
    const words = appliedQuotaWords({ quotas: q });
    return Object.keys(q ?? {})
      .sort()
      .map((k, i) => ({
        label: tk(cert ? `securityAccounts.detail.most.${k}` : `security.users.quotaKey.${k}`, {}, k),
        value: quotaValue(limitText(k, q![k].value), q![k], card.name, (e) => entityWords(e as Parameters<typeof entityWords>[0]), t('securityAccounts.detail.byDefault')),
        title: words[i],
      }));
  }
  const read = $derived(quotas?.name === card.name ? quotas : null);
  const limits = $derived(read ? quotaLines(read.values) : []);

  // The CN as title, the whole name under it; a name that is no certificate's stands whole.
  const sub = $derived(cert && user.cn && user.cn !== card.name ? card.name : undefined);
  // The name given takes one line, measured on the width of its box.
  let givenW = $state(0);
  const byListener = $derived(cert ? listenerNames(user, listeners) : []);
  const first = $derived(cert ? firstAttribute(card.name) : '');

  const rows = $derived([
    ...(password ? user.mechanisms : []).map((m) => ({ label: m.mechanism, value: num(m.iterations), tone: user.weak?.includes(m.mechanism) ? ('warn' as const) : undefined, testid: 'account-detail-mechanism' })),
    {
      label: t('securityAccounts.detail.acls'),
      value: user.acl_count === undefined ? t('securityAccounts.detail.unknown') : user.acl_count ? (user.never ? t('securityAccounts.detail.aclsNever', { n: num(user.acl_count) }) : num(user.acl_count)) : t(user.super_user ? 'securityAccounts.detail.aclsNormal' : 'securityAccounts.detail.aclsNone'),
      tone: card.tag === 'no_acl' || (user.never && user.acl_count) ? ('warn' as const) : undefined,
      testid: 'account-detail-acls',
    },
    ...(password || user.super_user
      ? [
          { label: t('securityAccounts.detail.super'), value: isSuper, testid: 'account-detail-super' },
          { label: t('securityAccounts.detail.reads'), value: ends('reads'), tone: card.reads.state === 'all' && !user.super_user ? ('warn' as const) : undefined, testid: 'account-detail-reads', whole: true },
          { label: t('securityAccounts.detail.writes'), value: ends('writes'), tone: card.writes.state === 'all' && !user.super_user ? ('warn' as const) : undefined, testid: 'account-detail-writes', whole: true },
        ]
      : []),
    ...(card.gone !== undefined ? [{ label: t('securityAccounts.detail.gone'), value: card.gone, tone: 'warn' as const, testid: 'account-detail-gone', whole: true }] : []),
    { label: t('securityAccounts.detail.team'), value: user.team ?? t('securityAccounts.detail.noTeam'), testid: 'account-detail-team' },
    // Under the names that Kafka gives, the limits of an account with a certificate would push its ways out below the fold.
    ...(cert ? limits.map((l) => ({ ...l, testid: 'account-detail-quota' })) : []),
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

  /** The ACLs read to prepare a removal: a name that holds more says so on its button. */
  const ACLS_READ = 500;
  // The ACLs of the name are read when it is asked to take them out: a name that no listener gives has no account to remove.
  let removing = $state(false);
  let failed = $state(false);
  // The reading and its failure are those of one account: the next one chosen starts without them.
  let asked = 0;
  $effect(() => {
    void principal;
    asked++;
    [removing, failed] = [false, false];
  });
  async function removeAcls() {
    if (removing || !onremoveacls) return;
    [removing, failed] = [true, false];
    const mine = ++asked;
    try {
      const list = await api.securityACLs(cluster, { account: principal, limit: ACLS_READ, offset: 0 });
      if (mine !== asked) return;
      if (list.state === 'ok') onremoveacls(list.items);
      else failed = true;
    } catch {
      if (mine === asked) failed = true;
    } finally {
      if (mine === asked) removing = false;
    }
  }

  const gestures = $derived([
    ...(ontry ? [{ text: t('securityAccounts.detail.try'), testid: 'account-try', onclick: ontry }] : []),
    ...(act && !password
      ? [
          ...(user.acl_count ? [{ text: t('securityAccounts.detail.copy'), testid: 'user-copy', onclick: oncopy }] : []),
          ...(user.acl_count && onremoveacls ? [{ text: user.acl_count > ACLS_READ ? tn('securityAccounts.detail.removeSome' as PluralKey, user.acl_count, { shown: num(ACLS_READ), n: num(user.acl_count) }) : tn('securityAccounts.detail.removeAcls' as PluralKey, user.acl_count, { n: num(user.acl_count) }), testid: 'user-remove-acls', danger: true, onclick: removeAcls }] : []),
        ]
      : []),
    ...(act && password
      ? [
          { text: t('securityAccounts.detail.change'), testid: 'user-password', onclick: () => onchange() },
          ...(user.weak ?? []).map((m) => ({ text: t('securityAccounts.detail.raise', { mechanism: m }), testid: 'user-password-raise', onclick: () => onchange(m) })),
          ...(user.acl_count ? [{ text: t('securityAccounts.detail.copy'), testid: 'user-copy', onclick: oncopy }] : []),
          { text: t('securityAccounts.detail.remove'), testid: 'user-delete', danger: true, onclick: onremove },
        ]
      : []),
  ]);
  // A name that no listener gives: what its rights call for, a copy to the name that Kafka gives, comes first.
  const actions = $derived(user.never ? [...gestures].sort((a, b) => Number(b.testid === 'user-copy') - Number(a.testid === 'user-copy')) : gestures);
  // One mechanism raised leaves the others as they were.
  const stays = $derived((user.weak?.length ?? 0) < user.mechanisms.length ? (user.weak ?? []) : []);
</script>

<div data-testid="account-detail" data-user={card.name}>
  <ObjectDetail icon={user.super_user ? 'shield' : 'person'} title={cert && user.cn ? user.cn : card.name} {sub} titleTestid="security-principal-name" {rows} {links} {actions}>
    {#snippet below()}
      {#if cert && byListener.length}
        <p class="quota">{t('securityAccounts.detail.given')}</p>
        {#each byListener as n (n.listener)}
          <div class="box" data-testid="account-detail-listener" data-listener={n.listener} data-gives={n.gives}>
            <span class="where">{n.gives !== 'yes' && n.name === undefined ? n.listener : t(n.rule === 0 ? 'securityAccounts.detail.givenWhole' : 'securityAccounts.detail.givenRule', { listener: n.listener, n: num(n.rule) })}{n.inter ? `, ${t('securityAccounts.listener.inter')}` : ''}</span>
            {#if n.gives === 'yes' || n.name !== undefined}
              {@const given = n.name ?? card.name}
              <b class="given" bind:clientWidth={givenW} use:tip={given} data-testid="account-detail-given">{fitMiddle(given, givenW || 230, '700 13px sans-serif')}</b>
            {:else}
              <span class="where">{t(n.gives === 'no' ? 'securityAccounts.cell.no' : n.gives === 'unproven' ? 'securityAccounts.cell.unproven' : 'securityAccounts.cell.unknown')}</span>
            {/if}
          </div>
        {/each}
        {#if first && first.toUpperCase() !== 'CN' && !user.never}<p data-testid="account-detail-openssl">{t('securityAccounts.detail.openssl', { first })}</p>{/if}
      {/if}
      {#if !password && user.why}<p data-testid="account-detail-why">{unknownWhy(user)}</p>{/if}
      {#if failed}<p class="warn" data-testid="account-detail-acls-failed">{t('securityAccounts.detail.aclsFailed')}</p>{/if}
      {#if limits.length && !cert}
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
  .box {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin: 0 0 var(--s2);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
  }
  .where {
    color: var(--muted);
    font-size: var(--t1);
  }
  .given {
    display: block;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
  }
</style>
