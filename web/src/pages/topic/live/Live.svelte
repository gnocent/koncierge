<script lang="ts">
  import { room as measured } from '../../../lib/room';
  // Topic › Activity: what does this topic receive, who reads it, and is it as usual? This file reads what the tab alone needs and puts
  // the verdict and the bands together.
  import { untrack } from 'svelte';
  import Card from '../../../components/frame/Card.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import AgedArea from '../../../components/group/draw/AgedArea.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import FlowLine from '../../../components/group/draw/FlowLine.svelte';
  import Frieze from '../../../components/group/draw/Frieze.svelte';
  import { api, type CurvePoint } from '../../../lib/api';
  import type { Flow } from '../../../lib/api/flow';
  import { curveFoot, type Why } from '../../../lib/curveFoot.svelte';
  import { asCompare, COMPARES, compareShift, unavailable, type Compare } from '../../../lib/curveCompare';
  import { clusters } from '../../../lib/clusters.svelte';
  import { agePaint, area } from '../../../lib/groupDraw';
  import { readPeriod, settled } from '../../../lib/groupRead';
  import { DASH, date, hour, per } from '../../../lib/groupSay';
  import { lineScale } from '../../../lib/friezeLayout';
  import { bytes, duration, sinceClock, timeOfDay } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import type { Way } from '../../../lib/ways';
  import { Poll } from '../../../lib/poll.svelte';
  import { crossing as crossingPath, enc, href, router } from '../../../lib/router.svelte';
  import { bandOff } from '../../../lib/usualBand';
  import type { TopicStateCode } from '../../../lib/topicState';
  import type { TabProps } from '../tabs';
  import { drawing, holes, keptCells, marks, storeBand, usualCells, type Event, type Pace, type TopicLine } from './bands';
  import Kept from './Kept.svelte';
  import Side, { type Detail } from './Side.svelte';
  import { again } from '../../../lib/again.svelte';
  import { lastWriteFull } from '../../../lib/lastWrite';
  import { chosen, groupRows, keptRows, partitionRows } from './side';
  import ExportButton from '../../../components/ExportButton.svelte';
  import { session } from '../../../lib/session.svelte';
  import { snapshotJob, type Format } from '../../../lib/export';
  import type { DashboardBlock } from '../../../lib/api';
  import Summit from './Summit.svelte';
  import Bundle from './Bundle.svelte';
  import { blank, during, failure, halted, keptReader, kept, keptSince, nodeRate, partitions, readers, type ReaderIn } from './facts';
  import { topline } from './top';
  import { windowHelp } from '../../../lib/flow';
  import { estimated, topicVolume } from '../../../lib/volume';

  let { cluster, name, base, keep, at, win, topic, mute, timeline, droite = $bindable(), pied = $bindable(), voies = $bindable() }: TabProps = $props();

  type Alert = { gone?: boolean; kind: string; subject?: string; items?: string[] };
  // These name a consumer group, which may bear the name of the topic.
  const GROUP_ALERTS = new Set(['stopped_with_lag', 'growing_lag', 'group_late', 'group_stuck', 'group_no_position', 'group_rebalancing', 'group_member_lagging', 'group_emptied', 'group_coordinator_lost', 'members_unbalanced']);
  type Group = ReaderIn & { last_advance?: number; catchup?: { state?: string; net_rate?: number; since?: number }; retention_left?: { lost_from?: number } };
  interface Read {
    key: string;
    to: number;
    /** When this answer arrived, ms. */
    readAt: number;
    flow: Flow | null;
    groups: Group[] | null;
    /** Msg/s produced now, as served with the readers. */
    produced?: number;
    axis: Parameters<typeof partitions>[2];
    size: CurvePoint[];
    /** The size was never read: the server answers an error. */
    sizeFailed: boolean;
    usualMade: CurvePoint[] | null;
    usualRead: CurvePoint[] | null;
    events: Event[];
    /** The flow of the period compared, and which it is. */
    before: { cmp: Compare; flow: Flow } | null;
    alerts: Alert[];
  }
  const poll = new Poll();
  let last = $state.raw<Read | null>(null);
  const key = $derived(`${cluster}|${name}|${at}|${win}`);
  const read = $derived(last?.key === key ? last : null);
  // « Comparer à » : the same flow a shift earlier.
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
  const footId = Symbol();
  $effect(() => {
    // The usual is always drawn here: there is none to ask for.
    const says = { off: offs, habituel: false, sansHabituel: 'kind' as const, reperes: true };
    return untrack(() => curveFoot.inscrire(footId, says));
  });
  $effect(() => {
    const [c, n, d, w, k, g, shift] = [cluster, name, at, win, key, keptReader(router.query.get('lu')), cmp];
    untrack(() => {
      poll.reset();
      poll.start(async (signal) => {
        const { from, to, cols } = readPeriod(w, d ?? Date.now());
        // The usual and the alerts are of the live view only; past a day the curve shows what the days are like.
        const usual = (kind: 'topic_end' | 'topic_read') => (d === undefined && bandOff('topic_end', n, to - from) === undefined ? api.usualBand(c, kind, n, from, to, signal) : Promise.resolve(null));
        const by = shift ? compareShift(shift) * 1000 : 0;
        const [flow, groups, dist, size, usualMade, usualRead, chronicle, alerts, earlier] = await Promise.allSettled([
          api.flow(c, { topic: n, series: '1', cols: String(cols), from: String(from), to: String(to), keep: g ? [g] : undefined }, d, signal),
          api.topicReaders(c, n, d, signal),
          d === undefined ? api.distribution(c, n, d, signal) : Promise.resolve(null),
          api.curve(c, 'topic_bytes', n, from, to, d, signal),
          usual('topic_end'),
          usual('topic_read'),
          api.chronicle(c, { kind: 'topic', name: n, from, to, near: 'near' }, signal),
          d === undefined ? api.alerts(c, signal) : Promise.resolve(null),
          shift ? api.flow(c, { topic: n, series: '1', cols: String(cols), from: String(from - by), to: String(to - by), keep: g ? [g] : undefined }, to - by, signal) : Promise.resolve(null),
        ] as const);
        if (signal.aborted) return;
        const before = last?.key === k ? last : null;
        const failed = failure(flow, groups, !!before?.groups, !!before?.flow);
        if (failed !== undefined) throw failed;
        last = {
          key: k,
          to,
          readAt: Date.now(),
          flow: settled<Flow | null>(flow, before?.flow ?? null),
          groups: groups.status === 'fulfilled' ? (groups.value.items ?? []) : (before?.groups ?? null),
          produced: groups.status === 'fulfilled' ? groups.value.produced : before?.produced,
          axis: dist.status === 'fulfilled' ? dist.value?.axes.find((a) => a.key === 'produced') : before?.axis,
          size: settled<CurvePoint[]>(size, before?.size ?? []),
          sizeFailed: size.status === 'rejected' && !before?.size.length,
          usualMade: settled<CurvePoint[] | null>(usualMade, before?.usualMade ?? null),
          usualRead: settled<CurvePoint[] | null>(usualRead, before?.usualRead ?? null),
          before: shift && earlier.status === 'fulfilled' && earlier.value ? { cmp: shift, flow: earlier.value } : null,
          events: chronicle.status === 'fulfilled' ? (chronicle.value.items ?? []) : (before?.events ?? []),
          alerts: alerts.status === 'fulfilled' ? ((alerts.value?.items ?? []) as Alert[]) : (before?.alerts ?? []),
        };
      }, d === undefined);
    });
    return () => poll.stop();
  });

  /** Up and down go from one band or consumer group to the next; left and right are the instant, held by the frieze. */
  function step(e: KeyboardEvent) {
    const by = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0;
    if (!by) return;
    const all = [...(e.currentTarget as HTMLElement).querySelectorAll<SVGElement>('[role="button"][tabindex]')];
    const next = all[all.indexOf(e.target as SVGElement) + by];
    if (!next) return;
    e.preventDefault();
    next.focus();
  }
  let col = $state<number | null>(null);
  let height = $state(0);
  /** The least height of the drawing: the card grows rather than cut its hours. */
  let needed = $state(0);
  const words = { t, tn };
  /** The hour of a column of the drawing. */
  const clock = (i: number) => (made ? hour(made.from + (i + 0.5) * made.step) : '');
  /** The round value under `v` that a scale mark says, in powers of 1024 for bytes. */
  function nice(v: number) {
    if (!(v > 0)) return 0;
    const unit = size && v >= 1024 ? 1024 ** Math.floor(Math.log(v) / Math.log(1024)) : 1;
    const pow = 10 ** Math.floor(Math.log10(v / unit));
    return ([5, 2, 1].find((x) => x * pow <= v / unit) ?? 1) * pow * unit;
  }
  // Without the series of the rates, the rest is still drawn on the columns of the period asked for.
  const made = $derived.by(() => {
    if (!read) return null;
    const f = read.flow;
    const cells = f?.produced_series?.[`t:${name}`]?.cells;
    const node = f?.topics?.find((x) => x.kind === 'topic');
    if (!f || !cells || f.series_from === undefined || f.series_step === undefined) {
      const p = readPeriod(win, read.to);
      return { ...blank(p.from, p.to, p.cols), node, unread: true };
    }
    const from = f.series_from > 1e11 ? f.series_from / 1000 : f.series_from;
    return { cells, from, step: f.series_step, n: cells.length, node, unread: false };
  });
  // The partitions on the columns of the flow.
  const aligned = $derived.by(() => {
    if (!timeline || !made) return timeline;
    const from = timeline.from > 1e11 ? timeline.from / 1000 : timeline.from;
    const step = timeline.step;
    const items = timeline.items.map((it) => ({
      ...it,
      produced: made.cells.map((_, i) => it.produced[Math.floor((made.from + (i + 0.5) * made.step - from) / step)] ?? -1),
    }));
    return { ...timeline, items };
  });
  const parts = $derived(partitions(aligned, topic.partitions?.map((p) => ({ id: p.id, rate: p.rate })) ?? [], read?.axis, at !== undefined));
  const groups = $derived(readers(read?.groups ?? null));
  const advanced = $derived(Object.fromEntries((read?.groups ?? []).map((g) => [g.group, g.last_advance])));
  const series = (kind: 'read_series' | 'behind_series') => Object.fromEntries((read?.groups ?? []).map((g) => [g.group, read?.flow?.[kind]?.[`g:${g.group}`]?.cells]));
  const paces = $derived(
    Object.fromEntries(
      (read?.groups ?? []).map((g) => {
        const said = topic.advice?.find((a) => (a.code === 'add_members' || a.code === 'look_members') && a.group === g.group);
        const state = g.catchup?.state;
        const own: Pace | undefined = state === 'never' ? 'slower' : state === 'eta' ? 'faster' : state === 'keeping_pace' ? 'same' : undefined;
        return [g.group, said?.code === 'add_members' ? 'slower' : ((said?.code === 'look_members' ? said.pace : undefined) ?? own)];
      }),
    ),
  );
  const compared = $derived(cmp && read?.before?.cmp === cmp ? read.before.flow : null);
  const past = $derived(
    compared
      ? { made: compared.produced_series?.[`t:${name}`]?.cells, behind: Object.fromEntries((read?.groups ?? []).map((g) => [g.group, compared.behind_series?.[`g:${g.group}`]?.cells])) }
      : undefined,
  );
  const size = $derived(at === undefined && !topic.summary.compacted ? made?.node?.mean_size : undefined);
  const drawn = $derived(
    made
      ? drawing({
          n: made.n, from: made.from, step: made.step, made: made.cells, read: series('read_series'), behind: series('behind_series'),
          usualMade: usualCells(read!.usualMade, made.from, made.step, made.n), usualRead: usualCells(read!.usualRead, made.from, made.step, made.n),
          past, pastName: cmp ? t(`gactivity.cmp.${cmp}`) : undefined, size, parts, readers: groups, advanced, at: col, dated: at !== undefined, produced: read!.produced, paces, words,
        })
      : null,
  );
  const span = $derived.by(() => {
    const { from, to } = readPeriod(win, read?.to ?? 0);
    const hours = Math.round((to - from) / 3_600_000);
    return hours <= 48 ? t('tlive.top.hours', { n: hours }) : duration(to - from);
  });
  const stored = $derived(made && (read?.size.length || read?.sizeFailed) ? keptCells(read.size, topic.summary.replication, made.from, made.step, made.n) : null);
  const held = $derived(kept((stored?.bytes ?? []).map((v, i) => ({ t: (made!.from + (i + 1) * made!.step) * 1000, v: v === null ? null : v * topic.summary.replication })), topic.summary.replication));
  // What is kept is said over the window, or since its first measure when that starts later.
  const since = $derived.by(() => {
    if (!read) return undefined;
    const { from, to } = readPeriod(win, read.to);
    const first = keptSince(held.since, at ?? read.to, to - from);
    return first === undefined ? undefined : sinceClock(first, at ?? read.to);
  });
  /** The stretch without a measure of the size that holds a column, between the two measures around it. */
  function unmeasured(i: number): string | undefined {
    const from = (made!.from + i * made!.step), known = read!.size.filter((p) => p.v !== null);
    const a = [...known].reverse().find((p) => p.t <= from), z = known.find((p) => p.t > from + made!.step);
    const said = (s: number) => t('readout.at', { day: date(s), time: hour(s) });
    return a && z ? t('readout.gap', { a: said(a.t), b: said(z.t) }) : undefined;
  }
  const change = (v: string) => (since === undefined ? t('tlive.kept.change', { v, span }) : t('tlive.kept.changeSince', { v, time: since }));
  /** The mean size of its messages; absent at a date, where it was not kept. */
  const mean = $derived(at === undefined ? topic.summary.mean_size : undefined);
  const top = $derived.by(() => {
    if (!read) return null;
    const { from, to } = readPeriod(win, read.to);
    const stopped = groups?.all.find(halted);
    const volume = at === undefined ? topicVolume(topic.summary) : undefined;
    return topline({
      over: { made: windowHelp(at === undefined ? 'flux' : 'slice'), read: windowHelp(at === undefined ? 'flux' : 'slice') },
      volume: volume && [volume.dash ? undefined : volume.text, volume.tip].filter(Boolean).join(' · '),
      weight: mean ? (v, floor) => estimated(v * mean, floor) : undefined,
      rate: read.produced ?? nodeRate(made?.node),
      usual: topic.summary.usual?.rate,
      state: at === undefined ? (topic.state?.code as TopicStateCode | undefined) : undefined,
      offline: at === undefined ? topic.summary.offline : 0,
      parts, read: groups, store: held,
      stoppedAt: stopped ? advanced[stopped.group] : undefined,
      now: at ?? read.to, at, mute, period: to - from, words,
    });
  });
  const lasts = $derived(during(topic.retention));
  const keptFor = $derived(lasts === 'forever' ? t('tlive.kept.forever') : lasts === null ? DASH : duration(lasts));
  // Compaction alone deletes nothing by age.
  const compacted = $derived(topic.retention?.verdict === 'compacted');
  const retry = (testid: string) => ({ words: t('tlive.retry'), testid, onpick: () => poll.reload() });
  const bands = $derived.by(() => {
    if (!drawn) return [];
    const flows = made?.unread ? drawn.bands.map((b) => (b.id === 'flow' ? { ...b, action: retry('topic-live-flow-retry') } : b)) : drawn.bands;
    if (!stored) return flows;
    const store = storeBand({ bytes: stored.bytes, during: keptFor, since, failed: read!.sizeFailed, gap: unmeasured }, groups, span, col, words);
    return [...flows, read!.sizeFailed ? { ...store, action: retry('topic-live-kept-retry') } : store];
  });
  // What is not known is hatched: the flow alone when its series were not read, the rest having its own.
  const unknown = $derived.by(() => {
    if (!made) return [];
    const whole = { from: made.from * 1000, to: (made.from + made.n * made.step) * 1000 };
    const rates = made.unread
      ? [{ ...whole, bands: ['flow'], words: t('tlive.noSeries') }]
      : holes(made.cells, made.from, made.step).flatMap((q) => [{ ...q, bands: ['flow'], words: t('tlive.hole') }, { ...q, bands: ['partitions', 'groups', 'lag', 'kept'] }]);
    return read?.sizeFailed ? [...rates, { ...whole, bands: ['kept'], words: t('tlive.kept.failed') }] : rates;
  });
  const lostFrom = $derived(Object.fromEntries((read?.groups ?? []).map((g) => [g.group, g.retention_left?.lost_from])));
  const crossing = $derived(
    made && router.query.get('marks') !== 'none'
      ? marks({ from: made.from * 1000, to: (made.from + made.n * made.step) * 1000, groups, advanced, lostFrom, events: read!.events, said: (ms) => sinceClock(ms, at ?? read!.to), words })
      : [],
  );
  /** When the stopped reader of a lane last advanced, ms. */
  const stopOf = (lane: string) => (groups?.all.some((r) => r.stopped && `lag:${r.group}` === lane) ? advanced[lane.slice(4)] : undefined);
  const choice = $derived(chosen(router.query.get('lu'), groups?.all ?? [], parts));
  const picked = $derived(choice.kind === 'group' ? `group:${choice.group}` : choice.kind === 'partition' ? 'bundle' : 'kept');
  function pick(id: string) {
    if (id === 'others-groups') return router.set({ tab: 'consumers', lu: null });
    const lu = id === 'bundle' ? `partition:${(parts.hot[0] ?? parts.rows[0]).partition}` : id === 'kept' ? id : `group:${id.slice(id.indexOf(':') + 1)}`;
    router.set({ lu }, false);
  }

  const detail = $derived.by((): Detail | null => {
    if (!read || !made) return null;
    const live = at === undefined;
    const alertHere = (metric: string, scope: 'group' | 'topic', object: string) =>
      live && session.info?.super ? [{ href: href(`/c/${enc(cluster)}/alerts`, { view: 'rules', new: 1, metric, scope, object }), testid: 'topic-live-alert-here' }] : [];
    const pin = (object: 'group' | 'topic', measure: string, selected: string) =>
      live ? { testid: 'topic-live-pin', block: ({ id: '', form: 'indicator', title: '', w: 0, h: 0, clusters: [cluster], object, selection: { mode: 'names', names: [selected] }, measure, reduce: 'each', window: 'now' } as DashboardBlock) } : undefined;
    const own = `${base}/t/${enc(name)}`;
    if (choice.kind === 'group') {
      const r = groups!.all.find((q) => q.group === choice.group)!;
      const g = read.groups!.find((q) => q.group === r.group)!;
      const cells = series('behind_series')[r.group];
      return {
        icon: 'people',
        title: r.group,
        rows: groupRows(r, {
          worst: cells?.some((v) => v !== null) ? Math.max(...cells.map((v) => v ?? 0)) : null,
          over: span, produced: read.produced, catchup: g.catchup,
          advanced: g.last_advance === undefined ? undefined : sinceClock(g.last_advance, at ?? read.to),
          lostSince: lostFrom[r.group] === undefined ? undefined : sinceClock(lostFrom[r.group]!, at ?? read.to), t,
        }),
        links: [
          { href: keep(`${base}/g/${enc(r.group)}`) },
          { href: keep(crossingPath(cluster, r.group, name)) },
          ...alertHere('group.lag_seconds', 'group', r.group),
        ],
        pin: pin('group', 'group_delay', r.group),
      };
    }
    if (choice.kind === 'partition') {
      const said = partitionRows(choice.id, parts, t);
      return {
        icon: 'balance',
        ...said,
        links: [
          { href: keep(own, { tab: 'partitions' }) },
          { href: keep(own, { tab: 'messages', partition: String(choice.id) }), more: t('tlive.side.theirMessages') },
          ...alertHere('topic.produced', 'topic', name),
        ],
        pin: pin('topic', 'topic_rate', name),
      };
    }
    const gained = [...(stored?.delta ?? [])].reverse().find((v) => v !== null);
    return {
      icon: 'cylinder',
      title: t('tlive.kept'),
      rows: keptRows({
        messages: live ? topic.summary.messages_approx : undefined,
        held: [...(stored?.bytes ?? [])].reverse().find((v) => v !== null) ?? null,
        copies: topic.summary.replication,
        change: gained === undefined || gained === null ? DASH : change(`${gained < 0 ? '−' : '+'}${bytes(Math.abs(gained))}`),
        policy: compacted || topic.summary.policy === 'compact' ? t('tlive.side.compacted') : topic.summary.policy === 'delete' ? t('tlive.side.deletes') : topic.summary.policy,
        team: topic.summary.team, t,
        last: live ? lastWriteFull(topic.summary, topic.offsets_at ?? topic.at) : null,
      }),
      links: [
        { href: keep(own, { tab: 'description', lu: 'topic' }), more: t('tlive.side.writers') },
        { href: keep(own, { tab: 'messages' }) },
        ...alertHere('topic.bytes', 'topic', name),
      ],
      pin: pin('topic', 'topic_size', name),
    };
  });
  const alertWays = $derived.by((): Way[] => {
    if (!read || at !== undefined) return [];
    const open = read.alerts.filter((a) => !a.gone);
    const names = (a: Alert, n: string) => a.subject === n || !!a.items?.includes(n);
    const own = open.filter((a) => !GROUP_ALERTS.has(a.kind) && names(a, name)).length;
    const theirs = open.filter((a) => GROUP_ALERTS.has(a.kind) && (read!.groups ?? []).some((g) => names(a, g.group))).length;
    const under = [...(own ? [{ text: tn('tlive.side.alertsOwn', own), tone: 'bad' as const }] : []), ...(theirs ? [{ text: tn('tlive.side.alertsReaders', theirs), tone: 'bad' as const }] : [])];
    return under.length ? [{ href: href(`/c/${enc(cluster)}/alerts`), under, testid: 'topic-live-alerts' }] : [];
  });
  $effect(() => {
    voies = alertWays;
    return () => {
      voies = undefined;
    };
  });

  // One line by column and by series.
  const exported = (format: Format, when: number) =>
    snapshotJob({
      cluster,
      view: 'topic-live',
      at: when,
      filters: { topic: name },
      format: format === 'json' ? 'json' : 'csv',
      items: () => {
        if (!made) return [];
        const rows: { date: string; series: string; of: string; value: number | null; unit: string }[] = [];
        const add = (series: string, of: string, unit: string, cells: (number | null | undefined)[] = []) =>
          cells.forEach((v, i) => rows.push({ date: new Date((made!.from + (i + 0.5) * made!.step) * 1000).toISOString(), series, of, value: v ?? null, unit }));
        add('produced', name, 'msg/s', made.cells);
        for (const [g, cells] of Object.entries(series('read_series'))) add('read', g, 'msg/s', cells);
        for (const [g, cells] of Object.entries(series('behind_series'))) add('lag', g, 's', cells);
        for (const p of parts.rows) add('partition', `p${p.partition}`, 'msg/s', p.cells);
        add('kept', name, 'bytes', stored?.bytes);
        return rows;
      },
    });
  $effect(() => {
    droite = detail ? side : undefined;
    pied = made ? foot : undefined;
    return () => {
      droite = undefined;
      pied = undefined;
    };
  });
  const legend = $derived(
    drawn
      ? [
          { signe: written, texte: t('tlive.sign.made') },
          ...(drawn.lines.flow.low ? [{ signe: readSign, texte: t('tlive.sign.read') }] : []),
          ...(drawn.lines.flow.usualUp ? [{ signe: usualSign, texte: t('tlive.sign.usual') }] : []),
          ...(groups?.all.some((r) => r.late && !r.stopped) ? [{ signe: unreadSign, texte: t('tlive.sign.unread') }] : []),
          ...(groups?.all.some((r) => r.stopped) ? [{ signe: stopSign, texte: t('tlive.sign.stopped') }] : []),
          ...(groups?.all.length ? [{ signe: ageSign, texte: t('tlive.sign.age') }] : []),
          ...(drawn.lines.flow.past ? [{ signe: beforeSign, texte: t(`gactivity.cmp.${cmp!}`) }] : []),
          ...(stored ? [{ signe: keptSign, texte: t('tlive.sign.kept') }] : []),
        ]
      : [],
  );
  const { escape, outside } = again({ narrow: () => null, widen: () => null });
</script>

<svelte:window onkeydown={escape} />

{#snippet side()}{#if detail}<Side {detail} />{/if}{/snippet}
{#snippet foot()}
  <ExportButton {cluster} view="topic-live" title={t('tlive.export')} {at} filters={{ topic: name }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exported} />
{/snippet}
{#snippet swatch(fill: string, stroke: string)}<svg width="18" height="12" viewBox="0 0 18 12" aria-hidden="true"><rect x="0.5" y="0.5" width="17" height="11" rx="3" {fill} {stroke} /></svg>{/snippet}
{#snippet written()}{@render swatch('color-mix(in srgb, var(--series-1) 25%, transparent)', 'var(--series-1)')}{/snippet}
{#snippet readSign()}{@render swatch('color-mix(in srgb, var(--series-2) 25%, transparent)', 'var(--series-2)')}{/snippet}
{#snippet unreadSign()}{@render swatch('color-mix(in srgb, var(--bad) 25%, transparent)', 'var(--bad)')}{/snippet}
{#snippet stopSign()}{@render swatch('url(#gd-stuck)', 'var(--bad)')}{/snippet}
{#snippet keptSign()}{@render swatch('color-mix(in srgb, var(--accent) 30%, transparent)', 'var(--accent)')}{/snippet}
{#snippet usualSign()}<svg width="18" height="12" aria-hidden="true"><line x1="0" x2="18" y1="6" y2="6" stroke="var(--text)" stroke-width="1.5" /></svg>{/snippet}
{#snippet beforeSign()}<svg width="18" height="12" aria-hidden="true"><line x1="0" x2="18" y1="6" y2="6" stroke="var(--muted)" stroke-width="1.25" /></svg>{/snippet}
{#snippet ageSign()}<svg width="18" height="12" aria-hidden="true">{#each [0, 600, 3600, 10800] as age, i (age)}<rect x={i * 4.5} y="1" width="4.5" height="10" fill={agePaint(age)} />{/each}</svg>{/snippet}

{#if top}<div class="figures"><Indicators testid="topic-live-top" verdict={top.verdict} items={top.items} /></div>{/if}
{#if read && poll.status === 'failed'}
  <p class="failed" role="alert" data-testid="topic-live-stale">{t('tlive.failed', { time: timeOfDay(read.readAt, true) })} <button type="button" class="act" onclick={() => poll.reload()}>{t('tlive.retry')}</button></p>
{/if}
<Card testid="topic-live" plein legende={legend}>
  {#if !made || !drawn}
    {#if poll.status === 'failed' || poll.status === 'notfound' || poll.status === 'nodata'}
      <Empty testid="topic-live-failed" phrase={poll.message || t('tlive.noSeries')} action={{ texte: t('tlive.retry'), testid: 'topic-live-retry', onclick: () => poll.reload() }} />
    {:else}
      <Empty testid="topic-live-reading" phrase={t('tlive.reading')} />
    {/if}
  {:else}
    <DrawDefs />
    <!-- With the line of a failed reading above, the card has no room to grow: the drawing scrolls instead of passing under the legend. -->
    <div class="drawing" style:min-height="{Math.max(560, needed) - (poll.status === 'failed' ? 40 : 0)}px" {@attach measured((w, h) => { height = h; })}>
      <!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
      <div class="held" onkeydown={step} onclick={outside}>
        <Frieze
          label={t('tlive.label')}
          from={made.from * 1000}
          end={(made.from + made.n * made.step) * 1000}
          now={at === undefined ? (made.from + made.n * made.step) * 1000 : Date.now()}
          n={made.n}
          bind:at={col}
          {bands}
          marks={crossing}
          holes={unknown}
          chosenBand={picked}
          onpick={pick}
          sides={{ names: 250, values: 216 }}
          h={height || undefined}
          bind:needed
        >
          {#snippet band(id, box)}
            {#if id === 'flow'}
              <FlowLine F={box.F} y={box.y} h={box.h} {...drawn.lines.flow} keys={{ up: 'made', low: 'read', usualUp: 'usual-made', usualLow: 'usual-read', past: 'past-made' }} />
              {@render scale(box.F, box.y, box.h, drawn.lines.flow)}
            {:else if id === 'partitions'}
              {#each box.lanes as l (l.id)}<Bundle F={box.F} y={l.y} h={l.h} {parts} {mean} side={206} />{/each}
            {:else if id === 'groups'}
              {#each box.lanes as l (l.id)}
                {#if l.id === 'free'}
                  <rect x={box.F.a} y={l.y + 2} width={box.F.b - box.F.a} height={l.h - 4} rx="8" fill="none" stroke="var(--border-strong)" stroke-dasharray="5 4" />
                  <text class="m" x={(box.F.a + box.F.b) / 2} y={l.y + l.h / 2 + 4.5} text-anchor="middle">{t('tlive.groups.noRead')}</text>
                {:else if drawn.lines[l.id]?.wanted}
                  <FlowLine F={box.F} y={l.y} h={l.h} {...drawn.lines[l.id]} keys={{ low: l.id, wanted: `made:${l.id}` }} />
                {/if}
              {/each}
            {:else if id === 'kept' && stored}
              <Kept F={box.F} y={box.y} h={box.h} delta={stored.delta} say={change} marks={crossing.map((m) => m.at)} />
            {:else if id === 'lag'}
              {#each box.lanes as l (l.id)}{@render lag(box.F, l.id, l.y, l.h, drawn.lines[l.id], drawn.oldest, stopOf(l.id))}{/each}
            {/if}
          {/snippet}
        </Frieze>
      </div>
    </div>
  {/if}
</Card>

{#snippet scale(F: import('../../../components/group/draw/frieze.types').FriezeTools, y: number, h: number, q: TopicLine)}
  {@const s = lineScale(y, h, q)}
  {@const up = Math.max(0, ...(q.up ?? []).map((v) => v ?? 0))}
  {@const low = Math.max(0, ...(q.low ?? []).map((v) => v ?? 0))}
  {@const mark = nice(Math.max(up, low) * 0.9)}
  {#if mark > 0}{@render F.level(s.base + (low > up ? mark : -mark) * s.k, size ? `${bytes(mark)}/s` : t('tlive.top.msg', { rate: per(mark) }))}{/if}
  <Summit {F} ceil={y} cells={q.up ?? []} base={s.base} k={s.k} say={(v, i) => t('tlive.flow.summit', { v: size ? `${bytes(v)}/s` : t('tlive.top.msg', { rate: per(v) }), time: clock(i) })} />
{/snippet}

{#snippet lag(F: import('../../../components/group/draw/frieze.types').FriezeTools, id: string, y: number, h: number, line: TopicLine, oldest: number, stop: number | undefined)}
  {@const cells = line.behind}
  {@const base = y + h - 1}
  {@const k = (h - 16) / Math.max(60, oldest)}
  {#if !cells}
    <text class="m" x={(F.a + F.b) / 2} y={y + h / 2 + 4} text-anchor="middle">{t('tlive.lag.unknown')}</text>
  {:else}
    <AgedArea curve={id} {cells} ages={cells} x0={F.a} x1={F.b} {base} {k} />
    {#if line.past}{#each area(line.past, { x0: F.a, x1: F.b, base, k }) as p, i (i)}<path class="past" data-curve="past:{id}" d={p.line} />{/each}{/if}
    {@render F.base(base)}
    {@const kept = (topic.retention?.set_ms ?? 0) / 1000}
    <!-- Past this line the stopped reader loses what it has not read. -->
    {#if stop !== undefined && !compacted && kept > 0 && kept < oldest && made}
      {@const py = base - kept * k}
      {@const since = F.a + Math.max(0, Math.min(1, (stop / 1000 - made.from) / (made.n * made.step))) * (F.b - F.a)}
      <line x1={F.a} x2={F.b} y1={py} y2={py} stroke="var(--text-muted)" stroke-width="1.3" stroke-dasharray="6 5" />
      <text class="m halo" x={Math.min(since + 10, F.b - 190)} y={py - 6}>{t('tlive.lag.erasedPast', { v: duration(kept * 1000) })}</text>
    {/if}
    {@const worst = Math.max(0, ...cells.map((v) => v ?? 0))}
    {#if worst >= 60}<Summit {F} {cells} {base} {k} say={(v, i) => t('tlive.lag.summit', { v: duration(v * 1000), time: clock(i) })} />{/if}
  {/if}
{/snippet}

<style>
  .past {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.25;
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
  }
  .failed {
    margin: 0 0 var(--s2);
    color: var(--bad-ink);
  }
  .figures {
    margin-bottom: var(--s3);
  }
  /* The drawing takes the height the card gives it, never less than it needs. */
  .drawing {
    position: relative;
    height: 100%;
  }
  .held {
    position: absolute;
    inset: 0;
    overflow: auto;
  }
</style>
