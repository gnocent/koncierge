<script lang="ts">
  // Who has access to a topic or a group, and for what: the effective rights that
  // the ACLs make, as the authorizer of Kafka would (a denial wins, prefixes and
  // wildcards cover, User:* is everyone). Read now: the security has no history.
  import { untrack } from 'svelte';
  import { api, type SecurityAccess } from '../lib/api';
  import { dateTime } from '../lib/format';
  import { t, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import AccessDots from './access/AccessDots.svelte';
  import AclForm from './AclForm.svelte';
  import ViewSwitch from './frame/ViewSwitch.svelte';
  import Rights from './Rights.svelte';
  import SecurityState from './SecurityState.svelte';

  let {
    cluster,
    base,
    type,
    name,
    act = false,
    dots = false,
  }: {
    cluster: string;
    base: string;
    type: 'topic' | 'group';
    name: string;
    /** The person changes the security of this cluster: the recipes of a producer and a consumer are offered. */
    act?: boolean;
    /** The dots are the way in and the table of the rights is the last view (the settings of a topic); false keeps the table alone. */
    dots?: boolean;
  } = $props();

  // The view is in the address (shape=table), so a link or a reload brings the table back.
  const shape = $derived<'dots' | 'table'>(router.query.get('shape') === 'table' ? 'table' : 'dots');
  const shapes = $derived([
    { id: 'dots', titre: t('donnees.access.view.dots'), picto: 'lock' as const, testid: 'access-view-dots' },
    { id: 'table', titre: t('donnees.access.view.table'), picto: 'table' as const, testid: 'access-view-table' },
  ]);
  const asDots = $derived(dots && shape === 'dots');

  let acting = $state.raw<'producer' | 'consumer' | null>(null);

  const poll = new Poll();
  let data = $state.raw<SecurityAccess | null>(null);

  $effect(() => {
    const [c, resource] = [cluster, `${type}:${name}`];
    untrack(() =>
      poll.start(async (signal) => {
        const a = await api.securityAccess(c, { resource }, signal);
        if (!signal.aborted) data = a;
      }, true, 30_000),
    );
    return () => poll.stop();
  });

  const security = $derived(`${base}/security`);
  const principalHref = (p: string) => href(security, { tab: 'principal', principal: p });
  const aclsHref = $derived(href(security, { tab: 'acls', type, name, match: 'resource' }));
  const resource = $derived(data?.resource);
  const settings = $derived(data?.settings);
</script>

<section class="panel zone" aria-label={t('security.access.title')} data-testid="access">
  <header>
    <h2>{t('security.access.title')}</h2>
    <a href={aclsHref} data-testid="access-acls">{t('security.access.seeACLs')}</a>
    {#if act}
      {#if type === 'topic'}<button type="button" class="act" aria-pressed={acting === 'producer'} onclick={() => (acting = 'producer')} data-testid="access-producer">{t('acl.mode.producer')}</button>{/if}
      <button type="button" class="act" aria-pressed={acting === 'consumer'} onclick={() => (acting = 'consumer')} data-testid="access-consumer">{t('acl.mode.consumer')}</button>
    {/if}
    {#if data}<span class="muted small" data-testid="access-read">{dateTime(data.at, true)}</span>{/if}
    {#if dots && data?.resource && !data.resource.no_acl}<span class="spacer"></span><ViewSwitch items={shapes} valeur={shape} onchange={(id) => router.set({ shape: id === 'table' ? 'table' : null })} />{/if}
  </header>
  {#if act && acting}
    {#key acting}
      <AclForm {cluster} start={{ mode: acting, ...(type === 'topic' ? { topic: name } : { group: name }) }} onclose={() => (acting = null)} />
    {/key}
  {/if}
  <p class="muted small">{t('security.access.help')}</p>

  {#if poll.status === 'failed' && !data}
    <p class="muted" data-testid="access-failed">{t('common.error', { msg: poll.message })}</p>
  {:else if !data}
    <p class="muted loading">{t('common.loading')}</p>
  {:else}
    <SecurityState state={data.state} message={data.message} />
    {#if resource}
      {#if resource.no_acl}
        <p data-testid="access-noacl">
          {t('security.access.noACL')}
          <span data-testid="access-fallback" data-fallback={resource.fallback}>{t(`security.access.fallback.${resource.fallback ?? 'unknown'}` as Key)}</span>
          {#if settings?.declared?.allow_everyone}<span data-testid="access-fallback-declared">{t('security.settings.defaultDeclared', { by: settings.declared.by, at: dateTime(settings.declared.at) })}</span>{/if}
        </p>
      {:else if asDots}
        <AccessDots principals={resource.principals} {principalHref} />
        {#if data.truncated}<p class="muted small">{t('security.truncated', { n: resource.principals.length, total: data.total })}</p>{/if}
      {:else}
        <table class="data dense" data-testid="access-table">
          <thead>
            <tr><th>{t('security.col.principal')}</th><th>{t('security.col.operation')}</th></tr>
          </thead>
          <tbody>
            {#each resource.principals as p (p.principal)}
              <tr data-testid="access-row" data-principal={p.principal}>
                <td class="who">
                  <a href={principalHref(p.principal)} data-testid="access-principal">{p.principal}</a>
                  {#if p.principal === 'User:*'}<span class="muted small">{t('security.access.everyone')}</span>{/if}
                </td>
                <td><Rights rights={p.rights} /></td>
              </tr>
            {/each}
          </tbody>
        </table>
        {#if data.truncated}<p class="muted small">{t('security.truncated', { n: resource.principals.length, total: data.total })}</p>{/if}
      {/if}
      {#if settings}
        <p class="muted small supers" data-testid="access-supers">
          {#if settings.super_users_known}
            {settings.super_users?.length ? t('security.settings.superUsers', { list: settings.super_users.join(', ') }) : t('security.settings.superNone')}
            {#if settings.declared?.super_users}<span data-testid="access-supers-declared">{t('security.settings.superDeclared', { by: settings.declared.by, at: dateTime(settings.declared.at) })}</span>{/if}
          {:else}
            <span data-testid="access-supers-unknown">{t('security.settings.superUnknown')}</span>
          {/if}
        </p>
      {/if}
    {/if}
  {/if}
</section>

<style>
  header {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  .spacer {
    flex: 1;
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .small {
    font-size: var(--t1);
  }
  .who {
    white-space: nowrap;
  }
  .supers {
    margin-top: var(--s2);
  }
  .dense :global(th),
  .dense :global(td) {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
  }
</style>
