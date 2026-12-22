<script lang="ts">
  // The summary of a group's lag (v34 A9): one row per position, all topics together, a sort on each column. It reads nothing: the page gives the
  // positions and the members. The lag in time is lag ÷ read rate, live only; where it has no value (no rate, a blocked partition, a past date) the
  // cell says « — » and a bubble says why. The cells without a value always go last, whatever the direction.
  import { untrack } from 'svelte';
  import { api, type GroupMember, type LagGrid, type Position } from '../../lib/api';
  import Spark from '../Spark.svelte';
  import { periodColumns } from '../../lib/period';
  import { Poll } from '../../lib/poll.svelte';
  import { windowMs } from '../TimeBand.svelte';
  import { duration, num, rate } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { crossing, router } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import { axisValueOf, type AxisCtx } from '../../lib/groupAxes';

  export type Col = 'topic' | 'partition' | 'member' | 'commit' | 'end' | 'lag' | 'time' | 'margin' | 'last';

  let {
    positions,
    members,
    cluster,
    name,
    at,
    now,
    keep,
    trendTopics = [],
    by,
    ctx,
    stuck,
  }: {
    positions: Position[];
    members: GroupMember[];
    cluster: string;
    name: string;
    /** The date asked for: the lag in time and the margin are live only, so they have no value then. */
    at?: number;
    /** The date of the reading, the base of « ago » (never the clock of the screen). */
    now: number;
    keep: (path: string) => string;
    /** The topics whose trend is read (one `lagGrid` each, the page caps them); the others have no series. */
    trendTopics?: string[];
    /** The axis the rows are grouped by, a subtotal line per value; without it, one flat table. */
    by?: string | null;
    ctx?: AxisCtx;
    /** The partitions the stream saw no longer advance (`topic/partition`): marked on their row, next to their last advance. */
    stuck?: Set<string>;
  } = $props();

  // The trend of each partition: the lag over the period of the strip, one request per topic, cancelled when the view is left.
  const poll = new Poll();
  let grids = $state.raw<Map<string, LagGrid>>(new Map());
  const win = $derived(router.query.get('win'));
  const topicsKey = $derived(trendTopics.join('\u0000'));
  $effect(() => {
    const [c, g, d, w, key] = [cluster, name, at, win, topicsKey];
    const list = key ? key.split('\u0000') : [];
    if (!list.length) return;
    untrack(() => {
      poll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const period = { from: to - windowMs(w), to, cols: periodColumns(w).cols, rates: 'read' as const };
          const got = await Promise.all(list.map((tp) => api.lagGrid(c, g, tp, d, signal, period).catch(() => null)));
          if (signal.aborted) return;
          grids = new Map(got.filter((r): r is LagGrid => r !== null).map((r) => [r.topic, r]));
        },
        d === undefined,
        60_000,
      );
    });
    return () => poll.stop();
  });
  const trendOf = (p: Position): { cells: (number | null)[]; from: number; step: number } | null => {
    const g = grids.get(p.topic);
    const cells = g?.rows?.find((r) => r.partition === p.partition)?.cells;
    return g && cells ? { cells, from: g.from, step: g.step } : null;
  };
  const trendMax = $derived(Math.max(0, ...[...grids.values()].flatMap((g) => (g.rows ?? []).flatMap((r) => r.cells.map((v) => v ?? 0)))));

  const LAG_WARN = 3000;
  const LAG_BAD = 20000;

  let sort = $state<Col>('lag');
  let desc = $state(true);
  const pick = (col: Col) => {
    if (col === sort) desc = !desc;
    else [sort, desc] = [col, !(col === 'topic' || col === 'partition' || col === 'member')];
  };

  type Why = 'liveOnly' | 'noRate' | 'blocked' | 'noLag' | 'noMargin' | 'noLast';
  type Row = {
    p: Position;
    key: string;
    member: string;
    host: string;
    secs: number | null;
    timeWhy: Why | null;
    margin: number | null;
    marginWhy: Why | null;
    state: 'ok' | 'warn' | 'bad';
  };

  const byId = $derived(new Map(members.map((m) => [m.id, m])));

  const rows = $derived.by(() => {
    const out: Row[] = positions.map((p) => {
      const m = p.member ? byId.get(p.member) : undefined;
      const lag = p.lag;
      let secs: number | null = null;
      let timeWhy: Why | null = null;
      if (at !== undefined) timeWhy = 'liveOnly';
      else if (lag === undefined) timeWhy = 'noLag';
      else if (lag === 0) secs = 0;
      else if (p.rate === undefined) timeWhy = 'noRate';
      else if (p.rate > 0) secs = lag / p.rate;
      else timeWhy = 'blocked';
      const margin = at === undefined ? (p.retention_left_ms ?? null) : null;
      // The state is carried by the lag in messages (M5: > 20 000 bad, > 3 000 warn), live or past; a blocked partition (it has a lag and no read) is bad. `rate` is live only (openapi groups.yaml, Position): at a date it is absent, so a blocked partition cannot be told then and only its lag colours it.
      const blocked = p.rate === 0 && (lag ?? 0) > 0;
      return {
        p,
        key: `${p.topic}/${p.partition}`,
        member: p.member ? (m?.client_id ?? p.member) : '',
        host: m?.client_host ?? '',
        secs,
        timeWhy,
        margin,
        marginWhy: at !== undefined ? 'liveOnly' : margin === null ? 'noMargin' : null,
        state: blocked || (lag ?? 0) > LAG_BAD ? 'bad' : (lag ?? 0) > LAG_WARN ? 'warn' : 'ok',
      };
    });
    const val = (r: Row): string | number | null => {
      switch (sort) {
        case 'topic': return r.p.topic;
        case 'partition': return r.p.partition;
        case 'member': return r.member || null;
        case 'commit': return r.p.commit ?? null;
        case 'end': return r.p.end ?? null;
        case 'lag': return r.p.lag ?? null;
        case 'time': return r.secs;
        case 'margin': return r.margin;
        default: return r.p.last_advance ?? null;
      }
    };
    const dir = desc ? -1 : 1;
    return out.sort((x, y) => {
      const [a, b] = [val(x), val(y)];
      if (a === null || b === null) return a === b ? tie(x, y) : a === null ? 1 : -1;
      const c = typeof a === 'string' ? a.localeCompare(b as string) : a - (b as number);
      return c !== 0 ? c * dir : tie(x, y);
    });
  });
  // With an axis, the rows are gathered per value (in order of appearance of the sort) under a subtotal line.
  const groups = $derived.by(() => {
    if (!by || !ctx) return [{ key: '', label: '', rows, n: 0, lag: 0, rate: 0 }];
    const m = new Map<string, Row[]>();
    for (const r of rows) {
      const k = axisValueOf(r.p, by, ctx);
      const a = m.get(k);
      if (a) a.push(r);
      else m.set(k, [r]);
    }
    return [...m].map(([key, g]) => ({
      key,
      label: by === 'broker' && key === '-1' ? t('group.axes.noLeader') : key || '·',
      rows: g,
      n: g.length,
      lag: g.reduce((s, r) => s + (r.p.lag ?? 0), 0),
      rate: g.reduce((s, r) => s + (r.p.rate ?? 0), 0),
    }));
  });
  // Ties fall back on the topic then the partition, so the order is stable.
  const tie = (x: Row, y: Row) => x.p.topic.localeCompare(y.p.topic) || x.p.partition - y.p.partition;

  // Bars in square root, against the largest of the column, so a big value does not crush the others.
  const most = $derived({
    lag: Math.max(0, ...rows.map((r) => r.p.lag ?? 0)),
    time: Math.max(0, ...rows.map((r) => r.secs ?? 0)),
  });
  const bar = (n: number, max: number) => (max > 0 && n > 0 ? Math.max(2, Math.round(Math.sqrt(n / max) * 100)) : 0);

  const HEADS: { id: Col; key: Key; num?: boolean; help?: Key }[] = [
    { id: 'topic', key: 'group.lagtbl.topic' },
    { id: 'partition', key: 'group.lagtbl.partition', num: true },
    { id: 'member', key: 'group.lagtbl.member' },
    { id: 'commit', key: 'group.lagtbl.commit', num: true },
    { id: 'end', key: 'group.lagtbl.end', num: true },
    { id: 'lag', key: 'group.lagtbl.lag' },
    { id: 'time', key: 'group.lagtbl.time', help: 'group.lagtbl.timeHelp' },
    { id: 'margin', key: 'group.lagtbl.margin' },
    { id: 'last', key: 'group.lagtbl.last' },
  ];
  const headTip = (id: Col): string | undefined => (at !== undefined && (id === 'time' || id === 'margin') ? t('group.lagtbl.liveOnly') : HEADS.find((h) => h.id === id)?.help ? t(HEADS.find((h) => h.id === id)!.help!) : undefined);
  const secsText = (s: number) => (s === 0 ? '0 s' : s < 1 ? t('group.lagtbl.underOne') : `≈ ${duration(s * 1000)}`);
</script>

<section class="panel zone" aria-label={t('group.lagtbl.title')} data-testid="group-lag-table-block">
  <h3 class="title">{t('group.lagtbl.title')}</h3>
  <div class="tbl">
    <table class="data" aria-label={t('group.lagtbl.label')} data-testid="group-lag-table">
      <thead>
        <tr>
          {#each HEADS as h (h.id)}
            {#if h.id === 'margin'}<th class="trend">{t('group.lagtbl.trend')}</th>{/if}
            <th class:num={h.num} aria-sort={h.id === sort ? (desc ? 'descending' : 'ascending') : undefined} use:tip={headTip(h.id)}>
              <button type="button" class="plain" aria-label={t('group.lagtbl.sort', { col: t(h.key) })} onclick={() => pick(h.id)} data-testid={`group-lag-sort-${h.id}`}>{t(h.key)}{h.id === sort ? (desc ? ' ▼' : ' ▲') : ''}</button>
            </th>
          {/each}
        </tr>
      </thead>
      <tbody>
        {#each groups as g (g.key)}
        {#if by}<tr class="subtotal" data-testid="lag-table-subtotal" data-value={g.key}><td colspan="10"><strong>{g.label}</strong> <span class="muted small">{t('group.lagtbl.subtotal', { n: g.n, lag: num(g.lag), rate: rate(g.rate) })}</span></td></tr>{/if}
        {#each g.rows as r (r.key)}
          {@const tr = trendOf(r.p)}
          <tr class={r.state} data-testid="group-lag-row" data-topic={r.p.topic} data-partition={r.p.partition} data-state={r.state} data-stuck={stuck?.has(r.key) ? 'true' : 'false'}>
            <td class="name"><a href={keep(crossing(cluster, name, r.p.topic))} aria-label={t('group.lagtbl.cross', { topic: r.p.topic })}>{r.p.topic}</a></td>
            <td class="num">p{r.p.partition}</td>
            <td class="member">{#if r.member}<span class="mono">{r.member}</span>{#if r.host}<br /><span class="muted small">{r.host}</span>{/if}{:else}<span class="muted">{t('crossing.nobody')}</span>{/if}</td>
            <td class="num">{r.p.commit === undefined ? '—' : num(r.p.commit)}</td>
            <td class="num">{r.p.end === undefined ? '—' : num(r.p.end)}</td>
            <td class="cell" class:dash={r.p.lag === undefined} use:tip={r.p.lag === undefined ? t('group.lagtbl.noLag') : undefined}>
              <span class="track" aria-hidden="true">{#if r.p.lag}<i style:width="{bar(r.p.lag, most.lag)}%"></i>{/if}</span><span class="val">{r.p.lag === undefined ? '—' : num(r.p.lag)}</span>
            </td>
            <td class="cell" class:dash={r.secs === null} use:tip={r.timeWhy ? t(`group.lagtbl.${r.timeWhy}` as Key) : undefined}>
              <span class="track" aria-hidden="true">{#if r.secs}<i style:width="{bar(r.secs, most.time)}%"></i>{/if}</span><span class="val">{r.secs === null ? '—' : secsText(r.secs)}</span>
            </td>
            <td class="trend" class:dash={!tr} style:--series-1={r.state === 'bad' ? 'var(--bad)' : r.state === 'warn' ? 'var(--warn)' : 'var(--accent)'} data-testid="group-lag-trend">
              {#if tr}<Spark cells={tr.cells} from={tr.from} step={tr.step} max={trendMax} w={52} h={18} testid="group-lag-trend-spark" />{:else}<span use:tip={t('group.lagtbl.noTrend')}>—</span>{/if}
            </td>
            <td class="margin" class:dash={r.margin === null} use:tip={r.marginWhy ? t(`group.lagtbl.${r.marginWhy}` as Key) : r.p.retention_left_open ? t('group.lagtbl.open') : undefined}>
              {#if r.margin === null}—{:else}{r.p.retention_left_open ? '≤ ' : ''}{duration(r.margin)}{/if}{#if r.margin !== null && r.p.retention_bytes_too}<button type="button" class="bytes" use:tip={t('group.lagtbl.bytes')} aria-label={t('group.lagtbl.bytes')} data-testid="group-lag-bytes">B</button>{/if}
            </td>
            <td class="last" class:dash={r.p.last_advance === undefined} use:tip={r.p.last_advance === undefined ? t('group.lagtbl.noLast') : undefined}>{r.p.last_advance === undefined ? '—' : t('group.ago', { d: duration(Math.max(0, now - r.p.last_advance)) })}{#if stuck?.has(r.key)}{' · '}<span class="stuck" data-testid="group-lag-stuck">{t('group.stuckRow')}</span>{/if}</td>
          </tr>
        {/each}
        {/each}
      </tbody>
    </table>
  </div>
  <p class="legend muted small" data-testid="group-lag-legend">
    <span>{t('group.lagtbl.legend.rows')}</span>
    <span>{t('group.lagtbl.legend.est')}</span>
    <span>{t('group.lagtbl.legend.sort')}</span>
  </p>
</section>

<style>
  .title {
    margin: 0 0 var(--s3);
  }
  .tbl {
    min-width: 0;
    overflow-x: auto;
  }
  table {
    font-size: var(--t2);
  }
  th.num,
  td.num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .plain {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font-family: inherit;
    font-weight: 600;
    cursor: pointer;
  }
  td.name {
    overflow-wrap: anywhere;
    font-family: var(--mono, monospace);
  }
  .member {
    overflow-wrap: anywhere;
  }
  /* The two bar columns have a fixed width: no column takes the free width. */
  td.cell {
    width: 10rem;
    min-width: 10rem;
    display: table-cell;
  }
  .track {
    display: block;
    height: 6px;
    margin-bottom: var(--s1);
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .track i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  tr.subtotal td {
    background: var(--surface-2, transparent);
    border-top: 1px solid var(--border, currentColor);
  }
  tr.warn .track i {
    background: var(--warn);
  }
  tr.bad .track i {
    background: var(--bad);
  }
  .val {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  td.dash {
    color: var(--mute);
  }
  td.margin,
  td.last {
    white-space: nowrap;
  }
  td.last .stuck {
    color: var(--warn);
  }
  td.trend,
  th.trend {
    width: 4.5rem;
    min-width: 4.5rem;
  }
  .bytes {
    margin-left: var(--s2);
    padding: 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: none;
    color: inherit;
    font-family: inherit;
    font-size: var(--t1);
    cursor: help;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: var(--s3) 0 0;
  }
</style>
