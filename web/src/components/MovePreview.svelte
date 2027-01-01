<script lang="ts">
  // What a plan of offsets does, on the strip of the log: for each group and each
  // topic, the marker of the group goes from where it stands to where the plan
  // sends it, partition by partition. The figures above count everything; beyond
  // what stays readable, the strip keeps the partitions that move the most. A
  // reset to a date that chose a range of the axis (the form says so in a context)
  // has its strip on an axis of time, where the group goes to the date.
  import { getContext } from 'svelte';
  import { distance, MOVE_AXIS, movesWords, totals, type MoveAxis } from '../lib/actions';
  import { api, type OffsetChange, type TopicLog, type TopicTimeline } from '../lib/api';
  import { duration, num } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import LogStrip, { coloursOf, stateOf } from './LogStrip.svelte';
  import TimeStrip, { standsAt } from './TimeStrip.svelte';

  let { cluster, changes }: { cluster: string; changes: OffsetChange[] } = $props();

  // Lanes of one strip, and strips of one preview.
  const MAX_LANES = 48;
  const MAX_STRIPS = 6;

  interface Block {
    id: string;
    group: string;
    topic: string;
    rows: OffsetChange[];
    kept: OffsetChange[];
  }

  const all = $derived(totals(changes));
  const blocks = $derived.by(() => {
    const by = new Map<string, Block>();
    for (const c of changes) {
      const id = `${c.group}/${c.topic}`;
      const b = by.get(id);
      if (b) b.rows.push(c);
      else by.set(id, { id, group: c.group, topic: c.topic, rows: [c], kept: [] });
    }
    return [...by.values()]
      .sort((a, b) => b.rows.length - a.rows.length || a.id.localeCompare(b.id))
      .map((b) => ({
        ...b,
        kept: [...b.rows]
          .sort((x, y) => distance(y) - distance(x) || x.partition - y.partition)
          .slice(0, MAX_LANES)
          .sort((x, y) => x.partition - y.partition),
      }));
  });
  const drawn = $derived(blocks.slice(0, MAX_STRIPS));
  const undrawn = $derived(blocks.length - drawn.length);

  let logs = $state.raw(new Map<string, TopicLog>());
  let loaded = $state(false);

  // The axis of time of the form, if it has one: its range and the date of the reset.
  const axisOf = getContext<(() => MoveAxis | undefined) | undefined>(MOVE_AXIS);
  const axis = $derived(axisOf?.());
  const range = $derived(axis?.range);
  // The axes are read again for another range or other pairs, not for another date.
  const wanted = $derived(range ? JSON.stringify([range, drawn.map((b) => [b.id, b.topic, b.group])]) : '');
  let lines = $state.raw(new Map<string, TopicTimeline>());
  let timed = $state(false);

  $effect(() => {
    lines = new Map();
    timed = false;
    if (!wanted) return;
    const [r, asks] = JSON.parse(wanted) as [string, [string, string, string][]];
    const ctrl = new AbortController();
    Promise.allSettled(asks.map(([, topic, group]) => api.topicTimeline(cluster, topic, { range: r, group }, ctrl.signal))).then((res) => {
      if (ctrl.signal.aborted) return;
      lines = new Map(res.flatMap((x, i) => (x.status === 'fulfilled' ? [[asks[i][0], x.value]] : [])));
      timed = true;
    });
    return () => ctrl.abort();
  });

  // What the reset does on the axis, in words: the direction, the messages, and how far back the group goes
  // (the latest date any of the positions stands at, less the date of the reset; unknown without a bracket).
  const direction = $derived.by(() => {
    const back = changes.some((c) => c.old >= 0 && c.new >= 0 && c.new < c.old);
    const ahead = changes.some((c) => c.old >= 0 && c.new >= 0 && c.new > c.old);
    return back && ahead ? 'mixed' : back ? 'back' : ahead ? 'ahead' : '';
  });
  const resumes = $derived.by(() => {
    if (!axis) return null;
    let latest = -Infinity;
    for (const b of drawn) {
      const tl = lines.get(b.id);
      if (!tl) continue;
      const keep = new Set(b.kept.map((c) => c.partition));
      for (const it of tl.items) if (keep.has(it.partition) && it.commit && it.commit.until >= tl.from) latest = Math.max(latest, standsAt(it.commit, tl.from));
    }
    return latest > -Infinity ? latest - axis.at : null;
  });
  const shown = $derived(drawn.reduce((n, b) => n + b.kept.length, 0));

  /** The axis of a block: the partitions it keeps, the position of its group on each. */
  function axisOfBlock(b: Block, log: TopicLog | undefined) {
    const tl = lines.get(b.id);
    if (!tl) return undefined;
    const keep = new Set(b.kept.map((c) => c.partition));
    const groupOf = (p: number) => log?.partitions.find((x) => x.partition === p)?.groups?.find((g) => g.group === b.group);
    return {
      tl: { ...tl, items: tl.items.filter((i) => keep.has(i.partition)) },
      commits: new Map([[b.group, new Map(tl.items.map((i) => [i.partition, i.commit ?? null] as const))]]),
      colours: coloursOf([b.group]),
      stateOf: (_: string, p: number) => {
        const g = groupOf(p);
        return g ? stateOf(g) : undefined;
      },
      lags: new Map([[b.group, (log?.partitions ?? []).reduce((n, x) => n + (x.groups?.find((g) => g.group === b.group)?.lag ?? 0), 0)]]),
      moves: new Map(b.kept.map((c) => [c.partition, c] as const)),
    };
  }

  $effect(() => {
    const names = [...new Set(drawn.map((b) => b.topic))];
    const ctrl = new AbortController();
    Promise.allSettled(names.map((n) => api.topicLog(cluster, n, undefined, ctrl.signal))).then((r) => {
      if (ctrl.signal.aborted) return;
      logs = new Map(r.flatMap((x, i) => (x.status === 'fulfilled' ? [[names[i], x.value]] : [])));
      loaded = true;
    });
    return () => ctrl.abort();
  });

  /** The log of a topic, reduced to the partitions of the block. */
  function logOf(b: Block): TopicLog | undefined {
    const log = logs.get(b.topic);
    if (!log) return undefined;
    const ids = new Set(b.kept.map((c) => c.partition));
    return { ...log, partitions: log.partitions.filter((p) => ids.has(p.partition)) };
  }

  const part = movesWords;
</script>

<div class="moves" data-testid="move-preview">
  <p class="sum" data-testid="move-summary">
    <strong>{tn('unit.partitions', all.partitions)}</strong>
    {#if blocks.length > 1}<span class="muted">· {t('action.moves.pairs', { n: num(blocks.length) })}</span>{/if}
    <span>· {part(changes)}</span>
  </p>
  {#if axis}
    <p class="sum" data-testid="move-axis-summary">
      <span class="badge live">{t('action.moves.live')}</span>
      {t('action.moves.shown', { n: num(shown), total: num(all.partitions) })}
      {#if direction}<span>· {t(`action.moves.dir.${direction}` as Key)}</span>{/if}
      {#if all.replayed}<span>· {tn('action.moves.replayed', all.replayed)}</span>{/if}
      {#if all.skipped}<span>· {tn('action.moves.skipped', all.skipped)}</span>{/if}
      {#if resumes !== null && Math.abs(resumes) >= 1000}<span data-testid="move-resumes">· {t(resumes > 0 ? 'action.moves.resumes' : 'action.moves.jumps', { d: duration(Math.abs(resumes)) })}</span>{/if}
    </p>
  {/if}
  <p class="key" aria-hidden="true">
    <span><i class="now"></i>{t('action.moves.now')}</span>
    <span><i class="then"></i>{t('action.moves.then')}</span>
    <span><i class="ahead"></i>{t('action.moves.ahead')}</span>
    <span><i class="behind"></i>{t('action.moves.behind')}</span>
  </p>

  {#each drawn as b (b.id)}
    {@const log = logOf(b)}
    {@const ax = range ? axisOfBlock(b, log) : undefined}
    <section class="block" data-testid={`move-block-${b.group}-${b.topic}`}>
      <h4><strong>{b.group}</strong> <span class="muted">{t('action.moves.on')}</span> {b.topic} <span class="muted small">{part(b.rows)}</span></h4>
      {#if ax}
        <TimeStrip tl={ax.tl} commits={ax.commits} colours={ax.colours} stateOf={ax.stateOf} lags={ax.lags} aggregate={false} canRead={!!axis?.pick} fixed={axis?.at} reset={ax.moves} onpick={axis?.pick} />
      {:else if range && !timed}
        <p class="muted loading">{t('common.loading')}</p>
      {:else if log}
        <LogStrip {log} selected={undefined} reading={null} canRead={false} moves={new Map(b.kept.map((c) => [c.partition, c]))} />
      {:else if loaded}
        <ul class="plain" data-testid="move-plain">
          {#each b.kept as c (c.partition)}<li>{t('messages.partition')} {c.partition}&nbsp;: <span class="mono">{num(c.old)} → {num(c.new)}</span></li>{/each}
        </ul>
      {:else}
        <p class="muted loading">{t('common.loading')}</p>
      {/if}
      {#if b.rows.length > b.kept.length}
        <p class="muted rest" data-testid="move-rest">{t('action.moves.rest', { n: num(b.rows.length - b.kept.length), kept: num(b.kept.length) })}</p>
      {/if}
    </section>
  {/each}
  {#if undrawn > 0}<p class="muted rest" data-testid="move-undrawn">{t('action.moves.undrawn', { n: num(undrawn) })}</p>{/if}
</div>

<style>
  .moves {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  .sum {
    margin: 0;
    font-size: var(--t2);
    font-variant-numeric: tabular-nums;
  }
  .live {
    color: var(--accent);
    border-color: var(--accent);
    margin-right: var(--s1);
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s3);
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .key span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .key i {
    display: inline-block;
    width: 7px;
    height: 0.8rem;
    border-radius: 0;
  }
  .key .now {
    border: 1.5px dashed var(--text);
  }
  .key .then {
    background: var(--accent);
  }
  .key .ahead {
    width: 1.3rem;
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 34%, transparent) 0 4px, transparent 4px 8px);
    outline: 1px solid var(--tile-border);
  }
  .key .behind {
    width: 1.3rem;
    background: color-mix(in srgb, var(--accent) 26%, transparent);
    outline: 1px solid var(--tile-border);
  }
  .block {
    min-width: 0;
  }
  h4 {
    margin: var(--s1) 0 var(--s1);
    font-size: var(--t1);
    font-weight: 500;
  }
  .small {
    font-size: var(--t1);
    font-weight: 400;
  }
  .rest {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  .plain {
    margin: 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
</style>
