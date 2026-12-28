<script lang="ts">
  // The chosen quota: each limit with where it comes from, whom the rule leaves out, the ways to the account and the two gestures.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import type { Quota } from '../../../lib/api/security';
  import { t, type Key } from '../../../lib/i18n';
  import { limitText } from '../../../lib/security';
  import { href } from '../../../lib/router.svelte';
  import { quotaRows } from './model';
  import { ruleSaid, whoSaid, whySaid } from './say';

  let { quota, id, base, act, onchange, onremove }: { quota: Quota | null; id: string; base: string; act: boolean; onchange: () => void; onremove: () => void } = $props();

  const row = $derived(quota ? quotaRows([quota])[0] : null);
  // A limit a block: its value, and under it where it comes from.
  const limits = $derived(
    Object.entries(row?.cells ?? {}).map(([key, c]) => ({
      text: t('securityQuotas.limit', { name: t(`securityQuotas.name.${key}` as Key), value: c.state === 'by_account' ? t('securityQuotas.byAccount') : limitText(key, c.value) }),
      why: c.state === 'by_account' ? '' : whySaid(c),
      masked: c.state === 'masked',
    })),
  );
  const user = $derived(quota?.entity.find((e) => e.type === 'user' && e.name !== '')?.name);
  const links = $derived([
    ...(user ? [{ more: t('security.quota.rights'), href: href(`${base}/security`, { by: 'account', open: `p:User:${user}` }), testid: 'quota-sheet-rights' }] : []),
    { href: `${base}/journal`, testid: 'quota-sheet-journal' },
  ]);
  const actions = $derived(
    act && quota
      ? [
          { text: t('securityQuotas.change'), testid: 'quota-change', onclick: onchange },
          { text: t('quota.remove'), testid: 'quota-delete', danger: true, onclick: onremove },
        ]
      : [],
  );
  const left = $derived(quota?.applies?.except ?? []);
</script>

<div data-testid="quota-sheet" data-entity={id}>
  <ObjectDetail icon={quota?.entity[0].type === 'user' ? 'person' : quota?.entity[0].type === 'ip' ? 'machine' : 'plug'} title={quota ? whoSaid(quota.entity) : id} sub={row ? ruleSaid(row.level) : undefined} titleTestid="quota-sheet-name" rows={[]} {links} {actions}>
    {#snippet below()}
      {#each limits as l, i (i)}
        <div class="limit" data-testid="quota-sheet-limit"><strong class:warn={l.masked}>{l.text}</strong>{#if l.why}<p>{l.why}</p>{/if}</div>
      {/each}
      {#if !quota}<p data-testid="quota-sheet-gone">{t('security.quota.gone')}</p>{/if}
      {#if quota?.applies?.default}<p data-testid="quota-sheet-kind" data-kind="default">{t('security.quota.isDefault')}</p>{/if}
      {#if left.length}<p data-testid="quota-sheet-except">{t('securityQuotas.scope.except', { names: left.map(whoSaid).join(', ') })}{quota?.applies?.except_more ? ` +${quota.applies.except_more}` : ''}</p>{/if}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  .limit {
    margin: var(--s2) 0;
    overflow-wrap: anywhere;
  }
  .limit p {
    margin: 0;
  }
  .warn {
    color: var(--warn-ink);
  }
  p {
    margin: 0 0 var(--s2);
    color: var(--muted);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
</style>
