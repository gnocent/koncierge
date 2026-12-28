<script lang="ts">
  // The view in time of the replicas of a broker: a line per topic, per family in a crowd, on one scale of time. The size and what is
  // produced have a scale per line; the growth has one for all, so that what grew stands out.
  import { minutesAt } from '../../../lib/localDate';
  import { untrack } from 'svelte';
  import { api } from '../../../lib/api';
  import type { BrokerReplicas, ReplicaTime, ReplicaTopic } from '../../../lib/api/home';
  import { bytes, num, rate, timeOfDay } from '../../../lib/format';
  import { spanWords } from '../../../lib/heat';
  import { area, timeAxis } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import { periodColumns } from '../../../lib/period';
  import { LIVE_MS, Poll } from '../../../lib/poll.svelte';
  import { reading, span as when } from '../../../lib/readout';
  import Empty from '../../../components/frame/Empty.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import TimeRows, { type Band } from '../../../components/inventory/TimeRows.svelte';
  import { luParam, type Address } from './address';
  import { FRAME, askedRows, fitParts, heatLines, partLines, splitKey, topParts } from './parts';
  import { isCrowd } from './facts';
  import { timeLines, type TimeLine } from './time';
  import { signed } from './top';

  let {
    cluster,
    id,
    at,
    win,
    data,
    topics,
    address,
    dir,
    family,
    old,
    onpick,
    opens,
    onparts,
  }: {
    cluster: string;
    id: number;
    at: number | undefined;
    win: string | null;
    data: BrokerReplicas;
    /** What the search keeps. */
    topics: ReplicaTopic[];
    address: Address;
    dir: string | null;
    /** The family of a crowd that is open. */
    family: string | null;
    old?: boolean;
    onpick: (lu: string) => void;
    opens: (lu: string) => boolean;
    /** Chooses the lines: the topics, or the partitions most written. */
    onparts: (on: boolean) => void;
  } = $props();

  // A crowd of topics weighs on each reading: it is read again less often.
  const CROWD_MS = 60_000;

  let answer = $state.raw<ReplicaTime | null>(null);
  const poll = new Poll();
  const every = $derived(isCrowd(data.summary.topics) ? CROWD_MS : LIVE_MS);
  // What the route is asked of the address, one by one: a row chosen must not read it again.
  // The server searches a part of a name: a topic shown alone is asked by its whole name, so that it is not in « the others »,
  // and the lines of another topic are dropped here.
  const only = $derived(address.topic);
  // In a crowd, the lines of the topic shown alone are asked within its family.
  const within = $derived(family ?? (address.topic && isCrowd(data.summary.topics) ? (topics[0]?.family ?? null) : null));
  const asked = $derived({ by: address.axis, q: address.topic || address.q.trim(), cmp: address.cmp, unit: address.unit });
  const key = $derived(JSON.stringify(asked));
  $effect(() => {
    const [c, b, date, w, way, fam] = [cluster, id, at, win, dir, within];
    void key;
    const { by, q, cmp, unit } = untrack(() => asked);
    untrack(() => {
      answer = null;
      poll.reset();
      poll.start(
        async (signal) => {
          const { cols, step } = periodColumns(w);
          const to = date ?? Date.now();
          const got = await api.brokerReplicasTime(c, b, { by, from: to - cols * step * 1000, to, cols: Math.min(96, cols), at: date, cmp: cmp ?? undefined, unit: unit ?? undefined, dir: way ?? undefined, family: fam ?? undefined, q: q || undefined }, signal);
          if (!signal.aborted) answer = got;
        },
        date === undefined,
        () => every,
      );
    });
    return () => poll.stop();
  });

  const axis = $derived(address.axis);
  const flow = (v: number) => (address.unit ? `≈ ${bytes(v)}/s` : `${rate(v)} msg/s`);
  const say = (v: number) => (axis === 'size' ? bytes(v) : axis === 'growth' ? signed(v, bytes) : flow(v));
  // The partitions most written of the broker, all topics together: only for the messages, whose past is kept by partition.
  const choosable = $derived(axis === 'produced' && !address.unit);
  const byPart = $derived(choosable && address.parts);
  let heat = $state.raw<string[] | null>(null);
  let heatFailed = $state(false);
  $effect(() => {
    const [c, b, date, way, on] = [cluster, id, at, dir, byPart];
    void answer?.to;
    if (!on) return void ((heat = null), (heatFailed = false));
    const ctl = new AbortController();
    untrack(() => {
      api
        .brokerInside(c, b, { measure: 'msgs', at: date, dir: way ?? undefined }, AbortSignal.any([ctl.signal, AbortSignal.timeout(60_000)]))
        .then((got) => ((heat = (got as { heat_keys?: string[] }).heat_keys ?? []), (heatFailed = false)))
        // Without them the topics stay on screen, and the choice made stays marked.
        .catch(() => ((heat = []), (heatFailed = true)));
    });
    return () => ctl.abort();
  });
  const heated = $derived.by(() => {
    if (!byPart || !heat || heatFailed) return null;
    const q = address.q.trim().toLowerCase();
    const families = new Map(topics.map((x) => [x.topic, x.family]));
    return heat.filter((k) => {
      const topic = splitKey(k)?.topic ?? '';
      return (!address.topic || topic === address.topic) && (!family || families.get(topic) === family) && (!q || k.toLowerCase().includes(q));
    });
  });
  // The partitions of the topic chosen, under its line. Their series are read by their own keys, over the columns of the answer.
  const unfolded = $derived.by(() => {
    const lu = address.lu;
    const name = lu?.kind === 'topic' ? lu.name : lu?.kind === 'partition' ? lu.topic : undefined;
    return name !== undefined && answer?.rows.some((r) => r.kind === 'topic' && r.key === name) ? topics.find((x) => x.topic === name) : undefined;
  });
  // A string, so that a new reading of the same partitions does not read their series again.
  const wanted = $derived.by(() => {
    // The past of what a partition receives is kept in messages only.
    if (heated) return heated.join('\n');
    if (!unfolded || (axis === 'produced' && address.unit)) return '';
    return topParts(unfolded, axis)
      .rows.filter((r) => axis !== 'produced' || r.role === 'leader')
      .map((r) => `${unfolded.topic}/${r.id}`)
      .join('\n');
  });
  let cells = $state.raw<ReadonlyMap<string, (number | null)[]>>(new Map());
  // The `now` of each curve read, the figure of its line.
  let nows = $state.raw<ReadonlyMap<string, number | null>>(new Map());
  $effect(() => {
    const [keys, period, c, date, by] = [wanted, answer, cluster, at, axis];
    if (!keys || !period) return;
    const ctl = new AbortController();
    untrack(() => {
      api
        .grid(c, by === 'produced' ? 'end' : 'part_bytes', { keys: keys.split('\n') }, period.from, period.to, period.cols, date, ctl.signal, undefined, by === 'produced' ? undefined : 'replica')
        .then((grid) => {
          cells = new Map(grid.rows.map((r) => [`${by}:${r.key}`, r.cells]));
          nows = new Map(grid.rows.map((r) => [`${by}:${r.key}`, r.now ?? null]));
        })
        // What could not be read is left as gaps, which say « pas mesuré ».
        .catch(() => {});
    });
    return () => ctl.abort();
  });
  const rowsOf = $derived(
    answer
      ? timeLines(only ? answer.rows.filter((r) => r.kind === 'topic' && r.key === only) : answer.rows, topics, answer.by, {
          say,
          size: bytes,
          time: (ms) => timeOfDay(ms),
          t,
          others: (n) => tn('brep.time.others', n, { n: num(n) }),
        })
      : [],
  );
  const lines = $derived.by(() => {
    if (heated) return heatLines(heated, cells, nows, { say, t });
    const topic = unfolded;
    if (!topic) return rowsOf;
    const own = new Map(topic.replicas.flatMap((r) => {
      const read = cells.get(`${axis}:${topic.topic}/${r.id}`);
      return read ? [[r.id, read] as const] : [];
    }));
    const parts = partLines(topic, axis, own, { say, size: bytes, t, more: morePartitions });
    return rowsOf.flatMap((l) => (l.key === `topic/${topic.topic}` ? [l, ...parts] : [l]));
  });
  const span = $derived(answer ? spanWords(Math.round((answer.to - answer.from) / 1000)) : '');
  const heads = $derived({
    name: t(lines.some((l) => l.kind === 'family') ? 'brep.time.family' : 'brep.time.topic'),
    choice: choosable
      ? [
          { label: t(isCrowd(data.summary.topics) && !address.topic ? 'brep.time.family' : 'brep.time.topic'), on: !byPart, testid: 'broker-replicas-time-by-topic', onpick: () => onparts(false) },
          { label: t('brep.time.partition'), on: !!byPart, testid: 'broker-replicas-time-by-partition', onpick: () => onparts(true) },
        ]
      : undefined,
    value: axis === 'growth' ? t('brep.time.over', { span }) : t(at === undefined ? 'brep.time.now' : 'brep.time.then'),
    band: heated ? t('brep.time.placeParts') : axis !== 'growth' && lines.some((l) => l.kind === 'family') ? t(`brep.time.placeFamily.${axis}`) : t(`brep.time.place.${axis}`, { span }),
  });
  const marks = $derived.by(() => {
    if (!answer) return null;
    const period = { from: answer.from / 1000, now: answer.to / 1000, past: at !== undefined && Date.now() / 1000 };
    return (x0: number, x1: number) => timeAxis({ ...period, x0, x1, offsetMin: minutesAt });
  });
  // One scale for all the growths.
  const reach = $derived(Math.max(1e-9, ...lines.flatMap((l) => (l.cells ?? []).map((v) => Math.abs(v ?? 0)))));
  // The partitions share one scale, so that they compare.
  const partMost = $derived(Math.max(1e-9, ...lines.flatMap((l) => (l.kind === 'partition' ? (l.cells ?? []).map((v) => v ?? 0) : []))));
  const chosen = $derived.by(() => {
    const lu = address.lu;
    if (lu?.kind === 'partition') {
      const own = `partition/${lu.topic}/${lu.partition}`;
      return lines.some((l) => l.key === own) ? own : `topic/${lu.topic}`;
    }
    return lu?.kind === 'topic' || lu?.kind === 'family' ? `${lu.kind}/${lu.name}` : undefined;
  });

  /** What a line says under the pointer; its counts stand under its values. */
  function said(l: TimeLine, colour: string, i: number) {
    const step = (answer!.to - answer!.from) / l.cells!.length;
    const cell = (cells: (number | null)[]) => (cells[i] === null ? null : say(cells[i]!));
    return {
      when: when(answer!.from + i * step, step),
      lines: [
        { key: 'now', colour, name: l.sub ? `${l.name} ${l.sub}` : l.name, value: cell(l.cells!) },
        ...(l.before ? [{ key: 'before', colour: 'var(--muted)', name: t('brep.time.before'), value: cell(l.before) }] : []),
      ],
      more: `${tn('brep.top.replicas', l.replicas, { n: num(l.replicas) })}${l.leaders === undefined ? '' : `, ${tn('brep.top.leaders', l.leaders, { n: num(l.leaders) })}`}`,
    };
  }

  // The partitions that do not fit are folded in one line, which opens them all.
  let all = $state(false);
  $effect(() => {
    void [byPart, unfolded?.topic, axis];
    all = false;
  });
  const morePartitions = (n: number) => tn('brep.time.morePartitions', n, { n: num(n) });
  function pick(key: string) {
    if (key === 'more') return void (all = true);
    const [kind, ...rest] = key.split('/');
    const name = rest.join('/');
    if (kind === 'topic' || kind === 'family') onpick(luParam({ kind, name })!);
    else if (kind === 'partition') onpick(`partition:${name}`);
  }
  /** The line that a second click shows alone. */
  function zoom(key: string): { name: string } | undefined {
    const [kind, ...rest] = key.split('/');
    const name = rest.join('/');
    return (kind === 'topic' || kind === 'family') && opens(`${kind}:${name}`) ? { name } : undefined;
  }
</script>

<DrawDefs />
{#if poll.status === 'failed'}
  <p class="note" role="alert" data-testid="broker-replicas-time-failed">
    {answer ? t('brep.stale', { time: timeOfDay(answer.at, true) }) : t('brep.failed')}
    <button type="button" onclick={() => poll.reload()}>{t('brep.retry')}</button>
  </p>
{/if}
{#if !answer}
  {#if poll.status !== 'failed'}<Empty testid="broker-replicas-time-reading" phrase={t('common.loading')} />{/if}
{:else if byPart && heat === null}
  <Empty testid="broker-replicas-time-reading" phrase={t('common.loading')} />
{:else if !lines.length && !byPart}
  <Empty testid="broker-replicas-filtered-out" phrase={t('brep.filteredOut')} />
{:else}
  <div class="time" class:old data-testid="broker-replicas-time">
    <DrawBox label={t('brep.view.time')} minH={FRAME + askedRows(lines, all) * 34}>
      {#snippet children(w, h)}
        <TimeRows rows={all ? lines : fitParts(lines, h, morePartitions)} {w} {h} {heads} axis={marks} {chosen} onpick={pick} {band} {zoom} />
      {/snippet}
    </DrawBox>
    {#if heatFailed}
      <p class="note" role="alert" data-testid="broker-replicas-parts-failed">{t('brep.time.partsFailed')}</p>
    {:else if byPart && !lines.length}
      <p class="none" data-testid="broker-replicas-parts-none">{t('brep.time.notAmongParts')}</p>
    {/if}
  </div>
{/if}

{#snippet band(l: TimeLine, b: Band)}
  {@const growth = axis === 'growth'}
  {@const room = b.h - (b.fine ? 4 : 12)}
  {@const base = growth ? b.y + b.h / 2 : b.y + b.h - (b.fine ? 2 : 5)}
  {@const most = l.kind === 'partition' ? partMost : Math.max(1e-9, ...(l.cells ?? []).map((v) => v ?? 0))}
  {@const k = growth ? room / 2 / reach : room / most}
  {@const paint = axis === 'produced' ? 'var(--series-1)' : growth && (l.cells?.filter((v) => v !== null).at(-1) ?? 0) < 0 ? 'var(--mute)' : 'var(--kept)'}
  {#if !l.cells && axis === 'produced'}
    <path class="base" d="M{b.x0} {base}H{b.x1}" />
    <text class="m" x={b.x0 + 10} y={b.y + b.h / 2 + 4}>{t('brep.time.noneProduced')}</text>
  {:else if !l.cells?.some((v) => v !== null)}
    <rect x={b.x0} y={b.y + b.h / 2 - 7} width={b.x1 - b.x0} height={Math.min(14, b.h - 2)} rx="3" fill="url(#gd-missing)" />
  {:else}
    {@const cw = (b.x1 - b.x0) / l.cells.length}
    <g use:reading={{ n: l.cells.length, x0: b.x0, x1: b.x1, top: b.y, bottom: b.y + b.h, read: (i) => said(l, paint, i) }}>
    <rect x={b.x0} y={b.y} width={b.x1 - b.x0} height={b.h} fill="transparent" />
    {#each l.cells as v, i (i)}
      {#if v === null}<rect x={b.x0 + i * cw} y={base - room / 2} width={cw + 0.3} height={room / 2} fill="url(#gd-missing)" />{/if}
    {/each}
    {#each area(l.cells, { x0: b.x0, x1: b.x1, base, k }) as piece, i (i)}
      <path d={piece.fill} style:fill={paint} fill-opacity="0.2" />
      <path data-curve="now" d={piece.line} fill="none" style:stroke={paint} stroke-width="1.6" stroke-linejoin="round" />
    {/each}
    {#if l.before}
      {#each area(l.before, { x0: b.x0, x1: b.x1, base, k }) as piece, i (i)}
        <path class="before" data-curve="before" d={piece.line} />
      {/each}
    {/if}
    <path class="base" d="M{b.x0} {base}H{b.x1}" />
    </g>
  {/if}
  {#if l.outFrom !== undefined && answer}
    {@const x = b.x0 + Math.max(0, Math.min(1, (l.outFrom - answer.from) / (answer.to - answer.from || 1))) * (b.x1 - b.x0)}
    <rect class="out" {x} y={b.y + b.h - 8} width={Math.max(3, b.x1 - x)} height="6" rx="3" fill="url(#gd-stripe-bad)" />
  {/if}
{/snippet}

<style>
  .time {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .old {
    opacity: 0.55;
  }
  .note {
    margin: 0 0 var(--s2);
    font-size: var(--t2);
    color: var(--bad-ink);
  }
  .none {
    margin: var(--s2) 0 0;
    font-size: var(--t2);
    color: var(--muted);
  }
  .base {
    fill: none;
    stroke: var(--border-strong);
    stroke-width: 0.9;
  }
  .before {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1;
    stroke-dasharray: 3 3;
  }
  .out {
    stroke: var(--bad);
    stroke-width: 0.8;
  }
</style>
