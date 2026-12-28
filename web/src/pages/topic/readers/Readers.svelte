<script lang="ts">
  // Topic › Consumers: who reads this topic, and where is each one? The answer and the figures, then a band for each consumer group over
  // the messages kept, from the oldest to now.
  import { untrack } from 'svelte';
  import ExportButton from '../../../components/ExportButton.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { again } from '../../../lib/again.svelte';
  import { api, type CurvePoint, type Grid, type TopicReaders } from '../../../lib/api';
  import { snapshotJob, type Format } from '../../../lib/export';
  import { about, date, hour, span, when } from '../../../lib/groupSay';
  import { periodColumns } from '../../../lib/period';
  import { t, tn } from '../../../lib/i18n';
  import { Poll } from '../../../lib/poll.svelte';
  import { router } from '../../../lib/router.svelte';
  import { topicReadersUndo, topicReadersZoom } from '../../../lib/zoomOn';
  import type { TabProps } from '../tabs';
  import Alone from './Alone.svelte';
  import Band from './Band.svelte';
  import Crowd from './Crowd.svelte';
  import { exportRows } from './detail';
  import Detail from './Detail.svelte';
  import { chosenReader, gridKeys, hatched, readerFacts, type Kind } from './facts';
  import { flagBox, gapBox, gapEnds, readFrame, type Frame } from './frame';
  import Made from './Made.svelte';
  import { flagSay, tickSay } from './say';
  import Side from './Side.svelte';
  import Table from './Table.svelte';
  import { readerRows, readOnly, shownFacts } from './table';
  import { topline } from './top';

  let { cluster, name, base, keep, at, win, topic, flow, shut, open, droite = $bindable(), pied = $bindable() }: TabProps = $props();

  let answer = $state.raw<TopicReaders | null>(null);
  const poll = new Poll();
  $effect(() => {
    const [c, n, d] = [cluster, name, at];
    untrack(() => {
      answer = null;
      poll.reset();
      poll.start(
        async (signal) => {
          const read = await api.topicReaders(c, n, d, signal);
          if (!signal.aborted) answer = read;
        },
        d === undefined,
        15_000,
      );
    });
    return () => poll.stop();
  });
  const failed = $derived(poll.status === 'failed');
  // No reading at that date, or no such topic then: said in the words of the other screens.
  const absent = $derived(poll.status === 'nodata' ? `${t('panel.noData')} ${t('panel.noDataHelp')}` : poll.status === 'notfound' ? t('topic.unknown', { name }) : undefined);

  const facts = $derived(answer && readerFacts(answer, topic.retention, topic.summary.state));

  // What is produced: the whole of the scale, then its last day in finer steps.
  const DAY = 86_400_000;
  const days = $derived(facts && Math.min(15, Math.max(1, Math.ceil(Math.max(facts.limit?.age ?? 7 * 86_400, facts.worst) / 86_400))));
  let points = $state.raw<CurvePoint[]>([]);
  const curve = new Poll();
  $effect(() => {
    const [c, n, d, over] = [cluster, name, at, days];
    untrack(() => {
      points = [];
      curve.reset();
      if (over === null) return;
      curve.start(
        async (signal) => {
          const to = d ?? Date.now();
          const [whole, day] = await Promise.all([api.curve(c, 'topic_end', n, to - over * DAY, to, d, signal), api.curve(c, 'topic_end', n, to - DAY, to, d, signal)]);
          if (!signal.aborted) points = [...whole.filter((p) => !day.length || p.t < day[0].t), ...day];
        },
        d === undefined,
        60_000,
      );
    });
    return () => curve.stop();
  });

  // The lag over the period of the foot, every reader in two calls.
  const CURVES = 200;
  const period = $derived(periodColumns(win ?? '24h'));
  const keys = $derived(gridKeys(facts?.readers ?? [], name, CURVES));
  let grids = $state.raw<{ lags: Grid; ages: Grid } | null>(null);
  const grid = new Poll();
  $effect(() => {
    const [c, d, p, k] = [cluster, at, period, keys];
    untrack(() => {
      grids = null;
      grid.reset();
      if (!k) return;
      grid.start(
        async (signal) => {
          const to = d ?? Date.now();
          const of = { keys: k.split('\n') };
          const [lags, ages] = await Promise.all((['group_lag', 'group_pair_behind'] as const).map((kind) => api.grid(c, kind, of, to - p.cols * p.step * 1000, to, p.cols, d, signal)));
          if (!signal.aborted) grids = { lags, ages };
        },
        d === undefined,
        60_000,
      );
    });
    return () => grid.stop();
  });
  const cellsOf = (g: Grid | undefined, group: string) => g?.rows.find((r) => r.key === `${group}|${name}`)?.cells;

  const producers = $derived(flow?.producers?.length ? flow.producers.reduce((n, p) => n + (p.count ?? 0), 0) || undefined : undefined);
  const parts = $derived(topic.retention?.partitions);
  const copy = $derived(at === undefined && parts?.length ? parts.reduce((n, p) => n + p.size, 0) : undefined);
  const kept = $derived({ messages: topic.summary.messages_approx, bytes: copy, copies: topic.summary.replication, producers });
  const top = $derived(facts && topline({ facts, produced: answer!.produced, kept, words: { t, tn } }));

  const lu = $derived(router.query.get('lu'));
  const { pick: choose, escape, outside, opens } = again({ narrow: topicReadersZoom, widen: topicReadersUndo });
  // `group=`: the drawing and the table show this consumer group alone; the head stays that of the topic.
  const lone = $derived(facts?.readers.find((g) => g.group === router.query.get('group')));
  // A consumer group asked for that does not read this topic narrows nothing: its token stays, and says so.
  const stranger = $derived(facts && !facts.unknown && !lone ? router.query.get('group') : null);
  const drawn = $derived(facts && (lone ? { ...facts, readers: [lone], crowd: false, counts: { stopped: 0, late: 0, unmeasured: 0, ok: 0, [lone.kind]: 1 } } : facts));
  const chosen = $derived(drawn && chosenReader(drawn.readers, lu?.startsWith('group:') ? lu.slice(6) : null));
  const pick = (group: string) => choose(`group:${group}`);
  const zoomOf = (group: string, x: number, y: number) => (opens(`group:${group}`) ? { x, y, name: group } : undefined);
  function widen() {
    const to = topicReadersUndo(router.query);
    router.go(to ? `${router.path}?${to}` : router.path);
  }

  const table = $derived(router.query.get('form') === 'table');
  const forms = [
    { forme: 'drawing' as const, id: 'drawing', testid: 'consumers-form-drawing' },
    { forme: 'table' as const, id: 'table', testid: 'consumers-form-table' },
  ];

  // Of each partition, in order: what one copy takes, measured live only.
  const ids = $derived((topic.partitions ?? []).map((p) => p.id).sort((a, b) => a - b));
  const sizes = $derived.by(() => {
    if (at !== undefined || !parts?.length) return undefined;
    const by = new Map(parts.map((p) => [p.partition, p.size]));
    return ids.map((id) => by.get(id));
  });
  // At a date, the right edge of the drawing is the hour of the view.
  const now = $derived(at === undefined || !facts ? t('tread.now') : when(facts.at, Date.now() / 1000));

  // What the filter keeps of the readers; the verdict and the figures stay those of all of them.
  const q = $derived(router.query.get('q') ?? '');
  const only = $derived(readOnly(router.query.get('only')));
  const shown = $derived(drawn && (lone ? drawn : shownFacts(drawn, q, only)));
  // A crowd has its field and its pills; with fewer, the filter set in the table or the address is said.
  const filtered = $derived(!table && !!drawn && !lone && !drawn.crowd && (!!q.trim() || !!only));
  const framed = (width: number, height: number) => readFrame({ facts: shown!, width, height, spread: answer!.spread_ms });
  const written = (kind: Kind) => (kind === 'unmeasured' ? 'unknown' : kind);
  const asTable = (kind: string) => router.set({ form: 'table', only: kind }, false);
  // A pill for each kind a crowd holds.
  const PILL_SIGNS = $derived({ late: pillLate, stopped: signLost, ok: signFresh, unmeasured: pillGrey });
  const PILLS = [['late', 'tread.pill.late'], ['stopped', 'tread.pill.stopped'], ['ok', 'tread.pill.ok'], ['unmeasured', 'tread.pill.unmeasured']] as const;
  const kinds = $derived(!drawn?.crowd || table ? undefined : PILLS.filter(([k]) => drawn.counts[k] || only === k).map(([k, key]) => ({ id: written(k), texte: t(key), signe: PILL_SIGNS[k], compte: String(drawn.counts[k]), on: only === k, testid: `consumers-only-${k}` })));
  // The consumer group asked for is a token among the filters.
  const token = (group: string) => ({ id: 'group', texte: `${group} ×`, compte: '', on: true, testid: 'consumers-zoom-out', bulle: t('crumbs.up', { name: group }) });
  const pills = $derived(lone ? [token(lone.group)] : stranger ? [token(stranger), ...(kinds ?? [])] : kinds);
  // The drawing takes what the window leaves it, and more when what it holds needs it.
  const minH = $derived(shown ? framed(1131, 320).h : 320);
  const title = $derived(facts?.endless ? t('tread.head.week') : t('tread.head.kept'));

  // The right column and the export of the page.
  const alignable = $derived(!!answer && ((answer.spread_ms ?? 0) >= 60_000 || !!answer.undated_readers));
  const detailed = $derived(!!facts && !facts.unknown);
  const listed = $derived(!!drawn?.readers.length);
  $effect(() => {
    droite = detailed ? detail : undefined;
    pied = listed ? foot : undefined;
    return () => {
      droite = undefined;
      pied = undefined;
    };
  });
  const exported = (format: Format, when: number) =>
    snapshotJob({
      cluster,
      view: 'topic-consumers',
      at: when,
      filters: { topic: name, group: lone?.group, q: q || undefined, only: only && written(only) },
      format: format === 'json' ? 'json' : 'csv',
      items: () => exportRows(readerRows({ facts: drawn!, produced: answer!.produced, q, only }), facts!, { t, tn }),
    });

  // Where the first one behind stands, said above what is produced.
  function flag(f: Frame) {
    const g = f.bands.find((b) => b.reader.kind === 'late' || b.reader.kind === 'stopped')?.reader;
    if (!g?.age) return null;
    const text = flagSay(g, facts!.at, { t, tn });
    const x = f.scale.x(g.age);
    const help = g.kind === 'stopped' && g.from.other_topics ? t('tread.flag.allTopics') : '';
    return { x, text, help, box: flagBox(x, text, f.cols) };
  }
  // The words and the ends of the gap, between the last one behind and the first one up to date.
  function apart(f: Frame) {
    const ends = gapEnds(shown!.readers);
    if (!f.gap || !ends || answer!.spread_ms === undefined) return null;
    const text = t('tread.flag.gap', { d: span(answer!.spread_ms / 1000) });
    const [from, to] = [f.scale.x(ends.from), f.scale.x(ends.to)];
    return { from, to, y: f.gap.y + f.gap.h / 2 - 6, text, box: gapBox(from, to, text, f.cols) };
  }

  const legend = $derived.by(() => {
    const facts = drawn;
    if (!facts || facts.unknown) return [];
    if (!facts.readers.length) {
      return table ? [] : [{ signe: signMade, texte: t('tread.sign.made') }, { signe: signKept, texte: t('tread.sign.kept') }, ...(sizes ? [{ signe: signSize, texte: t('tread.sign.size') }] : []), { signe: signNone, texte: t('tread.sign.scale') }];
    }
    if (table) return [];
    const behind = facts.counts.late + facts.counts.stopped > 0;
    const first = facts.readers.length > CURVES ? [{ signe: signNone, texte: t('tread.lag.first200') }] : [];
    const lost = facts.readers.some((g) => g.lost);
    return [
      ...first,
      ...(facts.crowd ? [] : [{ signe: signMade, texte: t('tread.sign.made') }]),
      { signe: signRead, texte: t('tread.sign.read') },
      behind ? { signe: signLeft, texte: t('tread.sign.left') } : { signe: signFresh, texte: t('tread.sign.fresh') },
      ...(lost ? [{ signe: signLost, texte: t('tread.sign.lost') }] : []),
      ...(facts.readers.some(hatched) ? [{ signe: pillGrey, texte: t('tread.sign.unmeasured') }] : []),
      { signe: behind ? signLate : signLine, texte: t('tread.sign.line') },
      ...(facts.limit && !facts.crowd ? [{ signe: signLimit, texte: t(facts.limit.by === 'size' ? 'tread.sign.limitSize' : 'tread.sign.limit', { d: span(facts.limit.age) }) }] : []),
      { signe: signScale, texte: `${t('tread.sign.upToDate')} → ${t('tread.sign.late')}` },
      { signe: signNone, texte: facts.unsaid ? `${t('tread.sign.scale')} · ${t(`tread.sign.${facts.unsaid}`)}` : t('tread.sign.scale') },
    ];
  });
</script>

<svelte:window onkeydown={escape} />

{#snippet detail()}
  {#if facts}
    <Detail {cluster} {name} {base} {keep} {facts} reader={chosen} apart={alignable} {shut} {open}
      kept={{ messages: kept.messages, copy, copies: kept.copies, partitions: topic.summary.partitions, policy: topic.summary.policy, team: topic.summary.team }} />
  {/if}
{/snippet}
{#snippet foot()}
  <ExportButton {cluster} view="topic-consumers" title={t('tread.export')} {at} filters={{ topic: name }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exported} />
{/snippet}
{#snippet cell(fill: string, stroke: string)}<svg width="24" height="12" viewBox="0 0 24 12" aria-hidden="true"><rect x="0.5" y="0.5" width="23" height="11" rx="3" style={`fill: ${fill}; stroke: ${stroke}`} /></svg>{/snippet}
{#snippet signMade()}{@render cell('color-mix(in srgb, var(--series-1) 30%, transparent)', 'var(--series-1)')}{/snippet}
{#snippet signRead()}{@render cell('color-mix(in srgb, var(--series-2) 30%, transparent)', 'var(--series-2)')}{/snippet}
{#snippet signLeft()}{@render cell('color-mix(in srgb, var(--bad) 30%, transparent)', 'var(--bad)')}{/snippet}
{#snippet signFresh()}{@render cell('var(--surface)', 'var(--border-strong)')}{/snippet}
{#snippet signLost()}<svg width="24" height="12" viewBox="0 0 24 12" aria-hidden="true"><rect width="24" height="12" rx="3" fill="url(#gd-stuck)" /></svg>{/snippet}
{#snippet stroke(colour: string)}<svg width="8" height="14" viewBox="0 0 8 14" aria-hidden="true"><path d="M4 0v14" style={`stroke: ${colour}; stroke-width: 2.4`} /></svg>{/snippet}
{#snippet signLate()}{@render stroke('var(--bad)')}{/snippet}
{#snippet signLine()}{@render stroke('var(--series-2)')}{/snippet}
{#snippet signLimit()}{@render stroke('var(--text)')}{/snippet}
{#snippet signScale()}<span class="ramp" class:short={facts?.crowd} aria-hidden="true"></span>{/snippet}
{#snippet signNone()}{/snippet}
{#snippet pillLate()}{@render cell('var(--surface)', 'var(--bad)')}{/snippet}
{#snippet pillGrey()}<svg width="24" height="12" viewBox="0 0 24 12" aria-hidden="true"><rect width="24" height="12" rx="3" fill="url(#gd-missing)" /></svg>{/snippet}
{#snippet signKept()}{@render cell('color-mix(in srgb, var(--series-1) 9%, transparent)', 'var(--muted)')}{/snippet}
{#snippet signSize()}{@render cell('color-mix(in srgb, var(--series-1) 22%, transparent)', 'var(--series-1)')}{/snippet}

{#if failed && answer}
  <p class="failed" role="alert">{poll.message} {t('tread.stale', { time: hour(answer.at / 1000) })} <button type="button" onclick={() => poll.reload()}>{t('tread.retry')}</button></p>
{/if}
{#if top}<div class="figures"><Indicators testid="topic-readers-top" verdict={top.verdict} items={top.items} /></div>{/if}
<ChoiceLine name="topic-readers" question={t('tread.question')} vues={forms} vue={table ? 'table' : 'drawing'} onvue={(id) => router.set({ form: id === 'table' ? 'table' : null }, false)} />
{#if filtered}
  <p class="filtered" data-testid="consumers-filtered">{t('tread.table.shown', { n: shown!.readers.length, total: facts!.readers.length })} <button type="button" data-testid="consumers-clear" onclick={() => router.set({ q: null, only: null })}>{t('tread.table.clear')}</button></p>
{/if}
{#if stranger}<p class="filtered" data-testid="consumers-stranger">{t('tread.zoom.stranger', { group: stranger })}</p>{/if}
<div class="anchor" data-anchor="flow">
  <Card testid="topic-consumers" plein={!table} legende={legend} filtres={pills} onfiltre={(id) => (id === 'group' ? widen() : router.set({ only: router.query.get('only') === id ? null : id }, false))}>
    {#if !facts}
      {#if absent}
        <Empty testid="consumers-failed" phrase={absent} action={{ texte: t('tread.retry'), testid: 'consumers-retry', onclick: () => poll.reload() }} />
      {:else if failed}
        <Empty testid="consumers-failed" phrase={poll.message} action={{ texte: t('tread.retry'), testid: 'consumers-retry', onclick: () => poll.reload() }} />
      {:else}
        <Empty testid="consumers-reading" phrase={t('tread.reading')} />
      {/if}
    {:else if facts.unknown}
      <Empty testid="consumers-unknown" phrase={`${t('tread.unknownReaders')} : ${t('tread.unknownReadersWhy')}`} />
    {:else if table && !facts.readers.length}
      <Empty testid="consumers-none" phrase={t('topic.noReader')} />
    {:else if table}
      <Table {cluster} {name} {keep} facts={drawn!} produced={answer!.produced} chosen={chosen?.group} opens={(group) => opens(`group:${group}`)} onpick={pick} />
    {:else}
      <DrawDefs />
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="held" onclick={outside}>
      <DrawBox label={t('tread.label')} {minH} minW={900}>
        {#snippet children(w, h)}
          {@const f = framed(w, h)}
          {@const mark = drawn!.crowd ? null : flag(f)}
          {@const gap = apart(f)}
          <defs>
            <linearGradient id="tr-read" x1="0" x2="1"><stop offset="0" class="read" stop-opacity="0.1" /><stop offset="1" class="read" stop-opacity="0.44" /></linearGradient>
            <linearGradient id="tr-left" x1="0" x2="1"><stop offset="0" class="left" stop-opacity="0.5" /><stop offset="1" class="left" stop-opacity="0.16" /></linearGradient>
          </defs>
          {#if drawn!.crowd}
            <foreignObject x={f.cols.name} y="6" width={f.cols.a0 - f.cols.name - 40} height="28">
              <input class="find" type="search" value={q} placeholder={t('tread.table.find')} aria-label={t('tread.table.find')} data-testid="consumers-filter" oninput={(e) => router.set({ q: e.currentTarget.value || null })} />
            </foreignObject>
          {:else}
            <text class="m" x={f.cols.name} y="22">{t('tread.head.group')}</text>
          {/if}
          <text class="m" x={f.cols.a0} y="22">{title}</text>
          {#if facts.readers.length}
            <text class="m" x={f.cols.read} y="22">{t('tread.head.read')}</text>
            <text class="m" x={f.cols.lag} y="22">{t('tread.head.lag', { d: about(period.cols * period.step) })}</text>
          {:else}
            <Alone {f} {facts} {ids} {sizes} copies={topic.summary.replication} />
          {/if}
          {#each f.scale.ticks as s (s)}
            <path class="tick" d={`M${f.scale.x(s)} ${f.top + 4}V${f.foot}`} />
            <text class={s === facts.limit?.age ? 'b' : 'm'} x={f.scale.x(s)} y={f.foot + 18} font-size="12" text-anchor="middle">{tickSay(s)}</text>
          {/each}
          {#each f.bands as band (band.reader.group)}
            {#if band.reader === chosen}<rect class="chosen" x={f.cols.name - 7} y={band.y - 6} width={w - 14} height={band.h + 12} rx="10" />{/if}
          {/each}
          {#each f.lines as l (l.reader?.group ?? `more-${l.kind}`)}
            {#if l.reader && l.reader === chosen}<rect class="chosen" x={f.cols.name - 7} y={l.y} width={w - 14} height={l.h} rx="5" />{/if}
          {/each}
          <Made {f} facts={drawn!} {points} now={facts.at} rate={answer!.produced} {producers} messages={topic.summary.messages_approx} {copy} mean={topic.summary.mean_size} to={keep(`${base}/flow`, { topic: name })} failed={curve.status === 'failed'} />
          {#if drawn!.readers.length && !shown!.readers.length}
            <text class="m" x={(f.cols.a0 + f.cols.a1) / 2} y={f.head.y + f.head.h + 40} text-anchor="middle">{t('tread.table.nothing')}</text>
          {/if}
          <Crowd {f} facts={drawn!} zoom={zoomOf} produced={answer!.produced} ages={(group) => cellsOf(grids?.ages, group)} onpick={pick} onmore={asTable} />
          {#each f.bands as band (band.reader.group)}
            <DrawPick label={t('tread.pick', { group: band.reader.group })} pressed={band.reader === chosen} onpick={() => pick(band.reader.group)} zoom={zoomOf(band.reader.group, f.cols.name - 5, band.y)}>
              <rect x="0" y={band.y} width={w} height={band.h} fill="transparent" />
              <Band {band} {f} now={facts.at} />
              <Side {band} {f} produced={answer!.produced} lags={cellsOf(grids?.lags, band.reader.group)} ages={cellsOf(grids?.ages, band.reader.group)} from={grids?.lags.from ?? 0} step={grids?.lags.step ?? 0} failed={grid.status === 'failed'} />
            </DrawPick>
          {/each}
          {#if drawn!.limit}<path class="limit" class:size={drawn!.limit!.by === 'size'} d={`M${f.scale.x(drawn!.limit!.age)} ${f.top - 2}V${f.foot + 3}`} />{/if}
          <path class="now" d={`M${f.cols.a1} ${f.top - 2}V${f.foot + 3}`} />
          <text class="b" x={f.cols.a1} y={f.foot + 18} font-size="12" text-anchor="end">{now}</text>
          {#if mark}
            <path class="flag" d={`M${mark.x} ${f.top + 10}V${f.head.y + f.head.h + 16}`} />
            <g><title>{mark.help}</title><rect class="flag-box" x={mark.box.x} y={f.top} width={mark.box.w} height="22" rx="7" /><text class="b bad" x={mark.box.x + mark.box.w / 2} y={f.top + 15.5} text-anchor="middle">{mark.text}</text></g>
          {/if}
          {#if gap}
            <path class="gap" d={`M${gap.from} ${gap.y}H${gap.to}M${gap.from} ${gap.y - 6}v12M${gap.to} ${gap.y - 6}v12`} />
            <rect class="gap-box" x={gap.box.x} y={gap.y - 9} width={gap.box.w} height="18" />
            <text class="b" x={gap.box.x + gap.box.w / 2} y={gap.y + 4.5} text-anchor="middle">{gap.text}</text>
          {/if}
        {/snippet}
      </DrawBox>
      </div>
    {/if}
  </Card>
</div>

<style>
  .held {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .anchor {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
    min-width: 0;
  }
  .anchor > :global(.carte) {
    flex: 1;
  }
  .find {
    box-sizing: border-box;
    width: 100%;
    height: 26px;
    font-family: inherit;
    font-size: var(--t2);
  }
  .filtered {
    margin: 0;
    color: var(--muted);
    font-size: var(--t2);
  }
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
  .read {
    stop-color: var(--series-2);
  }
  .left {
    stop-color: var(--bad);
  }
  .tick {
    stroke: var(--border);
    stroke-width: 0.8;
  }
  .chosen {
    fill: color-mix(in srgb, var(--accent) 4%, transparent);
    stroke: var(--accent);
    stroke-width: 2;
  }
  .limit {
    stroke: var(--text);
    stroke-width: 1.8;
  }
  .size {
    stroke-dasharray: 5 4;
  }
  .flag {
    stroke: var(--bad);
    stroke-width: 1.6;
    stroke-dasharray: 4 3;
  }
  .flag-box {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 1.6;
  }
  .gap {
    stroke: var(--text);
    stroke-width: 1.5;
    fill: none;
  }
  .gap-box {
    fill: var(--surface);
  }
  .ramp {
    display: inline-block;
    width: 90px;
    height: 10px;
    border-radius: var(--r1);
    background: linear-gradient(to right, var(--hm-a0), var(--hm-a19), var(--hm-a26), var(--hm-a33), var(--hm-a39));
  }
  /* A crowd has less room at the foot: the last sign must hold. */
  .short {
    width: 56px;
  }
  .now {
    stroke: var(--accent);
    stroke-width: 1.8;
  }
</style>
