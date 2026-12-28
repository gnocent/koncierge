<script lang="ts">
  // The alerts linked to a root (figure 5a): one line each, the objects that touch the root over its total in bars, and the sentence of
  // the correlation (they coincide with the root, between two instants, on its brokers; Koncierge does not prove that it causes them),
  // then what the channels were spared: where the root went out or is queued, what is held back, and what the next reminder will add.
  import type { AlertDelivery, AlertLinked, AlertRootInfo } from '../../lib/api';
  import { compactRanges } from '../../lib/actions';
  import { channelLabel, cutMiddle, untakenLinked } from '../../lib/alerts';
  import { num, timeOfDay } from '../../lib/format';
  import { t, tk, tn } from '../../lib/i18n';

  let { linked, rootTitle, info, deliveries, rootTaken }: { linked: AlertLinked[]; rootTitle: string; info?: AlertRootInfo | undefined; deliveries: AlertDelivery[]; rootTaken: boolean } = $props();

  const name = (l: AlertLinked) => `${tk(`alerts.kind.${l.kind}`, {}, l.kind)}${l.subject ? `${t('al.colon')}${cutMiddle(l.subject, 40)}` : ''}`;
  // What the objects of an alert are, to say "9 groups of 12 touch the root".
  const UNITS: Record<string, string> = {
    growing_lag: 'group', group_late: 'group', stopped_with_lag: 'group', group_stuck: 'group', group_rebalancing: 'group', group_member_lagging: 'group', group_emptied: 'group', group_no_position: 'group', retention_risk: 'group', group_coordinator_lost: 'group',
    producer_silent: 'topic', agent_silent: 'broker', host_agent_silent: 'host', connector_failed: 'connector', connector_dlq: 'connector',
  };
  const touches = (l: AlertLinked) => tn('al.linked.of', l.touch, { touch: num(l.touch), of: num(l.of), unit: tn(`al.unit.${UNITS[l.kind] ?? 'object'}` as 'al.unit.object', l.touch) });
  const brokers = $derived(info?.brokers.length ? tn('al.linked.brokers', info.brokers.length, { list: compactRanges(info.brokers) }) : t('al.linked.brokers.none'));
  // How many linked alerts each channel holds back (the root went out or is queued there: that is why it holds them).
  const heldBy = $derived.by(() => {
    const out = new Map<string, number>();
    for (const l of linked) for (const ch of l.held) out.set(ch, (out.get(ch) ?? 0) + 1);
    return [...out];
  });
  const untaken = $derived(untakenLinked(linked).length);
  const first = (ch: string) => deliveries.find((d) => d.channel === ch)?.first ?? 0;
  // The messages, in the order the root goes: where it went out (and when), where it is queued, what is held back, the next reminder.
  const messages = $derived.by(() => {
    const parts: string[] = [];
    const chans = info?.channels ?? [];
    const out = chans.filter(first);
    const queued = chans.filter((ch) => !first(ch));
    if (out.length) parts.push(t('al.linked.msg.sent', { parts: out.map((ch) => `${channelLabel(ch)} (${timeOfDay(first(ch))})`).join(', ') }));
    if (queued.length) parts.push(t('al.linked.msg.queued', { channels: queued.map(channelLabel).join(', ') }));
    if (heldBy.length) for (const [ch, n] of heldBy) parts.push(tn('al.linked.held', n, { channel: channelLabel(ch) }));
    else parts.push(t('al.linked.nothing'));
    // The reminder of the root names the linked alerts held back on its channel; it stops when the root is taken.
    let next: AlertDelivery | undefined;
    if (!rootTaken) for (const d of deliveries) if (d.next_reminder && (!next || d.next_reminder < next.next_reminder!)) next = d;
    const more = next ? heldBy.find(([ch]) => ch === next!.channel)?.[1] ?? 0 : 0;
    if (next && more) parts.push(t('al.linked.msg.reminder', { at: timeOfDay(next.next_reminder!), channel: channelLabel(next.channel), more: tn('al.linked.more', more) }));
    return t('al.linked.msg', { parts: parts.join(' ; ') });
  });
</script>

<section class="linked" data-testid="alert-linked">
  <p class="corr" data-testid="alert-linked-corr">{tn('al.linked.corr', linked.length, { root: rootTitle, from: info ? timeOfDay(info.from) : '', to: info ? timeOfDay(info.to) : '', brokers })}</p>
  <ul class="kt">
    {#each linked as l (l.alert)}
      <li data-testid="alert-linked-item" data-alert={l.alert} data-taken={l.taken}>
        <span class="nm">{name(l)}</span>
        <span class="bar" aria-hidden="true"><i style="width:{l.of ? Math.round((100 * l.touch) / l.of) : 0}%"></i></span>
        <b>{num(l.touch)}</b>
        <span class="small muted">{touches(l)}{l.taken ? ` · ${t('al.linked.taken')}` : ` · ${t('al.linked.untaken')}`}</span>
      </li>
    {/each}
  </ul>
  <p class="msgs small" data-testid="alert-linked-msgs">
    {messages}
    {#if untaken}<span class="muted">{' · '}{tn('al.linked.untaken.n', untaken)}</span>{/if}
  </p>
</section>

<style>
  .linked {
    border-top: 1px solid var(--border);
    padding-top: var(--s2);
    min-width: 0;
  }
  .corr {
    margin: 0 0 var(--s2);
    font-size: var(--t1);
  }
  .kt {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .kt li {
    display: grid;
    grid-template-columns: 1fr auto;
    gap: var(--s1) var(--s2);
    align-items: baseline;
    min-width: 0;
  }
  .nm {
    overflow-wrap: anywhere;
  }
  .bar {
    grid-column: 1 / -1;
    display: block;
    height: var(--s2);
    background: var(--layer);
    border-radius: var(--r1);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--series-1, var(--accent));
  }
  .kt .small {
    grid-column: 1 / -1;
  }
  .msgs {
    margin: var(--s2) 0 0;
  }
  .small {
    font-size: var(--t1);
  }
</style>
