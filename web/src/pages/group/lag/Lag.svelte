<script lang="ts">
  import { windowHelp } from '../../../lib/flow';
  // Consumer group › Lag: why is it late, and who is? This file puts the figures, the line of choice and the card together; the drawing
  // is one line a partition, from who produces to who reads.
  import Card from '../../../components/frame/Card.svelte';
  import { api } from '../../../lib/api';
  import type { GroupRetention } from '../../../lib/api/groups';
  import { inPairs, paced } from '../../../lib/groupBytes';
  import { minutesAt } from '../../../lib/localDate';
  import type { UsualFigure } from '../../../lib/api';
  import { deviation } from '../../../lib/usual';
  import { usualHeadWords } from '../../../lib/usualWords';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Pending from '../Pending.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import GroupFilter from '../../../components/group/draw/GroupFilter.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import TimeMarks from '../../../components/group/draw/TimeMarks.svelte';
  import { fitEnd, textWidth } from '../../../lib/fitText';
  import { dateTime, timeOfDay } from '../../../lib/format';
  import { partitionKey, readChoice, type Chosen } from '../../../lib/groupChoice';
  import { story } from '../../../lib/groupDay';
  import { link, timeAxis } from '../../../lib/groupDraw';
  import { searchable } from '../../../lib/groupFilter';
  import { axes as axesOf, explains, type AxisCode } from '../../../lib/groupLagChain';
  import { count, kilo, part, per, span, when } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { prefs } from '../../../lib/prefs.svelte';
  import { enc, router } from '../../../lib/router.svelte';
  import { lineFits } from '../../../lib/topFit';
  import { brokerHref } from '../../../lib/topology';
  import type { Snippet } from 'svelte';
  import { risesOf } from '../activity/frame';
  import type { TabProps } from '../tabs';
  import { groupAgain } from '../zoom.svelte';
  import { lagCrowd, type CrowdFrame } from './crowd';
  import Crowd from './Crowd.svelte';
  import { closestToLoss } from './detail';
  import Detail from './Detail.svelte';
  import { lagFrame, type LagFrame, type Ribbon } from './frame';
  import Partitions from './Partitions.svelte';
  import Readers from './Readers.svelte';
  import Table from './Table.svelte';
  import { topline } from './top';

  let { cluster, name, base, keep, at, shut, win, group, data, droite = $bindable() }: TabProps = $props();

  const model = $derived(data.model);
  // The drawing and its legend follow the filter; the answer, the figures and the answers of the axes are of the whole.
  const shown = $derived(data.shown);
  const filtered = $derived(shown !== model);
  const nothing = $derived(filtered && !shown?.rows.length);
  // Without the partitions of a date long past, there is nothing to draw.
  const gone = $derived(at !== undefined && !!model && !model.rows.length);
  const form = $derived(router.query.get('form') === 'table' || router.query.get('as') === 'table' ? 'table' : 'map');
  // A large part is drawn from the reading of the whole of it, which holds its columns.
  const served = $derived(shown?.crowd ? data.shownServed : null);

  // ── the axis: that of the address, else the first that explains the lag, else the machine, else the broker without a member
  const ORDER: AxisCode[] = ['host', 'member', 'client_rack', 'broker', 'broker_rack', 'subnet', 'topic'];
  const answers = $derived(model ? axesOf(model) : []);
  const axis = $derived.by<AxisCode>(() => {
    // In the table the topic is asked for even alone: its head is where its state is said.
    const asked = answers.find((a) => a.code === router.query.get('by') && (!a.unusable || (a.code === 'topic' && form === 'table')));
    if (asked) return asked.code;
    if (!model) return 'host';
    const usable = (c: AxisCode) => answers.some((a) => a.code === c && !a.unusable);
    return ORDER.find((c) => usable(c) && explains(model, c)) ?? (model.members.length && !model.manual ? 'host' : 'broker');
  });
  const choices = $derived(
    ORDER.flatMap((code) => answers.filter((a) => a.code === code)).map((a) => ({
      value: a.code,
      text: t(`group.axes.${a.code}`),
      // On a narrow screen the counts are short, so that the line holds with its two views.
      tag: !a.values ? t(a.unknown ? 'glag.axis.unknown' : 'glag.axis.none') : !model!.total.late ? String(a.values) : width && width < 1050 ? `${a.late}/${a.values}` : t('glag.axis.of', { late: a.late, n: a.values }),
      testid: `group-by-${a.code}`,
      off: a.unusable,
      why: a.unusable ? t(a.unknown ? 'glag.axis.unknownWhy' : a.values ? 'glag.axis.oneValue' : 'glag.axis.noValue') : undefined,
    })),
  );

  // ── the choice: that of the address, else the first partition past the end when none is late, else the latest one
  const picked = $derived(shown ? readChoice(router.query.get('lu'), shown) : null);
  const fallback = $derived.by<Chosen | null>(() => {
    if (!shown) return null;
    // `sub=retention`, an older address: the partition closest to a loss, in a large group too.
    const closest = router.query.get('sub') === 'retention' ? closestToLoss(shown.rows, group.positions ?? []) : undefined;
    if (closest) return { kind: 'partition', key: partitionKey(closest.topic, closest.partition) };
    // A large group gathers its partitions: the value at fault, else the first family or topic that is late.
    if (shown.crowd && served?.lines.by !== 'partition') {
      const value = axis === 'host' || axis === 'member' || axis === 'topic' ? axis : null;
      if (value && explains(shown, value)) {
        const list = value === 'host' ? shown.machines.map((m) => ({ key: m.host, lag: m.lag })) : value === 'member' ? shown.members.map((m) => ({ key: m.id, lag: m.lag })) : shown.topics.map((m) => ({ key: m.name, lag: m.lag }));
        const worst = [...list].sort((a, b) => (b.lag ?? -1) - (a.lag ?? -1))[0];
        if (worst) return { kind: value, key: worst.key };
      }
      // Before the reading `by=all`, only the value at fault is known.
      if (!served) return null;
      const line = [...served.lines.rows].sort((a, b) => Number(b.late > 0) - Number(a.late > 0) || (b.now ?? -1) - (a.now ?? -1))[0];
      return line && !line.count ? { kind: served.lines.by, key: line.key } : null;
    }
    const late = shown.rows.filter((r) => r.late);
    // Ages that are written alike do not tell two partitions apart: then the one with the most to read.
    const minutes = (r: (typeof late)[number]) => (r.behind === null ? -1 : Math.floor(r.behind / 60));
    let row = late.length ? undefined : shown.rows.find((r) => r.past > 0);
    row ??= [...(late.length ? late : shown.rows)].sort((a, b) => minutes(b) - minutes(a) || (b.lag ?? -1) - (a.lag ?? -1))[0];
    return row ? { kind: 'partition', key: partitionKey(row.topic, row.partition) } : null;
  });
  const chosen = $derived(gone || nothing ? null : (picked ?? fallback));
  const z = groupAgain(() => shown);
  const onpick = z.onpick;
  let drawing = $state<HTMLElement>();

  // ── the right column
  $effect(() => {
    droite = chosen && model && day ? detail : undefined;
    return () => {
      droite = undefined;
    };
  });

  // ── the filter: the one field of the group, at the head of the card of a long one, or of a group with several topics
  const query = $derived(router.query.get('q') ?? '');
  const several = $derived((model?.topics.length ?? 0) > 1);
  const filterable = $derived(!!model && !gone && searchable(model, query));

  // The topics the group reads without any position: they have no line, and are said. Not when the positions are a page of the whole.
  const silent = $derived(model && !gone && at === undefined && group.positions_total <= (group.positions?.length ?? 0) ? [...new Set([...(group.summary.topics ?? []), ...(group.topics ?? []).map((x) => x.topic)])].filter((tp) => !model.rows.some((r) => r.topic === tp)).length : 0);

  // ── the figures
  let width = $state(0);
  const day = $derived(model ? story(model, data.events) : null);
  // The short words as soon as the long ones would be cut.
  const top = $derived.by(() => {
    if (!model || !day) return null;
    const { total } = model;
    const volume = (read: number | null, produced: number | null) => paced([{ of: inPairs(total), read, produced }]);
    const of = (narrow: boolean) => topline({ model, story: day, group, at, period: win, narrow, words: { t, tn }, volume, pending: data.grid !== 'there' });
    const long = of(false);
    return lineFits(long.verdict, long.items, width) ? long : of(true);
  });
  // A figure of what is not read leads to the activity; the others stay here.
  const OF_ACTIVITY = ['unread', 'age', 'reads', 'catch'];
  // Why nothing is compared with the usual, in the bubble of the lag and of the read figure (live only).
  const unknown = $derived.by(() => {
    const u = at === undefined ? group.summary.usual : undefined;
    const said = (figure: UsualFigure | undefined, unit: 'rate' | 'lag') => (deviation(figure)?.state === 'unknown' ? usualHeadWords(figure, unit) : '');
    return { lag: said(u?.lag, 'lag'), read: said(u?.read, 'rate') };
  });
  // The figure whose bubble says it: the margin; a group nobody reads has none, what it lost or can still read stands for it.
  const carrier = $derived(['margin', 'erased', 'readable'].find((id) => top?.items.some((i) => i.id === id)));
  const items = $derived((top?.items ?? []).map((i) => {
    const why = i.valeurTestid === 'group-lag' ? unknown.lag : i.testid === 'group-lag-reads' ? unknown.read : '';
    return why ? { ...i, bulle: [i.bulle, why].filter(Boolean).join(' · ') } : i;
  }).map((i) => (i.id === carrier && caught ? { ...i, bulle: [i.bulle, caught].filter(Boolean).join(' · ') } : i))
    // What is read says over what it is computed, as every rate does.
    .map((i) => (i.id === 'reads' && !i.indisponible ? { ...i, bulle: [i.bulle, windowHelp(at === undefined ? 'flux' : 'slice')].filter(Boolean).join(' · ') } : i)).map((i) => ({ ...i, href: keep(`${base}/g/${enc(name)}`, { view: OF_ACTIVITY.includes(i.id) ? 'flow' : 'topics' }) })));

  // What the retention does to the group as a whole, in the bubble of the margin (or of what stands for it): live, and only when some partition is late.
  let whole = $state.raw<GroupRetention | undefined>(undefined);
  const anyLate = $derived(at === undefined && data.grid !== 'reading' && !!model?.total.late);
  $effect(() => {
    const [c, n, late] = [cluster, name, anyLate];
    whole = undefined;
    if (!late) return;
    const stop = new AbortController();
    api.groupRetention(c, n, {}, stop.signal).then(
      (r) => (whole = r),
      () => {},
    );
    return () => stop.abort();
  });
  const caught = $derived(whole ? wholeSaid(whole) : '');
  function wholeSaid(r: GroupRetention): string {
    const s = r.summary;
    const h = Math.round(r.horizon / 3600);
    const out: string[] = [];
    if (s.zones.overrun) out.push(`${tn('retention.sum.overrun', s.zones.overrun)}${s.lost ? ` (${tn('retention.lost', s.lost)})` : ''}`);
    if (s.overrun_parts?.length) out.push(t('retention.sum.parts', { parts: s.overrun_parts.map((p) => `${p.topic} p${p.partition}`).join(', ') }));
    // Within the horizon: the partitions of the hour and the ones at risk.
    if (s.zones.danger + s.zones.risk) {
      const first = s.next ? t('retention.sum.firstOf', { topic: s.next.topic, p: s.next.partition, at: timeOfDay(s.next.at), in: span(Math.max(0, (s.next.at - r.at) / 1000)) }) : '';
      out.push(tn('retention.sum.caught', s.zones.danger + s.zones.risk, { h }) + first);
    }
    if (s.resumed) out.push(tn('retention.sum.resumed', s.resumed, { lost: tn('retention.lost', s.resumed_lost ?? 0) }));
    return out.join(' · ');
  }

  // ── the drawing
  // Where the advances of the position were read, when the server tells it.
  const source = $derived(group.summary.active_source ? t(`verdict.source.${group.summary.active_source}`) : '');
  const rising = $derived(group.summary.catchup?.trend === 'rising' && group.summary.catchup.since !== undefined ? group.summary.catchup.since / 1000 : null);
  const drawnDay = $derived(shown === model ? day : shown ? story(shown, data.events) : null);
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const ages = $derived(Math.max(0, ...(shown?.crowd ? [] : shown?.rows ?? []).filter((r) => r.late && r.behind !== null).map((r) => textWidth(r.open ? t('glag.top.over', { d: span(r.behind) }) : span(r.behind), `600 15px ${family}`))));
  const frameOf = (w: number, h: number): LagFrame =>
    lagFrame({ model: shown!, story: drawnDay!, axis, w, h, chosen, rises: risesOf(shown!, drawnDay!, filtered ? null : rising), past: at !== undefined && Date.now() / 1000, offsetMin: minutesAt, ages });
  let boxWidth = $state(0);
  let boxHeight = $state(0);
  const drawn = $derived(!shown?.crowd && shown && drawnDay && shown.rows.length ? frameOf(Math.max(900, boxWidth), boxHeight) : null);

  // ── the drawing of a large part
  const measure = (text: string, size: number, bold: boolean) => textWidth(text, `${bold ? '600 ' : ''}${size}px sans-serif`);
  const crowdOf = (w: number, h: number): CrowdFrame =>
    lagCrowd({ model: shown!, served: served!, axis, w, h, chosen, past: at !== undefined && Date.now() / 1000, offsetMin: minutesAt, began: drawnDay?.spell?.since ?? null, words: { t, tn, span, per, count, kilo, part, hour: (s: number) => when(s, model!.now) }, measure, broker: (id) => brokerHref(keep, base, id) });
  const crowded = $derived(served && shown && drawnDay && shown.rows.length ? crowdOf(Math.max(900, boxWidth), boxHeight) : null);

  const PAINT = { late: 'url(#gd-late)', past: 'url(#gd-missing)', ok: 'url(#gd-ok)', unknown: 'url(#gd-missing)' };
  const ribbon = (r: Ribbon) => link(r.x0, r.y0, r.x1, r.y1, r.w0, r.w1);

  // Only the signs of what is drawn.
  const legend = $derived.by(() => {
    if (form !== 'table' && crowded && !nothing && !gone) {
      const all: [boolean, Snippet, Parameters<typeof t>[0]][] = [
        [true, scale, 'glag.sign.late'],
        [crowded.paths.some((p) => p.cls === 'ridge'), height, 'glag.sign.height'],
        [crowded.fault, read, 'glag.sign.read'],
        [crowded.fault, unread, 'glag.sign.unread'],
        [true, thick, 'glag.sign.thick'],
      ];
      return all.filter(([on]) => on).map(([, signe, key]) => ({ signe, texte: t(key) }));
    }
    if (form === 'table' || !drawn || !shown || gone || nothing) return undefined;
    const stalled = (group.summary.blocked?.length ?? 0) > 0 || (group.summary.stalled?.length ?? 0) > 0;
    const fault = drawn.values.some((v) => v.kind === 'fault');
    const all: [boolean, Snippet, Parameters<typeof t>[0]][] = [
      [true, scale, 'glag.sign.late'],
      [(shown.total.lost ?? 0) > 0 || shown.rows.some((r) => (r.lost ?? 0) > 0), stuck, 'glag.sign.erased'],
      [stalled, stuck, 'glag.sign.blocked'],
      [shown.rows.some((r) => r.past > 0), missing, 'glag.sign.past'],
      [fault, read, 'glag.sign.read'],
      [fault, unread, 'glag.sign.unread'],
      [true, thick, 'glag.sign.thick'],
    ];
    return all.filter(([on]) => on).map(([, signe, key]) => ({ signe, texte: t(key) }));
  });
</script>

{#snippet detail()}
  {#if chosen && model && day}<Detail choice={chosen} {model} story={day} {group} {cluster} {name} {base} {keep} {at} {shut} />{/if}
{/snippet}

{#snippet scale()}<Sign kind="scale" />{/snippet}
{#snippet stuck()}<Sign kind="stuck" />{/snippet}
{#snippet missing()}<Sign kind="missing" />{/snippet}
{#snippet read()}<Sign kind="read" />{/snippet}
{#snippet unread()}<Sign kind="unread" />{/snippet}
{#snippet thick()}<Sign kind="ribbon" />{/snippet}
{#snippet height()}<Sign paint="url(#gd-unread)" />{/snippet}
{#snippet search()}<GroupFilter {model} label={t('glag.filter')} testid={several ? 'group-filter-topic' : 'group-lag-filter'} pending={data.pending} partial={data.partial} placeholder={t('glag.filter.short')} />{/snippet}

<svelte:window onkeydown={z.escape} />

{#if top}
  <div class="figures" bind:clientWidth={width}><Indicators testid="group-lag-top" verdict={source ? { ...top.verdict, bulle: [top.verdict.bulle, source].filter(Boolean).join(' · ') } : top.verdict} {items} /></div>
{/if}
{#if data.message}
  <p class="failed" role="alert">
    {data.message}{data.readAt ? ` (${t('glag.lastRead', { time: dateTime(data.readAt) })})` : ''}
    <button type="button" onclick={() => data.retry()}>{t('glag.retry')}</button>
  </p>
{/if}
{#if model && !gone}
  <div class="choices">
  <ChoiceLine
    name="group-by"
    question={t('glag.axis.question')}
    axes={choices}
    axe={axis}
    onaxe={(v) => router.set({ by: v }, false)}
    vues={[
      { forme: 'drawing', id: 'map', testid: 'group-form-map' },
      { forme: 'table', id: 'table', testid: 'group-form-table' },
    ]}
    vue={form}
    onvue={(id) => router.set({ form: id === 'table' ? 'table' : null, as: null }, false)}
  />
  </div>
{/if}
{#if silent}<p class="silent" data-testid="group-pg-note-nopos">{tn('glag.noPosition', silent)}</p>{/if}
<Card testid="group-lag-card" plein legende={legend}>
  {#if !model || !shown}
    <Empty testid="group-lag-reading" phrase={t('glag.reading')} />
  {:else if gone}
    <Empty testid="group-lag-gone" phrase={t('glag.gone')} action={{ texte: t('glag.activity'), testid: 'group-lag-activity', href: keep(`${base}/g/${enc(name)}`, { view: 'flow' }) }} />
  {:else}
    <DrawDefs />
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="drawing" bind:this={drawing} bind:clientWidth={boxWidth} bind:clientHeight={boxHeight} onclick={form === 'table' ? undefined : z.outside}>
      <!-- In the corner, on the line of the heads of the drawing or of the legend of the table. -->
      {#if filterable}<div class="find">{@render search()}</div>{/if}
      {#if nothing}
        <Empty testid="group-lag-nothing" phrase={t('gactivity.filter.none', { q: query.trim() })} action={{ texte: t('gactivity.filter.remove'), testid: 'group-filter-topic-clear', onclick: () => router.set({ q: null }, false) }} />
      {:else if form === 'table'}
        <Table model={shown} {axis} {group} period={win} live={at === undefined} {chosen} {onpick} {cluster} {name} {at} {served} />
      {:else if served}
        <DrawBox label={t('glag.draw')} minH={crowded?.minH ?? 480}>
          {#snippet children(w, h)}
            {@const f = crowdOf(w, h)}
            <Crowd {f} win={shown!.win} {w} {h} label={t('glag.draw')} {onpick} onvoid={z.close} />
          {/snippet}
        </DrawBox>
      {:else if shown.crowd}
        <!-- A large group is drawn from the reading `by=all` alone: until then, its time scale and its topics as the detail counts them. -->
        <DrawBox label={t('glag.draw')} minH={480}>
          {#snippet children(w, h)}
            {@const time = timeAxis({ from: shown!.win.from, now: shown!.now, short: shown!.now - shown!.win.from < 20 * 3600, past: at !== undefined && Date.now() / 1000, x0: 200, x1: w - 150, offsetMin: minutesAt })}
            {#each shown!.topics.filter((m) => m.lag !== null).sort((a, b) => b.lag! - a.lag!).slice(0, Math.max(0, Math.floor((h - 96) / 17))) as m, i (m.name)}
              <text x="14" y={64 + i * 17} data-testid="group-lag-awaited-topic">{fitEnd(m.name, 174, `13px ${family}`)}</text>
              <text class="m" x={w - 14} y={64 + i * 17} text-anchor="end">{t('glag.awaited.unread', { n: count(m.lag) })}</text>
            {/each}
            <Pending box={{ x: 200, y: 48, w: w - 350, h: h - 78 }} failed={data.grid === 'failed'} onretry={() => data.retry()} />
            <TimeMarks axis={time} y={h - 9} />
          {/snippet}
        </DrawBox>
      {:else}
        <DrawBox label={t('glag.draw')} minH={drawn?.minH ?? 420}>
          {#snippet foot(w, h)}
            <TimeMarks axis={frameOf(w, drawn?.minH ?? 420).time} y={h - 9} />
          {/snippet}
          {#snippet children(w, h)}
            {@const f = frameOf(w, h)}
            {#each f.ribbons as r (`${r.from} ${r.row.key}`)}
              <path d={ribbon(r)} fill={PAINT[r.state]} opacity={r.from === 'source' ? 0.8 : 0.88} />
            {/each}
            {#each f.stubs as s (s.y)}<line class="stub" x1={s.x0} x2={s.x1} y1={s.y} y2={s.y} />{/each}
            <Partitions {f} model={shown!} {group} period={win} live={at === undefined} {picked} {onpick} />
            <Readers {f} model={shown!} {group} {picked} href={(id) => brokerHref(keep, base, id)} {onpick} />
            {#each f.marks as m (m.kind)}
              {@const words = t(m.kind === 'began' ? 'glag.mark.began' : 'glag.mark.rises', { time: when(m.t, model!.now) })}
              <line class="mark" x1={m.x} x2={m.x} y1={m.y0} y2={m.low} />
              <line class="mark faint" x1={m.x} x2={m.x} y1={m.low} y2={m.y1} />
              <text class="b said" x={m.tx} y={m.ty} text-anchor={m.anchor}>{words}</text>
            {/each}
            {#if data.grid !== 'there'}
              <Pending box={{ x: f.x.a0, y: f.marks[0]?.y0 ?? 24, w: f.x.a1 - f.x.a0, h: f.hoursY - (f.marks[0]?.y0 ?? 24) - 8 }} failed={data.grid === 'failed'} onretry={() => data.retry()} />
            {/if}
            <TimeMarks axis={f.time} y={f.hoursY + 1} />
          {/snippet}
        </DrawBox>
      {/if}
    </div>
  {/if}
</Card>

<style>
  /* The box of the drawing keeps the height the card gives it; the filter is placed over it. */
  .drawing {
    position: relative;
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .find {
    position: absolute;
    top: var(--s2);
    right: var(--s3);
    z-index: 2;
  }
  .find :global(.field) {
    flex-basis: 10rem;
    width: 10rem;
    height: 26px;
  }
  /* A filter set is read whole. */
  .find :global(.field:has(.token)) {
    flex-basis: 12rem;
    width: 12rem;
  }
  /* On a phone the drawing scrolls sideways: the field has its own row above it. */
  @media (max-width: 700px) {
    .find {
      position: static;
      padding: var(--s2) var(--s2) 0;
    }
  }
  /* Seven axes and the two views hold on one line at 1440 px. */
  .choices :global(.choiceline) {
    column-gap: var(--s2);
  }
  .choices :global(.choiceline .block),
  .choices :global(.choiceline .block.tagged) {
    gap: var(--s1);
    padding: 0 var(--s1);
  }
  .stub {
    stroke: color-mix(in srgb, var(--bad) 30%, var(--border-strong));
    stroke-width: 2;
  }
  .mark {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  /* A halo of the surface keeps the words legible over the areas. */
  .said {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
  }
  .faint {
    opacity: 0.4;
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .silent {
    margin: 0;
    color: var(--muted);
  }
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
</style>
