<script lang="ts">
  // What the security screens change on a cluster: the forms and their preview, the ACLs ticked, the plan of the assistant and the password
  // Koncierge made. Mounted once above the three parts, so that the password stays from one to the other.
  import { untrack } from 'svelte';
  import AclCopyForm from '../../components/AclCopyForm.svelte';
  import AclForm from '../../components/AclForm.svelte';
  import ActionPanel from '../../components/ActionPanel.svelte';
  import QuotaForm from '../../components/QuotaForm.svelte';
  import ScramForm from '../../components/ScramForm.svelte';
  import TryCertificate from './accounts/TryCertificate.svelte';
  import type { ActionItem } from '../../components/frame/ActionBar.svelte';
  import type { ACL, ActionBody, ActionResult, Quota, SCRAMUser, SecurityRights } from '../../lib/api';
  import type { AccountOrigin } from '../../lib/api/security';
  import { copyText } from '../../lib/clipboard';
  import { clusters } from '../../lib/clusters.svelte';
  import { t } from '../../lib/i18n';
  import { preparedPlan } from '../../lib/plan.svelte';
  import { aclKey, bareACL } from '../../lib/security';

  let {
    cluster,
    tab,
    ready,
    openAccount,
    openQuota,
    origin = 'password',
    tryable = true,
    quotas,
    rights,
  }: {
    cluster: string;
    tab: string;
    /** The security of the cluster is read: nothing shows before. */
    ready: boolean;
    /** The account and the quota chosen on their part: what is changed or removed. */
    openAccount: SCRAMUser | null;
    openQuota: Quota | null;
    /** The block of accounts in view: a SCRAM account is made only on the block of the passwords. */
    origin?: AccountOrigin;
    /** A listener asks for a certificate, or the listeners are not read: the head of the accounts offers to try one. */
    tryable?: boolean;
    /** Every quota of the cluster and the accounts the page holds, null when not read: a copy of rights says what does not travel with them. */
    quotas: Quota[] | null;
    rights: SecurityRights | null;
  } = $props();

  // Only the operator of a cluster that opened its security to changes is offered them.
  const act = $derived(clusters.changesSecurity(cluster));
  type Acting =
    | { what: 'acl'; mode: 'acl' | 'producer' | 'consumer'; principal?: string; plan?: ActionBody }
    | { what: 'copy'; from?: string; to?: string; plan?: ActionBody }
    | { what: 'delete-acls'; acls?: ACL[] }
    | { what: 'account'; user?: string; mechanisms?: string[] }
    | { what: 'delete-account'; user: string; mechanisms: string[] }
    | { what: 'quota'; quota?: Quota }
    | { what: 'delete-quota'; quota: Quota }
    | { what: 'try'; name?: string };
  let acting = $state.raw<Acting | null>(null);
  // The ACLs ticked in the list, by all they say.
  let selected = $state.raw<Record<string, ACL>>({});
  const chosen = $derived(Object.values(selected));
  // The password Koncierge made for an account: shown once, kept in this variable and nowhere else.
  let revealed = $state.raw<{ user: string; mechanism: string; password: string } | null>(null);
  let copied = $state(false);

  // Another cluster: what was open, ticked or revealed goes. Another part closes the form only.
  $effect(() => {
    void cluster;
    untrack(() => {
      acting = null;
      selected = {};
      revealed = null;
    });
  });
  $effect(() => {
    void tab;
    untrack(() => (acting = null));
  });

  export function ticked(a: ACL) {
    return aclKey(a) in selected;
  }
  export function tick(a: ACL) {
    const k = aclKey(a);
    if (k in selected) selected = Object.fromEntries(Object.entries(selected).filter(([key]) => key !== k));
    else selected = { ...selected, [k]: bareACL(a) };
  }
  export function allTicked(list: ACL[] = []) {
    return !!list.length && list.every(ticked);
  }
  export function tickAll(list: ACL[] = []) {
    const all = allTicked(list);
    const next = { ...selected };
    for (const a of list) {
      if (all) delete next[aclKey(a)];
      else next[aclKey(a)] = bareACL(a);
    }
    selected = next;
  }
  /** The removal of these ACLs, of those ticked with none given: its preview, nothing written yet. */
  export function remove(list?: ACL[]) {
    acting = { what: 'delete-acls', acls: list?.map(bareACL) };
  }
  /** `principal`: the account the form opens on. */
  export function create(principal?: string) {
    acting = { what: 'acl', mode: 'acl', principal };
  }
  /** The copy of the rights of `from` to another account (`to` when one is meant): its form, nothing written before the confirmation. */
  export function copyRights(from: string, to?: string) {
    if (act) acting = { what: 'copy', from, to };
  }
  /** The panel that tries a certificate, for a reader too: `name` is written in its field. */
  export function tryCertificate(name?: string) {
    acting = { what: 'try', name };
  }
  export function selection() {
    return chosen;
  }
  function done(result?: ActionResult) {
    selected = {};
    if (result?.password) {
      revealed = { user: String(result.user), mechanism: String(result.mechanism), password: String(result.password) };
      copied = false;
    }
  }
  async function copy() {
    if (revealed) copied = await copyText(revealed.password);
  }
  const close = () => (acting = null);

  // A plan of the assistant on the ACLs of this cluster (?plan=): its form, filled; the person confirms.
  preparedPlan(
    () => cluster,
    (kind, body) => {
      if (kind === 'acl.create' && body.copy) acting = { what: 'copy', plan: body };
      else if (kind === 'acl.create') acting = { what: 'acl', mode: body.recipe?.kind ?? 'acl', plan: body };
      else if (kind === 'acl.delete') acting = { what: 'delete-acls', acls: body.acls ?? [] };
      else return false;
      return true;
    },
  );

  const accountMechanisms = (u: SCRAMUser) => u.mechanisms.map((m) => m.mechanism);
  // The gestures, in the bar: the v33 buttons moved, each with its identifier, its click and its condition (only under `act`).
  const gestures = $derived<ActionItem[]>(
    act
      ? [
          { id: 'acl-new', libelle: t('acl.new'), primaire: true, icone: 'plus', onclick: () => (acting = { what: 'acl', mode: 'acl' }), testid: 'acl-new' },
          { id: 'acls-delete', libelle: t('acl.deleteSelected', { n: chosen.length }), court: t('acl.deleteShort', { n: chosen.length }), danger: true, icone: 'trash', ferme: chosen.length ? undefined : t('acl.deleteNone'), onclick: () => (acting = { what: 'delete-acls' }), testid: 'acls-delete' },
          openAccount
            ? { id: 'user-password', libelle: t('scram.change'), onclick: () => (acting = { what: 'account', user: openAccount.name, mechanisms: accountMechanisms(openAccount) }), testid: 'user-password' }
            : { id: 'user-new', libelle: t('scram.new'), icone: 'plus', onclick: () => (acting = { what: 'account' }), testid: 'user-new' },
          { id: 'user-delete', libelle: t('scram.delete'), danger: true, icone: 'trash', ferme: openAccount ? undefined : t('scram.deleteNone'), onclick: () => openAccount && (acting = { what: 'delete-account', user: openAccount.name, mechanisms: accountMechanisms(openAccount) }), testid: 'user-delete' },
          { id: 'quota-new', libelle: t('quota.new'), icone: 'plus', onclick: () => (acting = { what: 'quota' }), testid: 'quota-new' },
        ]
      : [],
  );
  /** The actions of the bar, none where the cluster is not open to changes. On the accounts, those of the chosen one are in its detail. */
  export function changeQuota() {
    if (act && openQuota) acting = { what: 'quota', quota: openQuota };
  }
  export function removeQuota() {
    if (act && openQuota) acting = { what: 'delete-quota', quota: openQuota };
  }
  export function poseQuota() {
    if (act) acting = { what: 'quota' };
  }
  export function items() {
    // The ACLs have one gesture at the head: what removes stands with the account, the resource and the table.
    if (tab === 'acls') return gestures.filter((g) => g.id === 'acl-new');
    if (tab === 'quotas') return act ? [{ id: 'quota-new', libelle: t('quota.new'), primaire: true, icone: 'plus' as const, onclick: () => (acting = { what: 'quota' }), testid: 'quota-new' }] : [];
    if (act && origin === 'password') return [{ id: 'user-new', libelle: t('scram.new'), primaire: true, icone: 'plus' as const, onclick: () => (acting = { what: 'account' }), testid: 'user-new' }];
    // The passwords keep their own head button; a reader, who makes no account, is offered the trial there too.
    return tryable ? [{ id: 'certificate-try', libelle: t('securityCertificate.head'), primaire: true, icone: 'plus' as const, onclick: () => tryCertificate(), testid: 'certificate-head-try' }] : [];
  }
  /** `first`: the mechanism the form opens on. */
  export function changeSecret(first?: string) {
    if (!act || !openAccount) return;
    const all = accountMechanisms(openAccount);
    acting = { what: 'account', user: openAccount.name, mechanisms: first ? [first, ...all.filter((m) => m !== first)] : all };
  }
  export function removeAccount() {
    if (act && openAccount) acting = { what: 'delete-account', user: openAccount.name, mechanisms: accountMechanisms(openAccount) };
  }
</script>

{#if ready}
  {#if revealed}
    <section class="panel secret" aria-label={t('secret.aria')} data-testid="secret">
      <h2>{t('secret.title', { user: revealed.user })}</h2>
      <p>{t('secret.once')}</p>
      <div class="value">
        <code class="mono" data-testid="secret-value">{revealed.password}</code>
        <button type="button" onclick={copy} data-testid="secret-copy">{copied ? t('secret.copied') : t('secret.copy')}</button>
      </div>
      <p class="muted small">{t('secret.mechanism', { mechanism: revealed.mechanism })}</p>
      <button type="button" class="act" onclick={() => (revealed = null)} data-testid="secret-close">{t('secret.close')}</button>
    </section>
  {/if}

  {#if acting && acting.what === 'try'}
    <div class="forms">
    {#key acting}
      <TryCertificate {cluster} start={acting.name} onclose={close} />
    {/key}
    </div>
  {:else if act && acting}
    <div class="forms">
    {#key acting}
      {#if acting.what === 'acl'}
        <AclForm {cluster} start={{ mode: acting.mode, principal: acting.principal, plan: acting.plan }} onclose={close} ondone={done} />
      {:else if acting.what === 'copy'}
        <AclCopyForm {cluster} start={{ from: acting.from, to: acting.to, plan: acting.plan }} {quotas} {rights} onclose={close} ondone={done} />
      {:else if acting.what === 'delete-acls'}
        <ActionPanel {cluster} title={t('acl.title.delete')} help={t('acl.help.delete')} request={{ kind: 'acl.delete', acls: acting.acls ?? chosen }} label={t('acl.confirm.delete')} onclose={close} ondone={done} />
      {:else if acting.what === 'account'}
        <ScramForm {cluster} user={acting.user} mechanisms={acting.mechanisms} onclose={close} ondone={done} />
      {:else if acting.what === 'delete-account'}
        <ScramForm {cluster} user={acting.user} mechanisms={acting.mechanisms} remove onclose={close} ondone={done} />
      {:else if acting.what === 'quota'}
        <QuotaForm {cluster} quota={acting.quota} onclose={close} />
      {:else}
        <QuotaForm {cluster} quota={acting.quota} remove onclose={close} />
      {/if}
    {/key}
    </div>
  {/if}
{/if}

<style>
  /* The notches and the names of the keys are written below 12 px by the pieces of the forms. */
  .forms :global(:is(.label, .mark b, .tag, .note, .unit, .why, .mono, .more)) {
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
  .secret {
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
    border-color: var(--warn);
  }
  .secret h2 {
    margin: 0 0 var(--s1);
    font-size: var(--t3);
  }
  .secret p {
    margin: 0 0 var(--s1);
  }
  .secret .value {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s1);
  }
  .secret code {
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    background: var(--well);
    font-size: var(--t3);
    letter-spacing: 0.04em;
    user-select: all;
  }
</style>
