<script lang="ts">
  // What the rule being written would have done over the history kept of this cluster (figure 2a, 5b, 5f): asked 500 ms after the last typing,
  // as a draft (one per person and cluster, the next replaces it), asked again every 3 s while the cluster computes it. It never blocks the save.
  import RuleReplayChart from './RuleReplayChart.svelte';
  import Blocks from '../Blocks.svelte';
  import ViewSwitch from '../frame/ViewSwitch.svelte';
  import { api, ApiError, type EventSpec, type RuleReplay, type RuleSpec } from '../../lib/api';
  import { dateTime, duration, shortDate } from '../../lib/format';
  import { t, tk, tn } from '../../lib/i18n';
  import { dayBars, FRIEZE_DAYS, SENSITIVE_OVER, windowDays } from '../../lib/ruleReplay';
  import { failureWords } from '../../lib/ruleSave';

  let {
    cluster,
    options = [],
    rule,
    valid,
    onrefused,
  }: {
    /** The cluster of the screen: the one that is replayed unless another is chosen. */
    cluster: string;
    /** The clusters the rule covers that the reader sees; the replay may be made on any of them (figure 5). */
    options?: string[];
    rule: RuleSpec | EventSpec | Record<string, never>;
    /** The checks of the form pass: only then is a draft asked for. */
    valid: boolean;
    /** The server refused the draft at a field of the rule. */
    onrefused?: (field: string, code: string) => void;
  } = $props();

  // A rule on events is replayed on the journal that Koncierge keeps: its messages (one per batch), not episodes of a threshold.
  const events = $derived('types' in rule);

  // The cluster that is replayed: the history kept of that cluster is read, as the view does.
  // svelte-ignore state_referenced_locally
  let target = $state(cluster);
  const targets = $derived(options.includes(cluster) ? options : [cluster, ...options]);
  $effect(() => {
    if (!targets.includes(target)) target = cluster;
  });

  type St = 'invalid' | 'waiting' | 'pending' | 'long' | 'busy' | 'ok' | 'unreplayable' | 'failed' | 'error';
  let st = $state<St>('invalid');
  let rep = $state.raw<RuleReplay | null>(null);
  let why = $state('');

  const DEBOUNCE_MS = 500;
  const AGAIN_MS = 3000;
  const LONG_AFTER_MS = 60_000;
  const GIVE_UP = 200; // asks: about 10 minutes

  $effect(() => {
    const body = JSON.stringify(rule);
    const c = target;
    if (!valid) {
      st = 'invalid';
      return;
    }
    st = 'waiting';
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let asked = 0;
    const began = Date.now();
    const ask = async () => {
      try {
        const got = await api.ruleDraft(c, JSON.parse(body));
        if (!alive) return;
        rep = got;
        if (got.state === 'pending') {
          asked++;
          const long = Date.now() - began >= LONG_AFTER_MS;
          st = long ? 'long' : 'pending';
          if (asked < GIVE_UP) timer = setTimeout(ask, long ? AGAIN_MS * 3 : AGAIN_MS);
        } else if (got.state === 'ok') st = 'ok';
        else if (got.state === 'unreplayable') st = 'unreplayable';
        else {
          st = 'failed';
          why = got.reason === 'timeout' ? t('rules.rp.failed.timeout') : t('rules.rp.failed.other');
        }
      } catch (e) {
        if (!alive) return;
        if (e instanceof ApiError && e.status === 400 && typeof e.body?.field === 'string') {
          onrefused?.(e.body.field, String(e.body.field_code ?? ''));
          st = 'invalid';
        } else if (e instanceof ApiError && e.status === 429) {
          st = 'busy';
          timer = setTimeout(ask, AGAIN_MS * 3);
        } else {
          st = 'error';
          why = failureWords(e);
        }
      }
    };
    timer = setTimeout(ask, DEBOUNCE_MS);
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  });

  const days = $derived(windowDays(rep ?? undefined) ?? FRIEZE_DAYS);
  const bars = $derived(rep?.state === 'ok' ? dayBars(rep, events) : []);
  const messages = $derived((rep?.episodes ?? []).slice(0, 8));
  const eventTotal = $derived((rep?.episodes ?? []).reduce((a, e) => a + (e.events ?? 0), 0));
  const complete = $derived((rep?.count ?? 0) <= (rep?.episodes?.length ?? 0));
  // The objects the episodes name most, and for how long.
  const touched = $derived.by(() => {
    const by = new Map<string, { n: number; ms: number }>();
    for (const e of rep?.episodes ?? []) {
      const k = e.top || '—';
      const v = by.get(k) ?? { n: 0, ms: 0 };
      v.n++;
      v.ms += e.duration_ms;
      by.set(k, v);
    }
    return [...by.entries()].sort((a, b) => b[1].n - a[1].n || b[1].ms - a[1].ms).slice(0, 5);
  });
  // The episodes open as a frieze (the bars of the days and the curve of the object); the table of the objects, or of the messages, is the last view.
  let asTable = $state(false);
  const views = $derived([
    { id: 'frieze', titre: t('al.view.frieze'), picto: 'events' as const, testid: 'replay-view-frieze' },
    { id: 'table', titre: t('rules.view.table'), picto: 'table' as const, testid: 'replay-view-table' },
  ]);
  const hasTable = $derived(events ? messages.length > 0 : touched.length > 0);
  const longest = $derived([...(rep?.episodes ?? [])].sort((a, b) => b.duration_ms - a.duration_ms)[0]);
</script>

<div class="rp" data-testid="rule-replay" data-state={st}>
  {#if targets.length > 1}
    <div class="pick" data-testid="replay-cluster-pick">
      <span class="muted small">{t('rules.rp.pickCluster')}</span>
      {#if targets.length <= 6}
        <Blocks label={t('rules.rp.pickCluster')} bare name="replay-cluster" choices={targets.map((c) => ({ value: c, text: c }))} value={target} onchange={(c) => (target = c)} />
      {:else}
        <select class="sel" value={target} onchange={(e) => (target = e.currentTarget.value)} aria-label={t('rules.rp.pickCluster')} data-testid="replay-cluster-select">
          {#each targets as c (c)}<option value={c}>{c}</option>{/each}
        </select>
      {/if}
    </div>
  {/if}
  <h3>{t(events ? 'rules.rp.titleEvents' : 'rules.rp.title', { n: days, cluster: target })}</h3>
  {#if st === 'invalid'}
    <p class="muted" data-testid="replay-note">{t(events && !(rule as { types?: unknown[] }).types?.length ? 'rules.rp.needsType' : 'rules.rp.invalid')}</p>
  {:else if st === 'waiting'}
    <p class="muted" data-testid="replay-note">{t('rules.rp.waiting')}</p>
  {:else if st === 'pending'}
    <p class="muted" data-testid="replay-note">{t('rules.rp.pending', { cluster: target })}</p>
  {:else if st === 'long'}
    <p class="warn" data-testid="replay-note">{t('rules.rp.long')}</p>
  {:else if st === 'busy'}
    <p class="warn" data-testid="replay-note">{t('rules.rp.busy')}</p>
  {:else if st === 'unreplayable'}
    <p class="muted" data-testid="replay-note">{rep?.reason === 'journal' ? t('rules.rp.unreplayable.journal') : rep?.metric ? t('rules.rp.unreplayable.metric', { metric: tk(`rules.metric.${rep.metric}`, {}, rep.metric) }) : t('rules.rp.unreplayable')}</p>
  {:else if st === 'failed'}
    <p class="warn" data-testid="replay-note">{t('rules.rp.failed', { why })}</p>
  {:else if st === 'error'}
    <p class="warn" data-testid="replay-note">{t('rules.rp.error', { why })}</p>
  {:else if rep}
    {#if events}
      {#if rep.count}
        <p class="verdict" data-testid="replay-verdict">{t('rules.rpe.verdict', { times: tn('rules.rpe.times', rep.count), events: complete ? ` (${tn('rules.rpe.events', eventTotal)})` : '' })}</p>
      {:else}
        <p class="verdict" data-testid="replay-verdict">{t('rules.rpe.never')}</p>
      {/if}
    {:else if rep.count}
      <p class="verdict" data-testid="replay-verdict">{t('rules.rp.verdict', { rang: tn('rules.rang', rep.count), total: duration(rep.total_ms ?? 0) })}</p>
      {#if longest}<p class="note" data-testid="replay-longest">{t('rules.rp.longest', { date: shortDate(longest.start), d: duration(longest.duration_ms) })}</p>{/if}
    {:else}
      <p class="verdict" data-testid="replay-verdict">{t('rules.rp.never')}</p>
    {/if}
    {#if rep.alone && !events}
      <p class="note" data-testid="replay-alone">{t('rules.rp.alone', { with: tn('rules.rp.n', rep.count ?? 0), alone: tn('rules.rp.n', rep.alone.count) })}</p>
      <span class="cmp" aria-hidden="true" data-testid="replay-alone-bars" title={t('rules.rp.aloneBars')}>
        <i class="a" style="--w:{Math.max(rep.alone.count, rep.count ?? 0) ? (rep.alone.count / Math.max(rep.alone.count, rep.count ?? 0)) * 100 : 0}"></i>
        <i class="w" style="--w:{Math.max(rep.alone.count, rep.count ?? 0) ? ((rep.count ?? 0) / Math.max(rep.alone.count, rep.count ?? 0)) * 100 : 0}"></i>
      </span>
    {/if}
    {#if (rep.count ?? 0) > SENSITIVE_OVER}<p class="warn small" data-testid="replay-mention" data-kind="sensitive">{t('rules.sensitive', { n: SENSITIVE_OVER, window: tn('rules.days', days) })}</p>{/if}
    {#if rep.fine_from}<p class="muted small" data-testid="replay-mention" data-kind="fine">{t('rules.fine', { date: dateTime(rep.fine_from) })}</p>{/if}
    {#if rep.coarse}<p class="muted small" data-testid="replay-mention" data-kind="coarse" title={t('rules.coarse.tip')}>{t('rules.rp.coarse')}</p>{/if}
    {#if days < FRIEZE_DAYS}<p class="warn small" data-testid="replay-mention" data-kind="short">{tn(events ? 'rules.rpe.short' : 'rules.short', days)}</p>{/if}
    {#if rep.capped}<p class="muted small" data-testid="replay-mention" data-kind="capped">{t('rules.capped', { n: 500 })}</p>{/if}
    {#if hasTable}<span data-testid="replay-view"><ViewSwitch items={views} valeur={asTable ? 'table' : 'frieze'} onchange={(v) => (asTable = v === 'table')} /></span>{/if}
    {#if asTable && hasTable}
      {#if events && messages.length}
        <table class="data msgs" data-testid="replay-messages">
          <thead><tr><th>{t('rules.rpe.col.message')}</th><th>{t('rules.rpe.col.events')}</th><th>{t('rules.rpe.col.objects')}</th></tr></thead>
          <tbody>
            {#each messages as m (m.start)}
              <tr data-testid="replay-message"><td>{dateTime(m.start)}</td><td>{m.events ?? 0}</td><td><span class="mono">{m.top}</span>{#if m.objects > 1} <span class="muted">{t('events.others', { n: m.objects - 1 })}</span>{/if}</td></tr>
            {/each}
          </tbody>
        </table>
      {:else if touched.length}
        <h4>{t('rules.rp.objects')}</h4>
        <ul class="objs" data-testid="replay-objects">
          {#each touched as [name, v] (name)}<li><span class="mono">{name}</span> <span class="muted">{t('rules.rp.objectLine', { n: v.n, d: duration(v.ms) })}</span></li>{/each}
        </ul>
      {/if}
    {:else}
      <span class="fr" aria-hidden="true" data-testid="replay-bars">
        {#each bars as b}<i class:z={!b.none && !b.h} class:n={b.none} style="--h:{b.none ? -1 : b.h}" title={b.none ? '' : `${shortDate(b.at)} · ${duration(b.amount)}`}></i>{/each}
      </span>
      <p class="note">{t(events ? 'rules.rpe.bars' : 'rules.rp.bars')}</p>
      {#if rep.top && !events}
        <RuleReplayChart top={rep.top} threshold={typeof (rule as { value?: unknown }).value === 'number' ? (rule as { value: number }).value : undefined} metric={tk(`rules.metric.${(rule as { metric?: string }).metric ?? ''}`, {}, (rule as { metric?: string }).metric ?? '')} {days} />
      {/if}
    {/if}
    {#if rep.to}<p class="note">{dateTime(rep.to)}</p>{/if}
    {#if targets.length > 1}<p class="note" data-testid="replay-cluster-note">{t('rules.rp.thisCluster', { cluster: target })}</p>{/if}
  {/if}
  <p class="note" data-testid="replay-noread">{t(events ? 'rules.rpe.noRead' : 'rules.rp.noRead')}</p>
</div>

<style>
  .rp {
    padding: var(--s3) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--panel);
    box-shadow: var(--shadow);
    min-width: 0;
  }
  h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  h4 {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t1);
  }
  p {
    margin: var(--s1) 0;
  }
  .verdict {
    font-size: var(--t3);
  }
  .note,
  .small {
    font-size: var(--t1);
    color: var(--muted);
  }
  .warn {
    color: var(--warn-ink);
  }
  .objs {
    margin: 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  .fr {
    display: inline-flex;
    align-items: flex-end;
    gap: var(--s1);
    height: 44px;
    padding-bottom: 0;
    border-bottom: 1px solid var(--border-strong);
  }
  .fr i {
    display: block;
    width: 12px;
    height: max(calc(var(--h) * 1%), 2px);
    background: var(--warn);
    border-radius: 0;
  }
  .cmp {
    display: grid;
    gap: var(--s1);
    max-width: 220px;
  }
  .cmp i {
    display: block;
    height: 6px;
    width: max(calc(var(--w) * 1%), 2px);
    background: var(--border-strong);
  }
  .cmp i.w {
    background: var(--warn);
  }
  .fr i.z {
    background: var(--border-strong);
  }
  .fr i.n {
    height: 60%;
    background: repeating-linear-gradient(135deg, var(--muted) 0 2px, transparent 2px 4px);
    opacity: 0.45;
  }
</style>
