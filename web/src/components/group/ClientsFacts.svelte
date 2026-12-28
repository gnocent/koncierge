<script lang="ts">
  // The clients of a group told new or gone (v33, lot B3c, figure 8a of the mockup): who never had this name before, who left, and the notes
  // that say why nothing is told yet (follow begun less than 24 h ago, a start, names that change, a group not read). Never a cause.
  import type { GroupClients } from '../../lib/api';
  import { NO_CLIENT_ID, clientsFigures, namesBeyond } from '../../lib/groupClients';
  import { timeOfDay } from '../../lib/format';
  import { endedAt, onward, when } from '../../lib/groupSay';
  import { goneAfter } from '../../lib/rebalances';
  import { t, tn } from '../../lib/i18n';
  import CurveIcon from '../CurveIcon.svelte';

  let { clients, now, past = false }: { clients: GroupClients | undefined; now: number; past?: boolean } = $props();

  const f = $derived(clientsFigures(clients, now));
  const said = (n: string) => (n === NO_CLIENT_ID ? t('topo.noClientId') : n);
</script>

{#if past}<p class="muted small" data-testid="group-clients-liveonly">{t('group.clients.liveOnly')}</p>{/if}
{#if f && !f.quiet}
  <section class="cl" data-testid="group-clients">
    {#if f.unread}<p class="note" data-testid="group-clients-unread"><CurveIcon name="caution" size={14} /> {t('group.clients.unread')}{#if f.readAt} {t('group.clients.unreadSince', { at: timeOfDay(f.readAt) })}{/if}</p>{/if}
    {#if f.churning}<p class="note" data-testid="group-clients-churning"><CurveIcon name="caution" size={14} /> {t('group.clients.churning')}{#if f.new24h} {tn('group.clients.new24h', f.new24h)}{/if}</p>{/if}
    {#if f.newTotal}
      <p class="said" data-testid="group-clients-new"><CurveIcon name="people" size={14} /> {tn('group.clients.new', f.newTotal)}</p>
      <ul class="names">
        {#each f.newNames as n (n)}<li class="mono new" title={said(n)} data-testid="group-clients-new-name">{said(n)}</li>{/each}
        {#if namesBeyond(f.newNames, f.newTotal)}<li class="muted">{tn('group.clients.more', namesBeyond(f.newNames, f.newTotal))}</li>{/if}
      </ul>
    {/if}
    {#if f.goneTotal}
      <p class="said" data-testid="group-clients-gone"><CurveIcon name="people" size={14} /> {tn('group.clients.gone', f.goneTotal)}{#if goneAfter(f.goneMin, f.goneMax)} {goneAfter(f.goneMin, f.goneMax)}{/if}</p>
      <ul class="names">
        {#each f.goneNames as n (n)}<li class="mono gone" title={said(n)} data-testid="group-clients-gone-name">{said(n)}</li>{/each}
        {#if namesBeyond(f.goneNames, f.goneTotal)}<li class="muted">{tn('group.clients.more', namesBeyond(f.goneNames, f.goneTotal))}</li>{/if}
      </ul>
    {/if}
    {#if f.newFrom}<p class="muted small" data-testid="group-clients-since">{t('group.clients.since', { since: when(f.since / 1000, now / 1000), ready: onward(f.newFrom / 1000, now / 1000) })}</p>{/if}
    {#if f.goneFrom}<p class="muted small" data-testid="group-clients-goneFrom">{f.started ? t('group.clients.goneFrom.started', { started: endedAt(f.started / 1000, now / 1000), at: onward(f.goneFrom / 1000, now / 1000) }) : t('group.clients.goneFrom', { at: onward(f.goneFrom / 1000, now / 1000) })}</p>{/if}
  </section>
{/if}

<style>
  .cl {
    margin: var(--s1) 0;
  }
  .said,
  .note {
    margin: var(--s1) 0;
    display: flex;
    gap: var(--s1);
    align-items: center;
    font-size: var(--t1);
  }
  .names {
    list-style: none;
    margin: 0 0 var(--s1);
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .names li {
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 24rem;
    white-space: nowrap;
  }
  .names li.new {
    border-color: var(--accent);
    color: var(--accent);
  }
  .names li.gone {
    color: var(--muted);
    text-decoration: line-through;
  }
  .names li.muted {
    border: none;
  }
</style>
