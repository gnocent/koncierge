<script lang="ts">
  // The right column of Before and after: the broker or the machine clicked in the drawing, the list a figure opens, and, when nothing is
  // chosen, the subjects of the verdict and what changed outside the brokers. It reads nothing.
  import Around from '../../components/frame/Around.svelte';
  import Ways from '../../components/frame/Ways.svelte';
  import type { Target, Testids } from '../../lib/around';
  import type { Way } from '../../lib/ways';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import Icon from '../../components/Icon.svelte';
  import type { DiffBroker, DiffFigure, TopologyDiff } from '../../lib/api';
  import { dateTime, num } from '../../lib/format';
  import { t, tnk, type Key } from '../../lib/i18n';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { Picto } from '../../lib/pictos';
  import { enc } from '../../lib/router.svelte';
  import type { Open } from './address';
  import { emptied, exchanged as moved, neighbourMean, outside, type Model } from './model';

  let {
    cluster,
    past,
    diff,
    lines,
    open,
    comings,
    base,
    from,
    to,
    keep,
    onclose,
  }: {
    cluster: string;
    /** The « after » date is not now. */
    past: boolean;
    diff: TopologyDiff;
    lines: Model;
    open: Open | null;
    /** Only topics came and went: those are drawn, not listed here. */
    comings: boolean;
    base: string;
    from: number;
    to: number;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    onclose: () => void;
  } = $props();

  /** Past these, the blocks of the subjects are not repeated: the drawing shows them all. */
  const NAMED = 3;

  // The box of the links speaks of the « after » date, of the « before » one for what has left since.
  const boxDate = (left: boolean) => (left ? from : past ? to : undefined);
  const boxKeep = (date: number | undefined) => (path: string, extra?: Record<string, string | undefined>) => keep(path, date === undefined ? extra : { at: String(date), ...extra });

  const at = (path: string, when: number, extra: Record<string, string> = {}) => keep(`${base}${path}`, { at: String(when), ...extra });
  const figure = (id: number) => diff.figures.find((f) => f.id === id);
  const peer = (id: number) => (id < 0 ? t('compare.flow.none') : t('compare.flow.broker', { id }));
  const rackName = (rack: string) => (rack ? t('compare.rack.title', { name: rack }) : t('compare.rack.unnamed'));
  const partition = (r: { topic: string; partition: number }) => at(`/t/${enc(r.topic)}`, to, { tab: 'activity', view: 'history', partition: String(r.partition) });

  const broker = $derived(open?.kind === 'broker' ? figure(open.id) : undefined);
  const machine = $derived(open?.kind === 'machine' ? open.host : null);
  const list = $derived(open?.kind === 'topics' || open?.kind === 'groups' ? open.kind : null);

  const mute = $derived(diff.figures.filter((f) => f.stale_since !== undefined).slice(0, NAMED));
  const gone = $derived(diff.brokers_left.items ?? []);
  const bare = $derived(emptied(diff).slice(0, NAMED));
  const joined = $derived(diff.brokers_joined.items?.[0]);
  const takers = $derived.by(() => {
    const left = new Set(gone.map((b) => b.id));
    const by = new Map<number, number>();
    for (const m of diff.leads ?? []) if (left.has(m.from) && m.to >= 0) by.set(m.to, (by.get(m.to) ?? 0) + m.count);
    return [...by].sort((a, b) => b[1] - a[1]);
  });

  const topics = $derived(diff.topics_created.total + diff.topics_deleted.total + diff.topic_configs.total + diff.topic_partitions.total);
  const listed = $derived(comings ? diff.topic_configs.total + diff.topic_partitions.total : topics);
  const groups = $derived(diff.groups_created.total + diff.groups_deleted.total + diff.group_states.total);
  const LIMIT = '.throttled.replicas';
  const pairs = (v: string | undefined) => v?.split(',').filter(Boolean).length ?? 0;
  /** The changes of settings, the topics that changed the same keys the same way together. The replication limits are two keys of hundreds of
   *  « partition:broker » pairs: one line with their number, the keys and the pairs in the bubble of the name. */
  const configs = $derived.by(() => {
    const groups = new Map<string, { id: string; limit?: 'set' | 'removed' | 'changed'; replicas: number; rest: string; topics: { name: string; title: string }[] }>();
    for (const c of diff.topic_configs.items ?? []) {
      const limits = c.changes.filter((e) => e.key.endsWith(LIMIT) && e.from !== '*' && e.to !== '*');
      const limit = !limits.length ? undefined : limits.every((e) => !e.from) ? ('set' as const) : limits.every((e) => !e.to) ? ('removed' as const) : ('changed' as const);
      const rest = c.changes.filter((e) => !limits.includes(e)).map((e) => `${e.key} : ${e.from || '—'} → ${e.to || '—'}`).join(' · ');
      const id = `${limits.map((e) => e.key).join()}|${limit}|${rest}`;
      const g = groups.get(id) ?? { id, limit, replicas: 0, rest, topics: [] };
      g.replicas += limits.reduce((n, e) => n + pairs(limit === 'removed' ? e.from : e.to), 0);
      g.topics.push({ name: c.name, title: c.changes.map((e) => `${e.key} : ${e.from || '—'} → ${e.to || '—'}`).join('\n') });
      groups.set(id, g);
    }
    return [...groups.values()];
  });
  const said = (g: (typeof configs)[number]) => [g.limit ? tnk(`comparep.limit.${g.limit}`, g.replicas, { n: num(g.replicas) }) : '', g.rest].filter(Boolean).join(' · ');
  /** A topic or a consumer group that changed: its name, what happened under it. */
  const object = (kind: 't' | 'g', name: string, date: number, what: string): Way => ({ href: at(`/${kind}/${enc(name)}`, date), name, icon: kind === 't' ? 'cylinder' : 'people', under: [{ text: what }] });
  const unlisted = (l: { total: number; items?: unknown[] }) => Math.max(0, l.total - (l.items?.length ?? 0));

  const held = (f: DiffFigure | undefined) => [
    { label: t('comparep.draw.replicas'), before: f?.was ? num(f.was.replicas) : '—', value: f?.is ? num(f.is.replicas) : '—', testid: 'compare-sheet-replicas' },
    { label: t('comparep.draw.leaders'), before: f?.was ? num(f.was.leaders) : '—', value: f?.is ? num(f.is.leaders) : '—', testid: 'compare-sheet-leaders' },
  ];
  const where = (f: DiffBroker) => `${f.host} · ${rackName(f.rack)}`;
  const status = (f: DiffFigure) => t(f.stale_since !== undefined ? 'comparep.detail.mute' : !f.is ? 'compare.sheet.left' : !f.was ? 'compare.sheet.joined' : 'compare.sheet.both');

  const links = (f: DiffFigure): Way[] => [
    ...(f.was ? [{ href: at(`/b/${f.id}`, from), more: t('compare.sheet.brokerBefore'), testid: 'compare-sheet-broker-before' }] : []),
    ...(f.is ? [{ href: at(`/b/${f.id}`, to), more: t('compare.sheet.brokerAfter'), testid: 'compare-sheet-broker-after' }] : []),
    { href: keep(`${base}/moves`), testid: 'compare-sheet-moves' },
  ];

  /** The machine of a line: what its brokers hold at both dates. */
  const machineOf = (host: string) => {
    const l = lines.racks.flatMap((r) => r.lines.flatMap((x) => x.rest ?? [x])).find((x) => x.host === host);
    if (!l) return null;
    const mean = neighbourMean(lines, host);
    return {
      line: l,
      rows: [
        { label: t('comparep.detail.rack'), value: l.rack || t('compare.rack.unnamed') },
        { label: t('comparep.detail.brokers'), value: l.brokers.join(', '), whole: true },
        { label: t('comparep.draw.replicas'), before: l.was ? num(l.was.replicas) : '—', value: l.is ? num(l.is.replicas) : '—' },
        { label: t('comparep.draw.leaders'), before: l.was ? num(l.was.leaders) : '—', value: l.is ? num(l.is.leaders) : '—' },
        ...(mean === null ? [] : [{ label: t('comparep.detail.neighbours'), value: t('comparep.detail.mean', { n: num(mean) }) }]),
      ],
      links: l.brokers.map((id) => ({ href: at(`/b/${id}`, l.is ? to : from) })),
    };
  };
</script>

{#snippet box(target: Target, left: boolean, testids?: Testids)}
  {@const date = boxDate(left)}
  <Around {cluster} {target} keep={boxKeep(date)} at={date} {testids} />
{/snippet}

{#snippet head(p: Picto, text: string)}
  <h4><DrawPicto name={p} x={0} y={0} size={18} />{text}</h4>
{/snippet}

{#snippet close()}
  <button type="button" class="close" aria-label={t('phys.sheet.close')} onclick={onclose} data-testid="compare-sheet-close"><Icon name="cross" size={16} /></button>
{/snippet}

{#snippet exchanged(f: DiffFigure)}
  {@const into = (diff.moves ?? []).filter((m) => m.to === f.id)}
  {@const out = (diff.moves ?? []).filter((m) => m.from === f.id)}
  {@const sum = moved(diff.moves, f.id)}
  {#if into.length}
    <h5>{t('compare.sheet.received', { n: num(sum.received) })}</h5>
    <ul data-testid="compare-sheet-received">{#each into as m (m.from)}<li>{t('compare.sheet.from', { n: num(m.count), who: peer(m.from) })}</li>{/each}</ul>
  {/if}
  {#if out.length}
    <h5>{t('compare.sheet.ceded', { n: num(sum.ceded) })}</h5>
    <ul data-testid="compare-sheet-ceded">{#each out as m (m.to)}<li>{t('compare.sheet.to', { n: num(m.count), who: peer(m.to) })}</li>{/each}</ul>
  {/if}
  {#each (diff.losses ?? []).filter((l) => l.id === f.id) as l (l.id)}
    <p class="bad" data-testid="compare-sheet-lost">{t('compare.sheet.lost', { replicas: num(l.replicas), leaders: num(l.leaders), offline: num(l.offline), under: num(l.under_min) })}</p>
    {@render lost(l)}
  {/each}
{/snippet}

{#snippet lost(l: NonNullable<TopologyDiff['losses']>[number])}
  <Ways ways={(l.lost.items ?? []).map((r) => ({ href: partition(r), name: `${r.topic}/${r.partition}`, icon: 'copies', more: r.leader ? t('topic.legend.leader') : undefined, under: [{ text: `ISR ${r.isr?.join(', ') || '—'}` }] }))} />
  {#if unlisted(l.lost)}<p class="muted">{t('events.others', { n: num(unlisted(l.lost)) })}</p>{/if}
{/snippet}

{#snippet topicList(all: boolean)}
  <div data-testid={list ? 'compare-sheet-list' : undefined}>
    <Ways
      ways={[
        ...(all ? (diff.topics_created.items ?? []).map((n) => object('t', n, to, t('event.topic_created'))) : []),
        ...(all ? (diff.topics_deleted.items ?? []).map((n) => object('t', n, from, t('event.topic_deleted'))) : []),
        ...(diff.topic_partitions.items ?? []).map((c) => object('t', c.name, to, `${t('event.partitions_added')} : ${c.from} → ${c.to}`)),
        ...configs.filter((g) => g.topics.length === 1).map((g) => ({ ...object('t', g.topics[0].name, to, said(g)), title: g.topics[0].title })),
      ]}
    />
    {#each configs.filter((g) => g.topics.length > 1) as g (g.id)}
      <p class="shared">{said(g)}</p>
      <Ways ways={g.topics.map((x): Way => ({ href: at(`/t/${enc(x.name)}`, to), name: x.name, icon: 'cylinder', title: x.title }))} />
    {/each}
  </div>
{/snippet}

{#snippet groupList()}
  <div data-testid={list ? 'compare-sheet-list' : undefined}>
    <Ways
      ways={[
        ...(diff.groups_created.items ?? []).map((n) => object('g', n, to, t('event.group_created'))),
        ...(diff.groups_deleted.items ?? []).map((n) => object('g', n, from, t('event.group_deleted'))),
        ...(diff.group_states.items ?? []).map((x) => object('g', x.name, to, `${x.from} → ${x.to}`)),
      ]}
    />
  </div>
{/snippet}

<div class="column">
  {#if broker}
    <div class="sheet" data-testid="compare-sheet">
      {@render close()}
      <ObjectDetail icon="broker" title={t('broker.title', { id: broker.id })} sub={where(broker)} rows={held(broker)} links={links(broker)}>
        {#snippet children()}<p class="status" class:bad={!broker.is} data-testid="compare-sheet-status">{status(broker)}</p>{/snippet}
        {#snippet below()}{@render exchanged(broker)}{/snippet}
      </ObjectDetail>
      {@render box({ kind: 'broker', ids: [broker.id] }, !broker.is, { eventsTestid: 'compare-sheet-events' })}
    </div>
  {:else if machine !== null && machineOf(machine)}
    {@const m = machineOf(machine)!}
    <div class="sheet" data-testid="compare-sheet">
      {@render close()}
      <ObjectDetail icon="machine" title={machine} rows={m.rows} links={[]} />
      {@render box({ kind: 'machine', name: machine, ids: m.line.brokers }, !m.line.is)}
    </div>
  {:else if list}
    <div class="sheet" data-testid="compare-sheet">
      {@render close()}
      {@render head(list === 'topics' ? 'messages' : 'people', t(list === 'topics' ? 'compare.sheet.topics' : 'compare.sheet.groups'))}
      {#if list === 'topics'}{@render topicList(true)}{:else}{@render groupList()}{/if}
      <p class="other"><a class="act" href={keep(`${base}/compare`, { open: list === 'topics' ? 'groups' : 'topics' })} data-testid="compare-sheet-other">{t((list === 'topics' ? 'compare.sheet.groups' : 'compare.sheet.topics') as Key)}</a></p>
      <Ways ways={[{ href: keep(`${base}/events`) }]} />
    </div>
  {:else}
    {#each mute as f (f.id)}
      <ObjectDetail
        icon="broker"
        title={t('broker.title', { id: f.id })}
        sub={t('comparep.detail.mute')}
        rows={[...held(f).map((r) => ({ label: r.label, value: r.value })), { label: t('comparep.detail.valuesAt'), value: dateTime(f.values_at ?? f.stale_since), whole: true }]}
        links={[{ href: keep(`${base}/b/${f.id}`) }]}
      />
    {/each}

    {#if takers.length}
      <section>
        {@render head('crown', t('comparep.detail.ledBy'))}
        <dl data-testid="compare-led-by">{#each takers as [id, n] (id)}<dt>{t('broker.title', { id })}</dt><dd>+{num(n)}</dd>{/each}</dl>
      </section>
    {/if}
    {#if gone.length}
      <Ways ways={gone.slice(0, NAMED).map((b) => ({ href: at(`/b/${b.id}`, from), more: t('compare.sheet.brokerBefore') }))} />
    {/if}

    {#if diff.losses?.length}
      <section data-testid="compare-losses">
        {@render head('caution', t('compare.losses'))}
        {#each diff.losses as l (l.id)}
          <details>
            <summary data-testid={`compare-loss-${l.id}`}>
              <b>{t('broker.title', { id: l.id })}</b>
              <span class="muted">{l.host}{l.rack ? ` · ${l.rack}` : ''}</span>
              · {t('compare.lossLine', { replicas: num(l.replicas), leaders: num(l.leaders) })}
              {#if l.offline}<span class="tag bad">{t('compare.offline', { n: num(l.offline) })}</span>{/if}
              {#if l.under_min}<span class="tag warn">{t('compare.underMin', { n: num(l.under_min) })}</span>{/if}
            </summary>
            <Ways ways={[{ href: at(`/b/${l.id}`, from), more: t('compare.sheet.brokerBefore') }]} />
            {@render lost(l)}
          </details>
        {/each}
      </section>
    {/if}

    {#each bare as e (e.id)}
      <ObjectDetail icon="broker" title={t('broker.title', { id: e.id })} rows={held(figure(e.id)).map((r) => ({ ...r, testid: undefined }))} links={[{ href: at(`/b/${e.id}`, to) }]} />
    {/each}

    {#if joined && !gone.length}
      {#if lines.crowd && machineOf(joined.host)}
        {@const m = machineOf(joined.host)!}
        <ObjectDetail icon="machine" title={joined.host} rows={m.rows} links={m.links} />
      {:else}
        <ObjectDetail icon="broker" title={t('broker.title', { id: joined.id })} sub={where(joined)} rows={held(figure(joined.id)).map((r) => ({ ...r, testid: undefined }))} links={[{ href: at(`/b/${joined.id}`, to) }]} />
      {/if}
    {/if}

    {#if lines.crowd}
      <section data-testid="compare-outside">
        <h4>{t('comparep.detail.outside')}</h4>
        <dl>{#each outside(diff) as r (r.id)}<dt>{t(`comparep.detail.outside.${r.id}` as Key)}</dt><dd>{num(r.n)}</dd>{/each}</dl>
        <Ways ways={[{ href: keep(`${base}/events`) }]} />
      </section>
    {/if}

    {#if listed}
      <section data-testid={comings ? 'compare-topics-changed' : 'compare-topics'}>
        {#if lines.crowd}
          <details>
            <summary>{t('org.topics')}</summary>
            {@render topicList(!comings)}
          </details>
        {:else}
          {@render head('messages', t('org.topics'))}
          {@render topicList(!comings)}
        {/if}
      </section>
    {/if}
    {#if groups}
      <section data-testid="compare-groups">
        {#if lines.crowd}
          <details>
            <summary>{t('org.groups')}</summary>
            {@render groupList()}
          </details>
        {:else}
          {@render head('people', t('org.groups'))}
          {@render groupList()}
        {/if}
      </section>
    {/if}
  {/if}
  <p class="muted note" data-testid="compare-read-at">{t('compare.note', { from: dateTime(diff.from_at ?? from, true), to: dateTime(diff.to_at ?? to, true) })}</p>
</div>

<style>
  .column {
    display: flex;
    flex-direction: column;
    gap: var(--s4);
    min-width: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .sheet {
    position: relative;
  }
  .close {
    position: absolute;
    top: 0;
    right: 0;
    border: 0;
    background: transparent;
    color: inherit;
    cursor: pointer;
  }
  .sheet :global(h4) {
    padding-right: var(--s5);
  }
  h4 {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s2);
    font-size: var(--t3);
    font-weight: 600;
  }
  h5 {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
  }
  li {
    padding: var(--s1) 0;
    border-top: 1px solid var(--border);
  }
  dl {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: var(--s1) var(--s2);
    margin: 0;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
  }
  details {
    font-size: var(--t1);
    margin-bottom: var(--s1);
  }
  .status {
    margin: 0 0 var(--s2);
    font-weight: 600;
  }
  .bad {
    color: var(--bad-ink);
  }
  .tag {
    display: inline-block;
    padding: 0 var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .tag.bad {
    border-color: var(--bad);
    color: var(--bad-ink);
  }
  .tag.warn {
    border-color: var(--warn);
    color: var(--warn-ink);
  }
  .shared {
    margin: var(--s2) 0 var(--s1);
    color: var(--muted);
  }
  .other {
    margin: var(--s2) 0;
  }
  p {
    margin: var(--s1) 0 0;
  }
  .note {
    font-size: var(--t1);
  }
</style>
