<script lang="ts">
  // What a pause for the health of the cluster says, under its sentence: the partitions that caused it (50 at most) and what the last
  // capture says of each, what they have in common (no cause is claimed), and, once nothing has held the job for 10 minutes, since
  // when, with the click that resumes it. Nothing resumes by itself. The sentence of the pause is the page's, unchanged.
  import CurveIcon from '../CurveIcon.svelte';
  import See from '../frame/See.svelte';
  import Ways from '../frame/Ways.svelte';
  import Icon from '../Icon.svelte';
  import { type MoveItemState, type MoveJob, type MovePause } from '../../lib/api';
  import { duration, num, timeOfDay } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { isrOf, middle, pauseHolds, pauseRest, pausedState } from '../../lib/moves';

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

  const SHOWN = 5;
  let all = $state(false);
  const parts = $derived(pause.partitions ?? []);
  const rest = $derived(pauseRest(pause));
  const lost = $derived(job.reason?.startsWith('broker_lost:') ? Number(job.reason.split(':')[1]) : undefined);
  const named = $derived(Object.entries(pause.named ?? {}).filter(([, n]) => n > 0) as [MoveItemState, number][]);
  // The ticks say who holds the partition; its ISR against the minimum and its state are read on hover.
  const said = (p: NonNullable<MovePause['partitions']>[number]) => {
    const state = pausedState(p);
    const word = state === 'gone' ? t('move.pause.gone') : state === 'still' ? t('move.pause.still') : t('move.pause.back');
    if (!p.known) return word;
    const isr = p.isr?.length ? t('move.pause.isr', { isr: isrOf(p), min: p.min ?? 0 }) : t('move.pause.isrNone', { min: p.min ?? 0 });
    return `${isr} · ${word}`;
  };
  const stillWord = $derived(pause.still_under ?? 0);
  // What the page says of the wait comes from what holds the job now (the server's last observation), not from the reason of the
  // pause, which is the moment it began, nor from the 50 partitions kept, which may all be back while others are not.
  const why = $derived(pauseHolds(pause));
</script>

<div class="pause" data-testid="move-pause-detail">
  {#if lost !== undefined}<h4 class="what"><Icon name="broker" size={14} /> {t('movesp.pause.lost', { id: lost })}</h4>{/if}
  {#if pause.total}<p class="count"><span>{t('movesp.pause.touched')}</span> <b>{num(pause.total)}</b></p>{/if}
  {#if lost !== undefined}
    <div class="small" data-testid="move-pause-lost">
      {#if named.length}<p>{t('move.pause.lostNamed', { n: pause.total ?? 0, parts: named.map(([s, n]) => t(`move.state.count.${s}` as Key, { n })).join(', ') })}</p>{/if}
      <Ways ways={[{ href: brokerHref(lost) }]} />
    </div>
    <p class="muted small">{t('move.pause.lostWait')}</p>
  {/if}
  {#if parts.length}
    <ol class="plist" data-ways data-testid="move-pause-list">
      {#each parts as p, i (`${p.topic}/${p.partition}`)}
        {@const state = pausedState(p)}
        <li data-testid="move-pause-partition" data-state={state} hidden={!all && i >= SHOWN}>
          <a class="who" data-way data-go href={topicHref(p.topic)} title={`${p.topic} ${t('move.pause.partition', { n: p.partition })}`}>
            <CurveIcon name="copies" size={16} testid="way-icon" />
            <span class="nm">{middle(p.topic, 24)} <span class="muted">p{p.partition}</span></span>
            <span class="reps" title={said(p)}>
              {#each p.known ? (p.replicas ?? []) : [] as id (id)}
                {@const inside = (p.isr ?? []).includes(id)}
                <span class={inside ? 'back' : 'still'}>{inside ? '✓' : '✗'} {id}</span>
              {/each}
              {#if !p.known}<span class="muted">{t(state === 'gone' ? 'move.pause.gone' : 'movesp.pause.unread')}</span>{/if}
            </span>
            <span class="muted" aria-hidden="true">↗</span>
            <span class="unseen">{said(p)}</span>
          </a>
        </li>
      {/each}
    </ol>
    {#if parts.length > SHOWN}
      <button type="button" class="fold" aria-expanded={all} onclick={() => (all = !all)}>{all ? tn('movesp.fold.less', parts.length - SHOWN) : tn('movesp.fold.more', parts.length - SHOWN)}</button>
    {/if}
    {#if pause.common?.length && stillWord > 0}
      <div class="muted small" data-testid="move-pause-common">
        <p>{t(pause.common.length === 1 ? 'move.pause.common' : 'move.pause.commonMany', { n: stillWord, ids: pause.common.join(', ') })}</p>
        <Ways ways={pause.common.map((id) => ({ href: brokerHref(id) }))} />
      </div>
    {/if}
    {#if rest > 0}
      <div class="muted small" data-testid="move-pause-rest">
        <p>{tn('move.pause.rest', rest, { total: pause.total ?? rest + parts.length })}</p>
        <See href={problemHref} more={t('move.pause.problem')} />
      </div>
    {/if}
    {#if pause.read_at}<p class="muted small">{t('move.pause.readAt', { time: timeOfDay(pause.read_at) })}</p>{/if}
  {/if}
  {#if pause.healthy_since}
    <div class="auto ok" data-testid="move-healthy">
      <div>
        <b>{t('move.pause.healthy', { d: duration(Date.now() - pause.healthy_since) })}</b>
        <p>{t('move.pause.healthyText', { time: timeOfDay(pause.healthy_since) })}</p>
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
  .what {
    display: flex;
    gap: var(--s1);
    align-items: center;
    margin: 0 0 var(--s1);
    color: var(--bad-ink);
    font-size: var(--t2);
  }
  .count {
    display: flex;
    justify-content: space-between;
    margin: 0;
    font-size: var(--t2);
  }
  .plist {
    list-style: none;
    margin: var(--s1) 0;
    padding: 0;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    overflow: hidden;
  }
  .plist li + li {
    border-top: 1px solid var(--border);
  }
  .who {
    position: relative;
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-height: 28px;
    padding: 0 var(--s2);
    color: var(--text);
    font-size: var(--t2);
    text-decoration: none;
  }
  .who:hover {
    background: var(--accent-soft);
  }
  .nm {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    font-weight: 600;
  }
  .reps {
    display: flex;
    gap: var(--s2);
    white-space: nowrap;
    font-size: var(--t1);
  }
  .fold {
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    color: var(--muted);
    font-size: var(--t2);
  }
  .small p {
    margin: 0 0 var(--s1);
  }
  @media (max-width: 800px) {
    .who {
      min-height: 44px;
    }
  }
  .unseen {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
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
</style>
