<script lang="ts">
  // What a pause for the health of the cluster says, under its sentence: the partitions that caused it (50 at most) and what the last
  // capture says of each, what they have in common (no cause is claimed), and, once nothing has held the job for 10 minutes, since
  // when, with the click that resumes it. Nothing resumes by itself. The sentence of the pause is the page's, unchanged.
  import Icon from '../Icon.svelte';
  import { type MoveItemState, type MoveJob, type MovePause } from '../../lib/api';
  import { duration, shortTime } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { isrOf, middle, pauseRest, pausedState } from '../../lib/moves';

  let {
    job,
    pause,
    canAct,
    busy,
    onresume,
    topicHref,
    brokerHref,
    problemHref,
  }: {
    job: MoveJob;
    pause: MovePause;
    canAct: boolean;
    busy: boolean;
    onresume: () => void;
    topicHref: (name: string) => string;
    brokerHref: (id: number) => string;
    problemHref: string;
  } = $props();

  const parts = $derived(pause.partitions ?? []);
  const rest = $derived(pauseRest(pause));
  const lost = $derived(job.reason?.startsWith('broker_lost:') ? Number(job.reason.split(':')[1]) : undefined);
  const named = $derived(Object.entries(pause.named ?? {}).filter(([, n]) => n > 0) as [MoveItemState, number][]);
  const out = (p: { replicas?: number[]; isr?: number[] }) => (p.replicas ?? []).filter((id) => !(p.isr ?? []).includes(id));
  const stillWord = $derived(pause.still_under ?? 0);
  // What the page says of the wait comes from what holds the job now (the server's last observation), not from the reason of the
  // pause, which is the moment it began, nor from the 50 partitions kept, which may all be back while others are not.
  const why = $derived(pause.now ?? '');
</script>

<div class="pause" data-testid="move-pause-detail">
  {#if lost !== undefined}
    <p class="small" data-testid="move-pause-lost">
      {#if named.length}{t('move.pause.lostNamed', { n: pause.total ?? 0, parts: named.map(([s, n]) => t(`move.state.count.${s}` as Key, { n })).join(', ') })}{/if}
      <a href={brokerHref(lost)}><Icon name="broker" size={13} /> {t('broker.title', { id: lost })} ↗</a>
    </p>
    <p class="muted small">{t('move.pause.lostWait')}</p>
  {/if}
  {#if parts.length}
    <ol class="plist" data-testid="move-pause-list">
      {#each parts as p (`${p.topic}/${p.partition}`)}
        {@const state = pausedState(p)}
        <li data-testid="move-pause-partition" data-state={state}>
          <i class="sw {state}"></i>
          <a class="who" href={topicHref(p.topic)} title={`${p.topic} ${t('move.pause.partition', { n: p.partition })}`}>{middle(p.topic, 40)} <span class="muted">{t('move.pause.partition', { n: p.partition })}</span></a>
          {#if p.known}
            <span class="isr">{#if p.isr?.length}{t('move.pause.isr', { isr: isrOf(p), min: p.min ?? 0 })}{:else}{t('move.pause.isrNone', { min: p.min ?? 0 })}{/if}{#each out(p) as id (id)} <s>{id}</s>{/each}</span>
          {:else}<span class="isr"></span>{/if}
          <span class={state === 'still' ? 'still' : 'back'}>{state === 'gone' ? t('move.pause.gone') : state === 'still' ? t('move.pause.still') : t('move.pause.back')}</span>
        </li>
      {/each}
    </ol>
    {#if pause.common?.length && stillWord > 0}
      <p class="muted small" data-testid="move-pause-common">
        {t(pause.common.length === 1 ? 'move.pause.common' : 'move.pause.commonMany', { n: stillWord, ids: pause.common.join(', ') })}
        {#each pause.common as id (id)} <a href={brokerHref(id)}><Icon name="broker" size={13} /> {t('broker.title', { id })} ↗</a>{/each}
      </p>
    {/if}
    {#if rest > 0}
      <p class="muted small" data-testid="move-pause-rest">
        {tn('move.pause.rest', rest, { total: pause.total ?? rest + parts.length })}
        <a href={problemHref}><Icon name="overview" size={13} /> {t('move.pause.problem')} ↗</a>
      </p>
    {/if}
    {#if pause.read_at}<p class="muted small">{t('move.pause.readAt', { time: shortTime(pause.read_at) })}</p>{/if}
  {/if}
  {#if pause.healthy_since}
    <div class="auto ok" data-testid="move-healthy">
      <div>
        <b>{t('move.pause.healthy', { d: duration(Date.now() - pause.healthy_since) })}</b>
        <p>{t('move.pause.healthyText', { time: shortTime(pause.healthy_since) })}</p>
        {#if canAct}<button class="act" disabled={busy} onclick={onresume} data-testid="move-healthy-resume"><Icon name="play" size={14} /> {t('move.resume')}</button>{/if}
      </div>
    </div>
  {:else}
    <div class="auto" data-testid="move-not-healthy">
      <div>
        <b>{t('move.pause.notYet')}</b>
        {#if why === 'health_unknown'}{t('move.pause.notYetUnknown')}
        {:else if why === 'broker_lost'}{t('move.pause.notYetLost')}
        {:else if why === 'under_min_isr'}{#if stillWord > 0 && rest === 0}{tn('move.pause.notYetText', stillWord)}{:else}{t('move.pause.notYetUnder')}{/if}
        {:else}{t('move.pause.notYetWait')}{/if}
      </div>
    </div>
  {/if}
</div>

<style>
  .pause {
    margin: 0 0 var(--s2);
  }
  .plist {
    list-style: none;
    margin: var(--s1) 0 var(--s1);
    padding: 0;
    display: grid;
    gap: var(--s1);
  }
  .plist li {
    display: grid;
    grid-template-columns: auto minmax(0, 22rem) minmax(0, 1fr) auto;
    gap: var(--s1) var(--s2);
    align-items: center;
    font-size: var(--t1);
  }
  .who {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .sw {
    display: inline-block;
    width: 0.65rem;
    height: 0.65rem;
    border-radius: 50%;
    background: var(--ok);
  }
  .sw.still {
    background: var(--bad);
  }
  .sw.gone {
    background: var(--muted);
  }
  .isr s {
    color: var(--muted);
  }
  .still {
    color: var(--bad-ink);
  }
  .back {
    color: var(--ok-ink);
  }
  .auto {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    padding: var(--s2) var(--s2);
    border: 1px dashed var(--accent);
    border-radius: var(--r2);
    font-size: var(--t1);
    margin: var(--s1) 0;
  }
  .auto.ok {
    border-style: solid;
    border-color: var(--ok);
    background: color-mix(in srgb, var(--ok) 8%, transparent);
    color: inherit;
  }
  .auto p {
    margin: 0 0 var(--s1);
  }
  @media (max-width: 760px) {
    .plist li {
      grid-template-columns: auto minmax(0, 1fr);
    }
  }
</style>
