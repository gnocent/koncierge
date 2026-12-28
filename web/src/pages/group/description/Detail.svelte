<script lang="ts">
  // The right column of Description: the member chosen in the drawing, or the coordinator when the consumer group has no member.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import Zoom from '../../../components/group/draw/Zoom.svelte';
  import type { GroupDetail } from '../../../lib/api';
  import { writeChoice, type Chosen } from '../../../lib/groupChoice';
  import { holderLines } from '../../../lib/groupHolder';
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, DASH, list } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import type { MemberShare } from '../../../lib/memberShare';
  import { enc } from '../../../lib/router.svelte';
  import { brokerHref, topologyHref } from '../../../lib/topology';
  import { assignWords } from '../../../lib/topologyText';
  import type { TabProps } from '../tabs';

  let { choice, model, share, group, name, base, keep }: Pick<TabProps, 'name' | 'base' | 'keep' | 'group'> & { choice: Chosen | null; model: GroupModel; share: MemberShare } = $props();

  type Line = { label: string; value: string | number; tone?: 'warn' | 'bad'; testid?: string; whole?: boolean };
  const member = $derived(choice?.kind === 'member' ? model.members.find((m) => m.id === choice.key) : undefined);
  const facts = $derived(member ? share.members.find((m) => m.id === member.id) : undefined);
  const leader = $derived(group.roles?.leader);
  const co = $derived(group.roles?.coordinator);
  const refs = (l: { partition: number }[]) => list(l.map((p) => `p${p.partition}`));

  const lines = $derived.by<Line[]>(() => {
    const m = member;
    if (!m) return [];
    if (model.manual) {
      const s = group.summary;
      const of = holderLines(m, model, { t }).filter((l) => ['partitions', 'read', 'produced', 'lag'].includes(l.id));
      const judged = s.active !== 'active' ? DASH : t('gdescription.d.advancing');
      return [...of, { label: t('gdescription.d.machine'), value: t('gdescription.d.noMachine') }, { label: t('gdescription.d.rack'), value: t('gdescription.d.noRack') }, { label: t('gdescription.d.active'), value: judged, whole: true }];
    }
    const other = m.rows.some((r) => !r.rack || !r.hostRack) ? null : m.rows.filter((r) => r.rack !== r.hostRack).length;
    return [
      // Partitions that are not kept are not « 0 partitions ».
      ...holderLines(m, model, { t }).map((l) => (l.id === 'partitions' && !model.rows.length ? { ...l, value: DASH } : l)),
      ...(facts?.waits.length ? [{ label: t('gdescription.d.waits'), value: refs(facts.waits), whole: true }] : []),
      ...(facts?.toGiveUp?.length ? [{ label: t('gdescription.d.keeps'), value: refs(facts.toGiveUp), tone: 'warn' as const, whole: true }] : []),
      ...(m.epoch !== null && share.epoch !== null ? [{ label: t('gdescription.d.epoch'), value: m.epoch === share.epoch ? `${m.epoch}` : t('gdescription.d.epochOf', { epoch: m.epoch, of: share.epoch }), tone: m.epoch === share.epoch ? undefined : ('warn' as const), whole: true }] : []),
      ...(m.rows.length ? [{ label: t('gdescription.d.other'), value: other === null ? DASH : t('gdescription.core.of', { n: other, total: m.rows.length }) }] : []),
      ...(m.instance ? [{ label: t('gdescription.d.instance'), value: m.instance, whole: true }] : []),
      ...(m.leads ? [{ label: t('gdescription.d.leader'), value: leader?.assign_ms === undefined ? DASH : assignWords(leader.assign_ms), tone: leader?.assign_slow ? ('bad' as const) : undefined }] : []),
    ];
  });

</script>

{#if member && model.manual}
  <ObjectDetail
    icon="people"
    title={t('gd.undeclared')}
    rows={lines}
    links={[
      ...(co ? [{ href: topologyHref(keep, base, { side: 'brokers', pick: String(co.id) }) }] : []),
    ]}
  >
    {#snippet below()}<p class="id">{t('gdescription.d.assign')}</p>{/snippet}
  </ObjectDetail>
{:else if member}
  <ObjectDetail
    icon="people"
    title={member.label}
    sub={member.client}
    rows={lines}
    links={[
      { href: keep(`${base}/g/${enc(name)}`, { view: 'members', lu: writeChoice({ kind: 'member', key: member.id }) }) },
      { href: topologyHref(keep, base, { pick: member.host }), more: t('gdescription.go.machine'), testid: 'group-leader-link' },
    ]}
  >
    <p class="id">{member.id}</p>
    {#snippet below()}<Zoom chosen={{ kind: 'member', key: member.id }} {model} rows={member.rows} />{/snippet}
  </ObjectDetail>
{:else if !model.members.length && co}
  <ObjectDetail
    icon="coordinator"
    title={t('group.roles.broker', { id: co.id })}
    rows={[
      { label: t('gdescription.d.role'), value: t('gdescription.core.coordinator') },
      { label: t('gdescription.d.machine'), value: co.host ?? DASH, whole: true },
      { label: t('gdescription.d.rack'), value: co.rack ?? DASH },
      { label: t('gdescription.d.coordinates'), value: tn('gdescription.d.groups', co.coordinated, { count: count(co.coordinated) }) },
    ]}
    links={[
      { href: topologyHref(keep, base, { side: 'brokers', pick: String(co.id) }) },
      { href: brokerHref(keep, base, co.id) },
    ]}
  >
    {#if co.unreachable}<p class="id">{t('group.roles.unreachable.tip', { id: co.id })}</p>{/if}
  </ObjectDetail>
{/if}

<style>
  .id {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
</style>
