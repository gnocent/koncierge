<script lang="ts">
  // The links of one object (see lib/around.ts): itself, the lists filtered on it with their first lines, then its other views,
  // two a line. It reads what the page does not hand to it: live, again and again at the pace of the pages, the last answer
  // staying until the next; at a past date, once.
  import { untrack } from 'svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import See from './See.svelte';
  import { aboutAny, onParam, type Alerted } from '../../lib/alertsOn';
  import { alertsOf, around, EVERY, groupLines, heard, topicKnown, type Cell, type Known, type Target, type Testids } from '../../lib/around';
  import { api } from '../../lib/api';
  import { groupsWay } from '../../pages/broker/description/floor';
  import { clusters } from '../../lib/clusters.svelte';
  import { toFoot } from '../../lib/foot';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { num } from '../../lib/format';
  import { span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { enc, router } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import { arrival, type Way } from '../../lib/ways';

  /** The consumer groups of a topic whose alerts are asked by name: an address has a length. */
  const ASKED = 60;
  const COUNTS_MS = 60_000;

  let { cluster, target, keep, at, known, unread, titled = false, heading, testids, extra = [] }: {
    cluster: string;
    target: Target;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    at: number | undefined;
    /** What the page already holds: nothing is read then. */
    known?: Known;
    /** The server says that nothing reads this topic. */
    unread?: boolean;
    /** At the foot of the column of a page of the object. */
    titled?: boolean;
    /** Which object the box is about, where the column shows two of a kind. */
    heading?: string;
    testids?: Testids;
    /** The other ways out of the column: they join the box. */
    extra?: Way[];
  } = $props();

  // A list of consumer groups is already a line of the box. A short way takes a cell, one with more to say a line.
  const others = $derived(extra.filter((w) => target.kind === 'topic' || target.kind === 'group' || !(w.testid === 'broker-to-topology' || w.href?.includes('tab=groups'))));
  const short = (w: Way) => !w.under && !w.more && !w.onclick && (w.name ?? arrival(w.href!, router.path, t).name).length <= 10;
  const rows = $derived(others.filter((w) => !short(w)));
  const small = $derived(others.filter(short));

  const key = $derived(`${cluster}|${target.kind}|${'ids' in target ? target.ids.join(',') : target.kind === 'connector' ? `${target.connect}/${target.name}` : target.name}|${at ?? ''}`);
  const handed = $derived(!!known);
  // How many topics and consumer groups an object has moves little: read less often than the delays of a topic or of a consumer group.
  const counts = $derived(target.kind !== 'topic' && target.kind !== 'group');
  let read = $state.raw<{ of: string; known: Known }>({ of: '', known: {} });
  const poll = new Poll();
  $effect(() => {
    // The key tells one box from another: nothing is read back out of it, a name may hold any sign.
    const [of, c, date] = [key, cluster, at];
    void counts;
    if (handed) return;
    untrack(() => {
      poll.reset();
      poll.start(async (signal) => {
        try {
          const k = await reading(c, date, signal);
          if (!signal.aborted) read = { of, known: k };
        } catch (e) {
          // A refused or failed first reading leaves the links without their counts; a later one keeps the last answer.
          if (!signal.aborted && read.of !== of) read = { of, known: {} };
          throw e;
        }
      }, date === undefined, counts ? COUNTS_MS : undefined);
    });
    return () => poll.stop();
  });
  async function reading(c: string, date: number | undefined, s: AbortSignal): Promise<Known> {
    const of = $state.snapshot(target) as Target;
    if (of.kind === 'topic') {
      const readers = await api.topicGroups(c, of.name, date, s);
      return topicKnown(readers, async () => (unread ? 'no_reader' : (await api.topic(c, of.name, date, s)).summary.state));
    }
    if (of.kind === 'group') {
      const g = await api.group(c, of.name, date, s, undefined, 1);
      return { lines: groupLines(g), share: g.summary.type === 'share' };
    }
    if (of.kind === 'host' || of.kind === 'connector' || of.kind === 'subject') return {};
    if (of.kind === 'app') return { topics: (await api.shortTopics(c, { group: of.name, ...EVERY, limit: 1, offset: 0, at: date } as Parameters<typeof api.shortTopics>[1], s)).total };
    // The lists that the lines of the box open, one line of each: what they count.
    const on = of.kind === 'family' ? { family: of.name } : of.kind === 'team' ? { team: of.name } : { broker: of.ids.join(',') };
    const readers = of.kind === 'family' ? { topic_family: of.name } : on;
    const [topics, groups] = await Promise.all([
      api.shortTopics(c, { ...on, ...EVERY, limit: 1, offset: 0, at: date } as Parameters<typeof api.shortTopics>[1], s),
      api.groups(c, { ...readers, limit: 1, offset: 0, at: date } as Parameters<typeof api.groups>[1], s),
    ]);
    return { topics: topics.total, groups: groups.total, behind: groups.counts?.late, groupsPartial: groups.groups_partial };
  }

  // The alerts that sound now on this object, read with the same pace. An answer names only the first objects of an alert: the
  // server is told those of the box, a topic with the consumer groups that read it, and marks the alerts that are about them.
  const readers = $derived(target.kind === 'topic' ? ((known ?? read.known).lines ?? []).slice(0, ASKED).map((l) => l.name) : []);
  const asked = $derived(onParam(alertsOf(target, readers)));
  let sounding = $state.raw<Alerted[]>([]);
  let soundingOf = '';
  const alarms = new Poll();
  $effect(() => {
    const [of, c, date, on] = [key, cluster, at, asked];
    // The same object, its consumer groups now known: the last answer stays until the next.
    if (soundingOf !== of) [soundingOf, sounding] = [of, []];
    if (date !== undefined || !on) return;
    untrack(() => {
      alarms.reset();
      alarms.start(async (signal) => {
        const r = await api.alerts(c, signal, on);
        if (!signal.aborted) sounding = r.items ?? [];
      }, true);
    });
    return () => alarms.stop();
  });
  // Those of a topic are its own and those of its consumer groups: the same as the screen that the link opens.
  const alerting = $derived(readers.filter((name) => sounding.some((a) => aboutAny(a, [{ kind: 'group', name }]))));
  const alerts = $derived(heard(sounding, alertsOf(target, alerting)));

  // A topic with a schema leads to it: asked once per topic, never on a cluster without a registry.
  let schema = $state('');
  $effect(() => {
    const of = target.kind === 'topic' ? `${cluster}|${target.name}` : '';
    if (!of || titled || (target.kind === 'topic' && target.subject) || !clusters.byId(cluster)?.schema_registry) return;
    const [c, n] = of.split('|');
    const stop = new AbortController();
    void api.topicSchemas(c, n, stop.signal).then(
      (r) => !stop.signal.aborted && (schema = (r.items ?? []).length ? of : ''),
      () => {},
    );
    return () => stop.abort();
  });
  const schemaHref = $derived(target.kind === 'topic' && schema === `${cluster}|${target.name}` ? keep(`/c/${enc(cluster)}/t/${enc(target.name)}`, { tab: 'config', view: 'schemas' }) : undefined);

  const waiting = $derived(!handed && read.of !== key);
  const said = $derived.by(() => {
    const have = known ?? (waiting ? {} : read.known);
    return around(target, { base: `/c/${enc(cluster)}`, keep, here: router.path, known: { ...have, unread: unread || have.unread, closed: !clusters.readsMasking(cluster), alerts, alerting }, testids });
  });
  const grey = $derived(waiting && (target.kind === 'topic' || target.kind === 'group'));

  const NAMES: Partial<Record<Cell, 'around.lag' | 'around.members' | 'around.access'>> = { lag: 'around.lag', members: 'around.members', access: 'around.access' };
  const itself = $derived(target.kind === 'app' ? { name: t('around.app') } : target.kind === 'subject' ? { name: t('around.subject') } : {});
  const title = $derived(t(`around.title.${target.kind === 'topic' && target.subject ? 'subject' : target.kind}`));
  const empty = $derived(!said.self && !said.subject && !said.brokers && !said.lists.length && !said.cells.length && !others.length);
  const word = (key: Cell, href: string) => (NAMES[key] ? t(NAMES[key]!) : arrival(href, router.path, t).name);
  const picture = (key: Cell, href: string) => (key === 'flow' ? 'flow' : key === 'lag' ? 'hourglass' : key === 'members' ? 'people' : key === 'access' ? 'shield' : arrival(href, router.path, t).icon);

  let width = $state(0);
  const font = () => getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  /** A name is cut only past what its delay and the arrow leave of the line: two margins, two gaps, the border. */
  const fit = (name: string, late: string, strong: boolean) =>
    width ? fitMiddle(name, width - 2 - 16 - 8 - textWidth(late, `${strong ? 600 : 400} 12px ${font()}`) - textWidth('↗', `12px ${font()}`), `12px ${font()}`) : name;
</script>

<!-- The box moves to the foot of the column (toFoot): hiding its wrapper would not hide it, an empty one is not drawn. -->
<div hidden={empty}>
{#if !empty}
<div class="around" data-testid="around" bind:clientWidth={width} use:toFoot>
  {#if titled || heading}<h5>{heading ?? title}</h5>{/if}
  <div class="box" data-ways aria-busy={waiting}>
    {#if said.subject}<See {...said.subject} name={t('around.subject')} icon="schema" row />{/if}
    {#if said.self}<See {...said.self} {...itself} row />{/if}
    {#if said.brokers}
      <div class="brokers">
        <span>{t('around.brokers')}</span>
        {#each said.brokers as b (b.id)}<a data-go href={b.href}>{b.id}</a>{/each}
        {#if said.moreBrokers}<em>+ {num(said.moreBrokers)}</em>{/if}
      </div>
    {/if}
    {#each said.lists as l, i (i)}
      <div class="list">
        {#if l.unread}
          <span class="line none"><CurveIcon name="people" size={16} />{t('around.unread')}</span>
        {:else if !l.headless}
          <See {...l.way} name={l.partial ? groupsWay(l.way.count as number, true, { t, tn, num }) : undefined} count={l.partial ? undefined : l.way.count} under={l.behind ? [{ text: t('around.behind', { n: num(l.behind) }), tone: 'bad' }] : undefined} row />
        {/if}
        {#if grey}
          <span class="line ghost"><i></i></span><span class="line ghost"><i></i></span>
        {:else}
          {#each l.lines as x (x.name)}
            {@const late = x.plain ? '' : x.tone ? (x.late === undefined ? t('around.late') : span(x.late / 1000)) : x.upToDate ? t('around.upToDate') : x.lag && x.late !== undefined ? span(x.late / 1000) : '–'}
            {@const who = fit(x.name, late, !!x.tone)}
            <a class="line" data-go href={x.href} use:tip={[who === x.name ? '' : x.name, x.note].filter(Boolean).join(' · ')}><span class="who">{who}</span><span class="late {x.tone ?? ''}">{late}</span><span class="go" aria-hidden="true">↗</span></a>
          {/each}
          {#if l.more}<a class="line more" data-go href={l.way.href}>{tn('around.more', l.more)}</a>{/if}
        {/if}
      </div>
    {/each}
    <div class="grid">
      {#each said.cells as c (c.key)}
        <a data-go data-way href={c.href} data-testid={c.testid}><CurveIcon name={picture(c.key, c.href)} size={16} /><b>{word(c.key, c.href)}</b>{#if c.count !== undefined}<span class="n">{c.count}</span>{/if}</a>
      {/each}
      {#if schemaHref}
        <a data-go data-way href={schemaHref}><CurveIcon name="schema" size={16} /><b>{t('tab.schemas')}</b></a>
      {/if}
      {#each small as w, i (i)}
        <a data-go data-way href={w.href} data-testid={w.testid}><CurveIcon name={w.icon ?? arrival(w.href!, router.path, t).icon} size={16} /><b>{w.name ?? arrival(w.href!, router.path, t).name}</b>{#if w.count !== undefined && w.count !== t('group.notes.none')}<span class="n quiet">{w.count}</span>{/if}</a>
      {/each}
    </div>
    {#each rows as w, i (i)}<See {...w} row />{/each}
  </div>
</div>
{/if}
</div>

<style>
  .around {
    align-self: stretch;
    min-width: 0;
    font-size: var(--t2);
    font-weight: 400;
  }
  h5 {
    margin: 0 0 var(--s1);
    color: var(--muted);
    font-size: var(--t1);
    font-weight: 400;
  }
  .box {
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    overflow: hidden;
  }
  .box > :global(* + *) {
    border-top: 1px solid var(--border);
  }
  a {
    color: var(--text);
    text-decoration: none;
  }
  a:hover {
    background: var(--accent-soft);
    text-decoration: none;
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--s1);
    height: 24px;
    padding: 0 var(--s2);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .who {
    flex: 1;
    min-width: 0;
    overflow: hidden;
  }
  .late {
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .late.bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .late.warn {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .more,
  .go {
    color: var(--muted);
  }
  .none {
    gap: var(--s1);
    height: 28px;
    padding-left: var(--s2);
    color: var(--muted);
  }
  .none :global(svg) {
    filter: grayscale(1);
    opacity: 0.6;
  }
  .n.quiet {
    color: var(--muted);
    font-weight: 400;
  }
  .ghost i {
    width: 70%;
    height: 8px;
    border-radius: var(--r1);
    background: var(--border);
  }
  .brokers {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    min-height: 28px;
    padding: 0 var(--s2);
  }
  .brokers span {
    margin-right: var(--s1);
    font-weight: 600;
  }
  .brokers a {
    min-width: 22px;
    padding: 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    line-height: 18px;
    text-align: center;
    font-variant-numeric: tabular-nums;
  }
  .brokers em {
    color: var(--muted);
    font-style: normal;
  }
  .grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
  }
  .grid a {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
    height: 28px;
    padding: 0 var(--s1);
  }
  .grid a:nth-child(even) {
    border-left: 1px solid var(--border);
  }
  .grid a:nth-child(n + 3) {
    border-top: 1px solid var(--border);
  }
  .grid a:hover {
    background: var(--accent-soft);
  }
  .grid a:last-child:nth-child(odd) {
    grid-column: 1 / -1;
  }
  .grid b {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 600;
  }
  .n {
    margin-left: auto;
    color: var(--bad-ink);
    font-weight: 600;
  }
  @media (max-width: 800px) {
    .line,
    .grid a {
      height: 40px;
    }
  }
</style>
