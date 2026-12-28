<script lang="ts">
  // One consumer group: the shell of its tabs, chosen in the address. The page reads the group, says its state, holds the gestures on it and
  // gives each tab (pages/group/tabs.ts) what it has read. A share group has tabs of its own, a manual group no tab of members.
  import { groupLines } from '../lib/around';
  import Absent from '../components/Absent.svelte';
  import { absentState } from '../lib/absent';
  import { untrack, type Snippet } from 'svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import { groupPhoto } from '../lib/photoObjects';
  import { photoSay } from '../lib/photoSay';
  import ExportButton from '../components/ExportButton.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import Empty from '../components/frame/Empty.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Icon from '../components/Icon.svelte';
  import CriticalMark from '../components/CriticalMark.svelte';
  import GroupDeleteAction from '../components/GroupDeleteAction.svelte';
  import MemberRemoveAction from '../components/MemberRemoveAction.svelte';
  import NewGroupAction from '../components/NewGroupAction.svelte';
  import OffsetsAction, { type OffsetsKind } from '../components/OffsetsAction.svelte';
  import SkipAction from '../components/SkipAction.svelte';
  import SkipManyAction from '../components/SkipManyAction.svelte';
  import { windowMs } from '../components/TimeBand.svelte';
  import { readSkip } from '../lib/groupGestures';
  import { closed } from '../lib/actions';
  import { api, type ActionBody, type GroupDetail } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { preparedPlan } from '../lib/plan.svelte';
  import { stateTip, stateWord } from '../lib/groupStateText';
  import { snapshotJob, type Format } from '../lib/export';
  import { positionRows } from '../lib/groupExport';
  import { num, sinceClock, timeOfDay } from '../lib/format';
  import { date, hour } from '../lib/groupSay';
  import { windowLabel } from '../lib/chart';
  import type { Etat } from '../lib/frame.svelte';
  import type { Way } from '../lib/ways';
  import Around from '../components/frame/Around.svelte';
  import { carried, type Chosen } from '../lib/groupChoice';
  import { groupConseils } from '../lib/groupAdvice';
  import { nothingToDo } from '../lib/groupFacts';
  import { prefs } from '../lib/prefs.svelte';
  import { partitionKey } from '../lib/groupChoice';
  import { GroupData } from '../lib/groupData.svelte';
  import { matching as keptBy } from '../lib/groupFilter';
  import { staleSince, tooMany } from '../lib/groupRead';
  import { shownFor, unsurePill } from './group/hold';
  import { SHARE_TABS, TABS, type View } from './group/tabs';
  import { t, tn, type Key } from '../lib/i18n';
  import { rank } from '../lib/lag';
  import { groupTone, proofText, verdictSaid } from '../lib/verdict';
  import { LIVE_MS, Poll } from '../lib/poll.svelte';
  import { enc, router } from '../lib/router.svelte';
  import { formOf, lagSubOf, memberSubOf } from '../lib/groupViews';

  let {
    cluster,
    base,
    name,
    at,
    keep: keepRaw,
    register,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** The line of the table of the tree, the levels above the group and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; href: string; type?: string }[];
    banners?: Snippet;
  } = $props();

  // As many positions as the server gives, read again at a slower pace for a large group.
  const POSITIONS = 5000;
  const LARGE_MS = 30_000;

  const poll = new Poll();
  // Held with what it was read for: another cluster, group or date shows nothing of it.
  let held = $state.raw<{ key: string; value: GroupDetail } | null>(null);
  const group = $derived(shownFor(held, `${cluster}|${name}|${at}`));
  // Live, the last reading stays on screen when the next ones fail: said above it, with no green and no advice.
  const lost = $derived(!!group && (poll.status === 'failed' || poll.status === 'nodata' || poll.status === 'waiting'));

  const win = $derived(router.query.get('win'));
  // The topic isolated in the thread (?lu=) and the filter go on in the links of this page, as the date does; the other addresses do not carry them.
  const keep = (path: string, extra: Record<string, string | undefined> = {}) =>
    keepRaw(path, path === `${base}/g/${enc(name)}` ? { lu: router.query.get('lu') ?? undefined, q: router.query.get('q') ?? undefined, ...extra } : extra);
  // A share group: the broker holds its positions and counts its lag; Koncierge reads, and changes nothing.
  const share = $derived(group?.summary.type === 'share');
  // The leader, named in the bubble of CompletingRebalance when the page knows it.
  const leaderName = $derived(group?.roles?.leader ? group.roles.leader.client_id || group.roles.leader.member : undefined);

  // The tabs, the one shown in the address (view=). The flow opens the page, the topics one that of a share group.
  const VIEWS: readonly View[] = ['flow', 'description', 'topics', 'members', 'access', 'activity'];
  // A share group has no flow of members' reads and no rebalance of its own to list.
  const SHARE_VIEWS: readonly View[] = ['topics', 'access', 'activity'];
  // Kafka knows no member of a manual group: it has no tab of them.
  const unmembered = $derived(group?.summary.coordination === 'manual');
  const views = $derived<readonly View[]>(share ? SHARE_VIEWS : VIEWS.filter((v) => !(v === 'members' && unmembered)));
  const firstView = $derived<View>(share ? 'topics' : 'flow');
  // The addresses of before the tabs: view=messages is the lag in messages of the members, view=time the lag in time of the topics read.
  const ALIASES: Record<string, View> = { messages: 'members', time: 'topics' };
  const asked = $derived(router.query.get('view') ?? '');
  const view = $derived<View>(views.find((v) => v === (ALIASES[asked] ?? asked)) ?? (share && asked === 'messages' ? 'topics' : firstView));
  const Tab = $derived((share ? SHARE_TABS : TABS)[view]);
  // Activity chooses an object without writing it in the address: the tabs that can show it are led to it.
  let seen = $state.raw<Chosen | null>(null);
  const viewHref = (v: View) => {
    const lu = view === 'flow' ? carried(v, seen) : undefined;
    return keep(`${base}/g/${enc(name)}`, { view: v === firstView || v === 'flow' ? undefined : v, ...(lu ? { lu } : {}) });
  };
  // One reading for the page: changing tab reads nothing again.
  const data = new GroupData({
    get cluster() { return cluster; },
    get name() { return name; },
    get at() { return at; },
    get win() { return win; },
    get query() { return router.query.get('q') ?? ''; },
    get detail() { return group; },
    get on() { return !!group; },
  });
  // Nothing collected over the whole period: a tab would draw it backwards. The last reading is offered instead.
  const stale = $derived(group ? staleSince(group, at, windowMs(win), Date.now()) : undefined);
  // What the tab draws in the column on the right.
  let droite = $state<Snippet>();
  const setCritical = (v: boolean) => {
    if (held) held = { ...held, value: { ...held.value, summary: { ...held.value.summary, critical: v || undefined } } };
  };

  // The addresses of a page that has moved are left by a replace (no entry of the history).
  const subAsked = $derived(router.query.get('sub'));
  const lagTwo = $derived(view === 'topics' && !share);
  const lagRead = $derived(lagSubOf({ view, asked, sub: subAsked, topic: undefined, share }));
  const memberTwo = $derived(view === 'members' && !share && !unmembered);
  const memberRead = $derived(memberSubOf({ view, asked, sub: subAsked, share, manual: unmembered }));
  $effect(() => {
    if (!group) return;
    if (share) {
      if ((asked && !(SHARE_VIEWS as readonly string[]).includes(asked)) || (view === 'activity' && (subAsked === 'curves' || subAsked === 'heatmap'))) router.set({ view: 'topics', sub: null, before: null });
    } else if (unmembered && (asked === 'members' || asked === 'messages')) router.set({ view: null, sub: null, member: null });
    else if (view === 'activity' && subAsked === 'curves') router.set({ view: 'topics', sub: 'curves', before: null });
    else if (lagTwo && subAsked !== null && subAsked !== 'retention' && (lagRead.sub !== subAsked || (lagRead.form === 'table' && formOf(router.query) !== 'table'))) router.set({ sub: lagRead.sub, form: lagRead.form === 'table' ? 'table' : router.query.get('form') })
    else if (memberTwo && memberRead.view === 'topics') router.set({ view: 'topics', sub: 'map', by: memberRead.by });
    else if (memberTwo && memberRead.sub !== subAsked) router.set({ sub: memberRead.sub });
  });

  $effect(() => {
    const [c, n, d] = [cluster, name, at];
    untrack(() => {
      register(poll);
      poll.reset();
      poll.start(async (signal) => {
        const g = await api.group(c, n, d, signal, '', POSITIONS);
        if (signal.aborted) return;
        // A usual read of 0 is no reference: nothing on the page is compared with it.
        if (g.summary.usual?.read?.value === 0) delete g.summary.usual.read;
        held = { key: `${c}|${n}|${d}`, value: g };
      }, d === undefined, () => (group && tooMany(group) ? LARGE_MS : LIVE_MS));
    });
    return () => poll.stop();
  });

  const members = $derived(group?.group.members ?? []);
  // The positions are a page, the most behind of the group.
  const positions = $derived(group?.positions ?? []);
  // The topics, what is wrong first: the order of the forms of the gestures.
  const topics = $derived.by(() => {
    const sums = new Map((group?.topics ?? []).map((s) => [s.topic, s.lag]));
    const health = new Map((group?.readings ?? []).map((r) => [r.topic, r.health]));
    return [...new Set([...(group?.summary.topics ?? []), ...sums.keys()])]
      .sort((a, b) => rank(health.get(a)) - rank(health.get(b)) || (sums.get(b) ?? 0) - (sums.get(a) ?? 0) || a.localeCompare(b));
  });
  const clientOf = $derived(new Map(members.map((m) => [m.id, m.client_id])));
  // The verdict is the state of the screen on every tab: its level and its word, its proofs in the bubble, and the advice of the six tabs.
  const verdict = $derived(group?.summary.verdict);
  const etat = $derived.by<Etat | undefined>(() => {
    if (!group || !verdict) return undefined;
    const tone = groupTone(group.summary);
    const pill = { niveau: tone === 'bad' || tone === 'warn' || tone === 'ok' ? tone : ('mute' as const), texte: verdictSaid(verdict.name, group.summary) };
    // An advice is given on the present: none from a reading older than the whole period.
    if (lost) return unsurePill(pill);
    if (stale !== undefined) return pill;
    const page = `${base}/g/${enc(name)}`;
    const skip = (tp: string, partitions: number[]) => router.set({ skip: partitions.map((p) => `${tp}/${p}`).join(',') });
    return {
      ...pill,
      rien: nothingToDo(verdict.name) ? t('gfacts.do.none') : undefined,
      bulle: [stateTip(group.summary.state, leaderName), ...(verdict.proofs ?? []).map((p) => proofText(p, group!.at))].join('\n'),
      conseils: groupConseils(group, data.events, { href: (v, extra) => keep(page, { view: v, ...extra }), here: view, skip: shut === null ? skip : undefined, at, tr: { t, tn, num, since: (ms) => sinceClock(ms, group!.at), lang: prefs.lang } }),
    };
  });

  let noteHost = $state<HTMLElement>();
  // The ways out of the group, at the foot of the column; its notes are counted on the tab Description.
  let notes = $state<number | null>(null);
  $effect(() => {
    const [c, n, d, on] = [cluster, name, at, view === 'description'];
    notes = null;
    if (!on) return;
    const ctrl = new AbortController();
    api
      .notesAbout(c, 'group', n, d, ctrl.signal)
      .then((r) => !ctrl.signal.aborted && (notes = r.notes.length))
      .catch(() => !ctrl.signal.aborted && (notes = -1));
    return () => ctrl.abort();
  });
  // The topics of the group, as the page already read them.
  const around = $derived.by(() => {
    const lines = data.detail && groupLines(data.detail);
    return lines ? { lines, share } : undefined;
  });
  const ways = $derived<Way[]>([
    ...(view === 'description'
      ? [{ href: keep(`${base}/org`, { tab: 'notes', lu: `group:${name}` }), count: notes === null ? undefined : notes < 0 ? t('group.notes.unread') : notes || t('group.notes.none'), testid: 'desc-notes' }]
      : []),
  ]);
  // --- actions ---------------------------------------------------------------------------
  const shut = $derived(closed(cluster, at));
  let acting = $state<OffsetsKind | null>(null);
  // The gestures on the group itself, beside the offsets: a new group made from it. One panel at a time.
  let making = $state<'fresh' | 'delete' | null>(null);
  const streams = $derived(group?.summary.type === 'streams');
  // The static member being removed (the panel is on the tab of the members), opened by its button or by ?remove=<instance> (the guide of a group that is active).
  let removing = $state<{ id: string; instance_id?: string; client_host: string } | null>(null);
  $effect(() => {
    const want = router.query.get('remove');
    if (!want || !group || !clusters.loaded) return;
    if (shut !== null) return router.set({ remove: null });
    const m = members.find((x) => x.instance_id === want);
    if (m) removing = m;
    router.set({ remove: null });
  });
  // A plan of the assistant on this group: its form, filled.
  let initial = $state<ActionBody | undefined>(undefined);
  // The jump over messages, on partitions of one topic: its panel is on the page, whatever the tab.
  let skipping = $state.raw<{ topic: string; partitions: number[] } | null>(null);
  const openSkip = (s: { topic: string; partitions: number[] }) => ((initial = undefined), (acting = null), (making = null), (resetting = null), (skipping = s));
  // ?skip=<topic>/<partition>[,…]: the jump opens once the positions are read, and the parameter leaves the address.
  $effect(() => {
    const want = router.query.get('skip');
    // The list of the clusters says whether actions are open here: until it is read, `shut` is not the answer.
    if (want === null || !group || !clusters.loaded) return;
    const asked = shut === null ? readSkip(want, positions) : null;
    if (asked) openSkip(asked);
    router.set({ skip: null });
  });
  // ?reset=<topic>/<partition>: the reset of that partition alone opens, and the parameter leaves the address.
  let resetting = $state.raw<{ topic: string; partitions: number[] } | null>(null);
  $effect(() => {
    const want = router.query.get('reset');
    if (want === null || !group || !clusters.loaded) return;
    const asked = shut === null ? readSkip(want, positions) : null;
    if (asked) ((initial = undefined), (acting = null), (making = null), (skipping = null), (resetting = asked));
    router.set({ reset: null });
  });
  // The topic the filter of the address names exactly: a gesture on the offsets keeps to it.
  const exact = $derived(topics.find((x) => x === router.query.get('q')));
  const skipFrom = $derived(skipping?.partitions.length === 1 ? positions.find((p) => p.topic === skipping!.topic && p.partition === skipping!.partitions[0]) : undefined);
  const skipHost = $derived(members.find((m) => skipping && m.assigned?.[skipping.topic]?.includes(skipping.partitions[0]))?.client_host.replace(/^\//, ''));
  const closeSkip = () => ((skipping = null), (initial = undefined));
  // A past date, a reader, a closed cluster: no form stays open to be confirmed.
  $effect(() => {
    if (shut !== null) [acting, making, removing, skipping, resetting, initial] = [null, null, null, null, null, undefined];
  });
  preparedPlan(
    () => cluster,
    (kind, body) => {
      if (body.group !== name || share) return false;
      // A jump is made on one topic; on several partitions it is a count of offsets.
      if (kind === 'offsets.skip') {
        if (shut !== null) return true;
        const part = body.parts?.length === 1 ? body.parts[0] : undefined;
        if (!part?.partitions.length || (part.partitions.length > 1 && !body.to?.startsWith('shift:+'))) return false;
        openSkip({ topic: part.topic, partitions: part.partitions });
        initial = body;
        return true;
      }
      // Shut gestures (past date, reader, closed cluster): the plan leaves the address and nothing opens.
      if (shut !== null) return true;
      // The gestures on the group itself: its deletion, and the removal of a static member, each in its panel (the person confirms there).
      if (kind === 'group.delete') {
        making = 'delete';
        return true;
      }
      if (kind === 'group.remove_member') {
        const m = members.find((x) => x.instance_id === body.instance);
        if (!m) return false;
        removing = m;
        return true;
      }
      // A new group made from this one: the form of the new group, filled.
      if (kind === 'offsets.reset' && body.fresh) {
        initial = body;
        making = 'fresh';
        return true;
      }
      if (kind !== 'offsets.reset') return false;
      // Opened on the page of one topic, a plan that names none keeps to that topic: the others never move unseen.
      initial = exact && !body.topics?.length && !body.parts?.length && !body.positions?.length ? { ...body, topics: [exact] } : body;
      acting = 'reset';
      return true;
    },
    // The members are those of the reading: a removal looks its member up among them, so the plan waits for the first one.
    () => clusters.loaded && (!!group || poll.status === 'notfound'),
  );
  // The partitions the group does not move on, `topic/partition`: the scope of a reset rings them.
  const stuckPartitions = $derived(new Set((group?.summary.blocked ?? []).flatMap((b) => [b.partition, ...(b.others ?? [])].map((p) => `${b.topic}/${p}`))));
  // The gestures on the group, each with its name; the three deletions are one button that asks what to delete.
  const gesture = (kind: OffsetsKind, label: Key, icon: string, more: Partial<ActionItem> & { testid: string }): ActionItem => ({
    id: kind,
    libelle: t(label),
    presse: acting === kind,
    onclick: () => ((initial = undefined), (making = null), (skipping = null), (resetting = null), (acting = acting === kind ? null : kind)),
    icone: icon,
    ...more,
  });
  const make = (what: 'fresh' | 'delete') => () => ((initial = undefined), (acting = null), (skipping = null), (resetting = null), (making = making === what ? null : what));
  const deletions = $derived<ActionItem[]>([
    gesture('delete', 'action.offsetsDelete', 'trash', { testid: 'group-action-delete', phrase: t('action.remove.offsets') }),
    gesture('clean', 'action.clean', 'trash', { testid: 'group-action-clean', phrase: t('action.remove.clean') }),
    ...(streams ? [] : [{ id: 'group-delete', libelle: t('action.groupDelete'), phrase: t('action.remove.group'), presse: making === 'delete', onclick: make('delete'), testid: 'group-action-group-delete' }]),
  ]);
  const items = $derived<ActionItem[]>(
    shut === null && !share
      ? [
          gesture('reset', 'action.reset', 'move', { testid: 'group-action-reset' }),
          gesture('align', 'action.align', 'path', { testid: 'group-action-align' }),
          ...(streams ? [] : [{ id: 'fresh', libelle: t('action.fresh'), court: t('action.freshShort'), presse: making === 'fresh', onclick: make('fresh'), testid: 'group-action-fresh', icone: 'group' }]),
          gesture('transfer', 'action.transfer', 'transfer', { testid: 'group-action-transfer', court: t('action.transferShort') }),
          { id: 'remove', libelle: t('action.remove'), danger: true, presse: deletions.some((d) => d.presse), testid: 'group-action-remove', icone: 'trash', choix: deletions },
        ]
      : [],
  );

  // --- export of the positions, as the page holds them --------------------------------------
  // The page has one filter for its tabs (`q`), and what it keeps is what the file holds.
  const tabFilter = $derived((router.query.get('q') ?? '').trim());
  const tabKept = $derived(tabFilter && data.model ? keptBy(data.model, tabFilter) : null);
  const exported = $derived(positions.filter((p) => !tabKept || tabKept.has(partitionKey(p.topic, p.partition))));
  const exportFilters = $derived<Record<string, unknown>>({ group: name, q: tabFilter || undefined });
  const exportJob = (format: Format, when: number) =>
    snapshotJob({
      cluster,
      view: 'group-positions',
      at: when,
      filters: exportFilters,
      format: format as 'csv' | 'json',
      items: () => positionRows(exported, new Map((data.model?.rows ?? []).map((r) => [`${r.topic}|${r.partition}`, r.read])), (id) => clientOf.get(id) ?? id),
    });
</script>

{#snippet title()}
  <!-- The bubble of the name holds what no tab says in one place. -->
  <h1 class="name" title={group ? [name, group.summary.team && t('team.badge', { name: group.summary.team }), [group.summary.type ?? 'classic', group.summary.protocol].filter(Boolean).join(' '), group.summary.critical && t('critical.badge'), share && t('group.share.banner')].filter(Boolean).join(' · ') : name}><Icon name="group" size={20} /> <span>{name}</span></h1>
  {#if group?.summary.critical}<CriticalMark {cluster} kind="group" {name} critical editable={false} onchanged={() => {}} />{/if}
{/snippet}

{#snippet bar()}
  <ActionBar {items}>
    {#if shut === 'past' && !share}
      <span class="muted past" data-testid="actions-past">{t('action.past')}</span>
    {/if}
  </ActionBar>
{/snippet}

<!-- The switch « critical »: the badge is beside the name. -->
{#snippet critique()}
  <CriticalMark {cluster} kind="group" {name} critical={group?.summary.critical === true} editable badge={false} onchanged={setCritical} />
{/snippet}

<!-- What writes nothing on the cluster is at the foot of the column on the right. -->
{#snippet foot()}
  {#if at === undefined}<ObjectActs {cluster} object={{ kind: 'group', name }} photo={() => groupPhoto(group!, cluster, photoSay, num, stateWord, { filter: '', when: timeOfDay })} host={noteHost} />{/if}
  {#if exported.length}
    <ExportButton
      {cluster}
      view="group-positions"
      title={t('export.title.positions')}
      {at}
      filters={exportFilters}
      formats={[{ id: 'csv' }, { id: 'json' }]}
      start={exportJob}
      probe={async () => exported.length}
      rows={{ label: t('export.positions'), text: (n) => (n === undefined ? '' : tn('export.positions', n)) }}
      what={t('export.what.positions')} />
  {/if}
{/snippet}
{#snippet panes()}
  <PanelTabs items={views.map((v) => ({ id: v, titre: t(`group.view.${share && v === 'topics' ? 'flow' : v}` as Key), href: viewHref(v), testid: `group-view-${v}` }))} courant={view} />
{/snippet}

{#snippet coordLost()}
{#if group?.coord_lost}
  <div class="banner warn" role="status" data-testid="group-coord-lost">
    {t('group.coordLost', { since: timeOfDay(group.coord_lost.since, true), cause: (group.coord_lost.cause === 'aside' ? t('group.coordLost.aside') : t('group.coordLost.no_leader')), broker: group.coord_lost.broker ?? '?' })}
  </div>
{/if}
{/snippet}

{#snippet failed()}
  <div class="banner warn" role="alert" data-testid="group-failed">
    {group ? t('group.failed', { time: timeOfDay(group.at, true), msg: poll.status === 'waiting' ? t('panel.firstReading') : poll.message || t('panel.noData') }) : poll.message}
    <button type="button" onclick={() => poll.reload()}>{t('group.retry')}</button>
  </div>
{/snippet}

<!-- The column of a reading that could not be renewed has no green either. -->
{#snippet greyed()}
  <div class="held unsure">{@render droite?.()}</div>
{/snippet}

<!-- The forms of the gestures on the group, when open. -->
{#snippet gestures()}
  {#if skipping}
    {@const on = skipping}
    {@const held = positions.filter((p) => p.topic === on.topic)}
    {#key `${on.topic}/${on.partitions.join(',')}`}
      {#if on.partitions.length > 1}
        <SkipManyAction {cluster} group={name} topic={on.topic} partitions={on.partitions} positions={held} {initial} onclose={closeSkip} />
      {:else if skipFrom?.commit !== undefined}
        <SkipAction {cluster} group={name} topic={on.topic} partition={on.partitions[0]} position={skipFrom.commit} positions={held} machine={skipHost} {initial} readHref={(q) => keep(`${base}/messages`, { topic: on.topic, partition: String(on.partitions[0]), around: String(q.around), before: String(q.before), after: String(q.after), group: name })} onclose={closeSkip} />
      {/if}
    {/key}
  {/if}

  {#if resetting}
    {@const on = resetting}
    {#key `${on.topic}/${on.partitions[0]}`}
      <OffsetsAction {cluster} group={name} kind="reset" topics={[on.topic]} topic={on.topic} only={on.partitions} stuck={stuckPartitions} onclose={() => (resetting = null)} />
    {/key}
  {/if}

  {#if making === 'fresh'}
    <NewGroupAction {cluster} group={name} {topics} {initial} onclose={() => ((making = null), (initial = undefined))} />
  {/if}

  {#if removing && removing.instance_id}
    {#key removing.id}
      <MemberRemoveAction {cluster} group={name} member={removing} onclose={() => (removing = null)} />
    {/key}
  {/if}

  {#if making === 'delete'}
    <GroupDeleteAction
      {cluster}
      group={name}
      onkeep={(way) => {
        making = null;
        if (way === 'fresh') making = 'fresh';
        else {
          initial = { kind: 'offsets.reset', group: name, to: 'latest' };
          acting = 'reset';
        }
      }}
      onclose={() => (making = null)}
    />
  {/if}

  {#if acting}
    {@const only = initial ? undefined : exact}
    {#key `${acting}/${only ?? ''}`}
      <OffsetsAction
        {cluster}
        group={name}
        kind={acting}
        topic={only}
        {topics}
        stuck={stuckPartitions}
        {initial}
        onclose={() => {
          acting = null;
          initial = undefined;
        }}
      />
    {/key}
  {/if}
{/snippet}

<Screen id={screenId} {fil} etat={poll.status === 'notfound' ? absentState(keep(`${base}/org`, { tab: 'groups' })) : etat} titre={title} actions={group ? bar : undefined} pied={group ? foot : undefined} volets={poll.status === 'notfound' || ((poll.status === 'nodata' || poll.status === 'failed') && !group) ? undefined : panes} tient={!!group} conseilsEnTete={!!group} droite={lost && droite ? greyed : droite}>
  {#snippet liens()}
    {#if group}<Around {cluster} target={{ kind: 'group', name }} {keep} {at} titled known={around} extra={ways} testids={{ flowTestid: 'group-flow-physical', eventsTestid: view === 'activity' ? 'group-changes-events' : undefined }} />{/if}
  {/snippet}
{@render banners?.()}
{#if poll.status === 'notfound'}
  <Absent testid="group-unknown" live={t('absent.group', { name })} past={t('group.unknown', { name })} list={keep(`${base}/org`, { tab: 'groups' })} />
  {#if at === undefined}<p class="muted small" data-testid="group-gone-note">{t('note.groupGone')}</p>{/if}
  <!-- A new group prepared by the assistant does not exist yet: its page is where its form is. -->
  {#if making === 'fresh' && initial?.fresh}
    <NewGroupAction {cluster} group={initial.source ?? name} topics={initial.topics ?? []} {initial} onclose={() => ((making = null), (initial = undefined))} />
  {/if}
{:else if poll.status === 'nodata' && !group}
  <div class="state panel" data-testid="no-data"><strong>{t('panel.noData')}</strong><p class="muted">{t('panel.noDataHelp')}</p></div>
{:else if !group && poll.status === 'failed'}
  {@render failed()}
{:else if !group}
  <p class="muted loading">{poll.status === 'waiting' ? t('panel.firstReading') : t('common.loading')}</p>
{:else if stale !== undefined}
  <div class="note-host" bind:this={noteHost} data-testid="note-host"></div>
  {@render gestures()}
  {@render coordLost()}
  <Empty testid="group-stale" phrase={t('group.lastRead.old', { period: windowLabel(windowMs(win)), date: date(stale / 1000), time: hour(stale / 1000) })} action={{ texte: t('group.lastRead.see'), testid: 'group-stale-see', onclick: () => router.set({ at: stale }) }} />
{:else if Tab}
  <div class="note-host" bind:this={noteHost} data-testid="note-host"></div>
  {@render gestures()}
  {@render coordLost()}
  {#if lost}{@render failed()}{/if}
  <div class="held" class:unsure={lost}>
    <Tab {cluster} {name} {base} {keep} {at} {shut} {win} group={data.detail ?? group} {data} critique={clusters.operates(cluster) && at === undefined ? critique : undefined} bind:droite onshown={(c) => (seen = c)} />
  </div>
{/if}
</Screen>

<style>
  /* Empty, it takes no gap above the card of a tab. */
  .held {
    display: contents;
  }
  /* In a screen that holds in the window (see Screen.svelte), what is held is the last box of the screen: its own last card takes the height that is left. */
  @media (min-width: 1101px) and (min-height: 700px) {
    :global(:where(:root):not([data-page-gesture]) .screen.tient .contenu) > .held {
      display: flex;
      flex-direction: column;
      gap: var(--s2);
    }
    :global(:where(:root):not([data-page-gesture]) .screen.tient .contenu) > .held > :global(*) {
      flex: none;
    }
    :global(:where(:root):not([data-page-gesture]) .screen.tient .contenu) > .held > :global(:last-child) {
      flex: 1;
      min-height: 0;
    }
  }
  /* What is green on a reading that could not be renewed is greyed. */
  .unsure {
    --ok: var(--muted);
    --ok-ink: var(--muted);
  }
  .note-host:empty {
    display: none;
  }
  /* A long name is cut by an ellipsis on one line (said whole in its title): the bar of the title never wraps. */
  h1.name {
    margin: 0;
    flex: 0 1 auto;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: var(--s2);
    white-space: nowrap;
  }
  h1.name span {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .past {
    font-size: var(--t1);
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .state p {
    margin: var(--s1) 0 0;
  }
</style>
