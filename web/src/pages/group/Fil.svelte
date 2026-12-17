<script lang="ts">
  // The thread of a consumer group (Résumé, first view): the Flux lane on the shared axis of time, with what the topics read produce,
  // what the group reads and its lag. Nothing is read here: the page gives the flow (with its series) and the group.
  import Fil from '../../components/fil/Fil.svelte';
  import Lane from '../../components/fil/Lane.svelte';
  import LaneFlux from '../../components/fil/LaneFlux.svelte';
  import FluxSplit from './FluxSplit.svelte';
  import LaneBacklog from '../../components/fil/LaneBacklog.svelte';
  import LaneRows, { type Row } from '../../components/fil/LaneRows.svelte';
  import LaneTapis, { type TapisRow } from '../../components/fil/LaneTapis.svelte';
  import type { Pin } from '../../lib/filPins';
  import { api, type Flow, type Grid, type GroupDetail, type LagGrid } from '../../lib/api';
  import { resample, type Cells, type Win } from '../../lib/fil';
  import { lagSeconds } from '../../lib/lagtime';
  import { enc } from '../../lib/router.svelte';
  import { duration, rate, shortDate, shortTime } from '../../lib/format';
  import { delayScale, zeroScale } from '../../lib/heat';
  import { DELAY_STEPS } from '../../lib/period';
  import { t, tn } from '../../lib/i18n';
  import { spreadCells } from '../../lib/groupFilBand';
  import { groupFil, laneTopic, memberRows, partitionRows, REST, memberLabels, memberSpread, partitionSide } from '../../lib/groupFil';
  import { prefs } from '../../lib/prefs.svelte';

  let { flow, group, name, at, selected = null, cluster, base, keep, margin, onSpread, pins }: {
    flow: Flow | null; group: GroupDetail; name: string; at: number | undefined;
    /** For the grid read (lag and commits of each pair) and the links of the rows. */
    cluster: string; base: string; keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** The topic isolated (its produced series stands in for the total of the topics read), or null for all of them. */
    selected?: string | null;
    /** The margin before loss of the moment (absent at a past date or when the group has none). */
    margin?: { label: string; tone: '' | 'ok' | 'warn' | 'bad'; ratio: number | null };
    /** The spread between members over time (for the balance tile of the band); null when the members are not told. */
    /** Named events to draw on the thread (the rebalances of the window). */
    pins?: Pin[];
    onSpread?: (s: { cells: (number | null)[]; from: number; step: number } | null) => void;
  } = $props();

  // Bottom of the box of the produced rate (top 20 + height 30 in the style below) and a margin: FluxSplit places its machine names under it.
  const PRODUCED_NOW_BOTTOM = 54;
  // Height of the Flux lane: given to LaneFlux and to FluxSplit, which places its trunk from it.
  const FLUX_HEIGHT = 140;
  const gf = $derived(flow ? groupFil(flow, group, name, { selected }) : null);
  // Reading: the flow came without series and does not say they are unavailable.
  const reading = $derived(!!flow && flow.series_unavailable !== true && (flow.series_from === undefined || flow.series_step === undefined));
  const unavailable = $derived(!reading && (!gf || gf.seriesUnavailable || gf.cols <= 0 || gf.step <= 0));
  // The produced rate of the moment: the last value of the series drawn (the topic isolated, else the topics read together).
  const producedNow = $derived.by(() => {
    const p = gf?.produced ?? [];
    for (let i = p.length - 1; i >= 0; i--) if (p[i] != null) return p[i] as number;
    return null;
  });
  const producedSub = $derived(gf?.selected ? t('group.fil.producedNowTopic', { topic: gf.selected }) : t('group.fil.producedNowAll'));
  const win = $derived<Win>({ from: gf?.from ?? 0, step: gf?.step || 1, cols: gf?.cols ?? 0 });
  // The pairs (consumer group, topic) read on the grid: the lag and the commits, on the window of the thread. A read that fails leaves the rows without history.
  const allTopics = $derived(gf ? [...gf.topics, ...gf.folded].slice(0, 200) : []);
  const keyOf = (tp: string) => `${name}|${tp}`;
  let pairLag = $state<Grid | null>(null);
  let pairCommit = $state<Grid | null>(null);
  $effect(() => {
    const [c, n, d, wf, ws, wc, tk] = [cluster, name, at, win.from, win.step, win.cols, allTopics.join('\n')];
    const tps = tk ? tk.split('\n') : [];
    const w = { from: wf, step: ws, cols: wc };
    if (!tps.length || w.cols <= 0) { pairLag = null; pairCommit = null; return; }
    const ctl = new AbortController();
    const keys = tps.map((tp) => `${n}|${tp}`);
    const from = w.from * 1000, to = (w.from + w.cols * w.step) * 1000;
    Promise.all([
      api.grid(c, 'group_lag', { keys }, from, to, w.cols, d, ctl.signal).catch(() => null),
      api.grid(c, 'group_commit', { keys }, from, to, w.cols, d, ctl.signal).catch(() => null),
    ]).then(([l, m]) => {
      if (ctl.signal.aborted) return;
      pairLag = l;
      pairCommit = m;
    });
    return () => ctl.abort();
  });
  // The lanes of the members and of the partitions read one topic (the one selected, else the furthest behind): one read of its lag grid.
  // A read that fails leaves both lanes without data.
  const topic = $derived(gf ? laneTopic(gf) : null);
  let lagGridRaw = $state<LagGrid | null>(null);
  let lagFailed = $state(false);
  let lagTry = $state(0);
  $effect(() => {
    const [c, n, d, tp, wf, ws, wc] = [cluster, name, at, topic, win.from, win.step, win.cols];
    void lagTry;
    lagFailed = false;
    if (!tp || wc <= 0) { lagGridRaw = null; return; }
    const ctl = new AbortController();
    api.lagGrid(c, n, tp, d, ctl.signal, { from: wf * 1000, to: (wf + wc * ws) * 1000, cols: wc, rates: true })
      .then((g) => { if (!ctl.signal.aborted) lagGridRaw = g && g.topic === tp ? g : null; })
      .catch(() => { if (!ctl.signal.aborted) { lagGridRaw = null; lagFailed = true; } });
    return () => ctl.abort();
  });
  // The grid of an older topic is not shown under the title of the new one.
  const lagGrid = $derived(lagGridRaw && lagGridRaw.topic === topic ? lagGridRaw : null);
  const mem = $derived(lagGrid && topic ? memberRows(lagGrid, group.group.members ?? null, topic, win, { manual: group.summary.coordination === 'manual' }) : null);
  $effect(() => {
    if (!onSpread) return;
    onSpread(mem?.kind === 'members' ? { cells: spreadCells(mem.rows.map((r) => r.cells.map((v) => v ?? null))), from: win.from, step: win.step } : null);
    return () => onSpread(null);
  });
  // The partitions of the topic of the lane each member holds now, said after its rate.
  const heldBy = $derived(new Map((group.group.members ?? []).map((m) => [m.id, topic ? (m.assigned?.[topic] ?? []).length : 0])));
  const memNames = $derived(mem?.kind === 'members' ? memberLabels(mem.rows) : []);
  // The tint of a member is the rate it reads at, from the surface to the second series colour, up to the strongest cell of the lane.
  const memMax = $derived(Math.max(0, ...(mem?.rows ?? []).flatMap((r) => r.cells.filter((v): v is number => v != null))));
  const rampStop = (p: number) => (p >= 100 ? 'var(--series-2)' : `color-mix(in srgb, var(--series-2) ${p}%, var(--surface))`);
  const memFill = (v: number) => rampStop(Math.round((8 + 92 * Math.min(1, memMax > 0 ? v / memMax : 0)) / 8) * 8);
  const memRamp = `linear-gradient(to right, ${rampStop(8)}, ${rampStop(100)})`;
  const memGroup = (i: number): string | undefined => {
    if (mem?.kind !== 'members') return undefined;
    const rs = mem.rows;
    const host = rs[i].host;
    if (!host || (i > 0 && rs[i - 1].host === host)) return undefined;
    return `${host} · ${tn('group.fil.membersCount', rs.filter((x) => x.host === host).length)}`;
  };
  const memRows = $derived<TapisRow[]>((mem?.rows ?? []).map((r, i) => ({ fill: memFill, group: memGroup(i), id: r.id, label: mem?.kind === 'machines' ? (r.id === '__others' ? tn('group.fil.membersOthers', mem.foldedMachines, { m: tn('group.fil.membersCount', r.count ?? 0) }) : `${r.label} · ${tn('group.fil.membersCount', r.count ?? 0)}`) : (memNames[i] ?? r.label), cells: r.cells, now: r.now, sep: r.sep, detail: mem?.kind === 'members' && topic ? tn('unit.partitions', heldBy.get(r.id) ?? 0) : undefined })));
  // These sentences do not depend on the grid: they come from the group alone.
  const memEmpty = $derived(
    group.summary.coordination === 'manual' ? t('group.fil.members.manual')
      : !group.group.members?.length ? t('group.fil.members.none')
        : group.group.members.length === 1 ? t('group.fil.members.one') : '',
  );
  // The right column of the lane: the line the furthest behind now, and the peak of the window.
  const partSide = $derived.by(() => {
    if (!part) return undefined;
    const { worst, peak } = partitionSide(partRows);
    const total = partRows.filter((r) => r.id !== 'rest').length + part.restCount;
    // The steps of the delay scale, the last one written short (« 15 min + ») so that it does not run into its neighbour.
    const top = DELAY_STEPS.length - 1;
    const ticks = part.refRate ? DELAY_STEPS.map((sec, i) => ({ at: i / top, text: i === 0 ? '0' : `${duration(sec * 1000)}${i === top ? ' +' : ''}` })) : [];
    const sub = peak ? t('group.fil.partitionsPeak', { p: peak.label, d: fmtPartCell(peak.value), at: shortTime((win.from + peak.col * win.step) * 1000) }) : undefined;
    if (!worst) return { text: t('group.fil.partitionsNone', { n: total }), sub, tone: 'ok' as const, ticks };
    return { text: t('group.fil.partitionsWorst', { p: worst.label, d: fmtPartCell(worst.now) }), sub, tone: toneOfStep(partScale().cls(worst.now)) || ('ok' as const), ticks };
  });
  const fmtRatio = (x: number) => `×${new Intl.NumberFormat(prefs.lang === 'fr' ? 'fr-FR' : 'en-GB', { maximumFractionDigits: 1 }).format(x)}`;
  // The gap of the moment between members, then the partitions without a member.
  const memSpread = $derived(mem && (mem.kind === 'members' || mem.kind === 'machines') ? memberSpread(mem.rows.map((r) => r.now)) : null);
  const memNote = $derived(
    [
      memSpread
        ? memSpread.ratio === null
          ? t('group.fil.membersSpreadZero', { min: rate(memSpread.min), max: rate(memSpread.max) })
          : t('group.fil.membersSpread', { min: rate(memSpread.min), max: rate(memSpread.max), x: fmtRatio(memSpread.ratio) })
        : '',
      mem && mem.unassigned > 0 ? tn('group.fil.membersUnassigned', mem.unassigned) : '',
    ].filter(Boolean).join(' · '),
  );
  // The server says the group is unbalanced (the condition of the tile Équilibre).
  const unbalanced = $derived(group.summary.coordination !== 'manual' && group.balance?.state === 'unbalanced');
  const part = $derived(lagGrid ? partitionRows(lagGrid, win) : null);
  // The `rest` line is the maximum of the folded partitions, not their sum: it is tinted at the rate of one partition, like the others.
  const partScale = () => (part?.refRate ? delayScale(part.refRate) : zeroScale());
  const partRows = $derived<TapisRow[]>((part?.rows ?? []).map((r) => {
    const rest = r.id === 'rest';
    return { id: r.id, label: rest ? tn('group.fil.partitionsRest', part?.restCount ?? 0) : r.label, cells: r.cells, now: r.now, cls: partScale().cls };
  }));
  const partRamp = $derived(partScale().gradient.replace('to top', 'to right'));
  const fmtPartCell = (v: number) => {
    const rt = part?.refRate ?? 0;
    const sec = rt > 0 ? lagSeconds(v, rt) : null;
    return sec !== null ? duration(sec * 1000) : fmtLag(v);
  };
  // A grid put on the columns of the thread (its step may differ).
  const cellsOf = (g: Grid | null, tp: string): Cells => {
    const row = g?.rows.find((r) => r.key === keyOf(tp));
    return row ? (g!.step === win.step && g!.from === win.from ? row.cells : resample(row.cells, g!.from, g!.step, win)) : [];
  };
  const info = $derived.by(() => {
    const m = new Map<string, { lag: number; rate: number | null }>();
    for (const r of [...(group.topics ?? []), ...(group.readings ?? [])]) m.set(r.topic, { lag: r.lag ?? 0, rate: r.rate ?? null });
    return m;
  });
  const meanOf = (cells: Cells) => {
    const v = cells.filter((x): x is number => x != null && x > 0);
    return v.length ? v.reduce((a, x) => a + x, 0) / v.length : null;
  };
  // Each row is tinted at the rate its pair is read at (its mean over the window, else its rate of the moment).
  const scaleOf = (tp: string) => { const rt = meanOf(cellsOf(pairCommit, tp)) ?? info.get(tp)?.rate ?? 0; return rt > 0 ? delayScale(rt) : zeroScale(); };
  const toneOfStep = (cls: string): Row['tone'] => { const n = Number(cls.slice(1)); return n >= 39 ? 'bad' : n >= 20 ? 'warn' : ''; };
  const toneOf = (tp: string): Row['tone'] => { const l = info.get(tp)?.lag; return l ? toneOfStep(scaleOf(tp).cls(l)) : ''; };
  const lagWordsOf = (tp: string) => {
    const i = info.get(tp);
    if (!i) return '—';
    if (i.lag === 0) return t('group.fil.upToDate');
    const sec = lagSeconds(i.lag, i.rate);
    return sec !== null ? duration(sec * 1000) : tn('flow.lag', i.lag);
  };
  let unfolded = $state(false);
  const shownTopics = $derived.by(() => {
    if (!gf) return [];
    if (unfolded) return [...gf.topics, ...gf.folded];
    // The selected topic stays visible, in the place of the last line when it was folded.
    return gf.selected && !gf.topics.includes(gf.selected) ? [...gf.topics.slice(0, -1), gf.selected] : gf.topics;
  });
  const several = $derived((gf?.topics.length ?? 0) + (gf?.folded.length ?? 0) > 1);
  const topicsPath = $derived(`${base}/g/${enc(name)}`);
  const rows = $derived<Row[]>(
    shownTopics.map((tp) => ({
      id: tp,
      label: tp,
      cells: cellsOf(pairLag, tp),
      href: keep(topicsPath, { lu: several && tp !== selected ? tp : undefined }),
      selected: several && tp === gf?.selected,
      now: `${info.get(tp)?.rate == null ? '—' : t('rate.read', { n: rate(info.get(tp)!.rate!) })} · ${lagWordsOf(tp)}`,
      tone: toneOf(tp),
      cls: scaleOf(tp).cls,
    })),
  );
  const foldedBand = $derived.by(() => {
    if (!gf || unfolded) return null;
    const rest = [...gf.topics, ...gf.folded].filter((tp) => !shownTopics.includes(tp));
    if (!rest.length) return null;
    const worst = rest.find((tp) => (info.get(tp)?.lag ?? 0) > 0);
    if (!worst) return { label: t('group.fil.topicsMoreUpToDate', { n: rest.length }) };
    return { label: t('group.fil.topicsMoreWorst', { n: rest.length, d: lagWordsOf(worst) }), tone: toneOf(worst) };
  });
  // A topic selected: the Flux takes the read rate and the lag of the pair when the grid gave them, else those of the group.
  const pairRead = $derived(gf?.selected ? cellsOf(pairCommit, gf.selected) : []);
  const pairLagCells = $derived(gf?.selected ? cellsOf(pairLag, gf.selected) : []);
  const fluxRead = $derived(pairRead.some((v) => v != null) ? pairRead : (gf?.read ?? []));
  const fluxLag = $derived(pairLagCells.some((v) => v != null) ? pairLagCells : (gf?.lag ?? []));
  const layers = $derived((gf?.layers ?? []).map((l) => (l.id === REST ? { ...l, label: t('group.fil.rest') } : l)));
  // The lag in messages is coloured as a delay at the rate the group reads at (its mean over the window).
  const refRate = $derived.by(() => {
    const vals = fluxRead.filter((v): v is number => v != null && v > 0);
    return vals.length ? vals.reduce((a, v) => a + v, 0) / vals.length : null;
  });
  const scale = $derived(refRate ? delayScale(refRate) : zeroScale());
  const fmtLagShort = (n: number) => `${new Intl.NumberFormat(prefs.lang === 'fr' ? 'fr-FR' : 'en-GB', { notation: 'compact', maximumFractionDigits: n >= 1e6 ? 2 : 1 }).format(n)} msg`;
  const fmtLag = (n: number) => (n === 0 ? t('group.fil.upToDate') : tn('flow.lag', n));
  // What is left to read now: the pair of the topic isolated, else the group.
  const leftNow = $derived(gf?.selected ? (info.get(gf.selected)?.lag ?? 0) : (group.summary.lag ?? [...info.values()].reduce((n, i) => n + i.lag, 0)));
  const fmtWhenShort = (c: number) => {
    const ms = (win.from + c * win.step) * 1000;
    return win.cols * win.step > 86400 ? `${shortDate(ms)} ${shortTime(ms)}` : shortTime(ms);
  };
  const labels = $derived({
    produced: t('group.fil.produced'), read: t('group.fil.read'), lag: t('group.fil.lag'),
    title: gf?.selected ? t('group.fil.titleTopic', { topic: gf.selected }) : t('group.fil.title'),
    usual: t('topic.fil.usual'), lagMax: t('topic.fil.lagMax'), noData: t('topic.fil.noData'), usualLive: t('topic.fil.usualLive'),
    zoneLocal: t('topic.fil.zoneLocal'), zoneUtc: t('topic.fil.zoneUtc'), noReader: t('topic.fil.noReaderDraw'),
  });
</script>

<section class="thread" data-testid="group-fil">
  {#if reading}
    <p class="muted unavailable" data-testid="group-fil-reading">{t('group.fil.reading')}</p>
  {:else if unavailable || !gf}
    <p class="muted unavailable" data-testid="group-fil-unavailable">{t('group.fil.unavailable')}</p>
  {:else}
    <Fil {win} live={at === undefined} nowLabel={t('topic.fil.now')} label={t('group.fil.label')} {pins}>
      <LaneFlux
        testid="group-fil-flux"
        produced={gf.produced}
        {layers}
        read={fluxRead}
        lag={fluxLag}
        {scale}
        {refRate}
        live={at === undefined}
        height={FLUX_HEIGHT}
        unit="msg/s"
        fmtRate={rate}
        fmtLag={fmtLag}
        {fmtLagShort}
        {fmtWhenShort}
        fmtSpan={(s) => duration(s * 1000)}
        {labels}
      >
        {#snippet present()}
          <div class="flux-right" style:min-height="{FLUX_HEIGHT}px">
          {#if producedNow != null}
            <div class="produced-now" data-testid="group-fil-flux-produced-now" title={producedSub}>
              <span class="pn-v">{t('group.fil.producedNow', { n: rate(producedNow) })}</span>
              <span class="pn-s">{producedSub}</span>
            </div>
          {/if}
          <FluxSplit balance={group.balance} members={group.group.members} manual={group.summary.coordination === 'manual'} height={FLUX_HEIGHT} top={PRODUCED_NOW_BOTTOM} />
          </div>
        {/snippet}
      </LaneFlux>
      <LaneRows
        title={t('group.fil.topicsTitle')}
        {rows}
        cls={(v) => scale.cls(v)}
        folded={foldedBand}
        onunfold={() => (unfolded = true)}
        order={1}
        noData={t('topic.fil.noData')}
        testid="group-fil-topics"
        rowsTestid="group-fil-topics-rows"
        rowTestid="group-fil-topic"
        moreTestid="group-fil-topics-more"
      />
      {#if topic}
        {#if memEmpty}
          <Lane title={t('group.fil.membersTitle', { topic })} testid="group-fil-members" height={32}>
            <p class="muted unavailable" data-testid="group-fil-members-empty">{memEmpty}</p>
          </Lane>
        {:else if lagFailed}
          <Lane title={t('group.fil.membersTitle', { topic })} testid="group-fil-members" height={32}>
            <p class="muted unavailable" data-testid="group-fil-members-empty">{t('group.fil.members.unavailable')}</p>
          </Lane>
        {:else}
          <LaneTapis
            rows={memRows}
            note={memNote}
            noteTone={unbalanced ? 'warn' : ''}
            title={t('group.fil.membersTitle', { topic })}
            barsLabel={t('group.fil.membersBars')}
            tintLabel={t('group.fil.membersTint')}
            ramp={memRamp}
            {fmtRatio}
            noData={t('topic.fil.noData')}
            fmt={(v) => `${rate(v)} msg/s`}
            order={2}
            rowHeight={14}
            labelAll
            testid="group-fil-members"
            rowTestid="group-fil-member"
          />
        {/if}
        {#if lagFailed}
          <Lane title={t('group.fil.partitionsTitle', { topic })} testid="group-fil-partitions" height={32}>
            <p class="muted unavailable" data-testid="group-fil-partitions-error">
              {t('group.fil.partitionsError')}
              <button type="button" class="retry" data-testid="group-fil-partitions-retry" onclick={() => lagTry++}>{t('group.fil.partitionsRetry')}</button>
            </p>
          </Lane>
        {:else}
        <LaneTapis
          rows={partRows}
          title={t('group.fil.partitionsTitle', { topic })}
          barsLabel={t('group.fil.partitionsBars')}
          side={partSide}
          tintLabel={t('group.fil.partitionsTint')}
          ramp={partRamp}
          fmtCell={fmtPartCell}
          noData={t('topic.fil.noData')}
          fmt={fmtLagShort}
          order={3}
          testid="group-fil-partitions"
          rowTestid="group-fil-partition"
        />
        {/if}
      {/if}
      <LaneBacklog
        cells={fluxLag}
        title={t('group.fil.backlogTitle')}
        noData={t('topic.fil.noData')}
        fmt={fmtLag}
        fit={() => fmtLagShort}
        nowLabel={t('group.fil.backlogLeft', { n: fmtLagShort(leftNow) })}
        margin={at === undefined && margin ? { ratio: margin.ratio, label: margin.label, tone: margin.tone || undefined } : undefined}
        note={at !== undefined ? t('group.fil.marginPast') : undefined}
        readLabel={t('group.fil.backlogRead')}
        order={4}
        testid="group-fil-backlog"
      />
    </Fil>
  {/if}
</section>

<style>
  .flux-right { position: relative; }
  /* The produced rate of the moment, in the upper half (above the axis of the Flux lane), against the ribbon produced. */
  .produced-now { position: absolute; top: 20px; left: 0; right: 0; height: 30px; box-sizing: border-box; padding: 0 var(--s2); display: flex; flex-direction: column; justify-content: center; border: 1px solid var(--series-1); border-radius: var(--r1); background: var(--surface); font-size: var(--t1); line-height: 14px; min-width: 0; }
  .pn-v { color: var(--text); font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .pn-s { color: var(--muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .retry {
    margin-left: var(--s2);
  }
  .thread {
    margin-top: var(--s3);
  }
  .unavailable {
    margin: var(--s2) 0;
  }
</style>
