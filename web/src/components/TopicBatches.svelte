<script lang="ts">
  // The batches really written (K-33): what the headers of the last batches of 8 partitions tell. Opening reads nothing and asks nothing of
  // the cluster (the GET gives the last result kept by the server); only the gesture reads, and it is written to the audit trail.
  import { api, ApiError, MASKING_UNAVAILABLE, type BatchPart, type TopicBatches, type TopicDetail } from '../lib/api';
  import { bytes, dateTime, duration, num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import CurveIcon from './CurveIcon.svelte';
  
  // `bare`: the host (a fold) already says the title.
  let { cluster, name, at, flowHref, bare = false }: { cluster: string; name: string; at: number | undefined; flowHref: string; bare?: boolean } = $props();

  const HEADER = 61;
  const PARTS = 8;
  let kept = $state<TopicBatches | null>(null);
  // Unknown until the answer: nothing is offered or refused before the server has said.
  let enabled = $state<boolean | undefined>(undefined);
  let readable = $state<boolean | undefined>(undefined);
  // The GET that failed: the batches are « non lus », which is not « pas encore examinés ».
  let unread = $state('');
  let running = $state(false);
  let failure = $state('');
  let maskingDown = $state(false);

  $effect(() => {
    const ctrl = new AbortController();
    kept = null;
    failure = '';
    unread = '';
    maskingDown = false;
    running = false;
    enabled = undefined;
    readable = undefined;
    detail = null;
    const why = (e: unknown) => (e instanceof Error ? e.message : String(e));
    api.topicBatches(cluster, name, ctrl.signal).then((r) => !ctrl.signal.aborted && (kept = r)).catch((e) => !ctrl.signal.aborted && (unread = t('batches.unread', { e: why(e) })));
    api.topicLog(cluster, name, undefined, ctrl.signal).then((l) => !ctrl.signal.aborted && ((enabled = l.enabled), (readable = l.readable))).catch(() => {});
    api.topic(cluster, name, undefined, ctrl.signal).then((d) => !ctrl.signal.aborted && (detail = d)).catch(() => {});
    return () => ctrl.abort();
  });

  // What the topic says of itself (compression.type, the leaders, the right Describe): one more reading, which the sentences below may do without.
  let detail = $state<TopicDetail | null>(null);
  const compression = $derived(detail ? (detail.config?.['compression.type'] ?? '') : undefined);
  const describeDenied = $derived(!!detail?.partitions?.length && detail.partitions.every((p) => p.newest?.denied));
  const brokersOf = (ids: number[]) => {
    const leaders = new Map((detail?.partitions ?? []).map((p) => [p.id, p.leader]));
    return [...new Set(ids.map((i) => leaders.get(i)).filter((b): b is number => b !== undefined && b >= 0))].sort((a, b) => a - b);
  };

  async function examine() {
    const key = `${cluster}/${name}`;
    running = true;
    failure = '';
    maskingDown = false;
    try {
      const r = await api.examineBatches(cluster, name);
      if (key === `${cluster}/${name}`) kept = r;
    } catch (e) {
      if (key !== `${cluster}/${name}`) return;
      if (e instanceof ApiError && e.code === MASKING_UNAVAILABLE) maskingDown = true;
      else failure = t('batches.failed', { e: e instanceof Error ? e.message : String(e) });
    } finally {
      if (key === `${cluster}/${name}`) running = false;
    }
  }

  const answered = (p: BatchPart) => !p.unreadable && !p.denied && !p.failed;
  const sum = (f: (p: BatchPart) => number) => (kept?.partitions ?? []).reduce((a, p) => a + f(p), 0);
  const batches = $derived(sum((p) => p.batches));
  const records = $derived(sum((p) => p.records));
  const totalBytes = $derived(sum((p) => p.bytes));
  const control = $derived(sum((p) => p.control ?? 0));
  const missedParts = $derived((kept?.partitions ?? []).filter((p) => !answered(p)).map((p) => p.partition));
  const missed = $derived(missedParts.length);
  const missedBrokers = $derived(brokersOf(missedParts));
  const cut = $derived((kept?.partitions ?? []).some((p) => p.cut));
  const codecs = $derived(
    (['None', 'Lz4', 'Zstd', 'Snappy', 'Gzip', 'Other'] as const)
      .map((k) => ({ k, n: sum((p) => p.codecs[k]) }))
      .filter((c) => c.n > 0),
  );
  const codecTotal = $derived(codecs.reduce((a, c) => a + c.n, 0));
  const label = (k: string) => (k === 'None' ? t('batches.codec.none') : k === 'Other' ? t('batches.codec.other') : k.toLowerCase());
  const perBatch = $derived(batches ? Math.round((records / batches) * 100) / 100 : 0);
  const size = $derived(batches ? Math.round(totalBytes / batches) : 0);
  const headerShare = $derived(size ? Math.round((HEADER / size) * 100) : 0);
  const spread = $derived(
    (['one', 'few', 'many', 'huge'] as const).map((k) => ({ k, n: kept?.spread?.[k] ?? 0 })),
  );
  const spreadMax = $derived(Math.max(1, ...spread.map((b) => b.n)));
  const gain = $derived(kept?.gain);
  const gainBar = (n: number) => (gain && gain.sample > 0 ? Math.max(1, Math.round((n / gain.sample) * 100)) : 0);
  const gainPct = (n: number) => (gain && gain.sample > 0 ? Math.round((1 - n / gain.sample) * 100) : 0);
  const gainTimes = $derived(gain && gain.zstd > 0 ? Math.round((gain.sample / gain.zstd) * 10) / 10 : 0);
  const gesture = $derived(at === undefined && enabled === true && readable === true);
  // Before the first examination the server knows no count (0): that of the topic, as read.
  const mib = $derived(Math.min(kept?.of || detail?.partitions?.length || PARTS, PARTS));
</script>

<section class="panel batches" aria-label={t('batches.title')} data-testid="topic-batches">
  <div class="hd">
    {#if !bare}<b><CurveIcon name="messages" size={16} /> {t('batches.title')}</b>{/if}
    {#if kept?.examined}<span class="muted small" data-testid="batches-when">{t('batches.when', { d: dateTime(kept.at), parts: tn('batches.parts', kept.partitions.length - missed, { of: kept.of }), lots: tn('batches.lots', batches) })}</span>{/if}
    {#if kept?.examined}<span class="muted small" data-testid="batches-by">{kept.by ? t('batches.by', { d: duration(Date.now() - kept.at), who: kept.by }) : t('batches.ago', { d: duration(Date.now() - kept.at) })}</span>{/if}
  </div>

  {#if describeDenied}<p class="stale" data-testid="batches-describe"><CurveIcon name="lock" size={14} /> {t('batches.describe')}</p>{/if}
  {#if unread && !kept}
    <p class="stale" data-testid="batches-unread"><CurveIcon name="caution" size={14} /> {unread}</p>
  {:else if !kept?.examined}
    <p class="say" data-testid="batches-never">{t('batches.never')}</p>
    {#if gesture}<p class="sayline small muted" data-testid="batches-cost">{t('batches.cost', { n: mib, mib })}</p>{/if}
  {:else if kept.partitions.length === 0}
    <p class="stale" data-testid="batches-empty"><CurveIcon name="caution" size={14} /> {t('batches.empty')}</p>
  {:else}
    {#if batches > 0}
      <p class="say" data-testid="batches-says">{t('batches.says', { m: num(perBatch), med: num(kept?.median ?? perBatch), b: num(size), p: headerShare })}</p>
      <ul class="codecs" aria-label={t('batches.codec')} data-testid="batches-codecs">
        {#each codecs as c (c.k)}
          <li><span class="pn">{label(c.k)}</span><span class="tk"><i style:width={`${Math.max(1, Math.round((c.n / codecTotal) * 100))}%`}></i></span><span class="r">{Math.round((c.n / codecTotal) * 100)} %</span></li>
        {/each}
      </ul>
      <ul class="codecs" aria-label={t('batches.spread')} data-testid="batches-spread">
        {#each spread as b (b.k)}
          <li data-testid={`batches-spread-${b.k}`}><span class="pn">{t(`batches.spread.${b.k}`)}</span><span class="tk"><i style:width={b.n ? `${Math.max(1, Math.round((b.n / spreadMax) * 100))}%` : '0'}></i></span><span class="r">{tn('batches.spread.n', b.n)}</span></li>
        {/each}
      </ul>
      {#if perBatch < 1.5}<p class="sayline small muted" data-testid="batches-correlate">{t('batches.correlate')}</p>{/if}
    {/if}
    {#if gain && gain.sample > 0}
      <div data-testid="batches-gain">
        <p class="sayline"><b data-testid="batches-gain-title">{tn('batches.gain.title', gain.batches, { size: bytes(gain.sample), parts: tn('batches.parts', kept.partitions.length - missed, { of: kept.of }) })}</b></p>
        <ul class="codecs" aria-label={t('batches.gain.now')}>
          {#each [{ k: 'now', l: 'batches.gain.now', n: gain.sample }, { k: 'lz4', l: 'batches.gain.lz4', n: gain.lz4 }, { k: 'zstd', l: 'batches.gain.zstd', n: gain.zstd }] as const as g (g.k)}
            <li data-testid={`batches-gain-${g.k}`}><span class="pn">{t(g.l)}</span><span class="tk"><i style:width={`${gainBar(g.n)}%`}></i></span><span class="r">{bytes(g.n)}{#if g.k !== 'now'} · −{gainPct(g.n)} %{/if}</span></li>
          {/each}
        </ul>
        {#if gainPct(gain.zstd) >= 5}<p class="sayline" data-testid="batches-gain-says">{t('batches.gain.says', { n: num(gainTimes) })}</p>{:else}<p class="sayline small" data-testid="batches-gain-none">{t('batches.gain.none')}</p>{/if}
        <p class="sayline small muted">{t('batches.gain.small')}</p>
      </div>
    {/if}
    {#if control > 0}<p class="sayline small" data-testid="batches-control">{t('batches.control', { n: num(control) })}</p>{/if}
    {#if kept.compacted}<p class="sayline small muted" data-testid="batches-compacted">{t('batches.compacted')}</p>{/if}
    {#if compression !== undefined}<p class="sayline small muted" data-testid="batches-compression">{compression === 'producer' ? t('batches.compression.producer') : compression ? t('batches.compression', { v: compression }) : t('batches.compression.unset')}</p>{/if}
    {#if cut}<p class="sayline small muted" data-testid="batches-cut">{t('batches.cut')}</p>{/if}
    {#if missed}<p class="stale" data-testid="batches-partial"><CurveIcon name="caution" size={14} /> {(missed === kept.partitions.length ? tn('batches.partial.all', missed) : tn('batches.partial', missed, { of: kept.partitions.length }))}{#if missedBrokers.length} {tn('batches.partial.brokers', missedBrokers.length, { b: missedBrokers.join(', ') })}{/if}</p>{/if}
  {/if}

  {#if enabled === false}
    <p class="stale" data-testid="batches-off"><CurveIcon name="lock" size={14} /> {t('batches.off')}</p>
  {:else if readable === false}
    <p class="stale" data-testid="batches-denied"><CurveIcon name="lock" size={14} /> {t('batches.denied')}</p>
  {:else if at !== undefined}
    <p class="stale" data-testid="batches-past"><CurveIcon name="lock" size={14} /> {t('batches.past')}</p>
  {/if}
  {#if maskingDown}<p class="stale" data-testid="batches-masking"><CurveIcon name="lock" size={14} /> {t('batches.maskingDown')}</p>{/if}
  {#if failure}<p class="banner warn" data-testid="batches-failed">{failure}</p>{/if}

  <div class="row">
    {#if gesture}
      <button class="go" type="button" disabled={running} onclick={examine} data-testid="batches-go">{running ? t('batches.running') : kept?.examined ? t('batches.again') : t('batches.go')}</button>
    {/if}
    <a class="xl" href={flowHref} data-testid="batches-flow"><CurveIcon name="flow" size={14} /> {t('batches.flow')} ↗</a>
  </div>
</section>

<style>
  .hd { display: flex; align-items: center; gap: var(--s2); justify-content: space-between; flex-wrap: wrap; }
  .say { margin: var(--s2) 0 var(--s1); }
  .sayline { margin: var(--s1) 0; }
  .codecs { list-style: none; margin: var(--s1) 0; padding: 0; display: grid; gap: var(--s1); }
  .codecs li { display: grid; grid-template-columns: 9rem 1fr 6rem; gap: var(--s2); align-items: center; }
  .tk { background: var(--well); border-radius: var(--r1); height: 0.6rem; overflow: hidden; }
  .tk i { display: block; height: 100%; background: var(--series-1); }
  .r { text-align: right; font-variant-numeric: tabular-nums; }
  .stale { display: flex; gap: var(--s1); align-items: center; margin: var(--s1) 0; }
  .row { display: flex; gap: var(--s3); align-items: center; margin-top: var(--s2); flex-wrap: wrap; }
</style>
