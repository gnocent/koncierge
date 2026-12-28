<script lang="ts">
  // Topic › History: what happened to it? What changed stands on the first line and falls through every band onto what it moved: what is
  // written and read, the size, the leaders. This file reads what the tab alone needs and puts the bands together.
  import { fewest, type ReadLine } from '../../../lib/readout';
  import { rateCell, rateLine } from './bytes';
  import { TINTS } from '../../../lib/groupDraw';
  import { untrack } from 'svelte';
  import ExportButton from '../../../components/ExportButton.svelte';
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import AnnotationCard from '../../../components/AnnotationCard.svelte';
  import { noteDraft, noteKey } from '../../../lib/noteDraft.svelte';
  import { reloadRails } from '../../../components/TimeRail.svelte';
  import { reloadMarks } from '../../../lib/marksRead.svelte';
  import PartitionChrono from '../../../components/PartitionChrono.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import Frieze from '../../../components/group/draw/Frieze.svelte';
  import type { FriezeBand } from '../../../components/group/draw/frieze.types';
  import { api, type CurvePoint, type PartitionStates } from '../../../lib/api';
  import type { ChronicleAnswer } from '../../../lib/api/chronicle';
  import type { Flow as FlowAnswer } from '../../../lib/api/flow';
  import { clusters } from '../../../lib/clusters.svelte';
  import { ruleLines } from '../../../lib/clusterRules.svelte';
  import { asCompare, compareShift, COMPARES, shifted, unavailable, type Compare } from '../../../lib/curveCompare';
  import { curveFoot, type Why } from '../../../lib/curveFoot.svelte';
  import { snapshotJob, type Format } from '../../../lib/export';
  import { bytes, dateTime } from '../../../lib/format';
  import { bandColumns, onColumns } from '../../../lib/groupCompare';
  import { readPeriod, settled } from '../../../lib/groupRead';
  import { count, DASH, hour, per, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { Poll } from '../../../lib/poll.svelte';
  import { writeChoice } from '../../../lib/topics/address';
  import { router, enc } from '../../../lib/router.svelte';
  import { room as measured } from '../../../lib/room';
  import { bandHours, bandOff } from '../../../lib/usualBand';
  import type { TabProps } from '../tabs';
  import { advice, unmeasuredAdvice, type Pick } from './advice';
  import Curves from '../Curves.svelte';
  import Around from './Around.svelte';
  import Detail from './Detail.svelte';
  import { again } from '../../../lib/again.svelte';
  import Disk from './Disk.svelte';
  import { lastOf, pastFacts, type Note, reuses } from './facts';
  import Flow from './Flow.svelte';
  import { absences, nextPill, pastAt, pastFrame } from './frame';
  import Leaders from './Leaders.svelte';
  import Parts from './Parts.svelte';
  import { partitionAsked } from './parts';
  import { changeRows } from './table';
  import Table from './Table.svelte';
  import { topline } from './top';

  let { cluster, name, base, keep, at, win, topic, timeline, mute, shut, propose, marksScope, markRead, droite = $bindable(), pied = $bindable(), conseils = $bindable(), voies = $bindable() }: TabProps = $props();

  interface Read {
    key: string;
    to: number;
    flow: FlowAnswer | null;
    size: CurvePoint[];
    chronicle: ChronicleAnswer | null;
    history: { items: PartitionStates[]; truncated: boolean } | null;
    /** A read failed and an earlier answer stands for it: `to` stays that of the earlier reading. */
    old: boolean;
  }
  const poll = new Poll();
  let last = $state.raw<Read | null>(null);
  const key = $derived(`${cluster}|${name}|${at}|${win}`);
  const read = $derived(last?.key === key ? last : null);
  $effect(() => {
    const [c, n, d, w, k] = [cluster, name, at, win, key];
    untrack(() => {
      poll.reset();
      poll.start(async (signal) => {
        const { from, to, cols } = readPeriod(w, d ?? Date.now());
        const [flow, size, chronicle, history] = await Promise.allSettled([
          api.flow(c, { topic: n, series: '1', cols: String(cols), from: String(from), to: String(to) }, d, signal),
          api.curve(c, 'topic_bytes', n, from, to, d, signal),
          api.chronicle(c, { kind: 'topic', name: n, from, to, near: 'near' }, signal),
          api.partitionsHistory(c, n, from, to, signal),
        ] as const);
        if (signal.aborted) return;
        if (flow.status === 'rejected' && !last) throw flow.reason;
        const kept = last?.key === k ? last : null;
        const old = reuses([flow, size, chronicle, history], [kept?.flow, kept?.size.length, kept?.chronicle, kept?.history]);
        last = {
          key: k,
          to: old ? kept!.to : to,
          old,
          flow: settled<FlowAnswer | null>(flow, kept?.flow ?? null),
          size: settled<CurvePoint[]>(size, kept?.size ?? []),
          chronicle: settled<ChronicleAnswer | null>(chronicle, kept?.chronicle ?? null),
          history: settled<Read['history']>(history, kept?.history ?? null),
        };
      }, d === undefined);
    });
    return () => poll.stop();
  });

  const facts = $derived.by(() => {
    if (!read) return null;
    const to = read.to / 1000;
    return pastFacts({ topic, flow: read.flow, size: read.size, chronicle: read.chronicle, history: read.history, from: readPeriod(win, read.to).from / 1000, to, live: at === undefined, historyFrom: clusters.byId(cluster)?.history_from });
  });
  const offline = $derived(at === undefined ? (topic.partitions ?? []).filter((p) => p.leader < 0).length : 0);
  const old = $derived(read?.old ? read.to / 1000 : undefined);
  const top = $derived(facts ? topline({ facts, old, offline, stale: mute === undefined ? undefined : mute / 1000, now: Date.now() / 1000, words: { t, tn }, past: at !== undefined }) : null);

  // « Comparer à »: the written and the size a shift earlier, and the usual of the written.
  const length = $derived.by(() => {
    const p = readPeriod(win, at ?? Date.now());
    return p.to - p.from;
  });
  const offs = $derived(Object.fromEntries(COMPARES.flatMap((c) => {
    const why = unavailable(c, 'topic_end', length, at ?? Date.now(), Date.now(), clusters.byId(cluster)?.history_from);
    return why ? [[c, why]] : [];
  })) as Partial<Record<Compare, Why>>);
  const cmp = $derived.by(() => {
    const c = asCompare(router.query.get('cmp'));
    return c && !offs[c] ? c : undefined;
  });
  const noBand = $derived(bandOff('topic_end', name, length));
  const usually = $derived(router.query.get('usual') === 'band' && !noBand);
  const footId = Symbol();
  $effect(() => {
    // In the curves view each curve speaks for itself at the foot.
    if (curves) return;
    // Read, and with no hour that has a usual: the cluster has less than the 7 days it takes.
    const why = noBand ?? (usually && past?.key === pastKey && past.usual && !past.usual.length ? ('absent' as const) : undefined);
    const says = { off: offs, habituel: !why, sansHabituel: why };
    return untrack(() => curveFoot.inscrire(footId, says));
  });

  let past = $state.raw<{ key: string; made: CurvePoint[] | null; size: CurvePoint[] | null; usual: CurvePoint[] | null } | null>(null);
  const comparing = new Poll();
  const pastKey = $derived(`${key}|${cmp}|${usually}`);
  $effect(() => {
    const [c, n, d, w, shift, band, k] = [cluster, name, at, win, cmp, usually, pastKey];
    untrack(() => {
      comparing.stop();
      if (!shift && !band) return;
      comparing.start(async (signal) => {
        const { from, to } = readPeriod(w, d ?? Date.now());
        const by = shift ? compareShift(shift) * 1000 : 0;
        const earlier = (kind: 'topic_end' | 'topic_bytes') => (shift ? api.curve(c, kind, n, from - by, to - by, d === undefined ? undefined : d - by, signal) : null);
        const [made, size, usual] = await Promise.all([earlier('topic_end'), earlier('topic_bytes'), band ? api.usualBand(c, 'topic_end', n, from, to, signal) : null]);
        if (!signal.aborted) past = { key: k, made, size, usual };
      }, d === undefined, 60_000);
    });
    return () => comparing.stop();
  });
  const was = $derived.by(() => {
    if (!facts?.made.length || past?.key !== pastKey) return {};
    const columns = { from: facts.from, step: facts.step, cols: facts.made.length };
    const moved = (points: CurvePoint[] | null) => (points && cmp ? onColumns(shifted(points, cmp).runs.flat(), columns) : undefined);
    return { made: moved(past.made), size: moved(past.size), usual: past.usual ? bandColumns(bandHours(past.usual), columns) : undefined };
  });

  // The first line: the kinds kept by the filters, the change chosen in the address.
  const KINDS = ['config', 'leaders', 'partitions'] as const;
  const kindOf = (kind: string): (typeof KINDS)[number] => (kind === 'config' || kind === 'leaders' ? kind : 'partitions');
  const off = $derived(router.query.get('off')?.split(',') ?? []);
  const lu = $derived(router.query.get('lu'));
  // With nothing asked, the last setting changed, else the last change; a hole in the collection speaks before them.
  const chosen = $derived.by(() => {
    if (!facts) return null;
    if (lu) return facts.changes.find((c) => lu === `change:${c.key}`) ?? null;
    return facts.holes.length ? null : ([...facts.changes].reverse().find((c) => c.kind === 'config') ?? facts.changes.at(-1) ?? null);
  });
  let width = $state(960);
  const frame = $derived(facts ? pastFrame(facts, { t, tn }, Math.max(200, width - (width < 700 ? 80 : 360))) : null);
  const pills = $derived(frame?.pills.map((p) => ({ ...p, shut: off.includes(kindOf(facts!.changes.find((c) => c.key === p.id)!.kind)) })));
  const chosenBand = $derived(!chosen ? (lu === 'messages' || (facts && !lu && !facts.holes.length) ? 'made' : '') : chosen.kind === 'config' ? (chosen.setting.startsWith('retention.') ? 'size' : 'made') : chosen.kind === 'leaders' || chosen.kind === 'replicas' ? 'leaders' : 'made');

  let col = $state<number | null>(null);
  const instant = $derived(facts ? pastAt(facts, facts.from + ((col ?? (facts.made.length || 1) - 1) + 0.5) * facts.step) : null);
  const short = (s: string) => (s.length > 21 ? `${s.slice(0, 19)}…` : s);

  // What the filters of the foot leave around the topic.
  const deedId = (n: { deed?: string }) => (n.deed === 'gesture' ? 'gestures' : 'operations');
  const around = $derived(facts ? { ...facts, near: facts.near.filter((n) => !(off.includes('alerts') && n.alert) && !(n.deed && off.includes(deedId(n)))) } : null);
  const marks = $derived(off.includes('notes') ? [] : (facts?.notes ?? []).map((n) => ({ at: n.from * 1000, to: n.to === null ? undefined : n.to * 1000, words: t(n.declared ? 'tpast.mark.declared' : 'tpast.mark.note') })));
  // What was announced, from when to when, by whom: the drawing has no room for it beside its line.
  const noteSaid = (n: Note, text = n.text) => [
    t(n.declared ? 'tpast.mark.declared' : 'tpast.mark.note'),
    n.to === null ? dateTime(n.from * 1000) : t('tpast.note.span', { from: dateTime(n.from * 1000), to: dateTime(n.to * 1000) }),
    n.by ? t('tpast.note.by', { by: n.by }) : undefined,
    text,
  ].filter(Boolean).join(' · ');
  const pointed = $derived.by(() => {
    if (col === null || !facts || off.includes('notes')) return undefined;
    const lo = facts.from + col * facts.step;
    return facts.notes.find((n) => n.from < lo + facts!.step && (n.to ?? n.from) >= lo);
  });
  let height = $state(0);
  // In a low window the drawing follows the height of the card, its hours in sight (the same floor as the frieze of lanes).
  const FLOOR = 320;
  // The band of what happened around keeps 48 px, whatever the height.
  const nearPart = $derived(4800 / Math.max(100, Math.max(FLOOR, height) - 72 - 13 * 3 - 48));

  // One line a partition instead of the first band and of the leaders.
  const unfolded = $derived(router.query.get('parts') === '1');
  const part = $derived(lu?.startsWith('partition:') ? Number(lu.slice(10)) : null);
  const unfold = () => router.set({ parts: unfolded ? null : '1', lu: null }, false);

  // The whole curves, in place of the card: the topic's, or those of the partition of the path.
  const curves = $derived(router.query.get('view') === 'curves');
  // Back from the curves of a partition, that partition stays chosen.
  function back() {
    const p = router.num('partition');
    router.set({ view: null, partition: null, ...(p === undefined ? {} : { lu: writeChoice({ kind: 'partition', key: String(p) }), parts: '1' }) }, false);
  }

  // A card reads its annotation when built: only those clicked, and one being written.
  const opened = $state<Record<number, boolean>>({});
  const noteOpen = (id: number) => opened[id] ?? noteDraft.has(noteKey.of(cluster, id));

  // The table of the changes, and the life of the partition chosen: one partition at a time when one is chosen.
  const ROWS = 500;
  const form = $derived(router.query.get('form'));
  const table = $derived(form === 'table');
  const chrono = $derived(form === 'chrono' && part !== null);
  const changed = $derived(facts ? changeRows({ facts, history: read?.history?.items ?? [], partition: part, words: { t, tn } }) : []);
  const exported = (format: Format, when: number) =>
    snapshotJob({
      cluster,
      view: 'topic-changes',
      at: when,
      filters: { topic: name, partition: part ?? undefined },
      format: format === 'json' ? 'json' : 'csv',
      items: () => changed.map((r) => ({ date: new Date(r.at).toISOString(), partition: r.partition, change: r.what })),
    });
  $effect(() => {
    pied = !curves && changed.length ? foot : undefined;
    return () => {
      pied = undefined;
    };
  });

  const pick = $derived<Pick>(
    chosen ? ({ kind: 'change', change: chosen } as const)
    : part !== null ? ({ kind: 'partition', id: part } as const)
    : !lu && facts?.holes.length ? ({ kind: 'hole' } as const)
    : ({ kind: 'messages' } as const),
  );
  $effect(() => {
    droite = facts ? detail : undefined;
    return () => {
      droite = undefined;
    };
  });

  // The ways out of the topic, at the foot of the column: its curves, those of the partition chosen, and its events.
  $effect(() => {
    voies = !facts ? undefined : [
      ...(curves ? [] : [{ href: keep(`${base}/t/${enc(name)}`, { tab: 'activity', view: 'curves', partition: pick.kind === 'partition' ? String(pick.id) : undefined }), testid: 'topic-tab-curves' }]),
      { href: keep(`${base}/events`, { subject: name, of: 'topic' }), more: t('donnees.act.events'), testid: 'activity-events-link' },
    ];
    return () => {
      voies = undefined;
    };
  });

  // Nothing on a past date, nor when the cluster is not read: the page says it then.
  $effect(() => {
    const texte = facts && at === undefined && mute === undefined && !read?.old && !facts.late ? advice({ pick, facts, topic, words: { t, tn } }) : null;
    conseils = texte === null ? [] : unmeasuredAdvice({ t, tn }).includes(texte) ? [{ texte: '', suite: notMeasured }] : [{ texte, texteTestid: 'topic-past-advice' }];
    return () => {
      conseils = undefined;
    };
  });

  const bands = $derived.by((): FriezeBand[] => {
    if (!facts || !instant) return [];
    const shown = (l: (number | null)[]) => (col === null ? lastOf(l) : (l[col] ?? null));
    const size = shown(facts.size);
    const kept = topic.summary.retention_set_ms ?? topic.retention?.set_ms;
    const line = (key: string, colour: string, name: string, v: number | null | undefined, say: (v: number) => string): ReadLine => ({ key, colour, name, value: v === null || v === undefined ? null : say(v), rank: v ?? undefined });
    const mean = facts.meanSize;
    const flows = (c: number, aimed: string | undefined) => fewest([
      rateLine('made', TINTS.produced, t('tpast.sign.written'), facts!.made[c], mean),
      ...facts!.reads.map((r) => rateLine(`g:${r.group}`, TINTS.read, r.group, r.cells[c], mean)),
      ...(was.made ? [rateLine('past:made', 'var(--muted)', t(`gactivity.cmp.${cmp!}`), was.made[c], mean)] : []),
      ...(was.usual ? [rateLine('usual', 'var(--text)', t('gactivity.cmp.usual'), was.usual[c], mean)] : []),
    ].map((l) => ({ ...l, on: l.key === (aimed ?? 'made') })));
    const disk = (c: number) => [
      line('size', TINTS.kept, t('tpast.row.disk'), facts!.size[c], bytes),
      ...(was.size ? [line('was', 'var(--muted)', t(`gactivity.cmp.${cmp!}`), was.size[c], bytes)] : []),
    ];
    const led = (c: number) => {
      const p = pastAt(facts!, facts!.from + (c + 0.5) * facts!.step);
      return [line('left', 'var(--bad)', t('tpast.row.left'), p.left, count), line('out', 'var(--warn)', t('tpast.row.out'), p.out, count)];
    };
    const all: FriezeBand[] = [
      {
        read: unfolded ? undefined : flows,
        id: 'made', icon: 'messages', name: t('tpast.band.messages'), sub: t('tpast.band.messagesSub'), part: 46, pickable: !unfolded,
        action: facts.partitions > 1 ? { words: unfolded ? `▾ ${t('tpast.part.fold')}` : `▸ ${tn('tpast.part.unfold', facts.partitions, { n: count(facts.partitions) })}`, onpick: unfold, pressed: unfolded, testid: 'topic-past-parts' } : undefined,
        rows: unfolded ? [] : [
          { name: t('tpast.row.written'), values: [facts.late && col === null ? DASH : rateCell(shown(facts.made), mean)] },
          ...(facts.reads.length ? [{ name: t('tpast.row.readBy'), values: [] }] : []),
          ...facts.reads.slice(0, 4).map((r) => ({ name: short(r.group), values: [facts!.late && col === null ? DASH : rateCell(shown(r.cells), mean)] })),
        ],
      },
      {
        read: disk,
        id: 'size', icon: 'disk', name: t('tpast.band.size'), sub: t('tpast.band.sizeSub'), part: 25,
        rows: [
          { name: t('tpast.row.disk'), values: [size === null ? DASH : bytes(size)] },
          ...(kept && kept > 0 ? [{ name: t('tpast.change.retention'), values: [span(kept / 1000)] }] : []),
        ],
      },
      {
        read: led,
        id: 'leaders', icon: 'crown', name: t('tpast.band.leaders'), sub: t('tpast.band.leadersSub'), part: 29,
        rows: [
          { name: t('tpast.row.left'), values: [instant.left === null ? DASH : count(instant.left)], level: instant.left ? 'bad' : undefined },
          { name: t('tpast.row.out'), values: [instant.out === null ? DASH : count(instant.out)], level: instant.out ? 'warn' : undefined },
        ],
      },
      {
        id: 'around', icon: 'cible', name: t('tpast.band.around'), sub: t('tpast.band.aroundSub'), part: nearPart,
        rows: (['groups', 'others', 'deeds'] as const)
          .filter((id) => id !== 'deeds' || around!.near.some((n) => n.deed))
          .map((id) => ({ name: t(`tpast.row.${id}`), values: [facts!.unwritten ? DASH : count(absences(around!.near).filter((n) => (id === 'deeds' ? !!n.deed : !n.deed && (n.kind === 'group') === (id === 'groups'))).length)] })),
      },
    ];
    if (!unfolded) return all;
    const [madeBand, sizeBand, , aroundBandOf] = all;
    return [{ ...madeBand, name: t('tpast.band.written'), sub: t('tpast.band.writtenSub'), part: 84 }, { ...sizeBand, part: 16 }, aroundBandOf];
  });

  const SIGNS = $derived({ config: setSign, leaders: leadSign, partitions: partSign, alerts: alertSign, notes: noteSign, gestures: gestureSign, operations: operationSign });
  const filters = $derived(
    ([...KINDS, 'alerts', 'notes', 'gestures', 'operations'] as const).flatMap((id) => {
      const n = (id === 'alerts' ? facts?.near.filter((q) => q.alert).length : id === 'notes' ? facts?.notes.length : id === 'gestures' || id === 'operations' ? facts?.near.filter((q) => q.deed && deedId(q) === id).length : facts?.changes.filter((c) => kindOf(c.kind) === id).length) ?? 0;
      // The gestures and the operations have their chip only when there are some.
      if ((id === 'gestures' || id === 'operations') && !n) return [];
      return [{ id, signe: SIGNS[id], texte: t(`tpast.filter.${id}`), compte: (id === 'leaders' ? facts?.unplaced : facts?.unwritten) ? DASH : String(n), on: !off.includes(id) && n > 0, testid: `topic-past-show-${id}` }];
    }),
  );
  let asked = $state('');
  let unknownPart = $state('');
  function choosePart(e: SubmitEvent) {
    e.preventDefault();
    const p = partitionAsked(asked, topic.partitions ?? []);
    unknownPart = p === null ? asked.trim() : '';
    if (p === null) return;
    asked = '';
    router.set({ lu: `partition:${p}` }, false);
  }
  function filter(id: string) {
    const next = off.includes(id) ? off.filter((k) => k !== id) : [...off, id];
    router.set({ off: next.join(',') || null }, false);
  }

  const leads = $derived(!!facts?.changes.some((c) => c.kind === 'leaders'));
  const legend = $derived([
    { signe: written, texte: t('tpast.sign.written') },
    ...(unfolded ? [] : [{ signe: readSign, texte: t('tpast.sign.read') }]),
    { signe: disk, texte: t('tpast.sign.disk') },
    ...(leads ? [{ signe: outSign, texte: t('tpast.row.out') }, { signe: leftSign, texte: t('tpast.sign.left') }] : []),
    ...(was.made ? [{ signe: before, texte: t(`gactivity.cmp.${cmp!}`) }] : []),
    ...(was.usual ? [{ signe: dashed, texte: t('gactivity.cmp.usual') }] : []),
  ]);
  const { escape, outside } = again({ narrow: () => null, widen: () => null });
</script>

<svelte:window onkeydown={escape} />

{#snippet swatch(colour: string)}<svg width="18" height="12" viewBox="0 0 18 12" aria-hidden="true"><rect x="0.5" y="0.5" width="17" height="11" rx="3" fill="color-mix(in srgb, {colour} 25%, transparent)" stroke={colour} /></svg>{/snippet}
{#snippet written()}{@render swatch('var(--series-1)')}{/snippet}
{#snippet readSign()}{@render swatch('var(--series-2)')}{/snippet}
{#snippet disk()}{@render swatch('var(--accent)')}{/snippet}
{#snippet outSign()}{@render swatch('var(--warn)')}{/snippet}
{#snippet leftSign()}{@render swatch('var(--bad)')}{/snippet}
{#snippet before()}<svg width="18" height="12" viewBox="0 0 18 12" aria-hidden="true"><path d="M0 6H18" stroke="var(--muted)" stroke-width="1.25" /></svg>{/snippet}
{#snippet dashed()}<svg width="18" height="12" viewBox="0 0 18 12" aria-hidden="true"><path d="M0 6H18" stroke="var(--disk)" stroke-width="1.75" stroke-dasharray="4 3" /></svg>{/snippet}

{#snippet setSign()}<CurveIcon name="configuration" size={14} />{/snippet}
{#snippet leadSign()}<CurveIcon name="crown" size={14} />{/snippet}
{#snippet partSign()}<CurveIcon name="copies" size={14} />{/snippet}
{#snippet alertSign()}<CurveIcon name="bell" size={14} />{/snippet}
{#snippet noteSign()}<CurveIcon name="annotation" size={14} />{/snippet}
{#snippet gestureSign()}<CurveIcon name="gesture" size={14} />{/snippet}
{#snippet operationSign()}<CurveIcon name="operations" size={14} />{/snippet}

<!-- A new window or date empties the facts before the column is taken back: both snippets draw nothing in between. -->
{#snippet notMeasured()}{#if facts}<span class="muted" data-testid="topic-past-advice">{advice({ pick, facts, topic, words: { t, tn } })}</span>{/if}{/snippet}

{#snippet detail()}
  {#if facts && read}
  <Detail {pick} f={facts!} old={!!read!.old} points={read!.size} {topic} {cluster} {name} {base} {keep} {at} {win} before={Number(router.query.get('before')) || undefined} {shut} {propose} />
  <!-- The drawing marks the annotations of the period with a line: their words, and what an operator does to them, are here. -->
  {#if !curves && !off.includes('notes') && facts!.notes.some((n) => n.ref)}
    <section class="notes" aria-label={t('tpast.filter.notes')} data-testid="topic-past-notes">
      {#each facts!.notes.filter((n) => n.ref) as n (n.key)}
        <div class="note">
          <button type="button" class="open-note muted" aria-expanded={noteOpen(n.ref!)} onclick={() => (opened[n.ref!] = !noteOpen(n.ref!))}>{noteSaid(n)} {noteOpen(n.ref!) ? '▾' : '▸'}</button>
          {#if noteOpen(n.ref!)}<AnnotationCard {cluster} id={n.ref!} onchanged={() => { poll.reload(); reloadMarks(); reloadRails(); }} />{/if}
        </div>
      {/each}
    </section>
  {/if}
  {/if}
{/snippet}

<!-- One partition among thousands is not found by its line: its number chooses it. -->
{#snippet partitionField()}
  <form class="pick-part" onsubmit={choosePart}>
    <input inputmode="numeric" size="9" aria-label={t('tpast.part.field')} placeholder={t('tpast.part.field')} aria-invalid={!!unknownPart} bind:value={asked} oninput={() => (unknownPart = '')} data-testid="topic-past-partition-entry" />
    {#if unknownPart}<span role="alert" data-testid="topic-past-partition-unknown">{t('tpast.part.unknown', { p: unknownPart })}</span>{/if}
  </form>
{/snippet}

{#snippet foot()}
  <ExportButton {cluster} view="topic-changes" title={t('tpast.table.export')} {at} filters={{ topic: name }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exported} />
{/snippet}
{#snippet onePartition()}
  <span data-testid="topic-past-one">{t('tpast.part.name', { p: part! })}</span>
  <button type="button" onclick={() => router.set({ lu: null }, false)} data-testid="topic-past-every">{t('tpast.table.every')}</button>
{/snippet}

{#if top}<div class="figures"><Indicators testid="topic-past-top" verdict={top.verdict} items={top.items} /></div>{/if}
{#if read?.old && !curves}
  <p class="back" data-testid="topic-past-old">{t('tpast.top.readOf', { time: hour(read.to / 1000) })} · <button type="button" onclick={() => poll.reload()} data-testid="topic-past-old-retry">{t('tpast.retry')}</button></p>
{/if}
{#if at !== undefined && !curves}
  <p class="back" data-testid="topic-past-date"><b>{t('act.past.title', { date: dateTime(at) })}</b> · {t('act.past.body')}</p>
{/if}
{#if facts?.unwritten && !read?.old && !curves}
  <p class="back" data-testid="topic-past-unread">{t('tpast.pillsUnread')} · <button type="button" onclick={() => poll.reload()} data-testid="topic-past-unread-retry">{t('tpast.retry')}</button></p>
{/if}
{#if curves}
  <p class="back"><button type="button" onclick={back} data-testid="topic-past-curves-back">← {t('tpast.curves.back')}</button></p>
  <Curves {cluster} {base} {name} {at} {win} {keep} {topic} partition={router.num('partition')} {marksScope} {markRead} choose={(id) => router.set({ partition: id }, false)} />
{:else}
<ChoiceLine name="topic-past-form" question={t('tpast.question')}
  vues={[
    { forme: 'drawing', id: 'drawing', testid: 'topic-past-form-drawing' },
    { forme: 'table', id: 'table', testid: 'topic-past-form-table' },
  ]}
  vue={table ? 'table' : 'drawing'}
  onvue={(id) => router.set({ form: id === 'table' ? 'table' : null }, false)} />
<div class="zeros" data-zero={filters.filter((q) => q.compte === '0').map((q) => q.id).join(' ')}>
<Card testid="topic-past" plein={!table && !chrono} outils={table && part !== null ? onePartition : undefined} legende={facts && !table && !chrono ? legend : []} filtres={facts && !table && !chrono ? filters : []} onfiltre={filter} apres={facts && facts.partitions > 1 ? partitionField : undefined}>
  {#if !facts || !frame}
    {#if poll.status === 'failed'}
      <Empty testid="topic-past-failed" phrase={poll.message} action={{ texte: t('tpast.retry'), testid: 'topic-past-retry', onclick: () => poll.reload() }} />
    {:else}
      <Empty testid="topic-past-reading" phrase={t('tpast.reading')} />
    {/if}
  {:else if chrono}
    <PartitionChrono {cluster} topic={name} partition={part!} {at} {win} onpartition={(id) => router.set(id === null ? { form: null, lu: null, parts: '1' } : { lu: `partition:${id}` }, false)} />
  {:else if table}
    {#if !changed.length}
      <Empty testid="topic-past-no-change" phrase={t(part === null ? 'tpast.table.none' : 'donnees.act.changes.none')} />
    {:else}
      <Table rows={changed.slice(0, ROWS)} onpick={(p) => router.set({ lu: `partition:${p}` }, false)} />
      {#if changed.length > ROWS || read?.history?.truncated}<p class="muted" data-testid="topic-past-cut">{t('tpast.table.cut', { time: dateTime(changed[Math.min(changed.length, ROWS) - 1].at) })}{#if read?.history?.truncated} {t('tpast.tip.cut')}{/if}</p>{/if}
    {/if}
  {:else}
    <DrawDefs />
    <div class="drawing" {@attach measured((w, h) => { width = w; height = h; })}>
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="held" onclick={outside}>
        <Frieze
          label={t('tpast.label')}
          from={frame.from}
          end={frame.end}
          now={at === undefined ? read!.to : Date.now()}
          n={frame.n}
          bind:at={col}
          {bands}
          {pills}
          pillsName={t('tpast.pills')}
          pillsEmpty={facts.unplaced || facts.unwritten ? t('tpast.pillsUnread') : facts.changes.length ? undefined : t('tpast.pillsNone')}
          rightNote={pointed ? noteSaid(pointed, pointed.text && pointed.text.length > 40 ? `${pointed.text.slice(0, 39)}…` : pointed.text) : col !== null ? t('tpast.top.at', { time: hour(facts.from + (col + 0.5) * facts.step) }) : facts.pending || facts.partial ? t('tpast.partial') : undefined}
          {marks}
          holes={frame.holes}
          chosen={chosen?.key ?? ''}
          {chosenBand}
          onpick={() => router.set({ lu: 'messages' }, false)}
          onpill={(ids) => {
            const next = nextPill(ids, chosen?.key);
            if (next !== null) router.set({ lu: `change:${next}` }, false);
          }}
          h={Math.max(FLOOR, height)}
        >
          {#snippet band(id, box)}
            {#if id === 'made' && unfolded}
              <Parts f={facts} mean={facts.meanSize} {box} {timeline} partitions={topic.partitions ?? []} chosen={part} onpick={(p) => router.set({ lu: `partition:${p}` }, false)} />
            {:else if id === 'made'}
              <Flow f={facts} {box} rules={ruleLines(cluster, { kind: 'topic_end', object: name }).filter((r) => !r.vs)} was={was.made} usual={was.usual} unread={topic.summary.readers === 0} />
            {:else if id === 'size'}
              <Disk f={facts} {box} points={read!.size} rules={ruleLines(cluster, { kind: 'topic_bytes', object: name }).filter((r) => !r.vs)} was={was.size} />
            {:else if id === 'around'}
              <Around f={around!} {box} />
            {:else}
              <Leaders f={facts} {box} />
            {/if}
          {/snippet}
        </Frieze>
      </div>
    </div>
  {/if}
</Card>
</div>
{/if}

<style>
  .open-note {
    background: none;
    border: 0;
    padding: 0;
    text-align: left;
    cursor: pointer;
  }
  .pick-part {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .pick-part input {
    font-size: var(--t1);
  }
  .notes, .note { display: grid; gap: var(--s2); }
  /* The last box of the screen: it takes the height left, and gives it to its card (which stops at its last line when it is a table). */
  .zeros {
    display: flex;
    flex-direction: column;
    min-height: 0;
  }
  .zeros > :global(.carte) {
    flex: 1 1 auto;
    min-height: 0;
  }
  .zeros:has(:global([data-table])) > :global(.carte) {
    flex: 0 1 auto;
  }
  .zeros[data-zero~='config'] :global([data-testid='topic-past-show-config']),
  .zeros[data-zero~='leaders'] :global([data-testid='topic-past-show-leaders']),
  .zeros[data-zero~='partitions'] :global([data-testid='topic-past-show-partitions']),
  .zeros[data-zero~='alerts'] :global([data-testid='topic-past-show-alerts']),
  .zeros[data-zero~='notes'] :global([data-testid='topic-past-show-notes']) {
    opacity: 0.5;
  }
  .back {
    margin: var(--s2) 0;
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .drawing {
    position: relative;
    flex: 1;
    height: 100%;
    min-height: 460px;
    min-width: 0;
  }
  @media (min-width: 1101px) and (max-height: 899px) {
    .drawing {
      min-height: 320px;
    }
  }
  .held {
    position: absolute;
    inset: 0;
    overflow: auto;
  }
</style>
