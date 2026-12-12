<script lang="ts">
  // The view "Découpage" of the list of topics: the topics under partitioned and over partitioned, the worst first (each way), the heaviest
  // partitions of the cluster, the topics concentrated on few brokers. From the collection, live only; a click opens the topic on its
  // partitions. The thresholds in force are those of Settings › Alerts.
  import { untrack } from 'svelte';
  import { api, type HeavyPartition, type PartitioningView, type SplitReason, type SplitRow } from '../lib/api';
  import { errorText } from '../lib/actions';
  import { bytes, num, rate } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { enc } from '../lib/router.svelte';
  import TeamBadge from './TeamBadge.svelte';

  let {
    cluster,
    base,
    at,
    family,
    team,
    nature,
    q: search,
    tag,
    keep,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    family?: string;
    team?: string;
    nature?: string;
    q?: string;
    tag?: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
  } = $props();

  const poll = new Poll();
  let view = $state.raw<PartitioningView | null>(null);
  let failed = $state('');
  let worstFirst = $state({ under: true, over: true });
  let heavyBy = $state<'produced' | 'read' | 'size'>('produced');

  $effect(() => {
    const q = { family: family || undefined, team: team || undefined, nature: nature || undefined, q: search || undefined, tag: tag || undefined, at };
    untrack(() => {
      poll.start(async (signal) => {
        try {
          const r = await api.partitioning(cluster, q, signal);
          if (signal.aborted) return;
          view = r;
          failed = '';
        } catch (e) {
          if (signal.aborted) throw e;
          failed = errorText(e);
        }
      }, at === undefined);
    });
    return () => poll.stop();
  });

  const topicHref = (topic: string) => keep(`${base}/t/${enc(topic)}`, { tab: 'partitions', view: 'balance' });
  const listHref = (split: string) => keep(`${base}/org`, { tab: 'topics', as: 'table', split });
  const speed = (v: number) => `${bytes(v)}/s`;
  const ordered = (rows: SplitRow[] | null, worst: boolean) => (worst ? (rows ?? []) : [...(rows ?? [])].reverse());
  const pct1 = (x: number) => (x < 0.001 ? t('split.shareLess') : (x * 100).toLocaleString(undefined, { maximumFractionDigits: 1 }));

  /** The reason that weighs most in a row, in a few words. */
  function main(r: SplitReason): string {
    if (r.kind === 'rate') return t('osplit.why.rate', { value: speed(r.value), p: r.partition ?? 0 });
    if (r.kind === 'size') return t('osplit.why.size', { value: num(Math.round(r.value)), p: r.partition ?? 0 });
    if (r.kind === 'consumers') return t('osplit.why.consumers', { group: r.group ?? '', members: num(r.value) });
    return t('osplit.why.over', { value: num(r.value) });
  }
  const overShare = $derived((view?.over ?? []).reduce((s, r) => ({ replicas: s.replicas + (r.shares?.replicas ?? 0), writes: s.writes + (r.shares?.writes ?? 0) }), { replicas: 0, writes: 0 }));
  const heavy = $derived<HeavyPartition[]>(view?.heaviest?.[heavyBy] ?? []);
  const heavySay = (h: HeavyPartition) => (heavyBy === 'size' ? bytes(h.value) : t('flow.rate', { n: rate(h.value) }));
  const top = $derived(Math.max(1e-9, ...heavy.map((h) => h.value)));
  const nothing = $derived(!!view && view.live && !(view.under?.length) && !(view.over?.length));
</script>

<div class="split" data-testid="org-split">
  {#if failed}
    <p class="muted" role="alert" data-testid="osplit-error">{t('osplit.error', { msg: failed })}</p>
  {:else if !view}
    <p class="muted small">{t('common.loading')}</p>
  {:else if !view.live}
    <p class="note" data-testid="osplit-live-only">{t('osplit.liveOnly')}</p>
  {:else}
    <div class="tiles" data-testid="osplit-tiles">
      <div class="tile"><b>{num(view.header.judged)}</b><span>{t('osplit.judged', { brokers: num(view.header.brokers) })}</span></div>
      <a class="tile" class:warn={view.header.under > 0} href={listHref('under')} data-testid="osplit-under"><b>{num(view.header.under)}</b><span>{t('osplit.under')}</span></a>
      <a class="tile" class:warn={view.header.over > 0} href={listHref('over')} data-testid="osplit-over"><b>{num(view.header.over)}</b><span>{t('osplit.over')}</span></a>
      <a class="tile" href={listHref('concentrated')} data-testid="osplit-concentrated"><b>{num(view.header.concentrated)}</b><span>{t('osplit.concentrated')}</span></a>
      <a class="tile" href={listHref('rule')} data-testid="osplit-rule"><b>{num(view.header.rule_broken)}</b><span>{t('osplit.rule')}</span></a>
      {#if view.header.over > 0}
        <div class="tile wide" data-testid="osplit-shares"><b>{pct1(overShare.replicas)} %</b><span>{t('osplit.shares', { writes: pct1(overShare.writes) })}</span></div>
      {/if}
    </div>

    {#if nothing}
      <p class="note" data-testid="osplit-nothing">
        {t('osplit.nothing', { rate: speed(view.header.thresholds.under_rate), share: num(view.header.thresholds.under_disk_share), over: speed(view.header.thresholds.over_rate) })}
      </p>
    {/if}

    {#each [['under', view.under], ['over', view.over]] as [kind, rows] (kind)}
      {#if (rows as SplitRow[] | null)?.length}
        {@const k = kind as 'under' | 'over'}
        <section class="blockq" data-testid={`osplit-${k}-list`}>
          <div class="hd">
            <b>{t(`osplit.list.${k}` as Key)}</b>
            <span class="muted small">{t(`osplit.list.${k}.help` as Key, { rate: speed(view.header.thresholds.under_rate) })}</span>
            <span class="spacer"></span>
            <button type="button" class="act sm" onclick={() => (worstFirst[k] = !worstFirst[k])} data-testid={`osplit-${k}-flip`}>{worstFirst[k] ? t('osplit.worstFirst') : t('osplit.bestFirst')}</button>
          </div>
          <ol>
            {#each ordered(rows as SplitRow[], worstFirst[k]) as r (r.topic)}
              <li data-testid={`osplit-row-${r.topic}`}>
                <a class="name" href={topicHref(r.topic)} title={r.topic}>{r.topic}</a>
                {#if r.team}<TeamBadge team={r.team} href={keep(`${base}/org`, { tab: 'topics', as: 'split', team: r.team })} />{/if}
                <span class="why">
                  {#if k === 'over' && r.shares}{t('osplit.row.over', { share: pct1(r.shares.replicas) })}{:else if r.reasons?.length}{main(r.reasons[0])}{/if}
                  {#if r.reasons && r.reasons.length > 1}<span class="muted"> · {t('osplit.more', { n: r.reasons.length - 1 })}</span>{/if}
                </span>
                {#if k === 'over' && r.shares}
                  <span class="share" aria-hidden="true"><i class="rep" style:width={`${Math.min(100, r.shares.replicas * 100 * 10)}%`}></i><i class="wr" style:width={`${Math.min(100, r.shares.writes * 100 * 10)}%`}></i></span>
                {/if}
                <span class="prop">
                  {#if r.proposal}{r.partitions} → <b>{r.proposal.partitions}</b>{:else if r.no_proposal}{t(`osplit.noProposal.${r.no_proposal}` as Key)}{/if}
                </span>
              </li>
            {/each}
          </ol>
        </section>
      {/if}
    {/each}

    {#if view.concentrated?.length}
      <section class="blockq" data-testid="osplit-concentrated-list">
        <div class="hd"><b>{t('osplit.conc.title')}</b><span class="muted small">{t('osplit.conc.help')}</span></div>
        <ol>
          {#each view.concentrated as c (c.topic)}
            <li data-testid={`osplit-conc-${c.topic}`}>
              <a class="name" href={topicHref(c.topic)} title={c.topic}>{c.topic}</a>
              {#if c.team}<TeamBadge team={c.team} href={keep(`${base}/org`, { tab: 'topics', as: 'split', team: c.team })} />{/if}
              <span class="why">{t('osplit.conc.row', { partitions: tn('unit.partitions', c.partitions), on: num(c.brokers), of: num(view.header.brokers) })}{#if c.rule_broken} · {tn('dist.say.rule', c.rule_broken)}{/if}</span>
            </li>
          {/each}
        </ol>
      </section>
    {/if}

    <section class="blockq" data-testid="osplit-heaviest">
      <div class="hd">
        <b>{t('osplit.heavy.title')}</b>
        <span class="spacer"></span>
        <div class="pick" role="group" aria-label={t('osplit.heavy.title')}>
          {#each ['produced', 'read', 'size'] as m (m)}
            <button type="button" aria-pressed={heavyBy === m} onclick={() => (heavyBy = m as typeof heavyBy)} data-testid={`osplit-heavy-${m}`}>{t(`osplit.heavy.${m}` as Key)}</button>
          {/each}
        </div>
      </div>
      {#if heavy.length}
        <ol class="heavy">
          {#each heavy as h (`${h.topic}/${h.partition}`)}
            <li data-testid="osplit-heavy-row">
              <a class="name" href={keep(`${base}/t/${enc(h.topic)}`, { tab: 'activity', view: 'curves', partition: String(h.partition) })} title={h.topic}>{h.topic} · {h.partition}</a>
              <span class="bar"><i style:width={`${Math.max(1, (h.value / top) * 100)}%`}></i></span>
              <span class="why">{heavySay(h)} · {t('osplit.heavy.leader', { id: h.leader })}{#if h.team} · {h.team}{/if}</span>
              {#if h.single}<span class="warn small">{t('osplit.heavy.single')}</span>{/if}
            </li>
          {/each}
        </ol>
        <p class="muted small">{t('osplit.heavy.note')}</p>
      {:else}
        <p class="muted small">{t('osplit.heavy.none')}</p>
      {/if}
    </section>
  {/if}
</div>

<style>
  .split {
    display: grid;
    gap: var(--s3);
  }
  .tiles {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .tile {
    display: flex;
    flex-direction: column;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    text-decoration: none;
    min-width: 8rem;
  }
  .tile b {
    font-size: var(--t4);
  }
  .tile span {
    color: var(--muted);
    font-size: var(--t1);
  }
  .tile.warn b {
    color: var(--warn-ink);
  }
  .hd {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s2);
    margin-bottom: var(--s1);
  }
  ol {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s1);
  }
  li {
    display: grid;
    grid-template-columns: minmax(8rem, 22rem) auto minmax(0, 1fr) 6rem max-content;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .why {
    color: var(--muted);
    min-width: 0;
  }
  .prop {
    font-family: var(--mono);
    text-align: right;
  }
  .share {
    position: relative;
    height: 0.6rem;
    background: var(--well);
    border-radius: var(--r1);
  }
  .share i {
    position: absolute;
    left: 0;
    border-radius: var(--r1);
  }
  .share .rep {
    top: 0;
    height: 0.45rem;
    background: var(--warn);
  }
  .share .wr {
    bottom: 0;
    height: 0.15rem;
    background: var(--accent);
  }
  .heavy li {
    grid-template-columns: minmax(8rem, 26rem) 8rem minmax(0, 1fr) max-content;
  }
  .bar {
    height: 0.6rem;
    background: var(--well);
    border-radius: var(--r1);
    position: relative;
  }
  .bar i {
    position: absolute;
    left: 0;
    top: 0;
    bottom: 0;
    background: var(--accent);
    border-radius: var(--r1);
    opacity: 0.75;
  }
  .warn {
    color: var(--warn-ink);
  }
  .small {
    font-size: var(--t1);
  }
  .pick {
    display: inline-flex;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    overflow: hidden;
  }
  .pick > button {
    border: 0;
    border-radius: 0;
    background: var(--surface);
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    cursor: pointer;
  }
  .pick > button[aria-pressed='true'] {
    background: var(--accent);
    color: var(--surface);
  }
</style>
