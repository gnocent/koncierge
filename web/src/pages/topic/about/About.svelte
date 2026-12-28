<script lang="ts">
  // Topic › Description: who writes, where is it laid, who reads?
  import { untrack } from 'svelte';
  import ExportButton from '../../../components/ExportButton.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawFlow from '../../../components/group/draw/DrawFlow.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { api, type ConnectorItem, type Distribution, type Flow, type TopicReader, type TopicSchema } from '../../../lib/api';
  import { clusters } from '../../../lib/clusters.svelte';
  import { snapshotJob, type Format } from '../../../lib/export';
  import { tint } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import { lastWriteOdd } from '../../../lib/lastWrite';
  import { Poll } from '../../../lib/poll.svelte';
  import { enc, router } from '../../../lib/router.svelte';
  import { readChoice, writeChoice, type TopicChoice } from '../../../lib/topics/address';
  import type { TabProps } from '../tabs';
  import { chosenOf } from './choice';
  import { filled, loads, settled } from './facts';
  import Copies from './Copies.svelte';
  import Kept from './Card.svelte';
  import { arrange, columns, ribbons, scale, seen, type Anchor, type Seen } from './lanes';
  import { CROWD, plan, type Plan } from './plan';
  import Readers from './Readers.svelte';
  import Side from './Side.svelte';
  import { again } from '../../../lib/again.svelte';
  import Source from './Source.svelte';
  import { topline } from './top';

  let { cluster, name, base, keep, at, topic, map, withSchemas, editable, patch, win, droite = $bindable(), pied = $bindable(), voies = $bindable() }: TabProps = $props();

  // The flow of the topic on its brokers, its consumer groups and how it is split: each read at its own pace, a failure leaves the rest.
  let flow = $state.raw<Flow | null>(null);
  let readers = $state.raw<TopicReader[] | null>(null);
  let dist = $state.raw<Distribution | null>(null);
  let config = $state.raw<Record<string, string> | null>(null);
  let schemas = $state.raw<TopicSchema[] | null>(null);
  let schemasFailed = $state(false);
  /** The settings set on the topic itself. */
  let own = $state.raw(new Set<string>());
  let connectors = $state.raw<ConnectorItem[]>([]);
  const flows = new Poll();
  const groups = new Poll();
  const split = new Poll();
  $effect(() => {
    const [c, n, d] = [cluster, name, at];
    void withSchemas;
    const ctrl = new AbortController();
    untrack(() => {
      [flow, readers, dist, config, schemas, schemasFailed] = [null, null, null, null, null, false];
      [own, connectors] = [new Set(), []];
      if (clusters.byId(c)?.connect)
        api
          .connect(c, { topic: n, limit: 20, offset: 0 }, ctrl.signal)
          .then((r) => {
            if (!ctrl.signal.aborted) connectors = r.items ?? [];
          })
          .catch(() => {});
      if (withSchemas)
        api
          .topicSchemas(c, n, ctrl.signal)
          .then((r) => {
            if (!ctrl.signal.aborted) schemas = r.items;
          })
          .catch(() => {
            if (!ctrl.signal.aborted) schemasFailed = true;
          });
      for (const p of [flows, groups, split]) p.reset();
      // Past the crowd of brokers the links go to the racks.
      const crowd = (map?.racks ?? []).reduce((a, r) => a + r.machines.reduce((b, m) => b + m.brokers.length, 0), 0) > CROWD;
      flows.start(async (signal) => {
        const r = await api.flow(c, { topic: n, view: 'physical', ...(crowd ? { middle: 'racks' as const } : {}) }, d, signal);
        if (!signal.aborted) flow = r;
      }, d === undefined);
      groups.start(async (signal) => {
        const r = await api.topicGroups(c, n, d, signal, true);
        if (!signal.aborted) readers = r;
      }, d === undefined, 60_000);
      split.start(async (signal) => {
        const r = await api.distribution(c, n, d, signal);
        if (!signal.aborted) dist = r;
      }, d === undefined, 60_000);
      if (d === undefined)
        api
          .topicConfig(c, n, ctrl.signal)
          .then((r) => {
            if (ctrl.signal.aborted) return;
            config = Object.fromEntries((r.items ?? []).map((i) => [i.key, i.value ?? '']));
            own = new Set((r.items ?? []).filter((i) => i.source === 'DYNAMIC_TOPIC_CONFIG').map((i) => i.key));
          })
          .catch(() => {});
    });
    return () => {
      ctrl.abort();
      for (const p of [flows, groups, split]) p.stop();
    };
  });

  // The notes of the topic: a way at the foot of the column, with their count. An internal topic has none: the server knows none of that name.
  let notes = $state<number | null>(null);
  $effect(() => {
    const [c, n, d] = [cluster, name, at];
    notes = null;
    if (topic.summary.internal) return;
    const ctrl = new AbortController();
    api
      .notesAbout(c, 'topic', n, d, ctrl.signal)
      .then((r) => !ctrl.signal.aborted && (notes = r.notes.length))
      .catch(() => !ctrl.signal.aborted && (notes = -1));
    return () => ctrl.abort();
  });
  $effect(() => {
    voies = topic.summary.internal
      ? undefined
      : [{ href: keep(`${base}/org`, { tab: 'notes', lu: `topic:${name}` }), count: notes === null ? undefined : notes < 0 ? t('group.notes.unread') : notes || t('group.notes.none'), testid: 'desc-notes' }];
    return () => {
      voies = undefined;
    };
  });

  const partitions = $derived(topic.partitions ?? []);
  const racks = $derived(
    (map?.racks ?? []).map((r) => ({ name: r.name || null, brokers: r.machines.flatMap((m) => m.brokers.map((b) => ({ id: b.id, host: m.name }))) })),
  );
  const rackNames = $derived(racks.flatMap((r) => r.name ?? []).sort());
  const held = $derived(new Set(partitions.flatMap((q) => q.replicas)));
  const axis = (key: string) => dist?.axes.find((a) => a.key === key);
  const over = $derived.by(() => {
    const a = axis('replicas_by_broker');
    return new Map((a?.outliers ?? []).map((id) => [Number(id), (a!.values.find((v) => v.id === id)?.value ?? 0) / a!.reference]));
  });
  const hot = $derived(new Set((axis('produced')?.outliers ?? []).map(Number)));
  const away = $derived(new Set(partitions.filter((q) => q.leader !== q.replicas[0]).map((q) => q.id)));
  const lost = $derived(new Set((map?.racks ?? []).flatMap((r) => r.machines.flatMap((m) => m.brokers.filter((b) => b.lost).map((b) => b.id)))));
  const held_by = $derived(
    filled(loads(partitions, racks.flatMap((r) => r.brokers.map((b) => b.id))), (flow?.brokers ?? []).filter((b) => b.kind === 'broker')),
  );
  const flowMade = $derived(flow?.topics?.[0]?.rate_partial ? undefined : flow?.topics?.[0]?.rate);
  // At a date the topic carries no rate of its own: the flow of that date does.
  const made = $derived(at === undefined ? topic.summary.rate : flowMade);
  // No producer counted on an internal topic says nothing: the brokers write it.
  const producers = $derived.by(() => {
    if (!flow || (flow.producers ?? []).some((p) => p.uncounted)) return null;
    const n = (flow.producers ?? []).reduce((a, p) => a + p.count, 0);
    return n === 0 && topic.summary.internal ? null : n;
  });
  const stoppedIn = $derived(new Set((flow?.groups ?? []).filter((g) => g.stopped).map((g) => g.name)));
  const chosen = $derived<TopicChoice>(
    chosenOf(readChoice(router.query.get('lu')), {
      partitions: partitions.map((q) => q.id),
      brokers: racks.flatMap((r) => r.brokers.map((b) => b.id)),
      racks: rackNames,
      readers: (readers ?? []).map((r) => ({ group: r.group, fault: stoppedIn.has(r.group) ? 'stopped' : r.health === 'bad' ? 'late' : undefined, age: r.behind?.age ?? r.behind?.lo })),
      away: [...away],
    }),
  );
  $effect(() => {
    droite = side;
    pied = partitions.length ? foot : undefined;
    return () => {
      droite = pied = undefined;
    };
  });
  const exported = (format: Format, when: number) =>
    snapshotJob({
      cluster,
      view: 'topic-about',
      at: when,
      filters: { topic: name },
      format: format === 'json' ? 'json' : 'csv',
      items: () =>
        partitions.map((q) => ({ partition: q.id, leader: q.leader, place: q.replicas[0], replicas: q.replicas.join(' '), isr: q.isr.join(' '), produced_per_second: q.rate, size: q.size })),
    });
  const sources = $derived(connectors.filter((x) => x.type === 'source'));
  const sinks = $derived(new Map(connectors.flatMap((x) => (x.type === 'sink' && x.group ? [[x.group, x] as const] : []))));
  const connectorHref = (x: ConnectorItem) => keep(`${base}/connect`, { connect: x.connect, connector: x.name });
  const pick = (c: TopicChoice) => router.set({ lu: writeChoice(c) }, false);
  const crowded = $derived(racks.reduce((a, r) => a + r.brokers.length, 0) > CROWD);
  // What goes through each line of the drawing: a broker, or its rack when they are too many.
  function anchorsOf(p: Plan, groups: Seen[][]): Anchor[] {
    const nodes = new Map<string, number>((flow?.brokers ?? []).map((b) => [b.id, b.rate]));
    for (const [id, l] of held_by) nodes.set(`b:${id}`, l.rate ?? 0);
    const reads = (flow?.links ?? []).filter((l) => l.kind === 'read');
    const lines = p.crowd
      ? p.zones.map((z) => ({ node: `r:${z.rack ?? ''}`, left: z.x, right: z.x + z.w, y: z.y + z.h / 2 }))
      : p.zones.flatMap((z) => z.rows.map((r) => ({ node: `b:${r.broker}`, left: r.x, right: r.x + r.w, y: r.y + r.h / 2 })));
    const of = (node: string, l: Seen[]) => reads.filter((k) => k.source === node && l.some((g) => !g.stopped && k.target === `g:${g.group}`)).reduce((a, k) => a + k.rate, 0);
    return lines.map((l) => ({ ...l, written: nodes.get(l.node) ?? 0, reads: groups.map((g) => of(l.node, g)) }));
  }

  const groupsSeen = $derived(readers ? seen(readers, flow?.groups ?? []) : null);
  const late = $derived(!!groupsSeen?.some((g) => g.late));
  const onTime = $derived(!!groupsSeen?.some((g) => !g.late && !g.stopped));

  let wide = $state(0);
  const top = $derived(
    topline({
      detail: topic,
      producers,
      readers: readers?.map((r) => ({ stopped: stoppedIn.has(r.group) })) ?? null,
      brokers: map ? racks.reduce((a, r) => a + r.brokers.length, 0) : null,
      config,
      own,
      at,
      narrow: wide > 0 && wide < 1050,
      words: { t, tn },
    }),
  );
  const items = $derived(
    top.items.map((i) => (i.id === 'team' && topic.summary.team ? { ...i, valeur: `${i.valeur} ↗`, href: keep(`${base}/org`, { tab: 'teams', lu: `team:${topic.summary.team}` }) } : i)),
  );
  const { escape, outside } = again({ narrow: () => null, widen: () => null });
</script>

<svelte:window onkeydown={escape} />

{#snippet ribbon(tone: 'produced' | 'read' | 'bad')}<svg width="26" height="14" viewBox="0 0 26 14" aria-hidden="true"><path d="M0 2c10 0 14 3 26 3v7c-12 0-16-3-26-3z" fill={tint(tone, 'chip')} stroke={tone === 'bad' ? 'var(--bad)' : tone === 'read' ? 'var(--series-2)' : 'var(--series-1)'} stroke-width="0.9" /></svg>{/snippet}
{#snippet produced()}{@render ribbon('produced')}{/snippet}
{#snippet readFlow()}{@render ribbon('read')}{/snippet}
{#snippet lateFlow()}{@render ribbon('bad')}{/snippet}
{#snippet leader()}<svg width="26" height="14" viewBox="0 0 26 14" aria-hidden="true"><rect x="1" y="1" width="24" height="12" rx="4" fill={tint('rackn', 'chip')} stroke="var(--rack-n)" /></svg>{/snippet}
{#snippet copy()}<svg width="24" height="14" viewBox="0 0 24 14" aria-hidden="true"><rect x="1" y="1" width="22" height="12" rx="4" fill="var(--surface)" stroke="var(--rack-n)" /></svg>{/snippet}
{#snippet heavy()}<svg width="24" height="14" viewBox="0 0 24 14" aria-hidden="true"><rect x="1" y="1" width="22" height="12" rx="4" fill={tint('warn', 'chip')} stroke="var(--warn)" stroke-width="2" /></svg>{/snippet}
{#snippet moved()}<svg width="24" height="14" viewBox="0 0 24 14" aria-hidden="true"><rect x="1" y="1" width="22" height="12" rx="4" fill="var(--surface)" stroke="var(--warn)" stroke-width="2" /></svg>{/snippet}

{#snippet side()}
  <Side {cluster} {chosen} {topic} {name} {base} {keep} {at} {racks} {readers} groups={flow?.groups ?? []} made={flowMade} held={held_by} {lost} {connectors} {connectorHref} />
  <Kept {cluster} {name} {base} {keep} {at} now={topic.offsets_at ?? topic.at} summary={topic.summary} {editable} {patch} {notes} />
{/snippet}

{#snippet foot()}
  <ExportButton {cluster} view="topic-about" title={t('tabout.export')} {at} filters={{ topic: name }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exported} />
{/snippet}

{#snippet gauge()}<svg width="18" height="14" viewBox="0 0 18 14" aria-hidden="true"><rect x="0.6" y="7" width="16.8" height="6.4" rx="3" fill={tint('produced', 'bed')} /><rect x="0.6" y="0.6" width="16.8" height="12.8" rx="3.5" fill="none" stroke="var(--rack-n)" /></svg>{/snippet}
{#snippet none()}<svg width="20" height="14" viewBox="0 0 20 14" aria-hidden="true"><rect x="1" y="1" width="18" height="12" rx="4" fill="var(--surface)" stroke="var(--border-strong)" stroke-dasharray="3 3" /></svg>{/snippet}

<div class="figures" data-testid="topic-description"><Indicators testid="topic-about-top" verdict={win ? { ...top.verdict, bulle: t('donnees.flow.instant') } : top.verdict} {items} /></div>
<Card
    testid="topic-about-card"
    plein
    legende={[
      { signe: produced, texte: t('tabout.draw.produced') },
      ...(onTime ? [{ signe: readFlow, texte: t('tabout.draw.read') }] : []),
      ...(late ? [{ signe: lateFlow, texte: t('tabout.draw.key.late') }] : []),
      ...(crowded ? [
        { signe: gauge, texte: t('tabout.racks.key.broker') },
        { signe: none, texte: t('tabout.racks.key.nothing') },
        { signe: heavy, texte: t('tabout.racks.key.heavy') },
      ] : [
      { signe: leader, texte: t(flow?.rack_aware ? 'tabout.draw.key.written' : 'tabout.draw.key.leader') },
      { signe: copy, texte: t('tabout.draw.key.copy') },
      ...(hot.size ? [{ signe: heavy, texte: t('tabout.draw.key.heavy') }] : []),
      ...(away.size ? [{ signe: moved, texte: t('tabout.draw.key.away') }] : []),
      ]),
    ]}
  >
    <DrawDefs />
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="drawing" bind:clientWidth={wide} onclick={outside}>
      <DrawBox label={t('tabout.draw.label')} minH={480} minW={940}>
        {#snippet children(w, h)}
          {@const c = columns(w)}
          {@const box = { x: c.t0, w: c.t1 - c.t0, h }}
          <text class="m" x={c.p0} y="22">{t('tabout.draw.writes')}</text>
          <text class="m" x={c.t0} y="22">{t('tabout.draw.laid')}</text>
          <text class="m" x={c.g0} y="22">{t('tabout.draw.reads')}</text>
          {@const laid = plan({ box, racks, parts: partitions, named: new Set([...hot, ...away]) })}
          {@const foot = h - 10}
          {#if map}
            {@const who = groupsSeen ?? []}
            {@const place = arrange(who.length, who.filter((g) => g.late || g.stopped).length, 36, foot, who.filter((g) => g.stopped).length)}
            {@const held_ = place.boxes.map((_, i) => (place.folded && i === place.boxes.length - 1 ? who.slice(-place.folded) : [who[i]]))}
            {@const anchors = anchorsOf(laid, held_)}
            {@const line = laid.crowd ? 40 : (anchors.length ? laid.zones[0].rows[0].h + 4 : 30)}
            {@const k = scale({ anchors, made: made ?? 0, line, height: foot - 116, card: Math.min(250, ...place.boxes.map((b) => b.h)) })}
            {@const flows_ = ribbons({ anchors, from: { x: c.p1 - 1, y0: withSchemas ? 116 : 36, y1: foot }, groups: place.boxes.map((b) => ({ x: c.g0, y: b.y0 + b.h / 2, h: b.h })), k })}
            <Copies p={laid} {box} name={topic.summary.name} {partitions} replication={partitions.length ? Math.max(...partitions.map((q) => settled(q).length)) : topic.summary.replication}
              brokers={{ all: racks.reduce((a, r) => a + r.brokers.length, 0), on: held.size }} racks={rackNames} loads={held_by} {lost} {over} {hot} {chosen} onpick={pick} compression={config?.['compression.type']} mean={topic.summary.mean_size} />
            <g data-anchor="lisent">
            {#each flows_.read as r (`${r.node} ${r.group}`)}
              {@const slow = held_[r.group].some((g) => g.late)}
              <DrawFlow points={r.points} tint={slow ? 'bad' : 'read'} strong={slow || !late} />
            {/each}
            </g>
            {#if groupsSeen && !onTime && !late}
              {#each anchors.filter((a) => a.written > 0) as a (a.node)}
                <path d="M{a.right} {a.y}h40" style:stroke={who.length ? 'var(--bad)' : 'var(--muted)'} stroke-width="2" stroke-dasharray="5 4" />
                <path d="M{a.right + 42} {a.y - 7}v14" style:stroke={who.length ? 'var(--bad)' : 'var(--muted)'} stroke-width="2.5" stroke-linecap="round" />
              {/each}
            {/if}
            <Readers x={c.g0} w={c.g1 - c.g0} {foot} readers={groupsSeen} plan={place} {made} mean={topic.summary.mean_size} past={at !== undefined} partitions={partitions.length} {sinks} chosen={chosen.kind === 'group' ? chosen.key : null} onpick={(g) => pick({ kind: 'group', key: g })} />
            <g data-anchor="ecrit">{#each flows_.written as r (r.node)}<DrawFlow points={r.points} tint="produced" strong />{/each}</g>
          {/if}
          <Source x={c.p0} w={c.p1 - c.p0} {foot} registry={withSchemas} {schemas} failed={schemasFailed} {producers} written={made} byteRate={topic.summary.bytes_rate}
            age={at === undefined && topic.summary.last_write !== undefined ? Math.max(0, (topic.offsets_at ?? topic.at) - topic.summary.last_write) : undefined} ageOpen={!!topic.summary.last_write_open}
            declared={topic.summary.declared_by} {sources} {connectorHref} past={at !== undefined}
            lastWrite={at === undefined ? topic.summary.last_write : undefined} lastHere={at === undefined && !lastWriteOdd(topic.summary)} schemaHref={keep(`${base}/t/${enc(name)}`, { tab: 'config', view: 'schemas' })} declaredHref={keep(`${base}/connect`, { connect: topic.summary.declared_by })} />
        {/snippet}
      </DrawBox>
    </div>
  </Card>

<style>
  .figures {
    min-width: 0;
  }
  .drawing {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
</style>
