<script lang="ts">
  // The account chosen, at the right: who it is, what may be done to it and the ways to its other screens. What it may do is drawn or listed beside.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import SecurityState from '../../../components/SecurityState.svelte';
  import TeamBadge from '../../../components/TeamBadge.svelte';
  import type { ACL, SecurityAccess, SecurityRights } from '../../../lib/api/security';
  import { num } from '../../../lib/format';
  import { principalPiles } from '../../../lib/principalPiles';
  import { t, tn } from '../../../lib/i18n';
  import { href, router } from '../../../lib/router.svelte';
  import { accountName } from './model';
  import Touches from './Touches.svelte';

  let {
    principal,
    rights,
    access,
    acls,
    total,
    ticked,
    base,
    act,
    teamHref,
    onremove,
    oncreate,
    oncopy,
  }: {
    principal: string;
    rights: SecurityRights | null;
    access: SecurityAccess | null;
    /** The ACLs that name it, at most 500 of `total`: what a removal takes. */
    acls: ACL[];
    total: number;
    ticked: ACL[];
    base: string;
    act: boolean;
    teamHref: (team: string) => string;
    onremove: (acls?: ACL[]) => void;
    oncreate: () => void;
    /** Opens the copy of its rights to another account. */
    oncopy: () => void;
  } = $props();

  const report = $derived(access?.principal?.principal === principal ? access.principal : undefined);
  const account = $derived(rights?.accounts?.find((a) => a.principal === principal));
  const count = $derived(account?.acls ?? (access ? total : undefined));
  const name = $derived(accountName(principal));
  const certificate = $derived(/^User:CN=/.test(principal));
  const supers = $derived(report ? report.super_user : account?.super_user);

  // How many resources of each type its rights name: the drawing shows them, this counts them.
  const types = $derived(report && count ? principalPiles(report.patterns).byType : []);

  const declared = $derived(rights?.declared?.super_users || access?.settings.declared?.super_users);
  const isSuper = $derived.by(() => {
    if (typeof supers !== 'boolean') return t('securityAcl.sheet.unknown');
    const value = t(supers ? 'securityAcl.sheet.yes' : 'securityAcl.sheet.no');
    return declared ? t('securityAcl.sheet.declaredShort', { value }) : value;
  });
  const rows = $derived([
    { label: 'ACL', value: count === undefined ? '…' : count ? num(count) : t('securityAcl.sheet.none') },
    { label: 'Super.user', value: isSuper, testid: supers === true ? 'security-principal-super' : supers === false ? 'security-principal-notsuper' : 'security-principal-super-unknown' },
    ...(account && account.scram !== null
      ? [{ label: t('securityAcl.sheet.scram'), value: account.scram.length ? account.scram.map((m) => m.replace('SCRAM-', '')).join(', ') : t('securityAcl.sheet.none'), tone: account.scram.length || certificate ? undefined : ('warn' as const) }]
      : []),
    ...(types.length ? [{ label: t('securityAcl.sheet.named'), value: types.map((s) => `${t(`plan.rights.type.${s.type}`)} ${num(s.piles)}`).join(', '), testid: 'principal-sheet-types' }] : []),
    ...(certificate ? [{ label: t('securityAcl.sheet.identity'), value: t('securityAcl.sheet.certificate') }] : []),
  ]);

  const links = $derived([
    { href: href(`${base}/org`, { tab: 'groups' }), testid: 'principal-sheet-groups' },
    { href: href(`${base}/org`, { tab: 'topics' }), testid: 'principal-sheet-topics' },
    ...(account?.scram?.length ? [{ href: href(`${base}/security`, { tab: 'users', q: name }), testid: 'principal-sheet-account' }] : []),
    ...(report?.team ? [{ href: href(`${base}/org`, { tab: 'teams' }), testid: 'principal-sheet-team' }] : []),
    { href: href(`${base}/org`, { tab: 'notes', q: principal }), testid: 'principal-sheet-notes' },
    { href: `${base}/journal`, testid: 'principal-sheet-journal' },
  ]);

  const mine = $derived(ticked.filter((a) => a.principal === principal));
  const actions = $derived.by(() => {
    if (!act || count === undefined) return [];
    if (!count) return [{ text: t('securityAcl.sheet.create'), testid: 'principal-sheet-create', onclick: oncreate }];
    const copy = principal === 'User:*' ? [] : [{ text: t('securityAcl.sheet.copy'), testid: 'principal-sheet-copy', onclick: oncopy }];
    if (ticked.length) return [...copy, { text: tn('securityAcl.sheet.removeTicked', ticked.length), testid: 'principal-sheet-remove-ticked', danger: true, onclick: () => onremove() }];
    if (!acls.length) return copy;
    const text = total > acls.length ? tn('securityAcl.sheet.removeSome', acls.length, { n: num(acls.length), total: num(total) }) : tn('securityAcl.sheet.remove', acls.length);
    return [...copy, { text, testid: 'principal-sheet-remove', danger: true, onclick: () => onremove(acls) }];
  });
  const shown = $derived(mine.length);
</script>

<div data-testid="account-sheet" data-principal={principal} data-ticked={shown}>
  <ObjectDetail icon={supers === true ? 'shield' : 'person'} title={name} titleTestid="security-principal-name" sub={certificate ? principal.replace(/^User:CN=[^,]+,?/, '').replaceAll(',', ', ') || undefined : undefined} {rows} {links} {actions}>
    {#snippet below()}
      <p><a class="act" data-go href={href(`${base}/security`, { as: 'table', by: 'account', account: principal })} data-testid="principal-sheet-filter">{t('security.principal.filter')}</a></p>
      {#if access && access.state !== 'ok'}<SecurityState state={access.state} message={access.message} />{/if}
      {#if report?.team}<p><TeamBadge team={report.team} href={teamHref(report.team)} testid="principal-team" /></p>{/if}
      {#if account && account.scram?.length === 0 && !certificate}<p>{t('securityAcl.sheet.noScram')}</p>{/if}
      {#if account?.denies}<p data-testid="principal-sheet-facts" data-acls={account.acls} data-denies={account.denies}>{tn('security.resource.acls', account.acls)}{account.denies ? ` · ${t('security.flow.denies', { n: num(account.denies) })}` : ''}</p>{/if}
      {#if access}<Touches {access} />{/if}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  p {
    margin: 0 0 var(--s2);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
</style>
