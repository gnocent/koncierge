<script lang="ts">
  // The inside of a broker at two dates (v31, lot A2): what arrived, left, grew or shrank in its share of the disk or of the writes
  // since an hour, a day or a week. The words say what changed, never why: the link to the events of the broker opens the period.
  import { untrack } from 'svelte';
  import { api, type BrokerInside, type BrokerWrite, type InsideChange, type InsideCmp } from '../lib/api';
  import { bytes, dateTime, num, pct, rate } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import { bytesPerSecond } from '../lib/volume';
  import Blocks, { type Choice } from './Blocks.svelte';
  import CurveIcon from './CurveIcon.svelte';

  let { cluster, id, at }: { cluster: string; id: number; at: number | undefined } = $props();

  type Measure = 'disk' | 'msgs' | 'bytes';
  const CMPS: InsideCmp[] = ['hour', 'day', 'week'];
  const MEASURES: Measure[] = ['disk', 'msgs', 'bytes'];

  let cmp = $state<InsideCmp>('day');
  let measure = $state<Measure>('disk');
  /** The oldest capture, asked for when none holds the date of the comparison. */
  let from = $state<number | undefined>(undefined);

  const poll = new Poll();
  let disk = $state.raw<BrokerInside | null>(null);
  let write = $state.raw<BrokerWrite | null>(null);

  $effect(() => {
    const [c, b, d, m, k, then] = [cluster, id, at, measure, cmp, from];
    untrack(() => {
      poll.start(async (signal) => {
        if (m === 'disk') {
          const r = await api.brokerInside(c, b, { measure: m, cmp: k, at: d, then }, signal);
          if (!signal.aborted) disk = r;
        } else {
          const r = await api.brokerInside(c, b, { measure: m, cmp: k, at: d, then }, signal);
          if (!signal.aborted) write = r;
        }
      }, false); // read once per choice: a comparison is not a screen that follows the live
    });
    return () => poll.stop();
  });

  const answer = $derived<BrokerInside | BrokerWrite | null>(measure === 'disk' ? (disk?.cmp === cmp ? disk : null) : write?.measure === measure && write.cmp === cmp ? write : null);
  // The week of the writes is not kept: the other end has no series, the disk alone is compared.
  const notKept = $derived(answer?.measure !== 'disk' && !!answer && 'traffic_then' in answer && answer.traffic_then === 'not_kept');
  const writeOff = $derived(cmp === 'week');

  const cmpChoices = $derived<Choice<InsideCmp>[]>(CMPS.map((k) => ({ value: k, text: t(`compare.${k}` as Key) })));
  const measureChoices = $derived<Choice<Measure>[]>(
    MEASURES.map((m) => ({ value: m, text: t(`inside.m.${m}` as Key), off: m !== 'disk' && writeOff, why: m !== 'disk' && writeOff ? t('compare.writeOff') : undefined })),
  );

  /** The shares are percentages (0 to 100), as the server sends them. */
  const pts = (a: number, b: number) => Math.round(b - a);

  interface Moved {
    topic: string;
    change: InsideChange;
    before: number;
    now: number;
    detail: string;
    said: string;
  }
  const moved = $derived.by<Moved[]>(() => {
    if (!answer || answer.then_missing) return [];
    const out: Moved[] = [];
    if (answer.measure === 'disk') {
      for (const x of (answer as BrokerInside).topics) {
        if (!x.change) continue;
        out.push({
          topic: x.topic,
          change: x.change,
          before: x.share_before,
          now: x.share,
          detail: x.change === 'arrived' ? t('compare.replicasIn', { n: num(x.replicas) }) : x.change === 'gone' ? t('compare.replicasOut', { n: num(x.replicas_before) }) : `≈ ${bytes(x.bytes_before)} → ${bytes(x.bytes)}`,
          said: '',
        });
      }
    } else {
      for (const x of (answer as BrokerWrite).topics) {
        if (!x.change) continue;
        const [a, b] = measure === 'bytes' ? [bytesPerSecond(x.rate_before), bytesPerSecond(x.rate)] : [`${rate(x.rate_before)}`, t('inside.perSecond', { n: rate(x.rate) })];
        out.push({
          topic: x.topic,
          change: x.change,
          before: x.share_before,
          now: x.share,
          detail: x.led_arrived ? t('compare.ledArrived') : x.change === 'gone' ? t('compare.ledOut', { n: num(x.led_before) }) : `${measure === 'bytes' ? '≈ ' : ''}${a} → ${b}`,
          said: '',
        });
      }
    }
    return out;
  });
  const topicsCount = $derived((answer?.topics.length ?? 0) + (answer?.others?.count ?? 0));
  const still = $derived(Math.max(0, topicsCount - moved.length));
  const approx = $derived(measure === 'disk' ? '≈ ' : '');
  const headline = $derived.by(() => {
    if (!answer || answer.then_missing || !answer.then) return '';
    if (answer.measure === 'disk') {
      const d = answer as BrokerInside;
      const delta = d.total - (d.total_before ?? 0);
      return t('compare.headDisk', { now: `${approx}${bytes(d.total)}`, before: `${approx}${bytes(d.total_before)}`, when: dateTime(d.then), delta: `${delta < 0 ? '−' : '+'}${bytes(Math.abs(delta))}` });
    }
    const w = answer as BrokerWrite;
    if (w.traffic_then === 'not_kept' || w.traffic === 'not_kept') return '';
    const f = (n: number) => (measure === 'bytes' ? `≈ ${bytesPerSecond(n)}` : t('inside.perSecond', { n: rate(n) }));
    const delta = w.total_before ? Math.round(((w.total - w.total_before) / w.total_before) * 100) : null;
    return t('compare.headWrite', { now: f(w.total), before: f(w.total_before ?? 0), when: dateTime(w.then), delta: delta === null ? '' : `(${delta >= 0 ? '+' : '−'}${Math.abs(delta)} %)` });
  });

  const WIN: Record<InsideCmp, string> = { hour: '1h', day: '24h', week: '7d' };
  const frise = $derived(href(`/c/${enc(cluster)}/events`, { subject: id, win: WIN[cmp], at: router.query.get('at') }));
  const topicHref = (topic: string) => href(`/c/${enc(cluster)}/t/${enc(topic)}`, { at: router.query.get('at'), win: router.query.get('win'), broker: id });
  const setCmp = (k: InsideCmp) => {
    cmp = k;
    from = undefined;
    if (k === 'week' && measure !== 'disk') measure = 'disk';
  };
</script>

<div class="compare" data-testid="broker-compare" data-cmp={cmp}>
  <div class="choices">
    <Blocks label={t('compare.against')} choices={cmpChoices} value={cmp} onchange={setCmp} name="compare-cmp" />
    <Blocks label={t('inside.measure')} choices={measureChoices} value={measure} onchange={(m) => (measure = m)} name="compare-measure" />
  </div>
  {#if poll.status === 'failed' && !answer}
    <p class="failed" data-testid="compare-failed">
      {t('inside.failed', { msg: poll.message })}
      <button type="button" onclick={() => poll.reload()}>{t('inside.retry')}</button>
    </p>
  {:else if !answer}
    <p class="muted loading">{t('common.loading')}</p>
  {:else if answer.then_missing}
    <p class="lack" data-testid="compare-missing">
      {t('compare.missing', { date: answer.then ? dateTime(answer.then) : '—' })}
      {#if answer.oldest_at}
        {t('compare.oldest', { date: dateTime(answer.oldest_at) })}
        <button type="button" data-testid="compare-oldest" onclick={() => (from = answer.oldest_at)}>{t('compare.useOldest')}</button>
      {/if}
    </p>
  {:else if answer.measure === 'disk' && (answer as BrokerInside).sizes_unknown}
    <p class="muted" data-testid="compare-lack">{t('inside.sizesUnknown')}</p>
  {:else if notKept}
    <p class="muted" data-testid="compare-lack">{t('inside.notKept')}</p>
  {:else}
    {#if headline}<p class="head" data-testid="compare-head">{headline}</p>{/if}
    {#if moved.length}
      <div class="list" role="list" data-testid="compare-list">
        {#each moved as m (m.topic)}
          <div class="line" role="listitem" data-testid={`compare-topic-${m.topic}`} data-change={m.change}>
            <span class="cut name" use:tip={m.topic}>{m.topic}</span>
            <span class="shares">
              <span class="bar" aria-hidden="true"><i class="before" style:--w={Math.min(1, m.before / 100)}></i></span>
              <span class="mono">{m.change === 'arrived' ? '—' : pct(m.before)}</span>
              <span aria-hidden="true">→</span>
              <span class="bar" aria-hidden="true"><i style:--w={Math.min(1, m.now / 100)}></i></span>
              <b>{m.change === 'gone' ? '—' : pct(m.now)}</b>
            </span>
            <span class="word {m.change}">{t(`compare.change.${m.change}` as Key)}{#if m.change === 'grew' || m.change === 'shrank'} <span class="muted">{pts(m.before, m.now) > 0 ? '+' : '−'}{Math.abs(pts(m.before, m.now))} {t('compare.pts')}</span>{/if}</span>
            <span class="muted detail">{m.detail}</span>
            <span class="go">
              {#if m.change !== 'gone'}<a href={topicHref(m.topic)} use:tip={t('inside.openTopic', { topic: m.topic })} aria-label={t('inside.openTopic', { topic: m.topic })}><CurveIcon name="cylinder" size={14} testid="compare-open-picto" /><span aria-hidden="true">↗</span></a>{/if}
              {#if m.change === 'arrived' || m.change === 'gone'}<a href={frise} class="frise" data-testid="compare-frise">{t('compare.frise')} ↗</a>{/if}
            </span>
          </div>
        {/each}
      </div>
    {/if}
    <p class="muted small still" data-testid="compare-still">{tn('compare.still', still)}</p>
  {/if}
</div>

<style>
  .compare {
    margin-top: var(--s1);
    min-width: 0;
  }
  .choices {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s5);
    margin-bottom: var(--s2);
  }
  .head {
    margin: var(--s1) 0;
    font-weight: 600;
    font-size: var(--t2);
  }
  .lack,
  .failed {
    color: var(--warn-ink);
  }
  .small {
    font-size: var(--t1);
  }
  .still {
    margin: var(--s1) 0 0;
  }
  .line {
    display: grid;
    grid-template-columns: minmax(8rem, 1.2fr) minmax(14rem, 1.6fr) minmax(7rem, 0.8fr) minmax(8rem, 1.2fr) auto;
    align-items: center;
    gap: var(--s1) var(--s3);
    padding: var(--s1) 0;
    font-size: var(--t1);
    border-bottom: 1px solid color-mix(in srgb, var(--border) 50%, transparent);
  }
  .cut {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .shares {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .bar {
    position: relative;
    flex: 1 1 2.5rem;
    max-width: 5rem;
    height: 8px;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .bar i {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: scaleX(var(--w));
    background: var(--disk);
  }
  .bar i.before {
    background: var(--role-follower);
  }
  .word {
    font-weight: 600;
  }
  .word.gone,
  .word.shrank {
    color: var(--muted);
  }
  .go {
    display: flex;
    gap: var(--s2);
    align-items: center;
  }
  .go a {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    text-decoration: none;
  }
  @media (max-width: 800px) {
    .line {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
