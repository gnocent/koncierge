<script lang="ts">
  // The three steps as cards, the one to do in front, and under them the removals of leaders that concern what stops. The removal is opened
  // by the page (`onremove`); the way back opens here. One write form at a time: `onundo` closes the page's, `reset` closes this one.
  import { untrack } from 'svelte';
  import PlacementAction from '../../../components/PlacementAction.svelte';
  import { timeOfDay } from '../../../lib/format';
  import { t, tk, tn } from '../../../lib/i18n';
  import { enc } from '../../../lib/router.svelte';
  import type { LeadershipAway } from '../../../lib/api/operations';
  import type { Act, Removal, Steps } from './steps';

  let {
    cluster,
    model,
    away,
    failed,
    onremove,
    onundo,
    reset = 0,
  }: {
    cluster: string;
    model: Steps;
    away?: LeadershipAway;
    /** The reading of the removals failed: what is said of them is not sure. */
    failed: boolean;
    onremove: () => void;
    onundo?: () => void;
    reset?: number;
  } = $props();

  let undoing = $state<{ job: number; ready: boolean } | null>(null);
  $effect(() => {
    void cluster;
    void reset;
    untrack(() => (undoing = null));
  });
  const run = (a: Act) => {
    if (a.off) return;
    if (a.kind === 'remove') onremove();
    else if (a.kind !== 'resume') {
      undoing = { job: a.job, ready: a.kind === 'backReady' };
      onundo?.();
    }
  };
  const ID: Record<Act['kind'], string> = { remove: 'restart-ready-away', resume: 'leadership-away-resume', back: 'leadership-away-back', backReady: 'leadership-away-back-ready' };
  const why = (code: string) => tk(`leadership.why.${code}`, {}, t('leadership.why.other', { code }));
  const said = (r: Removal) => {
    const brokers = [...r.d.away].sort((a, b) => a - b).join(', ');
    if (r.held === undefined) return t('leadership.heldUnknown', { brokers });
    return r.held > 0 ? tn('leadership.held', r.held, { brokers }) : tn('leadership.ready', r.d.open, { brokers });
  };
</script>

{#snippet act(a: Act, on: boolean)}
  {#if a.kind === 'resume' && !a.off}
    <a data-go class="act" class:on href={`/c/${enc(cluster)}/moves?job=${a.job}`} data-testid={ID[a.kind]}>{a.text}</a>
  {:else}
    <button type="button" class="act" class:on={on && !a.off} class:off={!!a.off} aria-disabled={a.off ? 'true' : undefined} title={a.off} onclick={() => run(a)} data-testid={ID[a.kind]}>{a.text}</button>
  {/if}
{/snippet}

<ol class="steps" data-testid="broker-three-steps" aria-label={t('phys.broker.steps.title')}>
  {#each model.cards as c (c.n)}
    <li class={c.state} title={t(`phys.broker.steps.${(['away', 'restart', 'back'] as const)[c.n - 1]!}How`)} aria-current={c.state === 'on' ? 'step' : undefined} data-step={c.n} data-state={c.state}>
      <span class="no" aria-hidden="true">{c.state === 'done' ? '✓' : c.n}</span>
      <span class="what"><b>{c.title}</b><span class="sub" class:warn={c.warn} title={c.sub}>{c.sub}</span></span>
      {#if c.state !== 'done'}
        <span class="acts">{#each c.acts as a (a.kind)}{@render act(a, c.state === 'on')}{/each}</span>
      {/if}
    </li>
  {/each}
</ol>

{#if failed || away?.unknown || away?.partial || model.removals.length || (away?.left ?? 0) > 0}
  <section class="removals" data-testid="leadership-away" data-unknown={away?.unknown ? 'true' : 'false'}>
    {#if failed}
      <p class="warn" role="status" data-testid="leadership-away-failed">{t('leadership.failed', { at: timeOfDay(Date.now()) })}</p>
    {:else if away?.unknown}
      <p class="warn" role="status" data-testid="leadership-away-unknown">{t('leadership.unknown', { why: why(away.unknown) })}</p>
    {/if}
    {#if away?.partial}<p class="warn" role="status" data-testid="leadership-away-partial">{t('leadership.partial')}</p>{/if}
    {#each model.removals as r (r.d.job)}
      <p data-testid={`leadership-away-${r.d.job}`} data-state={r.d.state} data-held={r.held ?? ''}>
        <b class:warn={r.held !== 0} data-testid="leadership-away-held">{said(r)}</b>
        <span class="muted">{t('leadership.job', { job: r.d.job })} · {tk(`leadership.state.${r.d.state}`, {}, '')}{r.d.failed > 0 ? ` ${tn('leadership.refused', r.d.failed)}` : ''}</span>
        {#each r.d.away as b (b)}
          {@const n = away?.leaders?.[String(b)]}
          <span class="muted" data-broker={b} data-leaders={n ?? ''}>{t('brst.scope.broker', { id: b })}&nbsp;: {n === undefined ? t('leadership.chipUnknown') : tn('leadership.chip', n)}</span>
        {/each}
        {#each r.acts as a (a.kind)}{@render act(a, false)}{/each}
        <a href={`/c/${enc(cluster)}/moves?job=${r.d.job}`} data-testid="leadership-away-job">{t('leadership.see')} ↗</a>
      </p>
    {/each}
    {#if (away?.left ?? 0) > 0}<p class="muted" data-testid="leadership-away-left">{tn('leadership.left', away?.left ?? 0)}</p>{/if}
  </section>
{/if}

{#if undoing}
  {#key `${undoing.job}-${undoing.ready}`}
    <PlacementAction {cluster} kind="undo" job={undoing.job} readyOnly={undoing.ready} onclose={() => (undoing = null)} />
  {/key}
{/if}

<style>
  .steps {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s5);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    position: relative;
    flex: 1 1 18rem;
    display: flex;
    align-items: center;
    gap: var(--s3);
    min-width: 0;
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  li.on {
    border: 2px solid var(--accent);
  }
  li + li::before {
    content: '→';
    position: absolute;
    left: calc(-1 * var(--s5));
    width: var(--s5);
    text-align: center;
    color: var(--muted);
  }
  .no {
    display: inline-grid;
    flex: none;
    place-items: center;
    width: 1.5rem;
    height: 1.5rem;
    border: 1px solid var(--border-strong);
    border-radius: 50%;
    font-size: var(--t1);
    font-weight: 600;
  }
  .on .no {
    border-color: var(--accent);
    background: var(--accent);
    color: var(--surface);
  }
  .done .no {
    border-color: var(--ok);
    background: color-mix(in srgb, var(--ok) 18%, var(--surface));
    color: var(--ok-ink);
  }
  .what {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-width: 0;
  }
  .sub {
    font-size: var(--t1);
    color: var(--muted);
  }
  .warn {
    color: var(--warn-ink);
  }
  .acts {
    display: flex;
    flex: none;
    flex-direction: column;
    gap: var(--s1);
  }
  .act.on {
    border-color: var(--accent);
    background: var(--accent);
    color: var(--surface);
  }
  .act.off {
    border-width: 1px;
    border-style: dashed;
    color: var(--muted);
    cursor: not-allowed;
  }
  .removals p {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  /* A low window: the second step leaves its room to the two that say more, each on one line of text. */
  @media (min-width: 1101px) and (max-height: 900px) {
    li[data-step='2'] {
      flex: 0 1 auto;
    }
    .sub {
      overflow: hidden;
      white-space: nowrap;
      text-overflow: ellipsis;
    }
    .acts {
      flex-direction: row;
    }
  }
  @media (max-width: 700px) {
    li + li::before {
      display: none;
    }
    .steps {
      gap: var(--s2);
    }
  }
</style>
