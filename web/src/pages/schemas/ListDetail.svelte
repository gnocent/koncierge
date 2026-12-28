<script lang="ts">
  // Under « Que faire ? » of the list: the subject chosen, or for a crowd where nothing is chosen the ways to those that want care.
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { api } from '../../lib/api';
  import type { SchemaItem, SchemaPage } from '../../lib/api/ecosystem';
  import type { SchemaHistory, SchemaUsage } from '../../lib/api/schemas';
  import { timeOfDay } from '../../lib/format';
  import { count, DASH } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { href, router } from '../../lib/router.svelte';
  import { topicOf } from './fields';
  import { split } from './Tiles.svelte';
  import Box from './Box.svelte';
  import SubjectMenu from './SubjectMenu.svelte';
  import { dateSaid, TYPE_WORDS } from './top';

  let { cluster, base, page, item, reread, at }: {
    cluster: string;
    at: number | undefined;
    base: string;
    page: SchemaPage;
    /** Absent: nothing is chosen in a crowd. */
    item?: SchemaItem;
    /** Reading the registry again, offered while it does not answer. */
    reread: { run: () => void; shut?: string; failed: boolean };
  } = $props();

  const time = (ms: number | undefined) => (ms ? timeOfDay(ms) : DASH);
  const registry = $derived([
    { label: t('sch.cut.lastRead'), value: time(page.read_at) },
    { label: t('sch.cut.tries'), value: page.failed_tries ?? DASH, tone: page.failed_tries ? ('bad' as const) : undefined },
    { label: t('sch.cut.next'), value: time(page.next_try_at) },
    { label: t('sch.cut.address'), value: page.addresses?.[0] ?? DASH },
  ]);

  let usage = $state.raw<SchemaUsage | undefined>(undefined);
  const subject = $derived(page.stale_since ? undefined : item?.subject);
  $effect(() => {
    const [c, s] = [cluster, subject];
    usage = undefined;
    if (!s) return;
    const stop = new AbortController();
    api.schemaUsage(c, s, stop.signal).then((u) => (usage = u), () => {});
    return () => stop.abort();
  });

  // The list does not say how well a date is known: the history of the chosen subject does.
  let history = $state.raw<SchemaHistory | undefined>(undefined);
  $effect(() => {
    const [c, s] = [cluster, subject];
    history = undefined;
    if (!s) return;
    const stop = new AbortController();
    api.schemaHistory(c, s, stop.signal).then((h) => (history = h), () => {});
    return () => stop.abort();
  });
  const registered = $derived.by(() => {
    const c = history?.changes.find((c) => c.kind === 'registered' && c.version === item?.version);
    return c?.at_ms && c.precision !== 'unknown' ? dateSaid({ at: c.at_ms, lo: c.lo_ms, bounded: c.precision === 'bounded' }, { t, tn }) : undefined;
  });

  const groups = $derived(usage && !usage.no_topic && usage.topics.length ? new Set(usage.topics.flatMap((x) => x.readers.map((r) => r.group))).size : undefined);

  const rows = $derived.by(() => {
    const it = item;
    if (!it) return [];
    const level = it.own ?? it.level ?? page.global_level;
    const topic = topicOf(it.subject);
    return [
      { label: t('sch.detail.version'), value: it.version && it.id ? t('sch.detail.versionId', { v: it.version, id: it.id }) : DASH },
      { label: t('sch.detail.registered'), value: registered ?? DASH, title: registered ? undefined : t('sch.top.unmeasured'), whole: true },
      { label: t('sch.detail.type'), value: it.type ? TYPE_WORDS[it.type] : DASH },
      { label: t('sch.detail.level'), value: level ? t(it.own ? 'sch.detail.levelOwn' : 'sch.detail.levelInherited', { level }) : DASH, tone: level === 'NONE' ? ('warn' as const) : undefined },
      it.no_topic === 'topic_absent'
        ? { label: t('sch.detail.topic'), value: t('sch.detail.absent', { topic }), tone: 'warn' as const }
        : { label: t('sch.detail.readBy'), value: groups === undefined ? DASH : tn('sch.top.groups', groups, { n: count(groups) }), title: groups === undefined ? t('sch.top.unmeasured') : undefined },
    ];
  });

  // What the list shows goes along: the way back returns to it.
  const kept = $derived(Object.fromEntries(['q', 'type', 'level', 'only', 'offset', 'as', 'sort', 'win'].flatMap((k) => (router.query.get(k) ? [[k, router.query.get(k)!]] : []))));
  const actions = $derived(item ? [{ text: t('sch.detail.open'), onclick: () => router.go(href(`${base}/schemas`, { ...kept, subject: item.subject, view: 'diff' })), testid: 'schema-detail-open' }] : []);

  const open = $derived(page.summary?.no_control ?? 0);
  const orphans = $derived(page.summary?.topic_absent ?? 0);
</script>

{#if page.stale_since}
  <ObjectDetail
    icon="schema"
    title={t('sch.cut.registry')}
    rows={registry}
    actions={[{ text: t('sch.cut.reread'), onclick: reread.run, shut: reread.shut, testid: 'schemas-reread-side' }]}
    links={[{ href: href('/settings', { section: 'clusters' }) }]}
  />
  {#if reread.failed}<p class="failed" data-testid="schemas-refresh-failed">{t('sreg.refresh.failed')}</p>{/if}
{:else if item}
  <ObjectDetail icon="schema" title={split(item).name} {rows} links={[]} {actions} />
  <SubjectMenu subject={item.subject} {base} topic={usage?.no_topic ? undefined : usage?.topics[0]?.name} />
  <Box {cluster} {at} subject={item.subject} {usage} query={kept} />
{:else}
  <p class="ways">
    {#if open}<a class="act" href={href(`${base}/schemas`, { level: 'NONE', as: 'table' })}>{t('sch.detail.seeThese')}</a>{/if}
    {#if orphans}<a class="act" href={href(`${base}/schemas`, { only: 'topic_absent', as: 'table' })}>{tn('sch.detail.orphans', orphans, { n: count(orphans) })}</a>{/if}
  </p>
{/if}

<style>
  .failed {
    margin: var(--s2) 0 0;
    color: var(--muted);
    font-size: var(--t1);
  }
  .ways {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin: 0;
    font-weight: 600;
  }
</style>
