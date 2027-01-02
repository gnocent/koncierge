<script lang="ts">
  // The settings of the authorizer, at the right: who passes the ACLs, what a resource without ACL is, and who said it when the brokers hide
  // it. A super administrator declares what they hide from here; nothing is written to Kafka, and everyone else reads it.
  import See from '../../../components/frame/See.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import type { SecurityOverview } from '../../../lib/api/security';
  import { dayDate, num, shortTime } from '../../../lib/format';
  import { t, type Key } from '../../../lib/i18n';
  import { session } from '../../../lib/session.svelte';
  import { tip } from '../../../lib/tip';
  import Declared from './Declared.svelte';

  let {
    cluster,
    overview,
    base,
    toAccount,
    onchange,
  }: {
    cluster: string;
    overview: SecurityOverview;
    base: string;
    toAccount: (p: string) => string;
    /** A declaration was made: the page reads again. */
    onchange?: () => void;
  } = $props();

  const SHOWN = 5;
  let editing = $state(false);
  let every = $state(false);

  const settings = $derived(overview.settings);
  const readable = $derived(overview.acls.state === 'ok');
  const tracking = $derived(overview.acls.tracking.state);
  const declared = $derived(settings.declared);
  const supers = $derived([...(settings.super_users ?? [])].sort());
  const shown = $derived(every ? supers : supers.slice(0, SHOWN));
  const byDefault = $derived(settings.allow_everyone_if_no_acl);
  // What the brokers say is not offered: only what they hide can be declared.
  const hidden = $derived({ supers: !settings.super_users_known || !!declared?.super_users, byDefault: byDefault === undefined || !!declared?.allow_everyone });
  // A declaration that the base did not give back may exist: a form that starts empty would efface it, so none is offered.
  const can = $derived(readable && !!session.info?.super && !settings.declared_unread && (hidden.supers || hidden.byDefault));
  // The word after the last dot of the class, on one line; the whole path is in the bubble. A name without a dot, or the words that say there is none, stay as they are.
  const classPath = $derived(overview.authorizer ?? t('security.sheet.noClass'));
  const className = $derived(overview.authorizer?.slice(overview.authorizer.lastIndexOf('.') + 1) || classPath);
</script>

<div data-testid="security-settings-sheet">
  <ObjectDetail
    icon="shield"
    title={t('security.sheet.title')}
    rows={editing || !readable
      ? []
      : [
          {
            label: t('security.sheet.noAcl'),
            value: t(byDefault === undefined ? 'security.sheet.unsaid' : byDefault ? 'security.sheet.open' : 'security.sheet.closed'),
            title: byDefault === undefined ? t('security.settings.allowUnknown') : `${t('security.settings.allow', { value: String(byDefault) })}. ${t(byDefault ? 'security.sheet.defaultAllow' : 'security.sheet.defaultDeny')}`,
            testid: 'security-allow',
          },
        ]}
    links={editing
      ? []
      : [
          { href: `${base}/journal`, testid: 'security-go-journal' },
          { href: base, testid: 'security-go-brokers' },
          { href: `${base}/approvals`, testid: 'security-go-approvals' },
        ]}
  >
    {#if editing}
      <Declared {cluster} {settings} {hidden} onclose={() => (editing = false)} {onchange} />
    {:else}
      <h5>{t('security.ind.supers')}</h5>
      {#if settings.super_users_known}
        <div class="supers" data-testid="security-sheet-supers">
          {#each shown as p (p)}<See href={toAccount(p)} name={p} icon="shield" />{:else}<p>{t('security.settings.superNone')}</p>{/each}
        </div>
        {#if supers.length > shown.length}<p><button type="button" class="act" onclick={() => (every = true)} data-testid="security-sheet-supers-more">{t('security.declared.more', { n: num(supers.length - shown.length) })}</button></p>{/if}
      {:else if readable}
        <p data-testid="security-sheet-supers-unknown">{t('security.settings.superUnknown')}</p>
      {:else}
        <p>{t('security.sheet.na')}</p>
      {/if}
    {/if}

    {#snippet below()}
      {#if !editing}
        {#if declared}<p data-testid="security-declared-by">{t(declared.super_users && declared.allow_everyone ? 'security.declared.by' : declared.super_users ? 'security.declared.bySupers' : 'security.declared.byDefault', { by: declared.by, date: dayDate(declared.at), time: shortTime(declared.at) })}</p>{/if}
        {#if settings.declared_unread}<p data-testid="security-declared-unread">{t('security.declared.unread')}</p>{/if}
        {#if can}<p><button type="button" class="act" onclick={() => (editing = true)} data-testid="security-declared-open">{t(declared ? 'security.declared.change' : 'security.declared.declare')}</button></p>{/if}
        <p class="class"><span>{t('security.sheet.class')}</span><b use:tip={classPath} data-testid="security-class">{className}</b></p>
        <h5>{t('security.sheet.tracking')}</h5>
        <p data-testid="security-sheet-tracking" data-state={tracking}>{t(`security.sheet.tracking.${tracking}` as Key)}</p>
      {/if}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  h5 {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t2);
  }
  p {
    margin: 0 0 var(--s2);
    color: var(--muted);
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .supers {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    gap: var(--s1);
    margin-bottom: var(--s2);
    max-height: 18rem;
    overflow-y: auto;
  }
  .supers > :global(.see) {
    flex: none;
    min-height: 32px;
  }
  .supers :global(.go) {
    margin-left: auto;
  }
  .class {
    display: flex;
    gap: var(--s3);
  }
  .class b {
    flex: 1;
    min-width: 0;
    color: var(--text);
    font-weight: 600;
    text-align: right;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
</style>
