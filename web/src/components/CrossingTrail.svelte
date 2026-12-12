<script lang="ts">
  // The trail under the verdict of a crossing: where to look next, in four steps that are shortcuts built on what is already computed
  // (the message at the position, what changed before the stop, the team and its channel, the jump). None reads a message by itself:
  // the address fills the form of the Messages screen, and the reading stays a click on "Read". A correlation, never a cause.
  import type { CrossingTeam, CrossingVerdict, Position } from '../lib/api';
  import { dateTime, num } from '../lib/format';
  import { t } from '../lib/i18n';
  import { enc, href } from '../lib/router.svelte';
  import CurveIcon from './CurveIcon.svelte';

  let {
    verdict,
    designated,
    team,
    subjects = [],
    base,
    topic,
    onskip,
  }: {
    verdict: CrossingVerdict;
    designated?: Position;
    team?: CrossingTeam;
    subjects?: string[];
    /** `/c/<cluster>`. */
    base: string;
    topic: string;
    /** Opens the jump on the partition designated: absent where the actions are not offered. */
    onskip?: (partition: number) => void;
  } = $props();

  const partition = $derived(verdict.partition);
  const stopped = $derived(partition !== undefined && (verdict.kind === 'blocked' || verdict.kind === 'unknown'));
  const commit = $derived(designated?.commit);
  // The message at the position of the commit is the first one that the group has not read. With `last` the address fills the form without
  // reading (an offset alone reads on opening): the mode of the form is the offset's.
  const readHref = $derived(
    stopped && commit !== undefined ? href(`${base}/t/${enc(topic)}`, { tab: 'messages', partition: partition, offset: commit, last: 50 }) : '',
  );
  const since = $derived(verdict.since && !verdict.no_commit ? verdict.since : undefined);
  const HOUR = 3_600_000;
  // The events page shows the window [at - win, at]: the hour that ends at the stop.
  const eventsHref = $derived(since ? href(`${base}/events`, { at: since, win: '1h' }) : '');
  const skippable = $derived(stopped && commit !== undefined && !!onskip);
  const hasTeam = $derived(!!team);
  const any = $derived(!!readHref || !!since || hasTeam || skippable);
</script>

{#if any}
  <ol class="trail" aria-label={t('crossing.trail.label')} data-testid="crossing-trail">
    {#if readHref}
      <li data-testid="crossing-trail-read">
        <span class="tx">{t('crossing.trail.read', { offset: num(commit ?? 0), p: String(partition) })}<small>{t('crossing.trail.read.help')}</small></span>
        <a class="go" href={readHref} data-testid="crossing-trail-read-link"><CurveIcon name="messages" size={15} testid="crossing-trail-icon" /> ↗</a>
      </li>
    {/if}
    {#if since}
      <li data-testid="crossing-trail-changed">
        <span class="tx"
          >{t('crossing.trail.changed', { since: dateTime(since) })}<small>
            {t('crossing.trail.changed.help', { from: dateTime(since - HOUR), since: dateTime(since) })}
            {#if subjects.length}{t('crossing.trail.changed.subjects', { list: subjects.join(', ') })}{/if}
          </small></span
        >
        <span class="gos">
          <a class="go" href={eventsHref} data-testid="crossing-trail-events"><CurveIcon name="events" size={15} testid="crossing-trail-icon" /> ↗</a>
          {#each subjects as s (s)}
            <a class="go" href={href(`${base}/schemas`, { subject: s })} data-testid="crossing-trail-subject" data-subject={s}><CurveIcon name="schema" size={15} testid="crossing-trail-icon" /> {s} ↗</a>
          {/each}
        </span>
      </li>
    {/if}
    {#if team}
      <li data-testid="crossing-trail-team" data-channel={team.channel}>
        <span class="tx">
          <b>{t('crossing.trail.team', { team: team.name })}</b>
          <small>{team.channel === 'mail' ? t('crossing.trail.team.mail', { list: team.mail.join(', ') }) : team.channel === 'webhook' ? t('crossing.trail.team.webhook') : t('crossing.trail.team.none')}</small>
        </span>
        <a class="go" href={href(`${base}/org`, { tab: 'groups', team: team.name })} data-testid="crossing-trail-team-link"><CurveIcon name="team" size={15} testid="crossing-trail-icon" /> ↗</a>
      </li>
    {/if}
    {#if skippable}
      <li data-testid="crossing-trail-skip">
        <span class="tx">{t('crossing.trail.skip', { p: String(partition) })}<small>{t('crossing.trail.skip.help')}</small></span>
        <button type="button" onclick={() => onskip?.(partition!)} data-testid="crossing-verdict-skip">{t('crossing.verdict.skip')}</button>
      </li>
    {/if}
  </ol>
{/if}

<style>
  .trail {
    display: grid;
    gap: var(--s1);
    margin: var(--s1) 0 0;
    padding: 0;
    list-style: none;
    counter-reset: step;
  }
  li {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--s2);
    counter-increment: step;
  }
  li::before {
    content: counter(step);
    flex: none;
    width: 1.3rem;
    height: 1.3rem;
    border: 1px solid var(--border-strong);
    border-radius: 50%;
    font-size: var(--t1);
    text-align: center;
    line-height: 1.2rem;
    color: var(--muted);
  }
  .tx {
    flex: 1;
    min-width: 0;
    line-height: 1.35;
  }
  small {
    display: block;
    color: var(--muted);
  }
  .gos {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    justify-content: flex-end;
  }
  .go {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    white-space: nowrap;
    font-size: var(--t1);
  }
</style>
