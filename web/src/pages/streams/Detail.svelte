<script lang="ts">
  // The right column of the list: the application chosen, or the topics that no application uses any more.
  import Around from '../../components/frame/Around.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import type { StreamItem, StreamOrphans } from '../../lib/api/ecosystem';
  import { bytes, fullRate, shortDate } from '../../lib/format';
  import { keepsUp } from '../../lib/groupFacts';
  import { count, DASH } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { recoveryShare } from '../../lib/streams';
  import { backRange } from '../../lib/streamsBack';
  import { keptWhy, wrongs } from './facts';
  import { instancesOf } from './instances';

  let {
    app,
    orphans,
    cluster,
    base,
    keep,
    at,
    now,
  }: {
    /** Null: the forgotten topics are shown. */
    app: StreamItem | null;
    orphans: StreamOrphans | null | undefined;
    cluster: string;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    at: number | undefined;
    /** The date of the view, in seconds. */
    now: number;
  } = $props();

  const found = $derived(app ? wrongs(app, now, { t, tn }) : []);

  const rows = $derived.by(() => {
    const a = app;
    if (!a) return [];
    const i = instancesOf(a);
    const stopped = a.state === 'Empty' || a.state === 'Dead';
    const share = recoveryShare(a);
    const slow = keepsUp(a.read, a.produced) === false;
    return [
      {
        label: t('slist.detail.instances'),
        value: i.here === null ? DASH : i.before !== null ? t('slist.inst.of', { n: i.here, m: i.before }) : !i.here ? t('slist.inst.none') : String(i.here),
        tone: i.here === 0 ? ('bad' as const) : i.before !== null && !i.old ? ('warn' as const) : undefined,
      },
      { label: t('slist.detail.state'), value: a.state ? t(`group.state.${a.state}` as Parameters<typeof t>[0]) : DASH },
      {
        label: t('slist.detail.reads'),
        value: stopped ? t('slist.detail.reads.none') : a.read === null || a.produced === null ? DASH : t('slist.detail.reads.of', { read: fullRate(a.read), produced: fullRate(a.produced) }),
        tone: stopped || slow ? ('bad' as const) : undefined,
        title: t('slist.detail.reads.help'),
      },
      { label: t('slist.detail.steps'), value: a.steps.length ? t('slist.detail.steps.min', { n: a.steps.length }) : DASH },
      { label: t('slist.detail.kept'), value: a.kept_total != null ? bytes(a.kept_total) : [DASH, keptWhy(a, { t, tn })].filter(Boolean).join(' '), title: keptWhy(a, { t, tn }), whole: a.kept_total == null },
      // Nothing comes back to a stopped application, and nothing is estimated at a date.
      ...(stopped || at !== undefined
        ? []
        : [{ label: t('slist.detail.back'), value: share !== undefined ? `${Math.round(share * 100)} %` : a.back ? backRange(a.back, t('streams.back.to')) : t('streams.back.unknown') }]),
      { label: t('slist.detail.known'), value: t(a.confidence === 'certain' ? 'slist.detail.certain' : 'slist.detail.probable'), title: t(`streams.conf.${a.confidence}.help`), whole: true },
    ];
  });

  // Only for one who may write rules, and never at a past date: the box has the rest.
  const links = $derived(
    app && at === undefined && session.info?.super ? [{ href: href(`/c/${enc(cluster)}/alerts`, { view: 'rules', new: 1, metric: 'group.lag_seconds', scope: 'group', object: app.name }) }] : [],
  );

  const items = $derived(orphans?.items ?? []);
  const why = (o: StreamOrphans['items'][number]) =>
    !o.abandoned ? t('streams.orphans.nogroup') : o.last_write > 0 ? t('streams.orphans.since', { d: shortDate(o.last_write) }) : t('streams.orphans.old');
  const unjudged = $derived(
    !orphans ? t(at === undefined ? 'slist.top.computing' : 'slist.top.past') : orphans.reason === 'short_history' ? t('streams.orphans.short', { n: orphans.history_days }) : orphans.reason === 'no_describe' ? t('slist.top.noDescribe') : t('streams.orphans.partial'),
  );
</script>

{#if app}
  <div data-testid="stream-detail" data-app={app.name}>
    <ObjectDetail icon="streams" title={app.name} {rows} {links}>
      {#snippet below()}
        {#if found.length}
          <ul class="wrongs" data-testid="stream-detail-wrongs">
            {#each found as w, i (i)}<li class={w.level}>{w.text}</li>{/each}
          </ul>
        {/if}
      {/snippet}
    </ObjectDetail>
    <Around {cluster} target={{ kind: 'app', name: app.name, group: { name: app.name, late: app.behind_ms ?? undefined, lag: app.lag_known ? app.lag : undefined } }} {keep} {at} testids={{ selfTestid: 'stream-open', groupsTestid: 'stream-group', membersTestid: 'stream-machines', flowTestid: 'streams-flow-physical' }} />
  </div>
{:else}
  <div class="orphans" data-testid="streams-orphans">
    <h4>{t('slist.orphans.title')}</h4>
    {#if !orphans?.judged}
      <p data-testid="streams-orphans-unjudged" data-reason={orphans?.reason}>{unjudged}</p>
    {:else if !items.length}
      <p data-testid="streams-orphans-none">{t('streams.orphans.none')}</p>
    {:else}
      <p>{tn('streams.orphans.say', items.length)}</p>
      <ul>
        {#each items as o (o.topic)}
          <li data-testid="streams-orphan" data-topic={o.topic} data-abandoned={o.abandoned}>
            <a href={keep(`${base}/t/${enc(o.topic)}`)} title={o.topic} data-testid="streams-orphan-topic">{o.topic}</a>
            <span>{why(o)}{o.partitions === null ? '' : ` · ${tn('unit.partitions', o.partitions)}`} · {o.bytes === null ? t('streams.orphans.size.unknown') : bytes(o.bytes)}</span>
          </li>
        {/each}
      </ul>
      <p><a href={keep(`${base}/org`, { tab: 'topics', nature: 'streams' })} data-testid="streams-orphans-all">{t('streams.orphans.all')}</a></p>
      <p data-testid="streams-orphans-note">{t('streams.orphans.note')}</p>
    {/if}
  </div>
{/if}

<style>
  .orphans {
    font-size: var(--t2);
  }
  h4 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
    font-weight: 600;
  }
  p {
    margin: 0 0 var(--s2);
    color: var(--muted);
  }
  ul {
    margin: 0 0 var(--s2);
    padding: 0;
    list-style: none;
  }
  .wrongs li {
    margin-bottom: var(--s1);
  }
  .wrongs .warn {
    color: var(--warn-ink);
  }
  .wrongs .bad {
    color: var(--bad-ink);
  }
  li {
    margin-bottom: var(--s2);
    overflow-wrap: anywhere;
  }
  li a {
    display: block;
    font-weight: 600;
  }
  li span {
    color: var(--muted);
    font-size: var(--t1);
  }
</style>
