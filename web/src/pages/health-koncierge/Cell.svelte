<script lang="ts">
  import { reading, span as readSpan } from '../../lib/readout';
  import Ways from '../../components/frame/Ways.svelte';
  // One source of one cluster, in the right column: its state, its last reading and its rhythm, what failed with its own words,
  // the age of the last hour, and what can be done. What the cause is never passes for the state of the cluster itself.
  import { api, type HealthCluster, type HealthCurve, type HealthErrorGroup, type HealthRight, type HealthSource } from '../../lib/api';
  import { copyText } from '../../lib/clipboard';
  import { duration, timeOfDay } from '../../lib/format';
  import { ageText, causesOf, rightText, sourceName } from '../../lib/healthText';
  import { health } from '../../lib/health.svelte';
  import { t, tk, tn } from '../../lib/i18n';
  import { closesOthers } from '../../lib/rights';
  import { href } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { tip } from '../../lib/tip';
  import { agentsRefused, grantLines, outside, span } from './shape';

  let { cluster, source, errors }: { cluster: HealthCluster; source: HealthSource; errors: HealthErrorGroup[] } = $props();

  const cell = $derived(cluster.cells.find((c) => c.source === source));
  let curve = $state<HealthCurve | null>(null);
  let grant = $state<{ of: string; lines: string[] } | null>(null);
  let copied = $state(false);

  // The curve is read again with the health (every 10 s), and when another cell is picked.
  $effect(() => {
    const id = cluster.id;
    const src = source;
    void health.lastOkAt;
    const ctrl = new AbortController();
    api
      .konciergeCurve(id, src, ctrl.signal)
      .then((c) => (curve = c))
      .catch(() => {});
    return () => ctrl.abort();
  });

  const creds = $derived(!!cell && agentsRefused(cell));
  const refused = $derived<HealthRight[]>((cell?.rights?.length ? cell.rights : cell?.right ? [cell.right] : []).filter((r) => r.operation !== 'Authenticate'));
  // A server that no longer answers: what was on time is not said so any more.
  const down = $derived(health.down);
  const wanted = $derived(refused.map((r) => `${r.operation} ${r.resource ?? ''}`).join('|'));
  // The lines of kafka-acls that grant a refused right are those of the page of the rights, asked once for this source.
  $effect(() => {
    const id = cluster.id;
    const keys = wanted;
    if (!keys) return;
    const ctrl = new AbortController();
    api
      .konciergeRights(ctrl.signal)
      .then((r) => {
        const rights = r.clusters.find((c) => c.id === id)?.rights ?? [];
        grant = { of: `${id} ${keys}`, lines: grantLines(rights, keys.split('|')) };
      })
      .catch(() => {});
    return () => ctrl.abort();
  });

  // A cluster never joined is tested from the server; a refused right is granted by the lines of kafka-acls.
  const never = $derived(cell?.state === 'never' && cell.level !== 'none');
  const command = $derived(never ? `koncierge check -cluster ${cluster.id}` : grant?.of === `${cluster.id} ${wanted}` ? grant.lines.join('\n') : '');
  const mine = $derived(errors.filter((e) => e.cluster === cluster.id && e.source === source));
  const others = $derived(cluster.cells.filter((c) => c.source !== source && outside(c)).map((c) => low(c.source)));
  const inTime = $derived(!down && cluster.cells.some((c) => c.source !== source && c.level === 'ok'));
  const late = $derived(cell && cell.every_ms && (cell.state === 'late' || cell.state === 'failing') ? Math.max(0, cell.age_ms - Math.max(cell.every_ms, cell.paced_ms ?? 0)) : 0);
  const tone = $derived(cell?.level === 'warn' || cell?.level === 'bad' ? cell.level : '');
  const stateText = $derived.by(() => {
    if (!cell) return '';
    if (down && cell.state === 'ok') return t('kb.state.unknown');
    if (cell.state === 'partial') return t('kb.state.partial');
    if (cell.state === 'never') return t(cell.level === 'none' ? 'kh.state.pending' : 'kb.state.never');
    return tk(`kh.state.${cell.state}`);
  });
  const read = $derived(cell && cell.state !== 'off' && cell.state !== 'sim');

  const low = (s: HealthSource) => (s === 'connect' ? sourceName(s) : sourceName(s).toLowerCase());

  // The hour in x; the age in y, up to a little over the first limit, or over the oldest age seen.
  const W = 227;
  const H = 74;
  const geometry = $derived.by(() => {
    const pts = curve?.cluster === cluster.id && curve.source === source ? curve.points : [];
    if (!curve || !pts.some((p) => p.age_ms >= 0)) return null;
    const t1 = pts[pts.length - 1].at;
    const t0 = t1 - 3_600_000;
    const top = Math.max(curve.warn_after_ms * 1.12, ...pts.map((p) => p.age_ms * 1.05), 1);
    const x = (at: number) => Math.max(0, ((at - t0) / 3_600_000) * W);
    const y = (age: number) => H - 16 - (age / top) * (H - 20);
    // A reading that never came has no age: the line is cut there, not drawn at zero.
    let d = '';
    let pen = false;
    for (const p of pts) {
      if (p.age_ms < 0) pen = false;
      else {
        d += `${pen ? 'L' : 'M'}${x(p.at).toFixed(1)} ${y(p.age_ms).toFixed(1)}`;
        pen = true;
      }
    }
    return { d, t0, t1, warn: curve.warn_after_ms ? y(curve.warn_after_ms) : null, bad: curve.bad_after_ms && curve.bad_after_ms <= top ? y(curve.bad_after_ms) : null, from: x(curve.started_at) };
  });
  const memory = $derived.by(() => {
    if (!curve) return '';
    const age = Date.now() - curve.started_at;
    const limits = curve.warn_after_ms ? `${t('kh.detail.curve.warn', { limit: ageText(curve.warn_after_ms) })} · ${t('kh.detail.curve.bad', { limit: ageText(curve.bad_after_ms) })}\n` : '';
    return limits + t(age < 3_600_000 ? 'kh.detail.curve.since' : 'kh.detail.curve.full', { age: duration(age) });
  });

  // The curve is read a minute at a time; a minute without a reading is said unmeasured.
  const MINUTE = 60_000;
  const readAt = (i: number) => {
    const from = geometry!.t0 + i * MINUTE;
    const near = curve!.points.filter((p) => p.at >= from && p.at < from + MINUTE).at(-1);
    return { when: readSpan(from, MINUTE), lines: [{ key: 'age', colour: 'var(--series-1)', name: t('kb.side.curve'), value: near && near.age_ms >= 0 ? ageText(near.age_ms) : null }] };
  };

  async function copy() {
    copied = await copyText(command);
    setTimeout(() => (copied = false), 2000);
  }
</script>

{#if cell}
  <dl>
    <dt>{t('kb.side.source')}</dt>
    <dd>{low(source)}</dd>
    <dt>{t('kb.side.state')}</dt>
    <!-- A mute broker is already what to do says: its longer words stay in the bubble of the state. -->
    <dd class={tone} data-testid="health-detail-state" use:tip={causesOf(cell).includes('broker_mute') ? t('kh.detail.cause.broker_mute') : ''}>{stateText}</dd>
    {#if read}
      <dt>{t('kb.side.last')}</dt>
      <dd use:tip={cell.last_ok_at_ms ? t(cell.every_ms ? 'kh.detail.last.value' : 'kh.detail.last.demand', { time: timeOfDay(cell.last_ok_at_ms, true), age: ageText(cell.age_ms), every: duration(cell.every_ms ?? 0) }) : t('kh.detail.last.never')}>
        {cell.last_ok_at_ms ? timeOfDay(cell.last_ok_at_ms) : t('kb.side.none')}
      </dd>
      <dt>{t('kb.side.pace')}</dt>
      <dd use:tip={cell.paced_ms && cell.every_ms && cell.paced_ms > cell.every_ms ? t('kh.cell.paced', { every: duration(cell.paced_ms) }) : ''}>{cell.every_ms ? span(cell.every_ms) : t('kh.state.demand')}</dd>
    {/if}
    {#if late > 0}
      <dt>{t('kh.detail.late')}</dt>
      <dd>+{ageText(late)}</dd>
    {/if}
    {#if cell.failures}
      <dt>{t('kb.side.attempts')}</dt>
      <dd use:tip={t('kh.detail.attempts.value', { n: cell.failures, time: cell.last_at_ms ? timeOfDay(cell.last_at_ms, true) : '—' })}>{cell.failures}</dd>
    {/if}
    {#if refused.length}
      <dt>{t('kb.side.right')}</dt>
      <dd data-testid="health-detail-rights">{refused.map(rightText).join(', ')}</dd>
    {/if}
    <dt>{t('kb.side.others')}</dt>
    <dd use:tip={others.length ? '' : inTime ? t('kh.detail.others.ok') : ''}>{others.length ? t('kb.side.also', { sources: others.join(', ') }) : inTime ? t('kh.state.ok') : '—'}</dd>
  </dl>

  {#if mine.length || cell.err}
    <div data-testid="health-detail-error">
      {#each mine as e (e.sample)}
        <p class="muted" use:tip={t('kb.fails.last', { time: timeOfDay(e.last_at) })}>{e.sample} <small>({tn('kh.detail.error.count', e.count, { n: e.count })})</small></p>
      {:else}
        <p class="muted">{cell.err}</p>
      {/each}
    </div>
  {/if}

  {#if cell.agents?.length}
    <p class="muted cap">{t('kh.detail.agents')}</p>
    <div class="agents" data-testid="health-agents" role="list">
      {#each cell.agents as a (a.name)}
        <span class="sq {down && a.state === 'ok' ? 'never' : a.state}" role="listitem" use:tip={`${a.name} : ${tk(`kh.detail.agent.${a.state}`)}`} data-testid={`health-agent-${a.name}`} data-state={a.state}>{a.name}</span>
      {/each}
    </div>
  {/if}

  {#if read && geometry}
    <p class="muted cap" use:tip={memory} data-testid="health-curve-memory">{t('kb.side.curve')}</p>
    <div>
      <svg viewBox="0 0 {W} {H}" role="img" aria-label={t('kb.side.curve')} data-testid="health-curve" use:reading={{ n: 60, x0: 0, x1: W, top: 2, bottom: H - 16, read: readAt }}>
        <!-- Before the start of the server nothing is known: hatched, never a flat line at zero. -->
        <defs><pattern id="kb-unknown" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><path class="hatch" d="M1 0v6" /></pattern></defs>
        <rect x="0" y="2" width={geometry.from} height={H - 18} rx="4" fill="url(#kb-unknown)" />
        <path class="axis" d="M0 {H - 16}H{W}" />
        {#if geometry.bad !== null}<path class="lim bad" d="M0 {geometry.bad}H{W}" />{/if}
        {#if geometry.warn !== null}<path class="lim warn" d="M0 {geometry.warn}H{W}" />{/if}
        <path class="line" d={geometry.d} data-curve="age" />
        <text x="0" y={H - 3}>{timeOfDay(geometry.t0)}</text>
        <text x={W} y={H - 3} text-anchor="end">{timeOfDay(geometry.t1)}</text>
        {#if geometry.warn !== null}<text x={W} y={geometry.warn + 14} text-anchor="end">{t('kh.detail.curve.warn', { limit: span(curve!.warn_after_ms) })}</text>{/if}
      </svg>
    </div>
  {:else if read && curve && !curve.points.length}
    <p class="muted">{t('kh.detail.curve.empty')}</p>
  {/if}

  {#if command}
    {#if closesOthers(command)}<p class="warn" data-testid="health-closes-note">{t('wizard.rights.closes')}</p>{/if}
    <code data-testid="health-detail-command">{command}</code>
  {/if}
  <p class="links">
    {#if command}<button type="button" class="act" onclick={copy}>{copied ? t('kr.copied') : t('krb.copy')}</button>{/if}
  </p>
  <!-- The page of the rights is for the super administrators only. -->
  <Ways
    ways={[
      ...(cell.muted ?? []).map((id) => ({ href: href(`/c/${encodeURIComponent(cluster.id)}/b/${id}`) })),
      ...(refused.length && session.info?.super ? [{ href: href(`/koncierge/rights?cluster=${encodeURIComponent(cluster.id)}`) }] : []),
      { href: href(`/c/${encodeURIComponent(cluster.id)}`) },
    ]}
  />

  <!-- A refusal and a mute broker can hold together: each is told, neither hides the other. -->
  {#if never}
    <p class="muted" data-testid="health-detail-never">{t('kh.detail.never')}</p>
  {:else if cell.state === 'lost'}
    <p class="muted">{t('kh.detail.lost')}</p>
  {:else if cell.state === 'blocked'}
    <p class="muted" data-testid="health-detail-blocked">{t('kh.detail.blocked')}</p>
  {:else}
    {#if creds}<p class="muted" data-testid="health-detail-cause">{t('kb.side.creds')}</p>{/if}
    {#each causesOf(cell).filter((c) => c !== 'broker_mute' && !(creds && c === 'source_denied')) as cause, i (cause)}
      <p class="muted" data-testid={i === 0 ? 'health-detail-cause' : `health-detail-cause-${cause}`}>{tk(`kh.detail.cause.${cause}`)}</p>
    {/each}
  {/if}
{/if}

<style>
  p {
    font-size: var(--t2);
  }
  .muted {
    overflow-wrap: anywhere;
  }
  .cap {
    margin-bottom: var(--s1);
  }
  p.warn,
  dd.warn {
    color: var(--warn-ink);
  }
  dd.bad {
    color: var(--bad-ink);
  }
  svg {
    display: block;
    width: 100%;
    max-width: 18rem;
    height: auto;
  }
  text {
    fill: var(--muted);
    font-size: var(--t1);
  }
  .hatch {
    stroke: var(--border-strong);
    stroke-width: 2;
  }
  .axis {
    stroke: var(--border-strong);
  }
  .lim {
    stroke-width: 1.5;
  }
  .lim.warn {
    stroke: var(--warn);
  }
  .lim.bad {
    stroke: var(--bad);
  }
  .line {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.3;
    stroke-linejoin: round;
  }
  code {
    display: block;
    margin: var(--s2) 0;
    padding: var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    font-family: var(--mono);
    font-size: var(--t1);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .links {
    display: grid;
    justify-items: start;
    gap: var(--s1);
  }
  /* The agents, a square per broker: green answers, hatched orange is mute, dashed refuses, grey is not tried. */
  .agents {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .sq {
    min-width: 1.7rem;
    padding: var(--s1);
    text-align: center;
    font-family: var(--mono);
    font-size: var(--t1);
    border: 1px solid var(--ok);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--ok) 14%, var(--surface));
    color: var(--ok-ink);
  }
  .sq.silent {
    border-color: var(--warn);
    color: var(--warn-ink);
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 22%, transparent) 0 5px, transparent 5px 10px);
  }
  .sq.denied {
    border: 1px dashed var(--warn);
    color: var(--warn-ink);
    background: transparent;
  }
  .sq.never {
    border: 1px dashed var(--muted);
    color: var(--muted);
    background: transparent;
  }
</style>
