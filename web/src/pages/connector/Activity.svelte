<script lang="ts">
  // One axis of time for a connector: a lane by task, what somebody did, and for a sink what waits, coloured by its age. A gesture opens
  // its event.
  import { bars, waitingTone } from './activity';
  import AgedArea from '../../components/group/draw/AgedArea.svelte';
  import { minutesAt } from '../../lib/localDate';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Sign from '../../components/group/draw/Sign.svelte';
  import Card from '../../components/frame/Card.svelte';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { quoted } from '../../lib/format';
  import { timeAxis, tint } from '../../lib/groupDraw';
  import { count, DASH, kilo, span, when } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import { prefs } from '../../lib/prefs.svelte';
  import { tip } from '../../lib/tip';
  import type { Activity, ActivityLane, Look, Stretch } from './activity';
  import { workerName } from './top';
  import { lagRead } from '../../components/streams/lagRead';
  import { reading } from '../../lib/readout';

  let {
    a,
    from,
    to,
    sink,
    waiting,
    quotes = {},
    since = {},
    idle = false,
    past = false,
    picked,
    observed,
    refs = [],
    onpick,
  }: {
    a: Activity;
    /** The period, Unix ms; `to` is the date of the view. */
    from: number;
    to: number;
    sink: boolean;
    /** What waits now for a sink, and the age of the oldest in ms; absent when not known. */
    waiting?: { lag?: number; behind?: number };
    /** By task: what its trace says. */
    quotes?: Record<number, string>;
    /** By task: when it failed, known even when before the period. */
    since?: Record<number, number>;
    /** A sink whose consumer group is empty: a task that runs reads nothing. */
    idle?: boolean;
    past?: boolean;
    picked?: string | null;
    /** Unix ms: the history is whole from here. */
    observed?: number;
    /** What waited a shift earlier, or usually waits, on the cells of the drawing. */
    refs?: { kind: 'cmp' | 'usual'; label: string; cells: (number | null)[] }[];
    onpick: (line: string) => void;
  } = $props();

  const MOST = 6;
  // The failed lanes first when all do not fit.
  const lanes = $derived(a.lanes.length <= MOST ? a.lanes : [...a.lanes].sort((x, y) => Number(y.state === 'FAILED') - Number(x.state === 'FAILED')).slice(0, MOST - 1));
  const fills: Record<Look, string> = { ok: 'url(#gd-ok)', bad: 'url(#gd-stuck)', off: 'url(#gd-off)', warn: tint('warn', 'chip'), none: 'url(#gd-missing)' };
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const wide = (text: string, size = 13, weight = 600) => textWidth(text, `${weight} ${size}px ${family}`);
  const most = $derived(Math.max(1, ...a.lag.map((v) => v ?? 0), ...refs.flatMap((r) => r.cells.map((v) => v ?? 0))));
  const ages = $derived(a.ages);

  // What is not known, or known in part, of the period: said under the drawing and on each stretch.
  const UNKNOWN = { unknown: 'connect.seg.unknown', 'partial-ok': 'connect.seg.partialOk', 'partial-bad': 'connect.seg.partialBad', gap: 'connect.seg.gap', notloaded: 'connect.seg.notLoaded' } as const;
  const word = (s: Stretch) => (s.cls === 'gap' && s.reason === 'not_read' ? t('connect.seg.notRead') : s.cls in UNKNOWN ? t(UNKNOWN[s.cls as keyof typeof UNKNOWN]) : '');
  const unknowns = $derived([...new Map(a.lanes.flatMap((l) => l.stretches).filter(word).map((s) => [word(s), s.cls])).entries()]);
  const partial = (cls: string) => (cls === 'partial-ok' || cls === 'partial-bad' ? `url(#ca-${cls})` : undefined);
  const line = (cells: (number | null)[], x0: number, x1: number, base: number, k: number) =>
    cells.map((v, i) => (v === null ? '' : `${i && cells[i - 1] !== null ? 'L' : 'M'}${x0 + ((i + 0.5) / cells.length) * (x1 - x0)} ${base - v * k}`)).join('');

  function said(lane: ActivityLane): [string, string, boolean] {
    if (lane.state === null) return [DASH, t('csheet.act.unknown'), false];
    if (lane.state === 'FAILED') {
      const at = (lane.task === undefined ? undefined : since[lane.task]) ?? (lane.failedSince !== undefined && lane.failedSince > from ? lane.failedSince : undefined);
      return [t('csheet.act.failed'), at === undefined ? t('csheet.act.allPeriod') : t('csheet.act.since', { time: when(at / 1000, to / 1000) }), true];
    }
    return [t(lane.state === 'RUNNING' ? 'csheet.act.running' : lane.state === 'PAUSED' ? 'csheet.act.paused' : 'csheet.act.other'), idle && lane.state === 'RUNNING' ? t('csheet.act.readsNothing') : '', false];
  }
</script>

{#snippet running()}<Sign paint="url(#gd-ok)" />{/snippet}
{#snippet failed()}<Sign kind="stuck" />{/snippet}
{#snippet missing()}<Sign kind="missing" />{/snippet}
{#snippet ageing()}<Sign kind="scale" />{/snippet}

<Card testid="connector-activity" plein legende={[{ signe: running, texte: t('csheet.act.running') }, { signe: failed, texte: t('csheet.act.failed') }, { signe: missing, texte: t('csheet.act.unknown') }, ...(sink ? [{ signe: ageing, texte: t('csheet.act.late') }] : [])]}>
  <DrawDefs />
  <svg width="0" height="0" aria-hidden="true" style="position: absolute">
    <defs>
      <pattern id="ca-partial-ok" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="3" height="7" style="fill: var(--ok); opacity: 0.5" /></pattern>
      <pattern id="ca-partial-bad" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="7" height="7" style="fill: var(--bad); opacity: 0.3" /><rect width="3" height="7" style="fill: var(--bad)" /></pattern>
    </defs>
  </svg>
  <!-- A source has its write rate under it, and both hold in the window. -->
  <DrawBox label={t('csheet.act.label')} minH={sink ? 360 : 200}>
    {#snippet children(w, h)}
      {@const xa = 214}
      {@const xb = w - 190}
      {@const xv = w - 174}
      {@const time = timeAxis({ from: from / 1000, now: to / 1000, x0: xa, x1: xb, offsetMin: minutesAt, past: past && Date.now() / 1000 })}
      {@const x = (ms: number) => Math.max(xa, Math.min(xb, time.x(ms / 1000)))}
      {@const top = 30}
      {@const foot = h - 30}
      {@const gap = 14}
      <!-- A lane is a share of the height, the gestures one, what waits three. -->
      {@const unit = (foot - top) / (lanes.length + 1 + (sink ? 2.5 : 0))}
      {@const lh = Math.min(84, unit)}
      {@const acts = top + lanes.length * lh}

      {#each time.hours as m (m.t)}
        <line class="grid" x1={m.x} x2={m.x} y1={top - 6} y2={foot} />
        <text class="m" x={m.x} y={foot + 18} font-size="12" text-anchor="middle">{m.label}</text>
      {/each}
      <text class="b" x={xb} y={foot + 18} font-size="12" text-anchor="end">{time.past ?? t('csheet.act.now')}</text>

      {#snippet title(y: number, icon: Picto, name: string, sub?: string)}
        <DrawPicto name={icon} x={14} y={y - 12} size={24} />
        <text class="b" x="48" y={sub ? y - 2 : y + 5} font-size="15">{name}</text>
        {#if sub}<text class="m" x="48" y={y + 15}>{fitMiddle(sub, xa - 60, `13px ${family}`)}</text>{/if}
      {/snippet}

      {#each lanes as lane, i (lane.id)}
        {@const c = top + i * lh + lh / 2}
        {@const bh = Math.min(30, lh - gap)}
        {@const [state, sub, bad] = said(lane)}
        {@const quote = lane.task === undefined ? undefined : quotes[lane.task]}
        <g data-testid="connector-activity-lane" data-task={lane.task ?? ''} data-state={lane.state ?? ''}>
          {@render title(c, 'queue', lane.task === undefined ? t('csheet.title') : t('csheet.sum.task', { id: lane.task }), workerName(lane.worker))}
          {#each bars(lane.stretches, from, to, x) as bar (bar.s.from)}
            {@const s = bar.s}
            <rect x={bar.x} y={c - bh / 2} width={bar.width} height={bh} rx="5" fill={partial(s.cls) ?? fills[s.look]} data-cls={s.cls}><title>{word(s) ? `${word(s)} · ${when(s.from / 1000, to / 1000)} → ${when(s.to / 1000, to / 1000)}` : ''}</title></rect>
          {/each}
          {#if bad && quote}
            {@const bad0 = x(lane.failedSince ?? from)}
            {@const room = Math.min(xb - xa - 24, wide(quoted(quote)) + 20)}
            {@const qx = Math.min(bad0 + 12, xb - room - 4)}
            <g use:tip={quote}>
              <rect class="plate" x={qx} y={c - 11} width={room} height="22" rx="6" />
              <text class="b bad" x={qx + 10} y={c + 4.5}>{fitMiddle(quoted(quote), room - 20, `600 13px ${family}`)}</text>
            </g>
          {/if}
          <text class="b" class:bad x={xv} y={sub ? c - 2 : c + 5} font-size="15">{state}</text>
          {#if sub}<text class="m" x={xv} y={c + 15}>{sub}</text>{/if}
          <line class="sep" x1="14" x2={w - 14} y1={top + (i + 1) * lh} y2={top + (i + 1) * lh} />
        </g>
      {/each}

      {#if observed !== undefined && observed > from && observed < to}
        <line class="observed" x1={x(observed)} x2={x(observed)} y1={top - 6} y2={acts} data-testid="timeline-observed"><title>{t('connect.hist.observedSay', { date: when(observed / 1000, to / 1000) })}</title></line>
      {/if}

      {@const gc = acts + lh / 2}
      {@render title(gc, 'gesture', t('csheet.act.gestures'), t('csheet.act.changes'))}
      <line class="rail" x1={xa} x2={xb} y1={gc} y2={gc} />
      {#each a.gestures as g (g.line)}
        {@const gx = x(g.at)}
        <DrawPick label={g.say} pressed={picked === g.line} onpick={() => onpick(g.line)} data-testid="connector-activity-gesture" data-n={String(g.n)} data-icon={g.icon}>
          <g use:tip={g.say}>
            <circle class="mark" class:red={g.red} class:on={picked === g.line} cx={gx} cy={gc} r="13" />
            <text class="b" class:bad={g.red} x={gx} y={gc + 4.5} text-anchor="middle">{g.n > 1 ? g.n : g.red ? '!' : '•'}</text>
          </g>
        </DrawPick>
      {/each}
      {@const acted = a.gestures.reduce((n, g) => n + g.n, 0)}
      <text class="b" x={xv} y={acted ? gc + 5 : gc - 2} font-size="15">{acted ? tn('csheet.act.count', acted) : t('csheet.act.none')}</text>
      {#if !acted}<text class="m" x={xv} y={gc + 15}>{t('csheet.act.untouched')}</text>{/if}

      {#if sink}
        {@const base = foot}
        {@const k = (foot - acts - lh - 10) / most}
        {@const c = (acts + lh + foot) / 2}
        <line class="sep" x1="14" x2={w - 14} y1={acts + lh} y2={acts + lh} />
        {@render title(c, 'messages', t('csheet.act.waiting'), t('csheet.act.byGroup'))}
        {@const n = a.lag.length}
        {@const step = (to - from) / Math.max(1, n)}
        {@const lagged = lagRead(from, step, ages, a.lag)}
        <g data-testid="connector-activity-lag" use:reading={{ n, x0: xa, x1: xb, top: acts + lh + 10, bottom: base, read: (i) => { const r = lagged(i); return { ...r, lines: [...r.lines, ...refs.map((f) => ({ key: f.kind, colour: 'var(--muted)', name: f.label, value: f.cells[i] === null || f.cells[i] === undefined ? null : count(f.cells[i]!) }))] }; } }}>
          <rect class="read-zone" x={xa} y={acts + lh + 10} width={Math.max(0, xb - xa)} height={Math.max(0, base - acts - lh - 10)} />
          {#if a.lag.every((v) => v === null)}<rect x={xa} y={acts + lh + 10} width={xb - xa} height={Math.max(0, base - acts - lh - 10)} rx="5" fill="url(#gd-missing)" />{/if}
          <AgedArea cells={a.lag} {ages} x0={xa} x1={xb} {base} {k} curve="lag" />
          {#each refs as r (r.kind)}<path class="ref {r.kind}" d={line(r.cells, xa, xb, base, k)} data-testid="connector-activity-{r.kind}" data-curve={r.kind} />{/each}
          <line class="rail" x1={xa} x2={xb} y1={base} y2={base} />
        </g>
        {#if waiting?.lag === undefined}
          <text class="b" x={xv} y={c - 2} font-size="15">{DASH}</text>
          {#if !waiting?.behind}<text class="m" x={xv} y={c + 15}>{t('csheet.top.lagUnknown')}</text>{/if}
        {:else}
          <text class="b {waitingTone(waiting.behind)}" x={xv} y={c - 2} font-size="15">{t('csheet.top.unread', { v: waiting.lag >= 10_000 ? kilo(waiting.lag) : count(waiting.lag) })}</text>
        {/if}
        {#if waiting?.behind}<text class="m" x={xv} y={c + 15}>{t('csheet.top.oldest', { age: span(waiting.behind / 1000) })}</text>{/if}
      {/if}

      {#if a.deleted !== undefined}
        <line class="gone" x1={x(a.deleted)} x2={x(a.deleted)} y1={top - 6} y2={foot} />
        <text class="b bad" x={x(a.deleted) + 6} y={top - 10}>{t('csheet.act.deleted', { time: when(a.deleted / 1000, to / 1000) })}</text>
      {/if}
      {#if a.lanes.length > lanes.length}<text class="m" x="14" y={top - 12}>{tn('csheet.sum.moreTasks', a.lanes.length - lanes.length)}</text>{/if}
    {/snippet}
  </DrawBox>
  {#if unknowns.length || refs.length}
    <p class="unknowns" data-testid="timeline-legend">
      {#each unknowns as [text, cls] (text)}<span><svg width="14" height="10" aria-hidden="true"><rect width="14" height="10" rx="2" fill={partial(cls) ?? 'url(#gd-missing)'} /></svg> {text}</span>{/each}
      {#each refs as r (r.kind)}<span><svg width="14" height="10" aria-hidden="true"><path class="ref {r.kind}" d="M0 5h14" /></svg> {r.label}</span>{/each}
    </p>
  {/if}
</Card>

<style>
  .read-zone {
    fill: transparent;
  }
  .grid,
  .sep {
    stroke: var(--border);
  }
  .rail {
    stroke: var(--border-strong);
    stroke-width: 2;
  }
  .plate {
    fill: var(--surface);
  }
  .mark {
    fill: var(--surface);
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .mark.red {
    stroke: var(--bad);
  }
  .mark.on {
    stroke-width: 3;
  }
  .observed {
    stroke: var(--muted);
    stroke-width: 1.5;
    stroke-dasharray: 2 3;
  }
  .ref {
    fill: none;
    stroke: var(--text);
    stroke-width: 1.5;
    stroke-dasharray: 5 4;
  }
  .ref.usual {
    stroke: var(--muted);
    stroke-dasharray: 2 3;
  }
  .unknowns {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: var(--s1) 0 0;
    color: var(--muted);
    font-size: var(--t1);
  }
  .gone {
    stroke: var(--bad);
    stroke-width: 2;
    stroke-dasharray: 4 3;
  }
</style>
