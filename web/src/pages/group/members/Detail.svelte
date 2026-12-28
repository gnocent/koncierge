<script lang="ts">
  // The right column of Members: the partition, the member or the machine chosen in the drawing.
  import type { Way } from '../../../lib/ways';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import MemberFacts from '../../../components/group/MemberFacts.svelte';
  import MemberHolders from '../../../components/group/MemberHolders.svelte';
  import MemberTarget from '../../../components/group/MemberTarget.svelte';
  import Zoom from '../../../components/group/draw/Zoom.svelte';
  import { untrack } from 'svelte';
  import { closed } from '../../../lib/actions';
  import { api, type GroupHolders } from '../../../lib/api';
  import { dateTime } from '../../../lib/format';
  import { partitionKey, writeChoice, type Chosen } from '../../../lib/groupChoice';
  import { clientName, holdersByMember } from '../../../lib/groupClients';
  import { holderLines, lateTone, type HolderId } from '../../../lib/groupHolder';
  import { rated } from '../../../lib/groupBytes';
  import type { GroupModel, Row } from '../../../lib/groupModel';
  import { count, DASH } from '../../../lib/groupSay';
  import { groupTarget } from '../../../lib/groupTarget';
  import { t, tn } from '../../../lib/i18n';
  import { Poll } from '../../../lib/poll.svelte';
  import { brokerHref, topologyHref } from '../../../lib/topology';
  import { enc, router } from '../../../lib/router.svelte';
  import { places } from '../lag/detail';
  import type { TabProps } from '../tabs';
  import Day from './Day.svelte';
  import { concentration } from './work';

  let { choice, model, cluster, name, base, keep, at, group, rebalances }: Pick<TabProps, 'cluster' | 'name' | 'base' | 'keep' | 'at' | 'group'> & { choice: Chosen; model: GroupModel; rebalances: number[] } = $props();

  type Line = { label: string; value: string | number; tone?: 'warn' | 'bad'; title?: string; testid?: string; whole?: boolean };
  const row = $derived(choice.kind === 'partition' ? model.rows.find((r) => partitionKey(r.topic, r.partition) === choice.key) : undefined);
  const member = $derived(choice.kind === 'member' ? model.members.find((m) => m.id === choice.key) : undefined);
  const machine = $derived(choice.kind === 'host' ? model.machines.find((m) => m.host === choice.key) : undefined);

  // What is not measured says why, and is never 0.
  const figure = (label: string, v: number | null, say: (v: number) => string, tone?: Line['tone']): Line =>
    v === null ? { label, value: DASH, title: t('gmembersTab.unmeasured') } : { label, value: say(v), tone };
  const rate = (label: string, r: Row, of: 'read' | 'produced') => figure(label, r[of], () => rated(r, of));

  // ── the partition
  const holder = $derived(row?.member ? model.members.find((m) => m.id === row.member) : undefined);
  // While the grids are read, the curve is expected and its place held.
  const curved = $derived(!!row && !!holder && (!!model.curves || row.readCells.filter((v) => v !== null).length > 1));
  const partitionLines = $derived<Line[]>(
    row
      ? [
          ...(curved ? [] : [{ label: t('gmembersTab.d.member'), value: holder?.label ?? t('gmembersTab.d.nobody'), tone: holder ? undefined : ('bad' as const) }]),
          figure(t('gmembersTab.d.position'), row.commit, count),
          figure(t('gmembersTab.d.end'), row.end, count),
          // Past the end of the log the server says 0 unread: nothing is read there.
          row.past ? { label: t('gmembersTab.d.tooFar'), value: count(row.past), tone: 'bad' as const } : figure(t('gmembersTab.d.lag'), row.lag, count, lateTone(row)),
          ...(row.lost ? [{ label: t('gmembersTab.d.erased'), value: count(row.lost), tone: 'bad' as const }] : []),
          rate(t('gmembersTab.d.read'), row, 'read'),
          rate(t('gmembersTab.d.produced'), row, 'produced'),
        ]
      : [],
  );
  const concentrated = $derived.by(() => {
    const c = row ? concentration(model.rows, group.positions_total) : null;
    return c?.parts.some((p) => partitionKey(p.topic, p.partition) === choice.key) ? c : null;
  });
  const read = (extra: Record<string, string | number>) => keep(`${base}/messages`, { topic: row!.topic, partition: String(row!.partition), group: name, ...Object.fromEntries(Object.entries(extra).map(([k, v]) => [k, String(v)])) });
  const partitionLinks = $derived<Way[]>(
    row
      ? [
          ...places(row, at).map((p) => ({ more: t(`gmembersTab.go.${p.say}`), href: read(p.extra) })),
          { href: keep(`${base}/t/${enc(row.topic)}`) },
          ...(row.leader === null ? [] : [{ href: brokerHref(keep, base, row.leader) }, { href: topologyHref(keep, base, { side: 'brokers', pick: String(row.leader) }) }]),
        ]
      : [],
  );

  // ── the member
  const described = $derived(member ? (group.group.members ?? []).find((m) => m.id === member.id) : undefined);
  const target = $derived(at === undefined && member ? groupTarget(group.group) : null);
  const targetOfMember = $derived(target?.members.find((m) => m.id === member?.id));
  const isNew = $derived(!!member && !group.clients?.unread && !group.clients?.churning && !!group.clients?.new?.includes(clientName(member.client)));
  const stuck = $derived.by(() => {
    const keys = new Set((group.summary.blocked ?? []).flatMap((b) => [b.partition, ...(b.others ?? [])].map((p) => partitionKey(b.topic, p))));
    return member?.rows.filter((r) => keys.has(partitionKey(r.topic, r.partition))).length ?? 0;
  });
  const TESTIDS: Partial<Record<HolderId, string>> = { machine: 'group-member-sheet-host', partitions: 'group-member-sheet-count', lag: 'group-member-sheet-lag' };
  const memberLines = $derived<Line[]>(
    member
      ? [
          ...holderLines(member, model, { t }).map((l) => ({ ...l, testid: TESTIDS[l.id] })),
          // Since when the collection sees it behind the assignment: live only.
          ...(at === undefined && group.lagging?.[member.id] !== undefined ? [{ label: t('gmembersTab.d.behindSince'), value: dateTime(group.lagging[member.id]), tone: 'warn' as const, testid: 'group-member-behind-since', whole: true }] : []),
          ...(stuck ? [{ label: t('gmembersTab.d.stuck'), value: tn('group.noAdvance', stuck), tone: 'bad' as const, testid: 'group-member-stuck', whole: true }] : []),
          { label: t('gmembersTab.d.client'), value: member.client || DASH, testid: 'group-member-sheet-client', whole: true },
          ...(member.instance ? [{ label: 'instance_id', value: member.instance, testid: 'group-member-static', whole: true }] : []),
          ...(isNew ? [{ label: t('gmembersTab.newClient'), value: group.clients?.since_ms === undefined ? DASH : t('gmembersTab.since', { time: dateTime(group.clients.since_ms) }), testid: 'group-member-new', whole: true }] : []),
        ]
      : [],
  );
  // The partitions by name, topic by topic, once the line « Partitions » only counts them or they span topics.
  const RUNS_OVER = 60;
  const listed = (ps: number[]) => {
    if (ps.length <= RUNS_OVER) return ps.map((p) => `p${p}`).join(', ');
    const runs: [number, number][] = [];
    for (const p of ps) {
      const last = runs.at(-1);
      if (last && p === last[1] + 1) last[1] = p;
      else runs.push([p, p]);
    }
    return runs.map(([a, b]) => (a === b ? `p${a}` : t('gmembersTab.range', { a: `p${a}`, b: `p${b}` }))).join(', ');
  };
  const parts = $derived.by(() => {
    const by = new Map<string, number[]>();
    for (const r of member?.rows ?? []) by.set(r.topic, [...(by.get(r.topic) ?? []), r.partition]);
    // Hundreds of topics would be a column without end: the zoom is the way to them.
    if (by.size > 8 || ((member?.rows.length ?? 0) <= 5 && by.size <= 1)) return [];
    return [...by].map(([topic, ps]) => ({ topic, text: listed([...ps].sort((a, b) => a - b)) }));
  });
  /** To the lag, on the same object. */
  const late = (of: { late: number }) => (of.late ? [{ more: t('gmembersTab.go.late'), href: keep(`${base}/g/${enc(name)}`, { view: 'topics', lu: writeChoice(choice) }) }] : []);
  const machineWay = (host: string, testid?: string) => ({ more: t('gdescription.go.machine'), href: topologyHref(keep, base, { pick: host }), testid });
  const memberLinks = $derived.by((): Way[] => {
    if (!member) return [];
    const host = model.machines.find((m) => m.members.some((x) => x.id === member.id))?.host;
    return [...late(member), ...(host ? [machineWay(host, 'group-member-sheet-machine')] : [])];
  });
  const removal = $derived(
    member?.instance && closed(cluster, at) === null && group.summary.type !== 'streams'
      ? keep(`${base}/g/${enc(name)}`, { view: 'members', sub: router.query.get('sub') === 'balance' ? 'balance' : undefined, remove: member.instance })
      : undefined,
  );

  // « Held since » is read when a member is chosen; a reading that failed says so.
  let holders = $state.raw<GroupHolders | null | undefined>(undefined);
  const asked = $derived(!!member);
  const holdersPoll = new Poll();
  $effect(() => {
    const [c, n, d, on] = [cluster, name, at, asked];
    holders = undefined;
    if (!on) return;
    let current = true;
    // A load given up after its delay says "not read" (null).
    untrack(() =>
      holdersPoll.start(async (signal) => {
        const ho = await api.groupHolders(c, n, d, signal).catch(() => null);
        if (current) holders = ho;
      }, d === undefined),
    );
    return () => {
      current = false;
      holdersPoll.stop();
    };
  });
  const holdersBy = $derived(holdersByMember(holders ?? undefined));
</script>

{#if row}
  <ObjectDetail icon="messages" title={`p${row.partition}`} sub={row.topic} rows={partitionLines} links={partitionLinks}>
    {#snippet after()}
      {#if concentrated}
        <p class="concentrated" data-testid="group-members-concentrated">{tn('gmembersTab.concentrated', concentrated.parts.length, { share: `${Math.round(100 * concentrated.share)} %` })}</p>
      {/if}
      {#if holder}<Day {model} rows={[row]} {rebalances} title={t('gmembersTab.day.readBy', { member: holder.label })} />{/if}
    {/snippet}
  </ObjectDetail>
{:else if member}
  <div data-testid="group-member-sheet" data-member={member.id}>
    <ObjectDetail icon="people" title={member.label} titleTestid="group-member-sheet-title" rows={memberLines} links={memberLinks}>
      {#if described}
        <div class="facts" data-testid="group-member-sheet-facts">
          <MemberFacts member={described} leader={member.leads} timeouts={group.timeouts?.[member.id]} />
        </div>
      {/if}
      {#if parts.length}
        <ul class="parts" data-testid="group-member-sheet-parts">
          {#each parts as p (p.topic)}
            <li data-topic={p.topic}><b>{p.topic}</b> <span>{p.text}</span></li>
          {/each}
        </ul>
      {/if}
      {#if described}
        {#if targetOfMember && target}<MemberTarget m={targetOfMember} epoch={target.epoch} nameOf={(id) => model.members.find((m) => m.id === id)?.label ?? id} />{/if}
        {#key member.id}<MemberHolders {holders} by={holdersBy} id={member.id} instance={member.instance ?? undefined} />{/key}
      {/if}
      {#snippet below()}
        <Zoom chosen={{ kind: 'member', key: member.id }} {model} rows={member.rows} />
        {#if removal}<p class="gesture"><a data-go class="act danger" href={removal} data-testid="group-member-remove-link">{t('action.memberRemove')}</a></p>{/if}
      {/snippet}
      {#snippet after()}<Day {model} rows={member.rows} sums={model.crowd ? member : undefined} {rebalances} title={t('gmembersTab.day.ofMember')} />{/snippet}
    </ObjectDetail>
  </div>
{:else if machine}
  <ObjectDetail icon="host" title={machine.host || DASH} rows={holderLines(machine, model, { t })} links={machine.host ? [...late(machine), { href: keep(`${base}/org`, { tab: 'groups', host: machine.host }) }] : []}>
    {#snippet below()}<Zoom chosen={{ kind: 'host', key: machine.host }} {model} rows={machine.rows} />{/snippet}
    {#snippet after()}<Day {model} rows={machine.rows} sums={model.crowd ? machine : undefined} {rebalances} title={t('gmembersTab.day.ofMachine')} />{/snippet}
  </ObjectDetail>
{/if}

<style>
  .gesture {
    margin: var(--s2) 0;
  }
  .concentrated {
    margin: var(--s2) 0;
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  .parts {
    list-style: none;
    margin: var(--s2) 0 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .parts span {
    color: var(--muted);
  }
</style>
