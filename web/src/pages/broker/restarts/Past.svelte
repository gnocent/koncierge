<script lang="ts">
  // The restarts of a broker, every one from the same zero: away, then its copies catching up, then leading again (past.ts). On top, what is
  // expected, or how far the stop going on is. A duration that is not measured draws nothing.
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { BrokerRuns } from '../../../lib/api/home';
  import { leftOf, pendingDeparture } from '../../../lib/brokerRuns';
  import { duration, num, shortDate, timeOfDay } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { href, router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { luParam, type Lu } from './address';
  import { chosen, fromDeparture, past, took, type Run, type Spans, isHabit } from './past';

  let {
    runs: read_,
    failed,
    cluster,
    id,
    at,
    lost = false,
    silentSince,
    lu,
    ready = false,
    auto = false,
  }: {
    /** Absent: not read yet, or the reading failed (`failed` says why). */
    runs?: BrokerRuns;
    failed?: string;
    cluster: string;
    id: number;
    at: number | undefined;
    lost?: boolean;
    silentSince?: number;
    lu: Lu | null;
    /** The answer above is « yes ». */
    ready?: boolean;
    auto?: boolean;
  } = $props();

  const runs = $derived<BrokerRuns>(read_ ?? { at: 0, state: 'live', items: [] } as unknown as BrokerRuns);
  // A departure without return that the answer above does not say: its return is not established.
  const pending = $derived(pendingDeparture(runs.items, lost));

  const data = $derived(past(fromDeparture(runs)));
  const pick = $derived(chosen(data, lu, auto));
  const read = $derived(runs.state === 'live');
  const count = $derived(data.named.length + (data.rest?.runs.length ?? 0));
  const since = $derived(runs.from === undefined ? '' : shortDate(runs.from));
  const title = $derived(
    since === '' ? t('brst.past.title') : data.rest ? tn('brst.past.countSince', count, { date: since }) : t('brst.past.titleSince', { date: since }),
  );

  const said = (ms: number | undefined) => (ms === undefined ? '—' : took(ms, duration));
  const day = (r: Run) => {
    const at = leftOf(r.line) ?? r.line.back_at;
    return at === undefined ? '—' : shortDate(at);
  };
  const howOf = (r: Run) => {
    if (r.line.how === 'abrupt') return t('brst.past.abrupt');
    if (r.line.how !== 'clean') return t('brst.past.unknownHow');
    return r.line.release ? `Kafka ${r.line.release.to}` : t('brst.past.clean');
  };
  const bubbleOf = (r: Run) => {
    const at = leftOf(r.line);
    const head = at === undefined ? t('brst.past.noDeparture') : `${shortDate(at)} ${timeOfDay(at)}`;
    const how = r.line.how === 'abrupt' ? t('runs.note.abrupt') : r.line.how !== 'clean' ? t('runs.note.unknown') : r.line.how_by === 'fetch' ? `${t('runs.how.clean')} ${t('runs.deduced')} : ${t('runs.note.fetch')}` : t('runs.how.clean');
    const back = r.line.back_at === undefined ? t('brst.past.notBack') : t('brst.past.bubble', { away: said(r.down), sync: said(r.sync), lead: said(r.lead) });
    return `${head} : ${how}. ${back}`;
  };
  const choose = (r: Run) => {
    const left = leftOf(r.line);
    if (left !== undefined) router.set({ lu: luParam({ kind: 'run', left }) });
  };
  const onkey = (e: KeyboardEvent, r: Run) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    choose(r);
  };

  const ROW = 30;
  const HEAD = 24;
  const restHigh = $derived(data.rest ? Math.max(48, Math.min(120, data.rest.runs.length * 3)) : 0);
  const expects = $derived(!!data.now || !!data.expected);
  const high = $derived(HEAD + (expects ? ROW : 0) + data.named.length * ROW + (restHigh ? restHigh + 8 : 0) + (count || data.now ? 4 : 64));
  const ticks = $derived(data.max ? Array.from({ length: Math.floor(data.max / data.step) + 1 }, (_, i) => i * data.step) : []);
</script>

{#snippet bar(s: Spans, x: (v: number) => number, y: number, dash: boolean)}
  {#if s.down !== undefined}<rect x={x(0)} y={y - 7} width={Math.max(3, x(s.down) - x(0))} height="14" rx="2" class="gone" class:dash fill={dash ? 'var(--surface)' : 'url(#gd-stripe-bad)'} />{/if}
  {#if s.down !== undefined && s.sync !== undefined}<rect x={x(s.down)} y={y - 7} width={Math.max(0, x(s.sync) - x(s.down))} height="14" rx="3" class="catch" class:dash fill={dash ? 'var(--surface)' : 'url(#gd-plain)'} />{/if}
  {#if s.lead !== undefined}
    {@const from = s.sync ?? s.down ?? 0}
    <path d="M{x(from)} {y}H{Math.max(x(from), x(s.lead) - 8)}" class="wait" class:dash />
    <g opacity={dash ? 0.55 : 1}><DrawPicto name="crown" x={x(s.lead) - 8} y={y - 8} size={16} /></g>
  {/if}
{/snippet}

{#if !read_}
  {#if failed !== undefined}<p class="note" data-testid="broker-runs-failed">{t('brst.top.runsNotRead')} {t('common.error', { msg: failed })}</p>{/if}
{:else}
<section class="past" aria-label={title} data-testid="broker-restarts-past">
  <DrawDefs />
  <DrawBox label={title} h={high}>
    {#snippet children(w, h)}
      {@const cols = [w - 190, w - 100, w - 12]}
      {@const x0 = 166}
      {@const px = cols[0] - 80}
      {@const x = (v: number) => x0 + (data.max ? Math.min(v, data.max) / data.max : 0) * (px - x0)}
      <text class="b" x="4" y="15" font-size="15">{title}</text>
      {#each ticks as v (v)}
        <path d="M{x(v)} {HEAD - 3}V{h}" class="grid" />
        <!-- A tick under the title says nothing: only its line stays. -->
        {#if v === 0 ? x0 > title.length * 8 + 16 : x(v) > title.length * 8 + 24}<text class="m" x={x(v)} y="15" text-anchor="middle">{v ? said(v) : t('brst.past.stop')}</text>{/if}
      {/each}
      <text class="m" x={cols[0]} y="15" text-anchor="end">{t('brst.past.away')}</text>
      <text class="m" x={cols[1]} y="15" text-anchor="end">{t('brst.past.inSync')}</text>
      <text class="m" x={cols[2]} y="15" text-anchor="end">{t('brst.past.leads')}</text>

      {#if data.now}
        {@const n = data.now}
        {@const c = HEAD + ROW / 2}
        {@const gone = n.down ?? n.elapsed}
        {@const usual = data.expected}
        <g data-row="now">
          <rect x="4" y={HEAD + 0.5} width={w - 8} height={ROW - 1} rx="7" class="now" />
          <text class="b" x="14" y={c + 4.5}>{n.since === undefined ? t('brst.past.now') : t('brst.past.since', { time: timeOfDay(n.since) })}</text>
          {#if usual}{@render bar(usual, x, c, true)}{/if}
          {#if gone !== undefined}<rect x={x(0)} y={c - 7} width={Math.max(3, x(gone) - x(0))} height="14" rx="2" class="gone" fill="url(#gd-stripe-bad)" />{/if}
          {#if n.down !== undefined && n.elapsed !== undefined}<rect x={x(n.down)} y={c - 7} width={Math.max(0, x(n.elapsed) - x(n.down))} height="14" rx="3" class="catch" fill="url(#gd-plain)" />{/if}
          {#if n.elapsed !== undefined}<path d="M{x(n.elapsed)} {HEAD + 3}V{HEAD + ROW - 3}" class="mark" />{/if}
          <text class="b" x={cols[0]} y={c + 4.5} text-anchor="end">{n.down !== undefined ? said(n.down) : n.elapsed !== undefined ? `${said(n.elapsed)}…` : '—'}</text>
          <text class="m" x={cols[1]} y={c + 4.5} text-anchor="end">{n.since !== undefined && isHabit(usual) && usual?.sync !== undefined ? t('brst.past.around', { time: timeOfDay(n.since + usual.sync) }) : '—'}</text>
          <text class="m" x={cols[2]} y={c + 4.5} text-anchor="end">{n.since !== undefined && isHabit(usual) && usual?.lead !== undefined ? t('brst.past.around', { time: timeOfDay(n.since + usual.lead) }) : '—'}</text>
        </g>
      {:else if data.expected}
        {@const u = data.expected}
        {@const c = HEAD + ROW / 2}
        <g data-row="expected" use:tip={u.of === 'others' ? tn('brst.past.fromOthers', u.runs, { n: num(u.runs) }) : tn('brst.past.fromSelf', u.runs, { n: num(u.runs) })}>
          <text class="b" x="14" y={c + 4.5}>{t(ready ? 'brst.past.ifStops' : isHabit(u) ? 'brst.past.usually' : u.runs === 1 ? 'brst.past.lastTime' : 'brst.past.lastTwo')}</text>
          {@render bar(u, x, c, true)}
          <text class="m" x={cols[0]} y={c + 4.5} text-anchor="end">{said(u.down)}</text>
          <text class="m" x={cols[1]} y={c + 4.5} text-anchor="end">{said(u.sync)}</text>
          <text class="m" x={cols[2]} y={c + 4.5} text-anchor="end">{said(u.lead)}</text>
        </g>
      {/if}

      {@const top = HEAD + (expects ? ROW : 0)}
      {#each data.named as r, i (i)}
        {@const c = top + i * ROW + ROW / 2}
        {@const abrupt = r.line.how === 'abrupt'}
        <g
          class="run"
          role="button"
          tabindex="0"
          aria-pressed={r === pick}
          aria-label={bubbleOf(r)}
          data-run={leftOf(r.line)}
          data-how={r.line.how ?? 'unknown'}
          use:tip={bubbleOf(r)}
          onclick={() => choose(r)}
          onkeydown={(e) => onkey(e, r)}
        >
          <rect x="4" y={c - ROW / 2 + 0.5} width={w - 8} height={ROW - 1} rx="7" class="line" class:abrupt class:picked={r === pick} />
          <text class:b={abrupt} x="14" y={c + 4.5}>{day(r)}</text>
          <text class={abrupt ? 'bad b' : 'm'} x="84" y={c + 4.5}>{howOf(r)}</text>
          {@render bar(r, x, c, false)}
          <text class={abrupt ? 'bad b' : ''} x={cols[0]} y={c + 4.5} text-anchor="end">{said(r.down)}</text>
          <text class={abrupt ? 'bad b' : ''} x={cols[1]} y={c + 4.5} text-anchor="end">{said(r.sync)}</text>
          <text class={abrupt ? 'bad b' : ''} x={cols[2]} y={c + 4.5} text-anchor="end">{said(r.lead)}</text>
        </g>
      {/each}

      {#if data.rest}
        {@const rest = data.rest}
        {@const y = top + data.named.length * ROW + 4}
        {@const lh = restHigh / rest.runs.length}
        {@const mid = y + restHigh / 2}
        <text class="b" x="14" y={mid - 3}>{tn('brst.past.others', rest.runs.length, { n: num(rest.runs.length) })}</text>
        <text class="m" x="14" y={mid + 15}>{t('brst.past.othersClean')}</text>
        {#each rest.runs as r, i (i)}
          <g use:tip={bubbleOf(r)}>
            {#if r.down !== undefined}<rect x={x(0)} y={y + i * lh} width={Math.max(2, x(r.down) - x(0))} height={Math.max(1, lh - 0.5)} class="thin-gone" />{/if}
            {#if r.down !== undefined && r.sync !== undefined}<rect x={x(r.down)} y={y + i * lh} width={Math.max(0, x(r.sync) - x(r.down))} height={Math.max(1, lh - 0.5)} class="thin-catch" />{/if}
          </g>
        {/each}
        <text x={cols[0]} y={mid + 4.5} text-anchor="end">{said(rest.median.down)}</text>
        <text x={cols[1]} y={mid + 4.5} text-anchor="end">{said(rest.median.sync)}</text>
        <text x={cols[2]} y={mid + 4.5} text-anchor="end">{said(rest.median.lead)}</text>
      {/if}

      {#if !count && !data.now}
        {@const c = top + 34}
        <rect x="4" y={top + 8} width={w - 8} height="52" rx="9" class="none" />
        <DrawPicto name="stopwatch" x={18} y={c - 12} size={24} />
        <text class="b" x="54" y={c - 2} data-testid="broker-restarts-none">{!read ? t('brst.past.notFollowed') : since === '' ? t('brst.past.never') : t('brst.past.neverSince', { date: since })}</text>
        <text class="m" x="54" y={c + 17}>{data.expected?.of === 'others' ? tn('brst.past.fromOthers', data.expected.runs, { n: num(data.expected.runs) }) : !read ? t('brst.past.notFollowedWhy') : ''}</text>
      {/if}
    {/snippet}
  </DrawBox>
  {#if !read}
    <p class="note" data-testid="runs-unread">{runs.state === 'failing' ? t('runs.failing') : t('runs.unread')} <a data-go href={href('/settings')}>{t('runs.settings')} ↗</a></p>
  {/if}
  {#if silentSince}<p class="note" data-testid="runs-silent">{t('runs.silent', { at: timeOfDay(silentSince) })}</p>{/if}
  {#if pending?.away && pending.line.left_at}<p class="note" data-testid="runs-away">{t('runs.away', { at: timeOfDay(pending.line.left_at), d: duration(Math.max(0, runs.at - pending.line.left_at)) })} {t('runs.notCounted')}</p>{/if}
  {#if pending && !pending.away && !runs.now}<p class="note" data-testid="runs-back-unknown">{t('runs.backUnknown', { at: timeOfDay(pending.line.left_at ?? 0) })} {t('runs.notCounted')}</p>{/if}
  {#if read && runs.at_least}<p class="note" data-testid="runs-incomplete">{runs.gap_from && runs.gap_to ? t('runs.incompleteAt', { from: timeOfDay(runs.gap_from), to: timeOfDay(runs.gap_to) }) : t('runs.incomplete')}</p>{/if}
</section>
{/if}

<style>
  .past {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin: 0;
    min-width: 0;
  }
  .past:not(:first-child) {
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
  }
  .grid {
    stroke: var(--border);
    fill: none;
  }
  .gone {
    stroke: color-mix(in srgb, var(--bad) 55%, var(--surface));
    stroke-width: 1.2;
  }
  .catch {
    stroke: color-mix(in srgb, var(--muted) 70%, var(--surface));
    stroke-width: 1.2;
  }
  .wait {
    fill: none;
    stroke: color-mix(in srgb, var(--muted) 70%, var(--surface));
    stroke-width: 1.4;
  }
  .dash {
    stroke-dasharray: 3 3;
  }
  .mark {
    stroke: var(--text);
    stroke-width: 1.6;
  }
  .now {
    fill: var(--surface);
    stroke: var(--accent);
    stroke-width: 2;
  }
  .run {
    cursor: pointer;
    outline: none;
  }
  .line {
    fill: transparent;
  }
  .line.abrupt {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
  }
  .line.picked,
  .run:focus-visible .line {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .thin-gone {
    fill: color-mix(in srgb, var(--bad) 55%, var(--surface));
  }
  .thin-catch {
    fill: color-mix(in srgb, var(--muted) 45%, var(--surface));
  }
  .none {
    fill: var(--surface);
    stroke: var(--border-strong);
    stroke-dasharray: 4 3;
  }
  .note {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
