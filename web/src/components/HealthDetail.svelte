<script lang="ts">
  // The detail of a cell of the grid of health: the curve of the age of the data over the last hour (kept in the memory of the server
  // only, and said so), the last success, the delay, the recent error, the other sources of the cluster, and for a cluster never joined
  // the command that tests the connection. What the cause is (a mute broker, a refused right, a lost cluster) is told in words that never
  // pass for the state of the cluster itself.
  import { api, type HealthCluster, type HealthCurve, type HealthErrorGroup, type HealthSource } from '../lib/api';
  import { copyText } from '../lib/clipboard';
  import { duration, timeOfDay } from '../lib/format';
  import { ageText, causesOf, rightText, sourceName } from '../lib/healthText';
  import { t, tk } from '../lib/i18n';
  import { health } from '../lib/health.svelte';
  import { tip } from '../lib/tip';

  let { cluster, source, startedAt, errors, onclose }: { cluster: HealthCluster; source: HealthSource; startedAt: number; errors: HealthErrorGroup[]; onclose: () => void } = $props();

  const cell = $derived(cluster.cells.find((c) => c.source === source));
  let curve = $state<HealthCurve | null>(null);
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

  const mine = $derived(errors.filter((e) => e.cluster === cluster.id && e.source === source));
  const others = $derived(cluster.cells.filter((c) => c.source !== source && (c.level === 'warn' || c.level === 'bad')).map((c) => sourceName(c.source)));
  const command = $derived(`koncierge check -cluster ${cluster.id}`);
  const late = $derived(cell && cell.every_ms ? Math.max(0, cell.age_ms - Math.max(cell.every_ms, cell.paced_ms ?? 0)) : 0);

  // The curve, drawn: time in x over the hour, the age in y up to the larger of the age seen and the red limit.
  const W = 360;
  const H = 110;
  const geometry = $derived.by(() => {
    if (!curve || !curve.points.length) return null;
    const pts = curve.points;
    const t1 = pts[pts.length - 1].at;
    const t0 = t1 - 3_600_000;
    const top = Math.max(curve.bad_after_ms, ...pts.map((p) => p.age_ms), 1) * 1.05;
    const x = (at: number) => 8 + ((at - t0) / 3_600_000) * (W - 16);
    const y = (age: number) => H - 14 - (Math.max(age, 0) / top) * (H - 24);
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
    return { d, warn: curve.warn_after_ms ? y(curve.warn_after_ms) : null, bad: curve.bad_after_ms ? y(curve.bad_after_ms) : null, from: x(Math.max(curve.started_at, t0)) };
  });
  const memory = $derived(curve ? (Date.now() - curve.started_at < 3_600_000 ? 'kh.detail.curve.since' : 'kh.detail.curve.full') : 'kh.detail.curve.full');

  async function copy() {
    copied = await copyText(command);
    setTimeout(() => (copied = false), 2000);
  }
</script>

{#if cell}
  <section class="panel detail" data-testid="health-detail">
    <h2>{t('kh.detail.title', { source: sourceName(source), cluster: cluster.name })}</h2>
    <button type="button" class="close" onclick={onclose} data-testid="health-detail-close">{t('common.close')}</button>
    <p class="st {cell.level}" data-testid="health-detail-state">{tk(`kh.state.${cell.state}`)}</p>

    {#if cell.state === 'never' && cell.level !== 'none'}
      <p class="note" data-testid="health-detail-never">{t('kh.detail.never')}</p>
    {:else if cell.state === 'lost'}
      <p class="note">{t('kh.detail.lost')}</p>
    {:else if cell.state === 'blocked'}
      <p class="note" data-testid="health-detail-blocked">{t('kh.detail.blocked')}</p>
    {:else}
      <!-- A refusal and a mute broker can hold together: each is told, neither hides the other. -->
      {#each causesOf(cell) as cause, i (cause)}
        <p class="note" data-testid={i === 0 ? 'health-detail-cause' : `health-detail-cause-${cause}`}>{tk(`kh.detail.cause.${cause}`)}</p>
      {/each}
    {/if}

    {#if cell.agents?.length}
      <h3>{t('kh.detail.agents')}</h3>
      <div class="agents" data-testid="health-agents" role="list">
        {#each cell.agents as a (a.name)}
          <span class="sq {a.state}" role="listitem" use:tip={`${a.name} : ${tk(`kh.detail.agent.${a.state}`)}`} data-testid={`health-agent-${a.name}`} data-state={a.state}>{a.name}</span>
        {/each}
      </div>
    {/if}

    {#if cell.state !== 'off' && cell.state !== 'sim'}
      <h3>{t('kh.detail.curve')}</h3>
      {#if geometry}
        <svg viewBox="0 0 {W} {H}" class="spk" role="img" aria-label={t('kh.detail.curve')} data-testid="health-curve">
          <line x1="8" y1={H - 14} x2={W - 8} y2={H - 14} class="ax" />
          {#if geometry.bad !== null}<line x1="8" y1={geometry.bad} x2={W - 8} y2={geometry.bad} class="lim bad" />{/if}
          {#if geometry.warn !== null}<line x1="8" y1={geometry.warn} x2={W - 8} y2={geometry.warn} class="lim warn" />{/if}
          <rect x="8" y="2" width={Math.max(0, geometry.from - 8)} height={H - 16} class="before" />
          <path d={geometry.d} class="ln" />
        </svg>
        {#if curve && curve.warn_after_ms}
          <p class="muted small">{t('kh.detail.curve.warn', { limit: ageText(curve.warn_after_ms) })} · {t('kh.detail.curve.bad', { limit: ageText(curve.bad_after_ms) })}</p>
        {/if}
      {:else}
        <p class="muted small">{t('kh.detail.curve.empty')}</p>
      {/if}
      <p class="muted small" data-testid="health-curve-memory">{t(memory as 'kh.detail.curve.since', { age: curve ? duration(Date.now() - curve.started_at) : '' })}</p>
    {/if}

    <dl class="kv">
      {#if cell.state !== 'off' && cell.state !== 'sim'}
        <dt>{t('kh.detail.last')}</dt>
        <dd>
          {#if cell.last_ok_at_ms}
            {t(cell.every_ms ? 'kh.detail.last.value' : 'kh.detail.last.demand', { time: timeOfDay(cell.last_ok_at_ms, true), age: ageText(cell.age_ms), every: cell.every_ms ? duration(cell.every_ms) : '' })}
          {:else}
            {t('kh.detail.last.never')}
          {/if}
        </dd>
      {/if}
      {#if late > 0 && (cell.state === 'late' || cell.state === 'failing')}
        <dt>{t('kh.detail.late')}</dt>
        <dd>{t('kh.detail.late.value', { late: ageText(late) })}</dd>
      {/if}
      {#if cell.failures}
        <dt>{t('kh.detail.attempts')}</dt>
        <dd>{t('kh.detail.attempts.value', { n: cell.failures, time: cell.last_at_ms ? timeOfDay(cell.last_at_ms, true) : '—' })}</dd>
      {/if}
      {#if mine.length || cell.err}
        <dt>{t('kh.detail.error')}</dt>
        <dd data-testid="health-detail-error">
          {mine[0]?.sample ?? cell.err}
          {#if mine[0]}<span class="muted">({t('kh.detail.error.count', { n: mine[0].count })})</span>{/if}
        </dd>
      {/if}
      {#if cell.rights?.length}
        <dt>{t('kh.state.denied')}</dt>
        <dd data-testid="health-detail-rights">{cell.rights.map(rightText).join(', ')}</dd>
      {/if}
      <dt>{t('kh.detail.others')}</dt>
      <dd>{others.length ? t('kh.detail.others.not', { sources: others.join(', ') }) : t('kh.detail.others.ok')}</dd>
    </dl>

    {#if cell.muted?.length}
      <p class="small">
        {#each cell.muted as id (id)}<a href={`/c/${encodeURIComponent(cluster.id)}/b/${id}`}>{t('kh.detail.broker', { id })}</a>{' '}{/each}
      </p>
    {/if}

    {#if cell.state === 'never' && cell.level !== 'none'}
      <p class="small">{t('kh.detail.check')}</p>
      <div class="cmd">
        <code data-testid="health-detail-command">{command}</code>
        <button type="button" onclick={copy}>{copied ? t('kh.detail.copied') : t('kh.detail.copy')}</button>
      </div>
    {/if}
    <span hidden data-started={startedAt}></span>
  </section>
{/if}

<style>
  h2 {
    margin: 0 0 var(--s1);
    font-size: var(--t3);
  }
  h3 {
    margin: var(--s3) 0 var(--s1);
    font-size: var(--t1);
  }
  .st {
    margin: 0 0 var(--s1);
    font-weight: 600;
    font-size: var(--t2);
  }
  .st.warn {
    color: var(--warn-ink);
  }
  .st.bad {
    color: var(--bad-ink);
  }
  .st.ok {
    color: var(--ok-ink);
  }
  .note {
    margin: var(--s1) 0;
    padding: var(--s2) var(--s2);
    border: 1px solid var(--note-border);
    background: var(--note);
    border-radius: var(--r1);
    color: var(--note-ink);
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
    margin: var(--s1) 0;
  }
  .spk {
    display: block;
    width: 100%;
    height: auto;
  }
  .ax {
    stroke: var(--border-strong);
    stroke-width: 1;
  }
  .lim {
    stroke-width: 1;
    stroke-dasharray: 4 3;
  }
  .lim.warn {
    stroke: var(--warn);
  }
  .lim.bad {
    stroke: var(--bad);
  }
  .ln {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.8;
    stroke-linejoin: round;
  }
  /* Before the start of the server nothing is known: hatched, never a flat line at zero. */
  .before {
    fill: color-mix(in srgb, var(--muted) 12%, transparent);
  }
  .kv {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s2);
    font-size: var(--t1);
    margin: var(--s2) 0 0;
  }
  .kv dt {
    color: var(--muted);
  }
  .kv dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .cmd {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    background: var(--well);
    border: 1px solid var(--tile-border);
    font-family: var(--mono);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .cmd button {
    flex: none;
    font-family: var(--font);
    font-size: var(--t1);
    padding: 0 var(--s2);
  }
  /* The agents, a square per broker: green answers, hatched orange is mute, dashed refuses, grey is not tried. */
  .agents {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin: var(--s1) 0 var(--s2);
  }
  .sq {
    min-width: 1.7rem;
    padding: var(--s1) var(--s1);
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
