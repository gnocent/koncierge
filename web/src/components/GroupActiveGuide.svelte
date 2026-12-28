<script lang="ts">
  // A gesture on the offsets of a group that still has members: Kafka changes the positions of an empty group only. This says so, gives
  // the way to follow in four steps, lists the members still there with the session timeout each declared (the delay, not the time
  // left: Kafka does not publish the last heartbeat), and reads what the collection knows of the group every few seconds, ten minutes
  // at most, then waits for "Resume". The button lights when the collection sees the group empty, and its click makes the full check
  // (the preview is computed again against the cluster). The age of the reading is shown: the collection runs about every 30 s.
  import { onMount } from 'svelte';
  import { api, type GroupDetail } from '../lib/api';
  import { duration, num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { enc, href } from '../lib/router.svelte';

  let { cluster, group, busy, oncheck }: { cluster: string; group: string; busy: boolean; oncheck: () => void } = $props();

  /** The reading of the group: every EVERY ms, for WATCH ms at most. */
  const EVERY = 5_000;
  const WATCH = 10 * 60_000;
  let detail = $state.raw<GroupDetail | null>(null);
  let readAt = $state(0);
  let now = $state(Date.now());
  let watching = $state(true);
  let failed = $state(false);
  let started = Date.now();
  let timer: ReturnType<typeof setInterval> | undefined;

  async function read() {
    try {
      const d = await api.group(cluster, group, undefined, undefined, '\u0001');
      detail = d;
      readAt = d.at || Date.now();
      failed = false;
    } catch {
      failed = true;
    }
    now = Date.now();
    if (now - started >= WATCH) stop();
  }
  function stop() {
    watching = false;
    if (timer) clearInterval(timer);
    timer = undefined;
  }
  function resume() {
    started = Date.now();
    watching = true;
    timer = setInterval(read, EVERY);
    read();
  }
  onMount(() => {
    resume();
    return stop;
  });

  const members = $derived(detail?.group.members ?? []);
  const empty = $derived(!!detail && members.length === 0 && detail.group.state !== 'Stable' && detail.group.state !== 'PreparingRebalance' && detail.group.state !== 'CompletingRebalance');
  const machines = $derived([...new Set(members.map((m) => m.client_host.replace(/^\//, '')))]);
  const age = $derived(readAt ? duration(Math.max(0, now - readAt)) : '');
  const timeout = (id: string) => detail?.session_timeouts?.[id];
</script>

<div class="guide" data-testid="active-guide" data-empty={empty ? '' : undefined}>
  <p class="head">
    <strong data-testid="active-title">{members.length ? tn('action.active.title', members.length) : t('action.active.title.none')}</strong>
    {t('action.active.why')}
  </p>
  <ol class="steps" data-testid="active-steps">
    <li><strong>{t('action.active.step1')}</strong> <span class="muted">{machines.length ? t('action.active.step1.on', { machines: machines.join(', ') }) : ''} {t('action.active.step1.you')}</span></li>
    <li><strong>{t('action.active.step2')}</strong> <span class="muted">{t('action.active.step2.say')}</span></li>
    <li><strong>{t('action.active.step3')}</strong> <span class="muted">{t('action.active.step3.say')}</span></li>
    <li><strong>{t('action.active.step4')}</strong> <span class="muted">{t('action.active.step4.say')}</span></li>
  </ol>
  {#if members.length}
    <ul class="members" data-testid="active-members">
      {#each members as m (m.id)}
        <li data-testid="active-member">
          <b>{m.client_id}</b>
          <span class="muted mono small">{m.client_host.replace(/^\//, '')}</span>
          {#if timeout(m.id) !== undefined}<span class="small" data-testid="active-session">{t('action.active.session', { d: duration(timeout(m.id) ?? 0) })}</span>{/if}
          {#if m.instance_id}<a class="small" href={href(`/c/${enc(cluster)}/g/${enc(group)}`, { view: 'members', remove: m.instance_id })} data-testid="active-remove" data-instance={m.instance_id}>{t('action.memberRemove.link')}</a>{/if}
        </li>
      {/each}
    </ul>
  {/if}
  <p class="watch small muted" data-testid="active-watch" data-watching={watching ? '' : undefined}>
    {#if failed}{t('action.active.failed')}{:else if watching}{t('action.active.watching', { s: String(EVERY / 1000) })}{:else}{t('action.active.stopped')}{/if}
    {#if age}<span data-testid="active-age">· {t('action.active.age', { d: age })}</span>{/if}
    {#if !watching}<button type="button" class="link" onclick={resume} data-testid="active-resume">{t('action.active.resume')}</button>{/if}
  </p>
  <p>
    <button type="button" class="check" class:on={empty} disabled={!empty || busy} onclick={oncheck} data-testid="active-recheck">{empty ? t('action.active.check') : t('action.active.waiting')}</button>
    {#if members.length}<span class="muted small">{t('action.active.sees', { n: num(members.length) })}</span>{/if}
  </p>
</div>

<style>
  .guide {
    display: grid;
    gap: var(--s1);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--tile-border);
    border-left: 4px solid var(--warn);
    border-radius: var(--r1);
    background: var(--panel);
  }
  p {
    margin: 0;
  }
  /* The steps are numbered in their words. */
  .steps {
    list-style: none;
    margin: 0;
    padding: 0;
    font-size: var(--t1);
  }
  .members {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 0;
    font-size: var(--t1);
  }
  .members li {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    align-items: baseline;
  }
  .small {
    font-size: var(--t1);
  }
  .check.on {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .link {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit; font-size: inherit; font-weight: inherit; line-height: inherit;
    text-decoration: underline;
  }
</style>
