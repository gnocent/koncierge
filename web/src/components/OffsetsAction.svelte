<script lang="ts" module>
  export type OffsetsKind = 'reset' | 'align' | 'delete' | 'clean' | 'transfer';
</script>

<script lang="ts">
  // The offsets of a group: move them, align them on another, delete them,
  // clean a topic of the groups it no longer needs, or pass the reading of a
  // topic to another group. A form, then the preview on the strip of the log.
  // Topics, partitions, the target and the group taken are chosen in blocks,
  // a filter narrowing thousands of them. An active group is refused there,
  // with the reason. A reset to a date of one topic may choose a range of the axis
  // of time: a click on it (the strip, the hours under it, or the axis of the preview) sets
  // the date, and the preview, read again at each date, goes on the same axis (the preview
  // finds it in the context). The date typed is read on the clock of the zone chosen (the browser's,
  // or UTC), which, for the browser's, the night it changes says how (see localDate.ts).
  import { setContext, tick, untrack } from 'svelte';
  import { errorText, MOVE_AXIS, type MoveAxis } from '../lib/actions';
  import { api, type ActionBody, type ActionPlan, type AssignmentPart, type Crossing, type OffsetChange, type Position, type TimelineCommit, type TopicTimeline } from '../lib/api';
  import { resetFileText } from '../lib/groupGestures';
  import type { PlanLine } from '../lib/planCsv';
  import { num } from '../lib/format';
  import { namedPartitions, partitionLimit, targetState } from '../lib/offsetsScope';
  import { carry, local, localMoment, offsetText } from '../lib/localDate';
  import { clusters } from '../lib/clusters.svelte';
  import { onZoneChange } from '../lib/zoneCarry.svelte';
  import { t, tn, type Key } from '../lib/i18n';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import NamePicker from './NamePicker.svelte';
  import OffsetsPlanTable from './OffsetsPlanTable.svelte';
  import PartitionPicker from './PartitionPicker.svelte';
  import PlanImport from './PlanImport.svelte';
  import ScopePicker, { type ScopeMode } from './ScopePicker.svelte';
  import StreamsWarning from './StreamsWarning.svelte';
  import TimeStrip from './TimeStrip.svelte';

  let {
    cluster,
    group,
    kind,
    topics,
    topic,
    initial,
    only,
    stuck = new Set<string>(),
    onclose,
  }: {
    cluster: string;
    group: string;
    kind: OffsetsKind;
    /** The topics of the group. */
    topics: string[];
    /** The topic of a crossing: the action keeps to it, and says so. */
    topic?: string;
    /** A plan the assistant prepared: the form starts from it. */
    initial?: ActionBody;
    /** The partitions of the topic that the action starts on (a gesture opened from the line of a partition); all of them can still be taken. */
    only?: number[];
    /** `topic/partition` of the partitions the group does not move on: ringed in the scope. */
    stuck?: Set<string>;
    onclose: () => void;
  } = $props();

  // A plan of the assistant, when it is one of this form.
  const seed = untrack(() => (initial?.kind === `offsets.${kind}` ? initial : undefined));
  // What this form cannot show as the plan says it, said in words: it then opens on that, and on no other plan. A target, a topic, a partition
  // or a field that it did not know would otherwise become "the end of the log" or "the whole group" without a word.
  const SEEDED = new Set(['kind', 'group', 'to', 'force', 'topics', 'only', 'parts', 'positions', 'streams']);
  function seedProblem(b: ActionBody | undefined): string {
    if (!b || kind !== 'reset') return '';
    const to = b.to ?? '';
    const known = ['earliest', 'latest', 'positions'].includes(to) || /^\d+$/.test(to) || /^date:\d+$/.test(to) || /^shift:[+-]?\d+$/.test(to);
    const outside = (names: string[]) => names.filter((x) => !topics.includes(x));
    const foreign = (b.positions ?? []).map((p) => p.topic).concat(b.topics ?? [], (b.parts ?? []).map((p) => p.topic));
    const unknownKey = Object.keys(b).find((k) => !SEEDED.has(k));
    if (!known) return t('action.seed.target', { to: to || '—' });
    if (unknownKey) return t('action.seed.field', { field: unknownKey });
    if (to === 'positions' && !b.positions?.length) return t('action.seed.positions');
    if (outside(foreign).length) return t('action.seed.topic', { topics: [...new Set(outside(foreign))].join(', ') });
    if (b.parts?.length && (b.topics?.length || b.only?.length)) return t('action.seed.parts');
    if (b.only?.length && (b.topics ?? []).length !== 1) return t('action.seed.only');
    return '';
  }
  const seedBad = untrack(() => seedProblem(seed));
  // The partitions that a plan names are checked once the topic is read.
  let seedLate = $state('');
  const unsupported = $derived(seedBad || seedLate);
  // The partitions of a plan of the assistant, taken as they are: the scope of the plan is not edited here.
  const fixedScope = untrack(() => (!seedBad && seed?.parts?.length ? { parts: seed.parts } : null));
  // The list of the sources: a preview says if a name reads nothing.
  const SOURCES = 200;
  // The groups a transfer may go to, every one of the cluster.
  const TARGETS = 10_000;

  type To = 'earliest' | 'latest' | 'offset' | 'date' | 'relative' | 'positions';
  const asked = untrack(() => seed?.to ?? '');
  let to = $state<To>(
    asked === 'earliest' ? 'earliest' : asked === 'positions' ? 'positions' : /^\d+$/.test(asked) ? 'offset' : asked.startsWith('date:') ? 'date' : /^shift:[+-]?\d+$/.test(asked) ? 'relative' : 'latest',
  );
  // The relative target: back or forward, in messages or in minutes ("N minutes ago" is a date, fixed when the preview is asked).
  const shifted = /^shift:([+-]?)(\d+)$/.exec(asked);
  let relDir = $state<'back' | 'forward'>(shifted && shifted[1] !== '-' ? 'forward' : 'back');
  let relUnit = $state<'messages' | 'minutes'>('messages');
  let relN = $state(shifted ? shifted[2] : '');
  const RELATIVE_PRESETS = { messages: [1, 10, 100, 1000], minutes: [5, 15, 60, 1440] } as const;
  // Minutes only go back: a date is never "in N minutes".
  $effect(() => {
    if (relDir === 'forward' && relUnit === 'minutes') relUnit = 'messages';
  });
  const relCount = $derived(/^\d+$/.test(relN.trim()) && Number(relN) > 0 && Number.isSafeInteger(Number(relN)) ? Number(relN) : 0);
  // Typed as text: an exact offset, without the arrows of a number field.
  let offset = $state(/^\d+$/.test(asked) ? asked : '');
  let date = $state(asked.startsWith('date:') ? local(Number(asked.slice(5))) : '');
  // The instant a click or a plan gave: an hour that comes twice is then the one meant, not the first.
  let exact = $state<number | null>(asked.startsWith('date:') ? Number(asked.slice(5)) : null);
  const fix = (ms: number) => ((exact = ms), (date = local(ms)));
  let source = $state('');
  let keepThis = $state(true);
  let target = $state('');
  let erase = $state(false);
  let picked = $state<string[]>(untrack(() => (topic ? [topic] : seed?.topics?.length ? seed.topics.filter((x) => topics.includes(x)) : [...topics])));
  let groups = $state.raw<{ name: string; members?: number; active?: string }[]>([]);
  let groupsFailed = $state('');
  let groupsTry = $state(0);
  // The partitions of the one topic chosen, and those taken of them.
  let ids = $state.raw<number[]>([]);
  let parts = $state<number[] | null>(null);
  let partsSeeded = $state(false);
  let partsFailed = $state('');
  let partsTry = $state(0);
  // The partitions the gesture asks: those of the line it was opened from, else those of a plan until the topic is read once.
  const wanted = $derived(only?.length ? only : partsSeeded ? undefined : seed?.only);

  const scoped = $derived(topic ? [topic] : topics);
  // A transfer takes one topic: that of the crossing, else the only one read, else the one chosen at the head of the form.
  let chosenTopic = $state('');
  const moved = $derived(topic ?? (topics.length === 1 ? topics[0] : chosenTopic));
  // The scope of a reset of the whole group: the group, topics (and their partitions, picked below), or the partitions one machine holds.
  let scopeMode = $state<ScopeMode>('topics');
  let scopeHost = $state('');
  let machineParts = $state.raw<AssignmentPart[] | null>(null);
  const showScope = $derived(kind === 'reset' && !topic && !fixedScope && !unsupported);
  const picking = $derived(!showScope || scopeMode === 'topics');
  // A zone chosen again keeps the instant: the text is written in it (the exact one of a click or a plan, when the text is its own).
  onZoneChange((was) => (date = exact !== null && local(exact, was) === date ? local(exact) : carry(date, was)));
  const when = $derived(exact !== null && local(exact) === date ? { ms: exact, offset: offsetText(exact), twice: false, gap: false } : localMoment(date));
  // The date of the field, Unix ms (NaN while it is not a whole date, or an hour the clock skips).
  const dateMs = $derived(when.ms);

  $effect(() => {
    if (kind !== 'align' && kind !== 'transfer') return;
    const ctrl = new AbortController();
    void groupsTry;
    groupsFailed = '';
    api
      .groups(cluster, { limit: kind === 'align' ? SOURCES : TARGETS, offset: 0 }, ctrl.signal)
      .then((r) => (groups = (r.items ?? []).filter((g) => g.name !== group).map((g) => ({ name: g.name, members: g.members, active: g.active }))))
      .catch((e) => {
        if (!ctrl.signal.aborted) groupsFailed = errorText(e);
      });
    return () => ctrl.abort();
  });

  // One topic chosen: its partitions are picked in blocks, all at first.
  const one = $derived((kind === 'reset' || kind === 'delete') && !fixedScope && picking && picked.length === 1 ? picked[0] : null);
  $effect(() => {
    const name = one;
    void partsTry;
    ids = [];
    parts = null;
    partsFailed = '';
    if (!name) return;
    const ctrl = new AbortController();
    api
      .topic(cluster, name, undefined, ctrl.signal)
      .then((d) => {
        ids = (d.partitions ?? []).map((p) => p.id);
        const asked = untrack(() => wanted);
        const read = partitionLimit(asked, ids, null);
        // A partition asked that the topic does not have: nothing is taken in its place.
        if (read.refusal === 'gone') {
          seedLate = only?.length ? tn('action.offsets.gone', read.missing.length, { list: read.missing.join(', '), topic: name }) : t('action.seed.partitions', { topic: name });
          parts = [];
        } else parts = asked?.length && !partsSeeded ? [...asked] : [...ids];
        partsSeeded = true;
      })
      .catch((e) => {
        if (!ctrl.signal.aborted) partsFailed = errorText(e);
      });
    return () => ctrl.abort();
  });

  // What a relative target asks, as the API reads it. Going back sends `force`: the direction chosen is the agreement. The date of
  // "N minutes ago" is fixed here, when the request is made, and the preview then shows the first message from that instant.
  const relative = $derived.by((): { to: string; force?: boolean } | null => {
    if (to !== 'relative' || !relCount) return null;
    if (relUnit === 'minutes') return { to: `date:${untrack(() => Date.now()) - relCount * 60_000}`, force: true };
    return relDir === 'back' ? { to: `shift:-${relCount}`, force: true } : { to: `shift:+${relCount}` };
  });
  const target_ = $derived.by(() => {
    if (to === 'positions') return 'positions';
    if (to === 'relative') return relative?.to ?? '';
    if (to === 'offset') return /^\d+$/.test(offset.trim()) ? offset.trim() : '';
    if (to === 'date') return Number.isFinite(dateMs) ? `date:${dateMs}` : '';
    return to;
  });

  // --- the axis of time of a reset to a date --------------------------------------------------
  const RANGES = ['all', '1h', '6h', '24h', '72h'] as const;
  type Range = (typeof RANGES)[number];
  let range = $state<Range>('all');
  const ranges = $derived<Choice<Range>[]>(RANGES.map((r) => ({ value: r, text: t(`time.range.${r}` as Key) })));
  // One topic only: the axis is the one of a topic. "all" is no axis, the strip of offsets of the preview.
  const axisOn = $derived(kind === 'reset' && to === 'date' && !!one && range !== 'all');
  setContext(MOVE_AXIS, (): MoveAxis | undefined => (axisOn && Number.isFinite(dateMs) ? { range, at: dateMs, pick: fix } : undefined));

  let axisTl = $state.raw<TopicTimeline | null>(null);
  let axisFailed = $state('');
  $effect(() => {
    const name = axisOn ? one : null;
    const r = range;
    axisTl = null;
    axisFailed = '';
    if (!name) return;
    const ctrl = new AbortController();
    api
      .topicTimeline(cluster, name, { range: r }, ctrl.signal)
      .then((v) => (axisTl = v))
      .catch((e) => {
        if (!ctrl.signal.aborted) axisFailed = errorText(e);
      });
    return () => ctrl.abort();
  });
  // The axis adds up the partitions the reset concerns.
  const strip = $derived.by(() => {
    if (!axisTl) return null;
    const keep = parts ? new Set(parts) : null;
    return keep ? { ...axisTl, items: axisTl.items.filter((i) => keep.has(i.partition)) } : axisTl;
  });
  const noCommits = new Map<string, Map<number, TimelineCommit | null>>();
  const noMoves = new Map<number, OffsetChange>();
  const noColours = new Map<string, string>();
  const noLags = new Map<string, number>();
  const stateless = () => undefined;
  // Every topic is what the API does by default; a cleaning names them. The partitions of a plan of the assistant go as the plan has them.
  const scope = $derived(
    fixedScope ?? (showScope && scopeMode === 'machine' ? { parts: machineParts ?? [] } : showScope && scopeMode === 'all' ? {} : picked.length === scoped.length && !topic ? {} : { topics: picked }),
  );
  const taken = $derived(fixedScope || !picking || !one ? {} : partitionLimit(wanted, parts === null ? null : ids, parts));
  const limit = $derived(taken.refusal ? {} : taken);
  // Going back is asked by the direction chosen, or was by the plan opened and is still the one asked.
  const forced = $derived(!!relative?.force || (!!seed?.force && !!target_ && target_ === asked));
  // Marked active: with members, or, for a group that assigns its partitions itself, committing.
  const busy = $derived(groups.filter((g) => targetState(g) === 'active').map((g) => g.name));
  const unread = $derived(groups.filter((g) => targetState(g) === 'unknown').map((g) => g.name));

  // The plan by partition, and what is typed in it by hand. The table keeps the last plan while the draft changes (the preview shown is then
  // away until it is asked again), and the draft is kept as long as what the plan is made of (target, scope) does not change.
  let tabledPlan = $state.raw<ActionPlan | null>(null);
  const rowKey = (r: { topic: string; partition: number }) => `${r.topic}/${r.partition}`;
  // The positions of a plan of the assistant are lines typed: they stay in the request whatever the plan proposes for them.
  const seeded = untrack(() => (seedBad ? [] : (seed?.positions ?? [])));
  let draft = $state<Record<string, string>>(Object.fromEntries(seeded.map((p) => [rowKey(p), String(p.offset)])));
  let typedKeys = $state.raw(new Set(seeded.map(rowKey)));
  let onlyEdited = $state(false);
  let proposal = $state.raw(new Map<string, number>());
  const invalid = $derived(Object.values(draft).some((x) => !/^\d+$/.test(x.trim())));
  const positions = $derived(
    Object.entries(draft)
      .filter(([k, x]) => /^\d+$/.test(x.trim()) && (typedKeys.has(k) || proposal.get(k) !== Number(x)))
      .map(([k, x]) => {
        const i = k.lastIndexOf('/');
        return { topic: k.slice(0, i), partition: Number(k.slice(i + 1)), offset: Number(x) };
      })
      .sort((a, b) => a.topic.localeCompare(b.topic) || a.partition - b.partition),
  );
  // What the plan is made of, hands apart.
  const basis = $derived(kind === 'reset' && target_ ? JSON.stringify([target_, forced, scope, limit]) : '');
  let basisSeen = untrack(() => basis);
  $effect(() => {
    if (basis === basisSeen) return;
    basisSeen = basis;
    untrack(() => {
      tabledPlan = null;
      draft = {};
      typedKeys = new Set();
      onlyEdited = false;
      proposal = new Map();
    });
  });
  // A Kafka Streams application: the plan says so (`streams_app`) with its internal topics, and the box of agreement goes in the request.
  let streamsOk = $state(false);
  let streamsInternal = $state.raw<string[] | null>(null);
  function planArrived(p: ActionPlan | null) {
    shown = p;
    const said = p ? [...p.blockers, ...p.warnings].find((n) => n.code === 'streams_app') : undefined;
    if (said) streamsInternal = said.names ?? [];
    if (!p || p.kind !== 'offsets.reset' || !p.changes?.length) return;
    tabledPlan = p;
    // What the plan proposes: the rows that no hand had changed when it was asked.
    const sent = new Set((request?.positions ?? []).map(rowKey));
    const next = new Map(proposal);
    for (const c of p.changes) if (!typedKeys.has(rowKey(c)) && (!sent.has(rowKey(c)) || !next.has(rowKey(c)))) next.set(rowKey(c), c.new);
    proposal = next;
  }
  // A plan of positions read from a file: its topics are the scope, its lines the positions typed (the draft is set once the form has
  // seen the new target, which would otherwise empty it).
  let importing = $state(false);
  async function fillPlan(lines: PlanLine[]) {
    importing = false;
    scopeMode = 'topics';
    picked = [...new Set(lines.map((l) => l.topic))];
    to = 'positions';
    await tick();
    draft = Object.fromEntries(lines.map((l) => [rowKey(l), String(l.offset)]));
    typedKeys = new Set(lines.map(rowKey));
    onlyEdited = false;
  }
  const edit = (k: string, text: string) => (draft = { ...draft, [k]: text });
  const revert = (k: string) => {
    const { [k]: _, ...rest } = draft;
    draft = rest;
  };
  const request = $derived.by((): ActionBody | null => {
    // A plan that this form cannot show has no request: nothing is asked in its place.
    if (unsupported) return null;
    // A group without any offset has its preview too: it says there is nothing to do.
    if (showScope && scopeMode === 'machine' && !machineParts?.length) return null;
    if (!fixedScope && picking && scoped.length && !picked.length) return null;
    if (!fixedScope && picking && one && parts !== null && !parts.length) return null;
    // Partitions asked and not read, or gone: nothing is asked on the whole topic in their place.
    if (taken.refusal) return null;
    if (kind === 'reset') {
      if (!target_ || invalid) return null;
      const base: ActionBody = { kind: 'offsets.reset', group, to: target_, ...(forced ? { force: true } : {}), ...scope, ...limit };
      // The rows changed by hand replace the lines of the target; alone, they are the only ones to move.
      const agreed = streamsOk ? { streams: true } : {};
      if (to === 'positions') return positions.length ? { ...base, ...agreed, positions } : null;
      if (!positions.length) return { ...base, ...agreed };
      return onlyEdited ? { ...base, ...agreed, to: 'positions', positions } : { ...base, ...agreed, positions };
    }
    if (kind === 'align') return source.trim() ? { kind: 'offsets.align', group, source: source.trim(), ...scope } : null;
    if (kind === 'delete') return { kind: 'offsets.delete', group, ...scope, ...limit };
    if (kind === 'transfer') return moved && target && target !== group ? { kind: 'offsets.transfer', group: target, source: group, topic: moved, ...(erase ? { erase } : {}) } : null;
    return picked.length ? { kind: 'offsets.clean', topics: picked, ...(keepThis ? { keep: group } : {}) } : null;
  });

  const titleKey = $derived((kind === 'delete' ? 'action.title.offsetsDelete' : `action.title.${kind}`) as Key);
  const plainTitle = $derived(
    kind === 'transfer' ? (moved ? t(titleKey, { group, topic: moved }) : t('action.transfer')) : topic ? t('action.title.on', { title: t(titleKey, { group }), topic }) : t(titleKey, { group }),
  );
  const named = $derived(namedPartitions(only, parts === null ? null : ids, parts));
  const title = $derived(
    !named.length ? plainTitle : named.length > 8 ? tn('action.title.partitionCount', named.length, { title: plainTitle }) : tn('action.title.partitions', named.length, { title: plainTitle, list: named.join(', ') }),
  );
  const help = $derived.by(() => {
    if (kind === 'delete') return t('action.help.offsetsDelete');
    if (kind === 'clean') return t('action.help.clean');
    if (kind === 'transfer') return moved ? t('action.help.transfer', { group, topic: moved }) : undefined;
    return undefined;
  });
  const choices = (['earliest', 'latest', 'offset', 'date', 'relative'] as const).map((v) => ({ value: v, text: t(`action.reset.${v}`) }));
  const dirs = $derived<Choice<'back' | 'forward'>[]>([
    { value: 'back', text: t('action.relative.back') },
    { value: 'forward', text: t('action.relative.forward') },
  ]);
  const units = $derived<Choice<'messages' | 'minutes'>[]>(
    relDir === 'forward' ? [{ value: 'messages', text: t('action.relative.messages') }] : [
      { value: 'messages', text: t('action.relative.messages') },
      { value: 'minutes', text: t('action.relative.minutes') },
    ],
  );
  // The plan shown, as a table by partition (a reset only): what a row says comes from the warnings of the plan and from the crossing of the one topic.
  let shown = $state.raw<ActionPlan | null>(null);
  let crossing = $state.raw<Crossing | null>(null);
  $effect(() => {
    const name = kind === 'reset' ? (topic ?? one) : null;
    crossing = null;
    if (!name) return;
    const ctrl = new AbortController();
    api
      .crossing(cluster, group, name, undefined, ctrl.signal)
      .then((c) => (crossing = c))
      .catch(() => {});
    return () => ctrl.abort();
  });
  const tabled = $derived(kind === 'reset' ? tabledPlan : null);
  // The preview is to be made again: the draft says what the one shown does not.
  const stale = $derived(!!tabled && shown?.kind !== 'offsets.reset');
  const boundedRows = $derived(new Set(tabled?.warnings.find((w) => w.code === 'shift_bounded')?.names ?? []));
  const stuckRows = $derived(new Set((crossing?.positions ?? []).filter((p) => p.stalled_since !== undefined).map((p) => `${crossing?.topic}/${p.partition}`)));
  const machines = $derived.by(() => {
    const m = new Map<number, string>();
    for (const h of crossing?.holders ?? []) for (const p of h.partitions) m.set(p, h.client_host.replace(/^\//, ''));
    return m;
  });
  // A Kafka Streams application: the command of its tool does this gesture exactly, or reads a file of the positions of the plan when the gesture is
  // not on whole topics (partitions, typed positions); the positions of the others come from the group.
  const partialGesture = $derived(!!fixedScope || !!limit.only || to === 'positions' || positions.length > 0);
  let current = $state.raw<Position[] | null>(null);
  $effect(() => {
    if (!streamsInternal || !partialGesture) return;
    const ctrl = new AbortController();
    api
      .group(cluster, group, undefined, ctrl.signal)
      .then((d) => (current = (d.positions ?? []).length >= d.positions_total ? (d.positions ?? []) : null))
      .catch(() => (current = null));
    return () => ctrl.abort();
  });
  const inputTopics = $derived(fixedScope ? [...new Set(fixedScope.parts.map((x) => x.topic))] : picked);
  const streamsFile = $derived.by(() => {
    const p = shown;
    const whole = !!p && p.kind === 'offsets.reset' && !!p.changes?.length && (p.changes_total ?? p.changes.length) <= p.changes.length && p.blockers.every((b) => b.code === 'streams_app');
    return partialGesture && whole && p && current ? resetFileText(inputTopics.filter((x) => !(streamsInternal ?? []).includes(x)), p.changes ?? [], current) : null;
  });
  const asked_ = $derived(to === 'relative' && relUnit === 'messages' && relDir === 'back' ? relCount : undefined);
  const aheadSay = $derived(to === 'relative' && relUnit === 'minutes' && relCount ? t('action.table.mark.ahead.minutes', { n: num(relCount) }) : '');
  const relSay = $derived(relCount ? t(relUnit === 'minutes' ? 'action.relative.say.minutes' : (`action.relative.say.${relDir}.messages` as Key), { n: num(relCount) }) : '');
</script>

<ActionPanel {cluster} {title} {request} label={t(kind === 'delete' ? 'action.confirm.offsetsDelete' : (`action.confirm.${kind}` as Key))} {help} live={axisOn} previewFirst={!!seed && !unsupported && (!seed.only || partsSeeded)} onplan={planArrived} previewLabel={tabled ? t('action.refresh') : undefined} {onclose}>
  {#if unsupported}
    <p class="banner warn" role="alert" data-testid="offsets-seed-error">{unsupported}</p>
  {/if}
  {#if groupsFailed && (kind === 'align' || kind === 'transfer')}
    <p class="banner warn small" role="alert" data-testid="offsets-groups-error">{t('action.offsets.groups.failed', { msg: groupsFailed })} <button type="button" class="link" onclick={() => groupsTry++} data-testid="offsets-groups-retry">{t('action.offsets.retry')}</button></p>
  {/if}
  {#if showScope}
    <ScopePicker
      {cluster}
      {group}
      mode={scopeMode}
      host={scopeHost}
      topics={picked}
      {stuck}
      onmode={(m) => {
        scopeMode = m;
        if (m !== 'machine') machineParts = null;
      }}
      onhost={(h, parts) => {
        scopeHost = h;
        machineParts = parts;
      }}
    />
  {/if}
  {#if kind === 'reset' && !unsupported}
    <Blocks label={t('action.reset.to')} {choices} value={to} onchange={(v: To) => (to = v)} name="offsets-to" />
    {#if to === 'date' && one}
      <Blocks label={t('action.reset.range')} choices={ranges} value={range} onchange={(r: Range) => (range = r)} name="offsets-range" />
    {/if}
    {#if to === 'offset'}<label>{t('action.reset.offset')}<input type="text" inputmode="numeric" autocomplete="off" aria-invalid={!!offset.trim() && !target_} bind:value={offset} data-testid="offsets-offset" /></label>{/if}
    {#if to === 'date'}<label>{t('action.reset.date')}<input type="datetime-local" step="1" bind:value={date} aria-invalid={when.gap} data-testid="offsets-date" />{#if when.offset}<span class="zone" data-testid="offsets-zone">{when.offset}</span>{/if}</label>{/if}
    {#if to === 'date' && when.gap}<p class="note warn" role="alert" data-testid="offsets-gap">{t('action.reset.gap')}</p>{/if}
    {#if to === 'relative'}
      <Blocks label={t('action.relative.dir')} choices={dirs} value={relDir} onchange={(v: 'back' | 'forward') => (relDir = v)} name="offsets-rel-dir" />
      <Blocks label={t('action.relative.unit')} choices={units} value={relUnit} onchange={(v: 'messages' | 'minutes') => (relUnit = v)} name="offsets-rel-unit" />
      <label>{t(`action.relative.n.${relUnit}` as Key)}<input type="text" inputmode="numeric" autocomplete="off" aria-invalid={!!relN.trim() && !relCount} bind:value={relN} data-testid="offsets-rel-n" /></label>
      <div class="presets" role="group" aria-label={t('action.relative.presets')}>
        {#each RELATIVE_PRESETS[relUnit] as n (n)}
          <button type="button" class="chip" class:on={relCount === n} aria-pressed={relCount === n} onclick={() => (relN = String(n))} data-testid={`offsets-rel-preset-${n}`}>{num(n)}</button>
        {/each}
      </div>
      {#if relSay}<p class="note" data-testid="offsets-rel-say">{relSay}</p>{/if}
    {/if}
    {#if !fixedScope}
      <p class="note" data-testid="offsets-import-line"><button type="button" class="link" onclick={() => (importing = !importing)} aria-pressed={importing} data-testid="offsets-import-open">{t('action.import.open')}</button></p>
    {/if}
    {#if importing}<PlanImport {cluster} {topics} onfill={fillPlan} onclose={() => (importing = false)} />{/if}
    {#if to === 'date' && when.twice}<p class="note" data-testid="offsets-twice">{t('action.reset.twice', { offset: when.offset })}</p>{/if}
  {:else if kind === 'align'}
    <label class="grow">{t('action.align.source')}
      <input type="text" list="offsets-sources" bind:value={source} autocomplete="off" data-testid="offsets-source" />
      <datalist id="offsets-sources">
        {#each groups as g (g.name)}<option value={g.name}></option>{/each}
        <option value="oldest">{t('action.align.oldest')}</option>
        <option value="newest">{t('action.align.newest')}</option>
      </datalist>
    </label>
  {:else if kind === 'transfer'}
    {#if !topic && topics.length > 1}
      <NamePicker title={t('action.transfer.topic')} names={topics} picked={chosenTopic ? [chosenTopic] : []} onchange={(v) => (chosenTopic = v[0] ?? '')} single name="transfer-topic" />
    {/if}
    <NamePicker title={t('action.transfer.to')} names={groups.map((g) => g.name)} picked={target ? [target] : []} onchange={(v) => (target = v[0] ?? '')} single free marked={new Set(busy)} markWord={t('action.transfer.active')} unknown={new Set(unread)} unknownWord={t('action.transfer.unknown')} name="transfer-target" />
    <p class="note" data-testid="transfer-stopped">{t('action.transfer.stopped')}</p>
    <label class="check"><input type="checkbox" bind:checked={erase} data-testid="transfer-erase" /> {t('action.transfer.erase', { group })}</label>
  {/if}

  {#if fixedScope && !unsupported}
    <p class="note" data-testid="offsets-fixed-scope">{t('action.seed.scope', { parts: fixedScope.parts.map((x) => `${x.topic} (${x.partitions.join(', ')})`).join(' ; ') })}</p>
  {/if}
  {#if to === 'positions' && !unsupported}
    <p class="note" data-testid="offsets-typed-only">{t('action.seed.typed', { n: num(positions.length) })}</p>
  {/if}

  {#if kind !== 'transfer' && scoped.length > 1 && !fixedScope && !unsupported && picking}
    <NamePicker title={t('action.offsets.topics')} names={scoped} {picked} onchange={(v) => (picked = v)} name="offsets-topics" />
  {/if}

  {#if one && parts === null && !unsupported && picking}
    {#if partsFailed}
      <p class="banner warn small" role="alert" data-testid="offsets-parts-error">{t('action.offsets.unread.failed', { msg: partsFailed })} <button type="button" class="link" onclick={() => partsTry++} data-testid="offsets-parts-retry">{t('action.offsets.retry')}</button></p>
    {:else if wanted?.length}
      <p class="note" data-testid="offsets-parts-unread">{t('action.offsets.unread')}</p>
    {/if}
  {/if}

  {#if one && ids.length && !unsupported && picking}
    <PartitionPicker {ids} picked={parts ?? ids} onchange={(v) => (parts = v)} title={t('action.offsets.parts', { topic: one })} name="offsets-parts" />
  {/if}

  {#if axisOn}
    <div class="axis" data-testid="offsets-axis">
      <p class="note">{t('action.reset.pickSay', { n: num(strip?.items.length ?? 0) })}</p>
      {#if strip}
        <TimeStrip
          tl={strip}
          commits={noCommits}
          colours={noColours}
          stateOf={stateless}
          lags={noLags}
          aggregate
          canRead
          fixed={Number.isFinite(dateMs) ? dateMs : undefined}
          reset={noMoves}
          onpick={fix}
        />
      {:else if axisFailed}
        <p class="banner warn small" role="alert" data-testid="offsets-axis-error">{t('common.error', { msg: axisFailed })}</p>
      {:else}
        <p class="muted loading">{t('common.loading')}</p>
      {/if}
      <p class="banner info small" data-testid="offsets-clocks">{t('action.reset.clocks')}</p>
    </div>
  {/if}

  {#if kind === 'reset' && streamsInternal}
    <StreamsWarning application={group} internal={streamsInternal} inputs={inputTopics} to={request?.to ?? target_} partial={partialGesture} file={streamsFile} brokers={`<brokers ${clusters.byId(cluster)?.name ?? cluster}>`} agreed={streamsOk} onagree={(v) => (streamsOk = v)} />
  {/if}

  {#if tabled}
    <label class="check only"><input type="checkbox" bind:checked={onlyEdited} disabled={!positions.length} data-testid="plan-only-edited" /> {t('action.table.only')}</label>
    <OffsetsPlanTable {cluster} {group} changes={tabled.changes ?? []} total={tabled.changes_total} bounded={boundedRows} stuck={stuckRows} {machines} asked={asked_} {aheadSay} {draft} {proposal} {stale} onedit={edit} onrevert={revert} />
  {/if}

  {#if kind === 'clean'}
    <label class="check"><input type="checkbox" bind:checked={keepThis} data-testid="offsets-keep" /> {t('action.clean.keep', { group })}</label>
  {/if}
</ActionPanel>

<style>
  .axis {
    flex: 1 1 100%;
    min-width: 0;
    display: grid;
    gap: var(--s1);
  }
  .axis .note {
    flex: none;
  }
  .axis .banner {
    margin: 0;
  }
  .zone {
    margin-left: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .presets {
    display: flex;
    gap: var(--s1);
    flex-wrap: wrap;
    align-items: flex-end;
  }
  .chip {
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: 999px;
    background: var(--panel);
    color: var(--text);
    cursor: pointer;
    font-family: inherit; font-size: inherit; font-weight: inherit; line-height: inherit;
    font-size: var(--t1);
  }
  .chip.on {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .link {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit; font-size: inherit; font-weight: inherit; line-height: inherit;
    text-decoration: underline;
  }
  .note.warn {
    color: var(--warn-ink);
  }
  .note {
    flex: 1 1 100%;
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
