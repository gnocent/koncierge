<script lang="ts">
  // The settings of the authorizer, in the column of the right of Security: its class, super.users, the default when no ACL is found,
  // and whether the changes of the ACLs made elsewhere are followed. Read, never written; a setting the brokers hide is said, not guessed.
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import type { SecurityOverview } from '../../lib/api';
  import { t, type Key } from '../../lib/i18n';

  let { overview, journal, brokers, approvals, principalHref }: { overview: SecurityOverview; journal: string; brokers: string; approvals: string; principalHref: (p: string) => string } = $props();
  const settings = $derived(overview.settings);
  const readable = $derived(overview.acls.state === 'ok');
  const tracking = $derived(overview.acls.tracking.state);
  // Nothing of the settings is drawn (no key): every way leaves the screen (« Open »).
  const ouvrir = $derived<Entree[]>([
    { key: 'journal', picto: 'journal', label: t('security.sheet.journal'), href: journal, testid: 'security-go-journal' },
    { key: 'brokers', picto: 'broker', label: t('security.sheet.brokers'), href: brokers, testid: 'security-go-brokers' },
    { key: 'approvals', picto: 'bell', label: t('security.sheet.approvals'), href: approvals, testid: 'security-go-approvals' },
  ]);
</script>

<div data-testid="security-settings-sheet">
  <h2 class="head">{t('security.sheet.title')}</h2>
  <dl class="kv">
    <dt>{t('security.sheet.class')}</dt>
    <dd class="mono" data-testid="security-class">{overview.authorizer ?? t('security.sheet.noClass')}</dd>
    <dt>{t('security.ind.supers')}</dt>
    <dd>
      {#if settings.super_users_known}
        {#if settings.super_users?.length}
          <ul class="supers" data-testid="security-sheet-supers">
            {#each settings.super_users as p (p)}<li class="mono"><a href={principalHref(p)}>{p}</a></li>{/each}
          </ul>
        {:else}
          <span class="mono" data-testid="security-sheet-supers">{t('security.settings.superNone')}</span>
        {/if}
      {:else if readable}
        <span class="muted small" data-testid="security-sheet-supers-unknown">{t('security.settings.superUnknown')}</span>
      {:else}
        <span class="muted">{t('security.sheet.na')}</span>
      {/if}
    </dd>
    {#if readable}
      <dt>{t('security.sheet.default')}</dt>
      <dd>
        <span class="mono" data-testid="security-allow">
          {settings.allow_everyone_if_no_acl === undefined ? t('security.settings.allowUnknown') : t('security.settings.allow', { value: String(settings.allow_everyone_if_no_acl) })}
        </span>
        {#if settings.allow_everyone_if_no_acl !== undefined}<br /><span class="muted small">{t(settings.allow_everyone_if_no_acl ? 'security.sheet.defaultAllow' : 'security.sheet.defaultDeny')}</span>{/if}
      </dd>
    {/if}
    <dt>{t('security.sheet.tracking')}</dt>
    <dd data-testid="security-sheet-tracking" data-state={tracking}>{t(`security.sheet.tracking.${tracking}` as Key)}</dd>
  </dl>
  <div class="go"><ObjectMenu {ouvrir} titre={t('security.sheet.title')} testid="security-settings-menu" /></div>
</div>

<style>
  .head {
    margin: var(--s2) 0;
    font-size: var(--t3);
  }
  .kv {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: var(--s2) var(--s3);
    margin: 0;
  }
  .kv dt {
    color: var(--muted);
  }
  .kv dd {
    margin: 0;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .supers {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .small {
    font-size: var(--t1);
  }
  .go {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-top: var(--s3);
  }
</style>
