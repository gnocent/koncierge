<script lang="ts">
  // The partition chosen, in the right column: where its copies are, what it weighs, what is left to read, its offsets, and the ways to
  // its messages and curves.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { closedWhy } from '../../../lib/actions';
  import { elrSay } from '../../../lib/elr';
  import { bytes, num, utc } from '../../../lib/format';
  import { DASH, list, per } from '../../../lib/groupSay';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { partitionWriteFull } from '../../../lib/lastWrite';
  import { enc, router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import type { TabProps } from '../tabs';
  import { logOf, hotOf, producersSaid, type PartsFacts, type PartsPartition, type WeightKey } from './facts';

  let {
    facts,
    p,
    weight,
    readers,
    readersError,
    bare,
    onmove,
    name,
    base,
    keep,
    at,
    shut,
    topic,
  }: Pick<TabProps, 'name' | 'base' | 'keep' | 'at' | 'shut' | 'topic'> & {
    facts: PartsFacts;
    p: PartsPartition;
    /** The axis of the drawing. */
    weight: WeightKey;
    /** Consumers active on it, the last value known; null when not measured. */
    readers: number | null;
    /** Why their reading failed; null when it did not. */
    readersError: string | null;
    /** The table shows the same facts under the same identifiers: the column then keeps none. */
    bare: boolean;
    onmove: () => void;
  } = $props();

  /** A number and its noun are never cut apart at the end of a line. */
  const tied = (s: string) => s.replace(/[ \u202f]/g, '\u00a0').replace(/-/g, '\u2011');
  const rackOf = $derived(new Map(facts.brokers.map((b) => [b.id, b.rack])));
  const atRack = (b: number) => (rackOf.get(b) ? `${b}, ${rackOf.get(b)}` : String(b));
  const id = (field: string) => (bare ? undefined : `partition-${field}-${p.id}`);
  const say = $derived(elrSay(p, topic.summary.min_isr));
  const live = $derived(at === undefined);
  const hot = $derived(hotOf(facts, p, weight));
  const byteRate = $derived(p.weight.produced && topic.summary.bytes_rate && topic.summary.rate ? (p.weight.produced * topic.summary.bytes_rate) / topic.summary.rate : null);

  type Row = { label: string; value: string; tone?: 'ok' | 'warn' | 'bad'; testid?: string; title?: string; whole?: boolean };
  const rows = $derived.by(() => {
    const out: Row[] = [{ label: t('tparts.detail.leader'), value: p.off ? t('tparts.detail.none') : atRack(p.leader), tone: p.off ? 'bad' : undefined }];
    if (p.away) out.push({ label: t('tparts.detail.place'), value: t('tparts.detail.broker', { id: p.preferred! }), tone: 'warn' });
    const others = p.replicas.filter((b) => b !== p.leader);
    const odd = (b: number) => p.last.includes(b) || p.behind.includes(b) || !!p.adding?.includes(b);
    if (others.length === 2 && !others.some(odd)) {
      out.push({ label: t('tparts.detail.copies'), value: others.map((b) => tied(atRack(b))).join(t('tparts.detail.and')), whole: true });
    } else {
      others.forEach((b, i) => {
        const tail = p.last.includes(b) ? t('tparts.detail.last') : p.behind.includes(b) ? t('tparts.detail.behind') : p.adding?.includes(b) ? t('tparts.detail.coming') : '';
        // A copy that says its state wraps rather than losing the middle of its sentence.
        out.push({ label: i ? '' : t('tparts.detail.copies'), value: tied(atRack(b) + tail).replace(':\u00a0', ': '), tone: p.behind.includes(b) ? 'bad' : undefined, whole: !!tail });
      });
    }
    const unmeasured = t('tparts.top.notMeasured');
    out.push({ label: t('tparts.detail.size'), value: p.weight.size === null ? unmeasured : bytes(p.weight.size), tone: facts.heavy.size.includes(p) ? 'warn' : undefined, testid: id('size') });
    out.push({ label: t('tparts.detail.produced'), value: p.weight.produced === null ? unmeasured : t('tparts.top.rate', { v: per(p.weight.produced) }), tone: facts.heavy.produced.includes(p) ? 'warn' : undefined, testid: id('rate'), title: [t('tparts.detail.producedHelp'), ...(byteRate === null ? [] : [`≈ ${bytes(byteRate)}/s`])].join(' ') });
    if (live) {
      out.push({ label: t('tparts.detail.producers'), value: p.producers === 0 && p.weight.produced ? t('tparts.detail.producersNone') : producersSaid(p.producers, t('partitions.producersUnknown'), num), testid: `partition-producers-${p.id}`, title: p.producers === undefined ? t('partitions.producersUnknownWhy') : t('partitions.producersNote') });
      const txn = logOf(p).openTxn;
      if (txn !== undefined) out.push({ label: t('partitions.openTxn'), value: t('tparts.detail.since', { n: num(txn) }), tone: 'warn', testid: `partition-txn-${p.id}`, title: t('partitions.openTxnTip', { offset: num(txn) }) });
      out.push({ label: t('partitions.lastWrite'), value: partitionWriteFull(p, topic.offsets_at ?? topic.at, topic.summary.newest?.clock), testid: `partition-lastwrite-${p.id}`, title: p.last_write ? utc(p.last_write) : undefined, whole: true });
    }
    if (p.weight.lag !== null) out.push({ label: t('tparts.detail.lag'), value: num(p.weight.lag), tone: p.late ? (p.late.level === 'bad' ? 'bad' : 'warn') : undefined, testid: id('messages-unread') });
    out.push({ label: t('tparts.detail.readers'), value: readers === null ? DASH : num(readers), testid: `partition-readers-${p.id}`, title: t('partitions.readersHelp') });
    if (p.rule) out.push({ label: t('partitions.rule'), value: t(`tparts.detail.rule.${p.rule}` as Key), tone: 'bad', testid: id('rule'), title: t(`partitions.ruleTip.${p.rule}` as Key), whole: true });
    if (p.elr !== undefined) out.push({ label: t('partitions.elr'), value: p.elr.length ? list(p.elr.map(String)) : p.last_known_elr?.length ? t('partitions.elrLast', { b: p.last_known_elr.join(', ') }) : DASH, testid: `partition-elr-${p.id}`, whole: true });
    return bare ? out.map((r) => ({ ...r, testid: undefined })) : out;
  });

  const offsetIds = $derived({ start: { testid: `partition-start-${p.id}` }, end: { testid: `partition-end-${p.id}` } });
  const edge = (which: 'start' | 'end') => {
    if (p.leader < 0 || p.start === undefined || p.end === undefined || p.start >= p.end) return null;
    const offset = which === 'start' ? p.start : p.end - 1;
    return { offset, href: keep(`${base}/t/${enc(name)}`, { tab: 'messages', partition: String(p.id), offset: String(offset), wait: '1' }) };
  };
  const links = $derived([
    { href: keep(`${base}/t/${enc(name)}`, { tab: 'messages', partition: String(p.id), broker: router.query.get('broker') ?? undefined }), more: t('tparts.detail.messages'), testid: `partition-messages-${p.id}` },
    { href: keep(`${base}/t/${enc(name)}`, { tab: 'activity', view: 'curves', partition: String(p.id) }), testid: `partition-history-${p.id}` },
    // Its broker opens with this partition framed; one offline has none.
    ...(p.leader >= 0 ? [{ href: keep(`${base}/b/${p.leader}`, { focus: `${name}/${p.id}` }), testid: `partition-inbroker-${p.id}` }] : []),
    { href: keep(`${base}/t/${enc(name)}`, { tab: 'activity', view: 'history', partition: undefined }), testid: 'partitions-evolution-link' },
  ]);
  // A past date has no gesture at all.
  const actions = $derived(at === undefined && p.replicas.length > 1 ? [{ text: t('tparts.detail.move'), onclick: onmove, shut: shut === null ? undefined : (closedWhy(shut) ?? ''), testid: 'partition-move' }] : []);
</script>

{#snippet offset(which: 'start' | 'end')}
  {@const to = edge(which)}
  {#if to}<a href={to.href} use:tip={t(which === 'start' ? 'partitions.startLink' : 'partitions.endLink', { n: num(to.offset) })} data-testid={bare ? undefined : offsetIds[which].testid}>{tied(num(p[which]))}&nbsp;↗</a>{:else}<span data-testid={bare ? undefined : offsetIds[which].testid}>{tied(num(p[which]))}</span>{/if}
{/snippet}

<div class="chosen" data-testid={`partition-detail-${p.id}`}>
  <ObjectDetail icon="disk" title={t('tparts.detail.title', { id: p.id })} {rows} {links} {actions}>
    {#snippet below()}
      <p class="offsets"><span>{t('tparts.detail.offsets')}</span><b>{@render offset('start')}{t('tparts.detail.to')}{@render offset('end')}</b></p>
      {#if logOf(p).empty}<p class="muted" data-testid={id('empty')}>{t('partitions.empty')}</p>{/if}
      {#if readersError}<p class="say bad" data-testid="partitions-series-error">{t('common.error', { msg: readersError })}</p>{/if}
      {#if say}<p class="say" class:bad={p.leader < 0} class:hard={say.hard} data-testid={id('say')}>{say.text}</p>{/if}
      {#if hot}<p class="say" data-testid="dist-explain">{t('dist.heaviest', { top: p.id, skew: num(Math.round(hot.skew * 10) / 10) })} {t(`dist.why.${hot.key}` as Key)}</p>{/if}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  p {
    margin: var(--s1) 0;
  }
  /* Close rows: the ways out under the detail stay in sight in a window of 900 px. */
  .chosen :global(dl) {
    row-gap: 0;
    margin: var(--s1) 0;
  }
  .chosen :global(.acts) {
    margin: var(--s1) 0;
  }
  .offsets {
    display: flex;
    justify-content: space-between;
    gap: var(--s3);
    font-size: var(--t2);
  }
  .offsets span,
  .muted {
    color: var(--muted);
  }
  .offsets b {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .say {
    font-size: var(--t1);
    color: var(--warn-ink);
  }
  .say.bad {
    color: var(--bad-ink);
  }
  /* No replica left to take over: only its last leader or an unclean election reopens it. */
  .say.hard {
    padding-left: var(--s2);
    border-left: 4px solid var(--bad);
    font-weight: 600;
  }
</style>
