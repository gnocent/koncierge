<script lang="ts">
  // What a sink sent to its dead letter queue in 24 hours, in the list: one bar per hour, from what the collection counted (never read
  // at the display). Nothing without a queue or without an entry; a queue not read, or whose series stopped, says so (0 is not none).
  import type { ConnectorDLQ } from '../../lib/api';
  import { num, timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let { dlq, href }: { dlq?: ConnectorDLQ; href: string } = $props();

  const unread = $derived(!!dlq && (!dlq.read || dlq.stale));
  const worst = $derived(Math.max(1, ...(dlq?.hourly ?? [])));
  const more = $derived(Math.max(0, (dlq?.shared_total ?? 0) - (dlq?.shared_with.length ?? 0)));
  const sharedNames = $derived((dlq?.shared_with ?? []).join(', ') + (more ? ` ${tn('refusal.more', more)}` : ''));
  const last3 = $derived((dlq?.hourly ?? []).slice(-3).reduce((a, b) => a + b, 0));
</script>

{#if dlq?.topic}
  {#if unread}
    <p class="muted small rej" data-testid="rejects-unread">{dlq.exists === false ? t('connect.rej.noQueue') : dlq.last_point ? t('connect.rej.unreadSince', { at: timeOfDay(dlq.last_point) }) : t('connect.rej.unreadYet')}</p>
  {:else if dlq.in_24h > 0}
    <div class="rej" data-testid="rejects" data-in24h={dlq.in_24h}>
      <a {href} title={t(dlq.since ? 'connect.rej.titleSince' : 'connect.rej.title', { n: num(dlq.in_24h), h: num(last3) })}>
        <span class="dq" aria-hidden="true">
          {#each dlq.hourly as n, i (i)}<i class:z={n === 0} style="height:{n === 0 ? 2 : Math.max(3, (16 * n) / worst)}px"></i>{/each}
        </span>
      </a>
      <span class="small">
        {#if dlq.since}{t('connect.rej.since', { n: num(dlq.in_24h), at: timeOfDay(dlq.since) })}{:else}<b>{num(dlq.in_24h)}</b> {t('connect.rej.in24h')}{/if}{#if dlq.shared_with.length}{t('connect.rej.shared', { names: sharedNames })}{/if}
      </span>
    </div>
  {/if}
{/if}

<style>
  .rej {
    display: flex;
    align-items: flex-end;
    gap: var(--s2);
    margin-top: var(--s1);
  }
  p.rej {
    margin-bottom: 0;
  }
  .small {
    font-size: var(--t1);
  }
  .dq {
    display: inline-flex;
    align-items: flex-end;
    gap: 0;
    height: 16px;
  }
  .dq i {
    border-right: 1px solid var(--surface);
    box-sizing: content-box;
    width: 3px;
    background: var(--warn);
  }
  .dq i.z {
    background: var(--border);
  }
</style>
