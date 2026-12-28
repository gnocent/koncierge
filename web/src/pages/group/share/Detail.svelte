<script lang="ts">
  // The object chosen in the drawing of a share group, in the right column: a partition, else a topic or a machine summed. Nothing here
  // writes: the broker holds the positions, and the column says so.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import type { GroupDetail } from '../../../lib/api/groups';
  import { num } from '../../../lib/format';
  import type { Way } from '../../../lib/ways';
  import { partitionKey, type Chosen } from '../../../lib/groupChoice';
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, DASH, list, per, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { enc, href } from '../../../lib/router.svelte';
  import { session } from '../../../lib/session.svelte';
  import type { TabProps } from '../tabs';
  import { LATE_MS } from '../../../lib/groupFacts';
  import { unmeasured } from './crowd';
  import { ageState } from './frame';
  import { membersUnknown, shareTable, type ShareLine } from './table';

  let { choice, model, group, cluster, name, base, keep, at }: Pick<TabProps, 'cluster' | 'name' | 'base' | 'keep' | 'at'> & { choice: Chosen; model: GroupModel; group: GroupDetail } = $props();

  const members = $derived(group.group.members ?? []);
  const lines = $derived(shareTable(model, group, 'age', true));
  const chosen = $derived(
    lines.filter((l) =>
      choice.kind === 'partition' ? l.partition !== null && partitionKey(l.topic, l.partition) === choice.key
        : choice.kind === 'topic' ? l.topic === choice.key
        : l.readers.some((id) => members.find((m) => m.id === id)?.client_host === choice.key),
    ),
  );
  const one = $derived(choice.kind === 'partition' ? chosen[0] : undefined);
  const sum = (f: (l: ShareLine) => number | null) => chosen.reduce<number | null>((a, l) => (a === null || f(l) === null ? null : a + f(l)!), 0);
  const oldest = $derived(chosen.reduce<ShareLine | undefined>((a, l) => (l.age !== null && (a === undefined || l.age > a.age!) ? l : a), undefined));
  const lag = $derived(sum((l) => l.lag));
  const unknown = $derived(chosen.filter(unmeasured).length);
  const tone = $derived.by(() => {
    const s = lag === 0 ? 'ok' : ageState(oldest?.age ?? null);
    return s === 'bad' || s === 'warn' ? s : undefined;
  });
  const readers = $derived([...new Set(chosen.flatMap((l) => l.readers))].map((id) => members.find((m) => m.id === id)!));
  const labels = $derived(new Map(model.members.map((m) => [m.id, m.label])));
  const readBy = $derived.by(() => {
    if (!readers.length) return t(membersUnknown(group) ? 'gshare.top.unmeasured' : 'gshare.table.nobody');
    if (readers.length < 3) return list(readers.map((m) => labels.get(m.id) ?? m.client_id));
    const who = tn('gshare.top.members', readers.length, { n: count(readers.length) });
    const hosts = new Set(readers.map((m) => m.client_host)).size;
    return `${who} ${tn('gshare.top.machines', hosts, { n: count(hosts) })}`;
  });

  // Kafka gives a share group no target: only the epoch says whether a member follows the group. Those behind come first.
  const epoch = $derived(group.group.epoch);
  const epochs = $derived(
    readers
      .flatMap((m) => (m.member_epoch === undefined ? [] : [{ id: m.id, label: labels.get(m.id) ?? m.client_id, epoch: m.member_epoch, late: epoch !== undefined && m.member_epoch !== epoch }]))
      .sort((a, b) => Number(b.late) - Number(a.late)),
  );
  const SHOWN = 8;

  const rows = $derived.by(() => {
    const figure = (id: string, label: string, value: string, more: { tone?: 'ok' | 'warn' | 'bad'; title?: string } = {}) => ({ testid: `group-share-detail-${id}`, label, value, whole: true, ...more });
    // With partitions not dated, the oldest of the others is a floor when it is late, and says nothing otherwise.
    const floor = unknown > 0 && !!oldest && oldest.age! >= LATE_MS / 1000;
    const age = lag === 0 ? t('gshare.top.upToDate') : unknown && !floor ? tn('gshare.crowd.unknown', unknown, { n: count(unknown) }) : !oldest ? DASH : `${floor ? '≥ ' : ''}${t(oldest.open && !floor ? 'gshare.top.over' : 'gshare.top.age', { d: span(oldest.age!) })}`;
    const produced = sum((l) => l.produced);
    return [
      figure('unread', t('gshare.day.waits'), count(lag), { tone }),
      figure('oldest', t('gshare.table.oldest'), age, { tone }),
      figure('produced', t('gshare.table.produced'), produced === null ? DASH : t('gshare.detail.rate', { v: per(produced) })),
      ...(one
        ? [
            figure('start', t('gshare.table.start'), one.start === null ? DASH : `≈ ${num(one.start)}`, { title: t('group.share.startHelp') }),
            figure('end', t('gshare.detail.end'), count(one.end)),
          ]
        : []),
      figure('readers', t('gshare.table.readers'), readBy),
      ...(one && one.leader !== null ? [figure('broker', t('gshare.table.broker'), [String(one.leader), one.rack ? t('gshare.detail.rack', { rack: one.rack }) : ''].filter(Boolean).join(', '))] : []),
    ];
  });

  const topic = $derived(choice.kind === 'host' ? undefined : chosen[0]?.topic);
  const links = $derived<Way[]>([
    ...(at === undefined && topic ? [{ href: keep(`${base}/messages`, { topic, partition: one?.partition == null ? undefined : String(one.partition) }) }] : []),
    ...(topic ? [{ href: keep(`${base}/t/${enc(topic)}`), testid: 'group-share-detail-topic' }] : []),
    ...(topic ? [{ href: keep(`${base}/t/${enc(topic)}`, { tab: 'partitions', partition: one?.partition == null ? undefined : String(one.partition) }), more: one ? t('brep.side.partition') : undefined }] : []),
    ...(choice.kind === 'host' ? [{ href: keep(`${base}/org`, { tab: 'groups', host: choice.key }) }] : []),
    ...(group.summary.team ? [{ href: href(`/c/${enc(cluster)}/org`, { tab: 'groups', team: group.summary.team }), name: t('team.badge', { name: group.summary.team }), icon: 'team' as const, testid: 'group-share-detail-team' }] : []),
    // Only for one who may write rules, and never at a past date.
    ...(at === undefined && session.info?.super ? [{ href: href(`/c/${enc(cluster)}/alerts`, { view: 'rules', new: 1, metric: 'group.lag_seconds', scope: 'group', object: name }) }] : []),
  ]);
  const title = $derived(one ? `p${one.partition}` : choice.key);
</script>

{#if chosen.length}
  <div data-testid="group-share-detail" data-kind={choice.kind} data-key={choice.key}>
    <ObjectDetail icon={choice.kind === 'host' ? 'host' : 'messages'} {title} sub={one && model.topics.length > 1 ? one.topic : undefined} {rows} {links}>
      {#snippet after()}
        {#if epochs.length}
          <ul data-testid="group-share-epochs">
            {#each epochs.slice(0, SHOWN) as m (m.id)}
              <li><span>{m.label}</span><b class:late={m.late} data-testid="group-member-epoch">{t('group.target.epoch', { epoch: m.epoch })}</b></li>
            {/each}
          </ul>
          {#if epochs.length > SHOWN}<p>+ {count(epochs.length - SHOWN)}</p>{/if}
          <p data-testid="group-target-note">{t('group.target.share')}</p>
        {/if}
        <p data-testid="group-share-never">{t('gshare.detail.never')}</p>
      {/snippet}
    </ObjectDetail>
  </div>
{/if}

<style>
  ul {
    list-style: none;
    margin: var(--s2) 0 0;
    padding: 0;
    font-size: var(--t2);
  }
  li {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
  }
  li span {
    overflow-wrap: anywhere;
  }
  .late {
    color: var(--warn-ink);
  }
  p {
    margin: var(--s2) 0;
    color: var(--muted);
  }
</style>
