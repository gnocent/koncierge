<script lang="ts" module>
  export type PlacementKind = 'move' | 'drain' | 'replication' | 'leaders' | 'rebalance' | 'undo' | 'retry';
  /** A topic of a move, with the partitions picked; the partitions of an added topic are read when it is added. */
  interface Chosen {
    name: string;
    parts?: { id: number; replicas: number[] }[];
    picked: number[];
  }
</script>

<script lang="ts">
  // What moves replicas: a form, then the preview on the map. A move says in
  // three steps what leaves, from where, and where it may go: the copies of the
  // partitions picked on the brokers picked, or all those of a broker and of
  // the brokers added beside it, to any broker left checked, and Koncierge
  // places each one; the other copies stay. A move from a topic takes the partitions of
  // several topics, added one by one, in a single job. The boxes of a rack or of a host
  // are taken or left in one click.
  // A factor is a block, a throttle a notch. A drain chooses alone; a rebalance
  // takes its criteria in their order, each with its tolerance, and sends them
  // only when they differ from the default of the server; an undo takes a job
  // back by topic (the grids of the job, those that moved since marked and left
  // unchecked, the preview read again at each click): with all of them checked it
  // is the whole undo of the job, with fewer a partial one; an election asks its mode in two blocks, its preview following each
  // click: give the lead back to the first replica, or balance the leaders by
  // reordering the replicas, then electing. A rebalance and a drain also take
  // two ceilings, the CPU and the network of the brokers: one over a ceiling
  // receives no copy. Their sliders start from what the agents measure, and
  // stay grey, at none, when no agent does.
  import { planTopics, stillAwaited, undoView } from '../lib/formKeeps';
  import { untrack } from 'svelte';
  import { CPU_CAPS, guardrails, NET_CAPS, startingCaps, throttleMarks, toMib, toRate } from '../lib/actions';
  import { api, type ActionBody, type ActionPlan, type ClusterMap, type MapBroker, type PlacementView, type PlanCriterion } from '../lib/api';
  import { num } from '../lib/format';
  import { goneParts } from '../lib/offsetsScope';
  import { t, tn, type Key } from '../lib/i18n';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import BrokerPicker from './BrokerPicker.svelte';
  import CriteriaPicker, { type PickedCriterion } from './CriteriaPicker.svelte';
  import PartitionPicker from './PartitionPicker.svelte';
  import RebalanceScope, { type ScopeKind } from './RebalanceScope.svelte';
  import StepSlider from './StepSlider.svelte';
  import TopicAdder from './TopicAdder.svelte';

  let {
    cluster,
    kind,
    topic,
    partitions = [],
    replication = 0,
    minIsr = 0,
    broker,
    away,
    job,
    readyOnly = false,
    jobRate,
    initial,
    onclose,
  }: {
    cluster: string;
    kind: PlacementKind;
    /** A plan the assistant prepared: the form starts from it. */
    initial?: ActionBody;
    topic?: string;
    /** The partitions of the topic, with the brokers that hold them. */
    partitions?: { id: number; replicas: number[] }[];
    /** The factor of the topic, and its min.insync.replicas. */
    replication?: number;
    minIsr?: number;
    broker?: number;
    /** An election: the brokers whose leaders are taken away, picked from the start (the third block). */
    away?: number[];
    /** The job an undo takes back. */
    job?: number;
    /** An undo of a removal of leaders: give back only what is ready. */
    readyOnly?: boolean;
    /** The throttle of the job that a retry runs again, in bytes per second. */
    jobRate?: number;
    onclose: () => void;
  } = $props();

  // MiB/s: the default of the API, a choice that shows before it is sent.
  const DEFAULT_RATE = 50;
  // The blocks of a factor: one per broker alive, up to six or the guardrail.
  const FACTORS = 6;

  let map = $state.raw<ClusterMap | null>(null);
  // A plan of the assistant, when it is one of this form.
  const seed = untrack(() => (initial?.kind === `placement.${kind}` ? initial : undefined));
  // The topics whose partitions leave, each with those picked: the topic of the page, whole by
  // default, then those added beside it. The partitions of the page's topic are read from the
  // page, which keeps them up to date; those of an added topic were read when it was added.
  const picks = $state<Chosen[]>(
    untrack(() => (topic ? [{ name: topic, picked: seed?.only ?? seed?.parts?.find((x) => x.topic === topic)?.partitions ?? partitions.map((p) => p.id) }] : [])),
  );
  const partsOf = (c: Chosen) => (c.name === topic ? partitions : (c.parts ?? []));
  const many = $derived(picks.length > 1);
  // The search for a topic to add: drawn at two places (beside the picker, then among the chips), so its state is here.
  let adding = $state(false);
  let addQ = $state('');
  // The topics of a plan that are not read yet: nothing is sent without them.
  let awaited = $state(untrack(() => planTopics(seed?.parts, topic)));
  let unread = $state(false);
  async function addTopic(name: string, only = awaited.find((x) => x.topic === name)?.partitions) {
    if (picks.some((c) => c.name === name)) return;
    try {
      const d = await api.topic(cluster, name);
      const parts = (d.partitions ?? []).map((p) => ({ id: p.id, replicas: p.replicas }));
      if (!picks.some((c) => c.name === name)) picks.push({ name, parts, picked: only ?? parts.map((p) => p.id) });
      awaited = stillAwaited(awaited, name);
    } catch {
      // The topic is gone, or the cluster does not answer: the chip is not added, and one of a plan stays awaited.
    }
  }
  // A plan of several topics: those beside the page's are read, then added with the partitions it names.
  async function readPlan() {
    unread = false;
    for (const x of awaited) await addTopic(x.topic, x.partitions);
    unread = true;
  }
  untrack(readPlan);
  const dropTopic = (name: string) => picks.splice(0, picks.length, ...picks.filter((c) => c.name !== name));
  // The brokers the copies leave: those picked for a topic, those added to the broker of the page otherwise.
  let chosen = $state<number[]>(untrack(() => seed?.from ?? []));
  // The destinations unchecked: every other broker may receive.
  let unchecked = $state<number[]>([]);
  // A rebalance: the part of the cluster it covers, and the brokers that receive nothing.
  const within = untrack(() => seed?.within);
  let scopeKind = $state<ScopeKind>(within?.family ? 'family' : within?.team ? 'team' : within?.topics?.length ? 'topics' : 'all');
  let scopeFamily = $state(within?.family ?? '');
  let scopeTeam = $state(within?.team ?? '');
  let scopeTopics = $state<string[]>(within?.topics ?? []);
  let scopeInternal = $state(!!within?.internal);
  let avoid = $state<number[]>(untrack(() => seed?.avoid ?? []));
  // What the form names, or null while the part chosen has no name yet.
  const scoped = $derived.by((): ActionBody['within'] | null | undefined => {
    if (scopeKind === 'all') return undefined;
    const inner = scopeInternal ? { internal: true } : {};
    if (scopeKind === 'family') return scopeFamily ? { family: scopeFamily, ...inner } : null;
    if (scopeKind === 'team') return scopeTeam ? { team: scopeTeam, ...inner } : null;
    return scopeTopics.length ? { topics: [...scopeTopics], ...inner } : null;
  });
  let factor = $state(untrack(() => seed?.replication ?? replication));
  let mib = $state<number | null>(untrack(() => (seed?.rate ? toMib(seed.rate) : jobRate ? toMib(jobRate) : DEFAULT_RATE)));
  let mode = $state<'elect' | 'balance' | 'away'>(untrack(() => (seed?.away?.length || away?.length ? 'away' : seed?.balance ? 'balance' : 'elect')));
  // The brokers that lose their leaders: taken on the drawing.
  let awayPicked = $state<number[]>(untrack(() => seed?.away ?? away ?? []));
  const modes = $derived<Choice<'elect' | 'balance' | 'away'>[]>([
    { value: 'elect', text: t('placement.mode.elect') },
    { value: 'balance', text: t('placement.mode.balance') },
    ...(topic ? [] : [{ value: 'away' as const, text: t('placement.mode.away') }]),
  ]);
  const removing = $derived(kind === 'leaders' && mode === 'away' && !topic);
  const balance = $derived(kind === 'leaders' && mode === 'balance');
  // The default of the server first, the rates after, off.
  const DEFAULT_PICKED: PickedCriterion[] = [
    { name: 'disk', on: true, tolerance: 10 },
    { name: 'replicas', on: true, tolerance: 10 },
    { name: 'produced', on: false, tolerance: 10 },
    { name: 'read', on: false, tolerance: 10 },
    { name: 'leaders', on: true, tolerance: 10 },
  ];
  // Those of a plan in their order, then the others off.
  let criteria = $state<PickedCriterion[]>(
    untrack(() => {
      const asked = seed?.criteria;
      if (!asked?.length) return DEFAULT_PICKED;
      const named = asked.map((c) => ({ name: c.name, on: true, tolerance: Math.round(c.tolerance * 100) }));
      return [...named, ...DEFAULT_PICKED.filter((d) => !asked.some((c) => c.name === d.name)).map((d) => ({ ...d, on: false }))];
    }),
  );
  const DEFAULT_CRITERIA = 'disk:10 replicas:10 leaders:10';
  const weighed = $derived<PlanCriterion[]>(criteria.filter((c) => c.on).map((c) => ({ name: c.name, tolerance: c.tolerance / 100 })));
  const plain = $derived(criteria.filter((c) => c.on).map((c) => `${c.name}:${c.tolerance}`).join(' ') === DEFAULT_CRITERIA);

  // The ceilings, 0 for none: the CPU in percent, the network of the host in MiB/s. A plan of the
  // assistant keeps its own; otherwise they start from the load, once it is known.
  const ceilinged = $derived(kind === 'rebalance' || kind === 'drain');
  let capCpu = $state<number | null>(untrack(() => Math.round((seed?.cap_cpu ?? 0) * 100)));
  let capNet = $state<number | null>(untrack(() => toMib(seed?.cap_net ?? 0)));
  // What the agents measure: null while the load is read; `any` is whether any broker has a measure.
  let measured = $state<{ any: boolean; cpu: boolean; net: boolean } | null>(null);
  $effect(() => {
    if (!ceilinged) return;
    const ctrl = new AbortController();
    api.load(cluster, ctrl.signal).then(
      (r) => {
        const start = startingCaps(r.items);
        // Agents declared but silent, or measures too old, leave nothing to read.
        measured = { any: start.cpu !== null || start.net !== null, cpu: start.cpu !== null || !!seed?.cap_cpu, net: start.net !== null || !!seed?.cap_net };
        if (!seed) [capCpu, capNet] = [start.cpu ?? 0, start.net ?? 0];
      },
      () => {
        if (!ctrl.signal.aborted) measured = { any: false, cpu: !!seed?.cap_cpu, net: !!seed?.cap_net };
      },
    );
    return () => ctrl.abort();
  });
  const limits = $derived<Partial<ActionBody>>({ ...(capCpu ? { cap_cpu: capCpu / 100 } : {}), ...(capNet ? { cap_net: toRate(capNet) } : {}) });


  // An undo: the partitions the job moved, by topic, read from the server with those that are not
  // where the job left them. They start unchecked, the rest checked.
  interface Back {
    name: string;
    ids: number[];
    moved: Set<number>;
    picked: number[];
  }
  // « Only what is ready » is the whole work whatever the grids say: they are neither read nor drawn.
  const partly = $derived(kind === 'undo' && !readyOnly);
  let back = $state.raw<Back[] | null>(null);
  let backFailed = $state(false);
  let backTry = $state(0);
  const backView = $derived(undoView(back, backFailed));
  $effect(() => {
    void backTry;
    backFailed = false;
    if (!partly || job === undefined) return;
    const ctrl = new AbortController();
    api.undoable(cluster, job, ctrl.signal).then(
      (r) => {
        back = r.topics.map((x) => {
          const moved = new Set(x.moved ?? []);
          return { name: x.topic, ids: x.partitions, moved, picked: x.partitions.filter((id) => !moved.has(id)) };
        });
      },
      () => {
        if (!ctrl.signal.aborted) backFailed = true;
      },
    );
    return () => ctrl.abort();
  });
  const pick = (name: string, picked: number[]) => (back = back?.map((b) => (b.name === name ? { ...b, picked } : b)) ?? null);
  const returning = $derived((back ?? []).filter((b) => b.picked.length > 0));
  const returned = $derived(returning.reduce((n, b) => n + b.picked.length, 0));
  const ofJob = $derived((back ?? []).reduce((n, b) => n + b.ids.length, 0));
  // Everything checked, none of it moved since: the whole undo of the job, as it was before the grids. One
  // checked that moved since is the choice to put it back, which only a partial undo does.
  const whole = $derived(!!back && ofJob > 0 && returned === ofJob && back.every((b) => b.moved.size === 0));
  const some = $derived(partly && !!back && !whole);

  const g = $derived(guardrails(cluster));
  // The topics with something picked: one without any is not part of the move.
  const leaving = $derived(picks.filter((c) => c.picked.length > 0));
  const total = $derived(leaving.reduce((n, c) => n + c.picked.length, 0));
  const gone = $derived(kind === 'move' && broker === undefined ? goneParts(leaving.map((c) => ({ name: c.name, picked: c.picked, ids: partsOf(c).map((x) => x.id) }))) : []);
  // The brokers that hold the partitions picked, today.
  const holding = $derived(
    broker === undefined ? new Set(leaving.flatMap((c) => partsOf(c).filter((x) => c.picked.includes(x.id)).flatMap((x) => x.replicas))) : undefined,
  );
  // A broker that holds none of them any more has nothing to send; the broker of the page always leaves.
  const sources = $derived(broker === undefined ? chosen.filter((id) => holding?.has(id)) : [broker, ...chosen.filter((id) => id !== broker)]);
  // Nothing to send: not a source of the topic, and for a whole broker, one that holds nothing.
  const empty = (b: MapBroker) => (broker === undefined ? !holding?.has(b.id) : b.id === broker || b.replicas === 0);
  const alive = $derived((map?.racks ?? []).flatMap((d) => d.machines.flatMap((m) => m.brokers)).filter((b) => !b.lost).map((b) => b.id));
  const destinations = $derived(alive.filter((id) => !sources.includes(id) && !unchecked.includes(id)));

  const flip = (list: number[], id: number) => (list.includes(id) ? list.filter((x) => x !== id) : [...list, id]);
  /** Some ids in the list or out of it, the others as they were. */
  const put = (list: number[], ids: number[], on: boolean) => (on ? [...list, ...ids.filter((x) => !list.includes(x))] : list.filter((x) => !ids.includes(x)));
  const sorted = (list: number[]) => [...list].sort((a, b) => a - b);

  $effect(() => {
    if (kind !== 'move' && kind !== 'replication' && kind !== 'rebalance' && kind !== 'leaders') return;
    const ctrl = new AbortController();
    api
      .map(cluster, undefined, ctrl.signal)
      .then((m) => (map = m))
      .catch(() => {});
    return () => ctrl.abort();
  });

  // The destinations of a plan, once the brokers are known: the others are
  // unchecked, once.
  let seeded = $state(untrack(() => !seed?.brokers));
  $effect(() => {
    if (seeded || !map || !seed?.brokers) return;
    const to = seed.brokers;
    unchecked = untrack(() => alive.filter((id) => !to.includes(id) && !sources.includes(id)));
    seeded = true;
  });
  // A plan's form shows its preview at once, once filled.
  const previewFirst = $derived(!!seed && seeded);

  // The factors: below min.insync.replicas no write would pass; past the
  // guardrail, a warning, or nothing when it is strict.
  const factors = $derived.by((): Choice<number>[] => {
    const top = Math.max(replication, Math.min(alive.length, Math.max(FACTORS, g.max_replication)));
    return Array.from({ length: top }, (_, i) => {
      const n = i + 1;
      const below = n < minIsr;
      const past = n > g.max_replication;
      const tag = [n === replication ? t('placement.factor.current') : '', n === minIsr ? t('topic.minIsr') : ''].filter(Boolean).join(' · ');
      const why = below ? t('placement.factor.below', { n: minIsr }) : past ? t(g.strict ? 'guard.strict' : 'guard.beyond') : undefined;
      return { value: n, text: String(n), tag: tag || undefined, off: below || (past && g.strict), why, beyond: past && !g.strict };
    });
  });
  const factorNote = $derived(
    [
      minIsr > 1 ? t('placement.factor.below', { n: minIsr }) : '',
      factors.some((c) => c.value > g.max_replication) ? t(g.strict ? 'placement.factor.strict' : 'placement.factor.beyond', { n: g.max_replication }) : '',
    ]
      .filter(Boolean)
      .join(' '),
  );

  const outside = (v: number) => v < g.min_throttle_mib || v > g.max_throttle_mib;

  /** What leaves: one topic, whole or in part, or the partitions of several in a single job; from a broker's page, no topic. */
  const where = (): Partial<ActionBody> => {
    if (broker !== undefined) return {};
    if (leaving.length === 1) {
      const c = leaving[0];
      return { topic: c.name, ...(c.picked.length === partsOf(c).length ? {} : { only: sorted(c.picked) }) };
    }
    return { parts: leaving.map((c) => ({ topic: c.name, partitions: sorted(c.picked) })) };
  };

  const request = $derived.by((): ActionBody | null => {
    if (removing) return awayPicked.length ? { kind: 'placement.leaders', away: sorted(awayPicked) } : null;
    if (kind === 'leaders') return { kind: 'placement.leaders', ...(topic ? { topic } : {}), ...(balance ? { balance: true } : {}) };
    if (!mib || mib <= 0) return null;
    const rate = toRate(mib);
    // The sliders wait for the load: a preview sent before would not carry the ceilings.
    if (ceilinged && (!measured || capCpu === null || capNet === null)) return null;
    if (kind === 'rebalance') {
      if (scoped === null) return null;
      return { kind: 'placement.rebalance', rate, ...limits, ...(plain ? {} : { criteria: weighed }), ...(scoped ? { within: scoped } : {}), ...(avoid.length ? { avoid: [...avoid].sort((a, b) => a - b) } : {}) };
    }
    if (kind === 'drain') return { kind: 'placement.drain', broker, rate, ...limits };
    if (kind === 'undo') {
      // « Only what is ready » is the whole work, whatever moved since: the server keeps what is ready, the grids do not apply.
      if (readyOnly) return { kind: 'placement.undo', job, rate, ready_only: true };
      if (!back) return null;
      if (whole) return { kind: 'placement.undo', job, rate };
      return returned > 0 ? { kind: 'placement.undo', job, rate, parts: returning.map((b) => ({ topic: b.name, partitions: [...b.picked].sort((x, y) => x - y) })) } : null;
    }
    if (kind === 'retry') return { kind: 'placement.retry', job, rate };
    if (kind === 'replication') return factor > 0 ? { kind: 'placement.replication', topic, replication: factor, rate } : null;
    if ((awaited.length && broker === undefined) || gone.length) return null;
    if (!sources.length || !destinations.length) return null;
    return { kind: 'placement.move', ...where(), from: sorted(sources), brokers: sorted(destinations), rate };
  });

  const title = $derived.by(() => {
    if (kind === 'move') {
      if (broker === undefined) return many ? t('action.title.moveParts') : t('action.title.move', { target: picks[0]?.name ?? topic ?? '' });
      return sources.length > 1 ? t('action.title.moveBrokers', { n: sources.length }) : t('action.title.moveBroker', { id: broker });
    }
    if (removing) return t('action.title.leadersAway', { brokers: sorted(awayPicked).join(', ') || '…' });
    if (kind === 'leaders' && balance) return topic ? t('action.title.leadersBalance', { target: topic }) : t('action.title.leadersBalanceAll');
    if (kind === 'leaders') return topic ? t('action.title.leaders', { target: topic }) : t('action.title.leadersAll');
    if (kind === 'drain') return t('action.title.drain', { id: broker ?? '' });
    if (kind === 'retry') return t('action.title.retry', { id: job ?? '' });
    if (kind === 'undo') return t(some ? 'action.title.undoPart' : 'action.title.undo', { id: job ?? '' });
    return kind === 'replication' ? t('action.title.replication', { target: topic ?? '' }) : t('action.title.rebalance');
  });
  // The button of a partial undo counts what the plan takes back: a partition checked that is already back, or moving, is left out of it.
  const planned = (p: ActionPlan) => (p.after as PlacementView | undefined)?.partitions;
  const undoLabel = (p: ActionPlan) => {
    const n = planned(p);
    return n ? tn('action.confirm.undoPart', n) : t('action.confirm.undoPartAny');
  };
  const undoSaid = (p: ActionPlan) => {
    const left = returned - (planned(p) ?? returned);
    return left > 0 ? tn('placement.undo.dropped', left) : '';
  };
  const label = $derived(removing ? t('action.confirm.leadersAway') : kind === 'retry' ? t('action.confirm.retry') : balance ? t('action.confirm.leadersBalance') : some ? undoLabel : t(`action.confirm.${kind}` as Key));
</script>

{#if kind === 'leaders'}
  <ActionPanel {cluster} {title} {request} {label} help={t(removing ? 'placement.help.leadersAway' : balance ? 'placement.help.leadersBalance' : 'placement.help.leaders')} live {onclose}>
    <Blocks label={t('placement.mode')} choices={modes} value={mode} onchange={(v) => (mode = v)} name="leaders-mode" />
    {#if removing}
      {#if map}
        <BrokerPicker
          {map}
          picked={awayPicked}
          ontoggle={(id) => (awayPicked = flip(awayPicked, id))}
          onset={(ids, on) => (awayPicked = put(awayPicked, ids, on))}
          title={t('placement.away.title')}
          name="away"
          off={(b) => b.lost}
        />
      {:else}
        <p class="help muted loading">{t('common.loading')}</p>
      {/if}
    {/if}
  </ActionPanel>
{:else}
  <ActionPanel {cluster} {title} {request} {label} said={some ? undoSaid : undefined} {previewFirst} live={kind === 'undo'} {onclose}>
    <p class="help" data-testid="placement-help">{t(`placement.help.${kind === 'retry' ? 'retry' : some ? 'undoPart' : kind === 'move' && broker !== undefined ? 'moveBroker' : kind}` as Key)}</p>
    {#if kind === 'move' && broker === undefined && unread && awaited.length}
      <p class="note inactive" role="alert" data-testid="plan-unread">{t('placement.plan.unread', { topics: awaited.map((x) => x.topic).join(', ') })} <button type="button" onclick={readPlan}>{t('placement.read.again')}</button></p>
    {/if}
    {#if kind === 'move'}
      <h4 class="step">{t('placement.from.title')}</h4>
      {#if broker === undefined}
        {#if many}
          <p class="help muted" data-testid="parts-help">{t('placement.parts.help')}</p>
          <div class="chips" data-testid="parts-topics">
            {#each picks as c (c.name)}
              <span class="chip" data-testid={`parts-topic-${c.name}`}>
                <span class="mono">{c.name}</span>
                <button type="button" class="x" aria-label={t('placement.parts.remove', { topic: c.name })} onclick={() => dropTopic(c.name)} data-testid={`parts-remove-${c.name}`}>×</button>
              </span>
            {/each}
            <TopicAdder {cluster} taken={picks.map((c) => c.name)} onadd={addTopic} bind:open={adding} bind:q={addQ} />
          </div>
        {/if}
        {#each picks as c (c.name)}
          <PartitionPicker
            ids={partsOf(c).map((x) => x.id)}
            picked={c.picked}
            onchange={(p) => (c.picked = p)}
            title={many ? c.name : t('placement.from.partitions')}
            name={c.name === topic ? 'action-parts' : `parts-${c.name}`}
          />
        {/each}
        {#each gone as g (g.name)}
          <p class="note inactive" role="alert" data-testid="parts-gone">{tn('placement.parts.gone', g.missing.length, { list: g.missing.join(', '), topic: g.name })}</p>
        {/each}
        {#if !many}<TopicAdder {cluster} taken={picks.map((c) => c.name)} onadd={addTopic} bind:open={adding} bind:q={addQ} />{/if}
        {#if many}
          <p class="q" data-testid="parts-count">{tn('placement.parts.partitions', total)}, {tn('placement.parts.topics', leaving.length)}. {t('placement.parts.common')}</p>
        {/if}
      {:else}
        <p class="help strong" data-testid="placement-from-broker">{t('placement.from.broker', { id: broker })}</p>
      {/if}
      <h4 class="step">{t('placement.where.title')}</h4>
      {#if map}
        <!-- A lost broker has copies to send too: they are what most needs to leave. -->
        <BrokerPicker
          {map}
          picked={sources}
          ontoggle={(id) => (chosen = flip(chosen, id))}
          onset={(ids, on) => (chosen = put(chosen, ids, on))}
          title={t('placement.from.brokers')}
          name="from"
          {holding}
          off={empty}
        />
      {/if}
      <h4 class="step">{t('placement.to.title')}</h4>
      {#if map}
        <BrokerPicker
          {map}
          picked={destinations}
          ontoggle={(id) => (unchecked = flip(unchecked, id))}
          onset={(ids, on) => (unchecked = put(unchecked, ids, !on))}
          title={t('placement.to.brokers')}
          name="pick"
          off={(b) => b.lost || sources.includes(b.id)}
          all={() => (unchecked = [])}
          none={() => (unchecked = [...alive])}
        />
      {:else}
        <p class="help muted loading">{t('common.loading')}</p>
      {/if}
    {:else if kind === 'replication'}
      {#if map}
        <Blocks label={t('topic.replication')} choices={factors} value={factor} onchange={(v) => (factor = v)} said={tn('placement.copies', factor)} note={factorNote} name="action-replication" />
      {:else}
        <p class="help muted loading">{t('common.loading')}</p>
      {/if}
    {:else if partly}
      <h4 class="step">{t('placement.undo.what')}</h4>
      {#if backView === 'failed'}
        <p class="note inactive" role="alert" data-testid="undo-unread">{t('placement.undo.unread')} <button type="button" onclick={() => backTry++}>{t('placement.read.again')}</button></p>
      {:else if !back}
        <p class="help muted loading">{t('common.loading')}</p>
      {:else if backView === 'none'}
        <p class="note inactive" data-testid="undo-none">{t('placement.undo.none')}</p>
      {:else}
        <p class="q" data-testid="undo-count">{tn('parts.picked', returned, { total: num(ofJob) })}{ofJob > returned ? ` · ${tn('placement.undo.rest', ofJob - returned)}` : ''}</p>
        {#each back as b (b.name)}
          <PartitionPicker ids={b.ids} picked={b.picked} onchange={(p) => pick(b.name, p)} title={b.name} marked={b.moved} markWord={t('placement.undo.moved')} name={`undo-${b.name}`} />
        {/each}
      {/if}
    {:else if kind === 'rebalance'}
      <RebalanceScope {cluster} bind:kind={scopeKind} bind:family={scopeFamily} bind:team={scopeTeam} bind:topics={scopeTopics} bind:internal={scopeInternal} bind:avoid {map} />
      <CriteriaPicker {criteria} onchange={(c) => (criteria = c)} name="criteria" />
    {/if}
    {#if ceilinged}
      <h4 class="step">{t('placement.cap.title')}</h4>
      {#if measured}
        <div class="cap" class:off={!measured.cpu} inert={!measured.cpu} data-testid="cap-cpu-box">
          <StepSlider
            label={t('placement.cap.cpu')}
            marks={CPU_CAPS}
            value={capCpu}
            onchange={(v) => (capCpu = v)}
            short={(v) => (v === 0 ? t('placement.cap.none') : String(v))}
            words={(v) => (!measured?.cpu ? t('placement.cap.off') : v === 0 ? t('placement.cap.noCeiling') : t('placement.cap.cpuWords', { n: v }))}
            impossible={(v) => v > 100}
            why={() => t('placement.cap.cpuMax')}
            exact={measured.cpu ? { unit: '%' } : undefined}
            name="cap-cpu"
          />
        </div>
        <div class="cap" class:off={!measured.net} inert={!measured.net} data-testid="cap-net-box">
          <StepSlider
            label={t('placement.cap.net')}
            marks={NET_CAPS}
            value={capNet}
            onchange={(v) => (capNet = v)}
            short={(v) => (v === 0 ? t('placement.cap.none') : num(v))}
            words={(v) => (!measured?.net ? t('placement.cap.off') : v === 0 ? t('placement.cap.noCeiling') : t('move.rate', { n: num(v) }))}
            exact={measured.net ? { unit: t('slider.mibs'), decimals: true } : undefined}
            name="cap-net"
          />
        </div>
        {#if !measured.any}
          <p class="note inactive" data-testid="cap-inactive"><b>{t('placement.cap.inactive')}</b> {t('placement.cap.inactiveWhy')}</p>
        {:else}
          <p class="help muted" data-testid="cap-help">{t('placement.cap.help')}</p>
        {/if}
      {:else}
        <p class="help muted loading">{t('common.loading')}</p>
      {/if}
    {/if}
    <StepSlider
      label={t('placement.rate')}
      marks={throttleMarks(g)}
      value={mib}
      onchange={(v) => (mib = v)}
      words={(v) => t('move.rate', { n: num(v) }) + (outside(v) ? ` · ${t('guard.beyond')}` : '')}
      beyond={outside}
      impossible={(v) => g.strict && outside(v)}
      why={() => t('placement.rate.strict', { min: num(g.min_throttle_mib), max: num(g.max_throttle_mib) })}
      exact={{ unit: t('slider.mibs'), decimals: true }}
      name="action-rate"
    />
  </ActionPanel>
{/if}

<style>
  .help {
    flex: 1 1 100%;
    margin: 0;
    font-size: 0.84rem;
  }
  .help.strong {
    font-weight: 500;
  }
  .cap {
    flex: 1 1 100%;
    min-width: 0;
  }
  .cap.off {
    opacity: 0.5;
  }
  .note.inactive {
    flex: 1 1 100%;
    margin: 0;
    padding: 0.3rem 0.55rem;
    border: 1px solid var(--accent-ring);
    border-radius: var(--radius);
    background: color-mix(in srgb, var(--accent) 7%, var(--surface));
    font-size: 0.84rem;
  }
  .chips {
    flex: 1 1 100%;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.03rem 0.55rem;
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    font-size: 0.82rem;
    background: var(--panel);
  }
  .chip .x {
    padding: 0 0.2rem;
    border: none;
    background: none;
    box-shadow: none;
    line-height: 1;
  }
  .q {
    flex: 1 1 100%;
    margin: 0;
    font-size: 0.76rem;
    color: var(--muted);
  }
  .step {
    flex: 1 1 100%;
    margin: 0.3rem 0 0;
    font-size: 0.86rem;
    font-weight: 600;
  }
</style>
