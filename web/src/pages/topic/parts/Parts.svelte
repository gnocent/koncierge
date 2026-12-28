<script lang="ts">
  // Topic › Partitions: where are its partitions, and does one weigh too much? The answer and the figures, the line of choice and the card.
  import ExportButton from '../../../components/ExportButton.svelte';
  import PartitioningVerdict from '../../../components/PartitioningVerdict.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import FilterLine from '../../../components/frame/FilterLine.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import { untrack } from 'svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { closedWhy } from '../../../lib/actions';
  import { again } from '../../../lib/again.svelte';
  import { api, type Distribution } from '../../../lib/api';
  import { snapshotJob, type Format } from '../../../lib/export';
  import { periodColumns } from '../../../lib/period';
  import { bytes, dateTime, num } from '../../../lib/format';
  import { count, list } from '../../../lib/groupSay';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { Poll } from '../../../lib/poll.svelte';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { readChoice, writeChoice } from '../../../lib/topics/address';
  import { brokerHref } from '../../../lib/topology';
  import { topicPartsUndo, topicPartsZoom } from '../../../lib/zoomOn';
  import type { Snippet } from 'svelte';
  import type { TabProps } from '../tabs';
  import { advice, moveOf, rebalanceOf, type Gesture } from './advice';
  import Detail from './Detail.svelte';
  import Grid from './Grid.svelte';
  import { gridFrame, gridMin } from './grid';
  import { partsFacts, type WeightKey } from './facts';
  import { rowsFrame, rowsMin } from './rows';
  import Rows from './Rows.svelte';
  import { kept, matching, ONLY, readOnly, type Only } from './table';
  import Table from './Table.svelte';
  import { axisSaid, topline } from './top';

  let { cluster, name, base, keep, at, win, topic, map, mute, shut, open, droite = $bindable(), pied = $bindable(), conseils = $bindable() }: TabProps = $props();

  let dist = $state.raw<Distribution | null>(null);
  const poll = new Poll();
  $effect(() => {
    const [c, n, d] = [cluster, name, at];
    untrack(() => {
      dist = null;
      poll.reset();
      poll.start(
        async (signal) => {
          const r = await api.distribution(c, n, d, signal);
          if (!signal.aborted) dist = r;
        },
        d === undefined,
        60_000,
      );
    });
    return () => poll.stop();
  });
  const failed = $derived(poll.status === 'failed');

  const facts = $derived(partsFacts(topic, map, dist));
  const top = $derived(topline({ facts, topic, stale: mute === undefined ? undefined : mute / 1000, now: Date.now() / 1000, words: { t, tn } }));

  const AXES: { id: string; key: WeightKey }[] = [
    { id: 'size', key: 'size' },
    { id: 'rate', key: 'produced' },
    { id: 'read', key: 'read' },
    { id: 'lag', key: 'lag' },
  ];
  const said = (key: WeightKey) => axisSaid(facts, key, at !== undefined, { t, tn });
  // Without an axis in the address, the lag when it is the only thing wrong: the answer and the drawing then say the same.
  const weight = $derived.by<WeightKey>(() => {
    const asked = AXES.find((a) => a.id === router.query.get('by') && !said(a.key).off);
    if (asked) return asked.key;
    const quiet = !facts.off.length && !facts.behind.length && !facts.heavy.produced.length && !facts.heavy.size.length;
    return quiet && facts.late?.length ? 'lag' : 'size';
  });
  const choices = $derived(
    AXES.map((a) => {
      const { off, why, tag } = dist ? said(a.key) : { off: false, why: undefined, tag: undefined };
      return { value: a.id, text: t(`tparts.draw.by.${a.id}` as Key), tag, testid: `topic-parts-by-${a.id}`, off, why };
    }),
  );

  const picked = $derived(readChoice(router.query.get('lu')));
  // A broker that holds no copy of the topic has nothing to show alone.
  const { pick: choose, escape, outside, opens } = again({ narrow: (q, lu) => (facts.brokers.some((b) => `broker:${b.id}` === lu && b.copies.length) ? topicPartsZoom(q, lu) : null), widen: topicPartsUndo });
  // `broker=`: only the partitions it holds a copy of. One the cluster does not have narrows nothing.
  const zoomed = $derived(facts.brokers.find((b) => String(b.id) === router.query.get('broker')));
  const carried = $derived(zoomed ? facts.partitions.filter((p) => p.replicas.includes(zoomed.id)) : facts.partitions);
  const chosenBroker = $derived(picked?.kind === 'broker' ? facts.brokers.find((b) => String(b.id) === picked.key) : undefined);
  // What is wrong is chosen when the address says nothing, among the partitions that the filters keep.
  const chosen = $derived.by(() => {
    if (chosenBroker) return null;
    if (picked?.kind === 'partition' && carried.some((p) => String(p.id) === picked.key)) return Number(picked.key);
    const first = [...facts.off, ...facts.behind, ...facts.heavy.produced, ...facts.heavy.size, ...(facts.late ?? []), ...facts.moving, ...facts.away, ...rows].find((p) => rows.includes(p));
    return first?.id ?? null;
  });
  const pick = (id: number) => choose(writeChoice({ kind: 'partition', key: String(id) }));
  const pickBroker = (id: number) => choose(writeChoice({ kind: 'broker', key: String(id) }));
  const brokerOpens = (id: number) => opens(writeChoice({ kind: 'broker', key: String(id) }));

  // Past 48 partitions the squares no longer say how they spread: minimum, quartiles and maximum of the drawn weight.
  const spread = $derived.by(() => {
    const v = facts.partitions.flatMap((p) => p.weight[weight] ?? []).sort((a, b) => a - b);
    if (facts.partitions.length <= 48 || !v.length) return null;
    const say = (q: number) => {
      const i = (v.length - 1) * q;
      const low = Math.floor(i);
      const x = v[low] + (v[Math.ceil(i)] - v[low]) * (i - low);
      return weight === 'size' ? bytes(x) : num(Math.round(x * 10) / 10);
    };
    return t('tparts.draw.spread', { total: count(v.length), what: t(`tparts.grid.what.${weight}` as Key), min: say(0), q1: say(0.25), median: say(0.5), q3: say(0.75), max: say(1) });
  });

  // The one sentence above the drawing: the rule of the racks first, then the split.
  const sentence = $derived.by(() => {
    const broken = dist?.rule_broken ?? [];
    if (broken.length) return { bad: true, text: t('dist.rule', { parts: list(broken.map((r) => `p${r.partition}`)) }) };
    if (facts.one.length) return { bad: true, text: tn(facts.one.length === facts.partitions.length ? 'tparts.draw.oneRackAll' : 'tparts.draw.oneRack', facts.one.length) };
    const v = dist?.partitioning?.verdict;
    if (!v) return null;
    if (v === 'fine') return { bad: false, text: t('tparts.draw.fine', { partitions: tn('tparts.top.partitions', facts.partitions.length), brokers: tn('tparts.top.brokers', facts.brokers.length) }) };
    return { bad: false, text: t(`split.title.${v}` as Key) };
  });

  // ── the form, the field and the filters
  const MARKS = { off: mOff, behind: mBehind, heavy: mHeavy, late: mLate, away: mAway, moving: mMoving };
  const form = $derived(router.query.get('form') === 'table' || router.query.get('as') === 'table' ? 'table' : 'map');
  const q = $derived(router.query.get('q') ?? '');
  const only = $derived(readOnly(router.query.get('only')));
  const rows = $derived(kept(facts, { q, only, weight }).filter((p) => carried.includes(p)));
  const narrowed = $derived(rows.length < carried.length);
  const toggle = (id: string) => {
    if (id === 'broker') {
      const to = topicPartsUndo(router.query);
      return router.go(to ? `${router.path}?${to}` : router.path);
    }
    const next = only.includes(id as Only) ? only.filter((o) => o !== id) : [...only, id];
    router.set({ only: next.join(',') || null }, false);
  };
  // One that counts nothing is not offered, unless it is on; the weight stands under one name, that of its axis.
  const filters = $derived(
    ONLY.filter((o) => (o === 'late' ? weight === 'lag' : o === 'heavy' ? weight !== 'lag' : true) || only.includes(o))
      .map((o) => ({ o, n: matching(facts, o, weight).filter((p) => carried.includes(p)).length }))
      .filter((f) => f.n || only.includes(f.o))
      .map((f) => ({ id: f.o as string, texte: t(`tparts.filter.${f.o}` as Key), compte: count(f.n), signe: MARKS[f.o], on: only.includes(f.o), testid: `topic-parts-only-${f.o}` })),
  );

  // The broker shown alone is a token among the filters, first.
  const pills = $derived(
    zoomed
      ? [{ id: 'broker', texte: `${t('tabout.draw.broker', { id: zoomed.id })} ×`, compte: '', on: true, testid: 'topic-parts-zoom-out', bulle: t('crumbs.up', { name: t('tabout.draw.broker', { id: zoomed.id }) }) }, ...filters]
      : filters,
  );

  // ── the active readers of each partition, over the period: for the chosen one and the export
  let readers = $state.raw(new Map<number, number>());
  const series = new Poll();
  $effect(() => {
    const [c, n, d, w] = [cluster, name, at, win];
    untrack(() => {
      readers = new Map();
      series.reset();
      const { cols, step } = periodColumns(w);
      series.start(
        async (signal) => {
          const to = d ?? Date.now();
          const g = await api.grid(c, 'part_readers', { topic: n }, to - cols * step * 1000, to, cols, d, signal);
          if (signal.aborted) return;
          readers = new Map(g.rows.flatMap((r) => { const last = r.cells.filter((v): v is number => v !== null).at(-1); return last === undefined ? [] : [[Number(r.key.slice(r.key.lastIndexOf('/') + 1)), last] as const]; }));
        },
        d === undefined,
        60_000,
      );
    });
    return () => series.stop();
  });

  // ── the right column: the chosen partition, or the split, and « Que faire ? »
  const chosenPartition = $derived(facts.partitions.find((p) => p.id === chosen));
  const split = $derived(picked?.kind === 'split');
  $effect(() => {
    droite = !dist ? undefined : split ? splitDetail : chosenBroker ? brokerDetail : chosenPartition ? detail : undefined;
    return () => {
      droite = undefined;
    };
  });
  const HREF = { koncierge: () => href('/koncierge/health'), moves: () => keep(`${base}/moves`) };
  const gesture = (g: Gesture) => ({ href: HREF[g.to]() });
  // Who cannot write, and a past date, are given no button.
  const rebalance = $derived(at === undefined && shut === null && dist ? rebalanceOf(facts, name) : null);
  $effect(() => {
    // Nothing to advise on a past date.
    conseils = at !== undefined || !dist ? [] : advice({ facts, stale: mute === undefined ? undefined : mute / 1000, words: { t, tn } }).map((a) => ({ texte: a.texte, texteTestid: 'topic-parts-advice', ...(a.gesture ? gesture(a.gesture) : {}) }));
    return () => {
      conseils = undefined;
    };
  });

  $effect(() => {
    pied = dist ? foot : undefined;
    return () => {
      pied = undefined;
    };
  });
  // The file holds what the screen shows: its header says what narrows it.
  const filtering = $derived({ topic: name, broker: zoomed && String(zoomed.id), q: q || undefined, only: only.join(',') || undefined });
  const exported = (format: Format, when: number) =>
    snapshotJob({
      cluster,
      view: 'topic-partitions',
      at: when,
      filters: filtering,
      format: format === 'json' ? 'json' : 'csv',
      items: () =>
        (topic.partitions ?? []).filter((p) => rows.some((r) => r.id === p.id)).map((p) => ({
          partition: p.id,
          leader: p.leader,
          replicas: p.replicas.join(' '),
          isr: p.isr.join(' '),
          start: p.start,
          end: p.end,
          produced_per_second: p.rate,
          size: p.size,
          active_consumers: readers.get(p.id),
          producers: p.producers,
          last_write: p.last_write,
        })),
    });
  const messagesAt = (id: number, offset: number) => keep(`${base}/t/${enc(name)}`, { tab: 'messages', partition: String(id), offset: String(offset), wait: '1' });

  const min = $derived(facts.many ? { w: 900, h: gridMin(facts) } : rowsMin(facts, rows.length));
</script>

<svelte:window onkeydown={escape} />

{#snippet leader()}
  <svg width="24" height="14" viewBox="0 0 24 14" aria-hidden="true"><rect x="0.7" y="0.7" width="22" height="12.6" rx="4" fill="url(#gt-rackn-chip)" stroke="var(--rack-n)" stroke-width="1.4" /><DrawPicto name="crown" x={6.5} y={1.5} size={11} /></svg>
{/snippet}
{#snippet other()}
  <svg width="24" height="14" viewBox="0 0 24 14" aria-hidden="true"><rect x="0.7" y="0.7" width="22" height="12.6" rx="4" fill="var(--surface)" stroke="var(--rack-n)" stroke-width="1.4" /></svg>
{/snippet}
{#snippet written()}<Sign kind="flow" tint="rackn" />{/snippet}
{#snippet held()}
  <svg width="28" height="11" viewBox="0 0 28 11" aria-hidden="true"><rect x="0.6" y="1" width="26" height="9" rx="3" fill="none" stroke="var(--rack-n)" /><rect x="0.6" y="1" width="10" height="9" rx="3" fill="url(#gt-rackn-chip)" stroke="var(--rack-n)" /></svg>
{/snippet}
{#snippet toLeader()}<svg width="24" height="12" viewBox="0 0 24 12" aria-hidden="true"><path d="M0 6h24" stroke="var(--rack-n)" stroke-width="8" opacity="0.45" /></svg>{/snippet}
{#snippet toCopies()}<Sign kind="line" tint="rackn" />{/snippet}

{#snippet mOff()}<svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true"><rect x="1" y="1" width="12" height="12" rx="3" fill="url(#gt-bad-chip)" stroke="var(--bad)" stroke-width="2" /><path d="M4 4l6 6M10 4l-6 6" stroke="var(--bad)" stroke-width="1.6" /></svg>{/snippet}
{#snippet mBehind()}<svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true"><rect x="1" y="1" width="12" height="12" rx="3" fill="none" stroke="var(--bad)" stroke-width="1.6" stroke-dasharray="3 2.5" /></svg>{/snippet}
{#snippet mHeavy()}<svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true"><rect x="1" y="1" width="12" height="12" rx="3" fill="url(#gt-warn-chip)" stroke="var(--warn)" stroke-width="1.6" /></svg>{/snippet}
{#snippet mLate()}<svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true"><rect x="1" y="1" width="12" height="12" rx="3" fill="url(#gt-bad-chip)" stroke="var(--bad)" stroke-width="2" /></svg>{/snippet}
{#snippet mAway()}<svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true"><rect x="1" y="1" width="12" height="12" rx="3" fill="none" stroke="var(--warn)" stroke-width="2" /></svg>{/snippet}
{#snippet mMoving()}<svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true"><rect x="1" y="1" width="12" height="12" rx="3" fill="none" stroke="var(--series-1)" stroke-width="1.6" stroke-dasharray="3 2.5" /></svg>{/snippet}

{#snippet detail()}
  {#if chosenPartition}
    <Detail {facts} p={chosenPartition} {weight} readers={readers.get(chosenPartition.id) ?? null} readersError={series.status === 'failed' ? series.message : null} bare={form === 'table'} onmove={() => open('move', { initial: moveOf(name, chosenPartition.id) })} {name} {base} {keep} {at} {shut} {topic} />
  {/if}
{/snippet}
{#snippet brokerDetail()}
  {#if chosenBroker}
    {@const b = chosenBroker}
    <div data-testid="topic-parts-broker">
      <ObjectDetail icon="broker" title={t('tabout.draw.broker', { id: b.id })}
        rows={[
          ...(b.lost ? [{ label: t('tabout.side.state'), value: t('tabout.side.lost'), tone: 'bad' as const }] : []),
          ...(b.rack ? [{ label: t('tabout.side.rack'), value: b.rack }] : []),
          ...(b.host ? [{ label: t('tabout.side.machine'), value: b.host }] : []),
          { label: t('tabout.side.leaders'), value: num(b.leads.length) },
          { label: t('tabout.side.copies'), value: num(b.copies.length) },
          ...(b.behind.length ? [{ label: t('tparts.filter.behind'), value: num(b.behind.length), tone: 'bad' as const }] : []),
        ]}
        links={[{ href: brokerHref(keep, base, b.id) }, { href: keep(`${base}/b/${b.id}`, { tab: 'replicas' }) }]} />
    </div>
  {/if}
{/snippet}
{#snippet splitDetail()}
  <PartitioningVerdict
    verdict={dist?.partitioning}
    operator={at === undefined && shut === null}
    rate={at === undefined ? topic.summary.rate : undefined}
    lag={at === undefined ? topic.summary.lag : undefined}
    onprepare={(kind, n) => open(kind, kind === 'partitions' ? { total: n } : kind === 'copy' ? { initial: { kind: 'topic.copy', source: name, topic: '', partitions: n } } : undefined)}
  />
{/snippet}
{#snippet foot()}
  <ExportButton {cluster} view="topic-partitions" title={t('export.title.partitions')} {at} filters={filtering} formats={[{ id: 'csv' }, { id: 'json' }]} start={exported} />
{/snippet}

<div class="figures"><Indicators testid="topic-parts-top" verdict={top.verdict} items={top.items} /></div>
{#if failed && dist}
  <p class="failed" role="alert">{poll.message}<button type="button" onclick={() => poll.reload()}>{t('tparts.draw.retry')}</button></p>
{/if}
<ChoiceLine name="topic-parts-by" question={t('tparts.draw.question')} axes={choices} axe={AXES.find((a) => a.key === weight)!.id} onaxe={(v) => router.set({ by: v }, false)}
  vues={[
    { forme: 'drawing', id: 'map', testid: 'topic-parts-form-map' },
    { forme: 'table', id: 'table', testid: 'topic-parts-form-table' },
  ]}
  vue={form}
  onvue={(id) => router.set({ form: id === 'table' ? 'table' : null, as: null }, false)}
/>
<Card
  testid="topic-partitions"
  plein
  filtres={dist ? pills : undefined}
  onfiltre={toggle}
  legende={form === 'table' ? undefined : facts.many
    ? [{ signe: held, texte: t('tparts.grid.sign.held') }, { signe: toLeader, texte: t('tparts.grid.sign.leader') }, { signe: toCopies, texte: t('tparts.grid.sign.copies') }]
    : [{ signe: leader, texte: t('tparts.draw.sign.leader') }, { signe: other, texte: t('tparts.draw.sign.copy') }, { signe: written, texte: t('tparts.draw.sign.written') }]}
>
  {#if !dist && !failed}
    <Empty testid="topic-parts-reading" phrase={t('tparts.draw.reading')} />
  {:else if !dist}
    <Empty testid="topic-parts-failed" phrase={poll.message || dateTime(topic.at)} action={{ texte: t('tparts.draw.retry'), testid: 'topic-parts-retry', onclick: () => poll.reload() }} />
  {:else}
    <DrawDefs />
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="drawing" onclick={outside}>
      <div class="headline">
        {#if form === 'table'}
          <span class="said" data-testid="topic-parts-count">{tn(facts.many ? 'tparts.table.worstFirst' : 'tparts.table.byNumber', rows.length)}</span>
        {:else if sentence}
          <button type="button" class="said" class:bad={sentence.bad} data-testid="topic-parts-said" onclick={() => router.set({ lu: writeChoice({ kind: 'split' }) }, false)}>{sentence.text}</button>
        {/if}
        {#if at !== undefined}<span class="said" data-testid="topic-parts-past">{t('tparts.draw.past')}</span>{/if}
        {#if rebalance}<button type="button" class="outlined" data-go data-testid="dist-rebalance-action" onclick={() => open('rebalance', { initial: rebalance })}>{t('tparts.advice.rebalance')}</button>{/if}
        <span class="find"><FilterLine compact groupes={[]} actifs={[]} onchange={() => {}} libre={{ titre: t('tparts.table.find'), valeur: q, onchange: (v) => router.set({ q: v || null }), testid: 'topic-parts-find' }} /></span>
      </div>
      {#if !rows.length}
        <Empty testid="topic-parts-none" phrase={t('tparts.table.none')} action={{ texte: t('tparts.table.clear'), testid: 'topic-parts-clear', onclick: () => router.set({ q: null, only: null, broker: null }, false) }} />
      {:else if form === 'table'}
        <Table {facts} {rows} {weight} minIsr={topic.summary.min_isr} {chosen} onpick={pick} href={messagesAt} />
      {:else}
        {#if spread}<p class="spread" data-testid="topic-parts-spread">{spread}</p>{/if}
        <DrawBox label={t('tparts.draw.label')} minH={min.h} minW={min.w}>
          {#snippet children(w, h)}
            {#if facts.many}
              <Grid {facts} f={gridFrame({ facts, weight, w, h, chosen, shown: carried })} {weight} median={facts.median[weight]} kept={narrowed ? new Set(rows.map((p) => p.id)) : null} onpick={pick} onbroker={pickBroker} chosenBroker={chosenBroker?.id ?? null} opens={brokerOpens} />
            {:else}
              <Rows {facts} f={rowsFrame({ facts, weight, w, h, chosen, shown: rows })} {weight} onpick={pick} onbroker={pickBroker} chosenBroker={chosenBroker?.id ?? null} opens={brokerOpens} />
            {/if}
          {/snippet}
        </DrawBox>
      {/if}
    </div>
  {/if}
</Card>

<style>
  .outlined {
    display: block;
    flex: none;
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    color: var(--accent);
    font-size: var(--t2);
    font-weight: 600;
    cursor: pointer;
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .drawing {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .headline {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
    padding: var(--s2) var(--s3) 0;
  }
  .find {
    margin-left: auto;
  }
  .find :global(.champ) {
    width: 16rem;
  }
  .said {
    min-width: 0;
    padding: 0;
    border: 0;
    background: none;
    color: var(--muted);
    font-size: var(--t2);
    text-align: left;
  }
  button.said {
    cursor: pointer;
  }
  .said.bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .spread {
    margin: 0;
    padding: var(--s1) var(--s3) 0;
    color: var(--muted);
    font-size: var(--t2);
  }
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
</style>
