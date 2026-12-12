<script lang="ts">
  // What an alert holds beyond its card: the diagnosis, the comment of the assistant and the course of the episode, with the way
  // to the events around its opening. The words of the diagnosis are the server's.
  import { courseOf } from '../../lib/alerts';
  import type { AlertComment, AlertDiagnosis, AlertEpisode, AlertLink } from '../../lib/api';
  import { render } from '../../lib/assistant.svelte';
  import { dateTime, timeOfDay } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import type { RemedyIssue } from '../../lib/remedy';
  import { enc } from '../../lib/router.svelte';
  import RemedyBox from '../remedy/RemedyBox.svelte';
  import JustBefore from '../JustBefore.svelte';
  import { beforeObject } from '../../lib/justBefore';

  let { episode, diagnosis, comment, cluster, channelName, link }: { episode: AlertEpisode; diagnosis?: AlertDiagnosis; comment?: AlertComment; cluster: string; channelName: (ch: string) => string; link?: AlertLink } = $props();

  const course = $derived(courseOf(episode));
  // The problem of the episode, as much as the alert holds of it: "what to do" asks for it by its identifier.
  const issue = $derived<RemedyIssue>({ id: episode.alert, kind: episode.kind as RemedyIssue['kind'], subject: episode.subject, total: episode.total, items: episode.items?.map((name) => ({ name })) });
  // The events page opens on a window of an hour around a date.
  // "Just before" the opening of the episode: the object of the alert when it bears on one, else the cluster.
  const about = $derived(beforeObject(episode.kind, episode.subject, episode.items?.map((name) => ({ name })), episode.total));
  const eventsHref = $derived(`/c/${enc(cluster)}/events?at=${episode.opened + 30 * 60_000}&win=1h`);
</script>

<div class="detail" data-testid="alert-detail" data-id={episode.id}>
  <div class="col" data-testid="alert-why" data-id={episode.alert}>
    <h4>{t('al.detail.diagnosis')}</h4>
    {#if diagnosis?.unavailable}
      <p class="muted note" data-testid="alert-diagnosis-unavailable">{t('alerts.diagnosis.unavailable')}</p>
    {:else if diagnosis}
      <div class="diagnosis" data-testid="alert-diagnosis">
        <p class="summary"><span data-testid="alert-summary">{diagnosis.summary}</span></p>
        {#if diagnosis.facts?.length}
          <ul class="facts">
            {#each diagnosis.facts as f}
              <li data-testid="alert-fact">
                <span class="muted">{f.label}</span>
                {#if f.link}<a href={f.link}>{f.value}</a>{:else}<span>{f.value}</span>{/if}
              </li>
            {/each}
          </ul>
        {/if}
        {#if diagnosis.links?.length}
          <p class="links">
            {#each diagnosis.links as l}<a class="pill" href={l.path} data-testid="alert-link">{l.label}</a>{/each}
          </p>
        {/if}
      </div>
    {:else}
      <p class="muted note">—</p>
    {/if}
    {#if comment}
      <div class="comment" data-testid="alert-comment" data-pending={comment.pending ? 'true' : 'false'}>
        <p class="by muted">
          <span data-testid="alert-comment-by">{t('alerts.comment.by', { model: comment.model })}</span>
          {#if comment.pending}<span data-testid="alert-comment-pending"> · {t('alerts.comment.pending')}</span>{/if}
        </p>
        {#if !comment.pending}<div class="md" data-testid="alert-comment-text">{@html render(comment.text ?? '')}</div>{/if}
      </div>
    {/if}
  </div>
  <div class="col">
    <h4>{t('al.detail.timeline')}</h4>
    <ol class="tl" data-testid="alert-course">
      {#each course as s}
        <li data-kind={s.kind}>
          <time title={dateTime(s.at, true)}>{timeOfDay(s.at)}</time>
          {#if s.kind === 'opened'}{t('al.tl.opened')}
          {:else if s.kind === 'told'}{t('al.tl.told', { list: (s.channels ?? []).map(channelName).join(', ') })}
          {:else if s.kind === 'seen'}{t('al.tl.seen', { who: s.who ?? '' })}
          {:else if s.kind === 'taken'}{t('al.tl.taken', { who: s.who ?? '' })}{s.note ? ` « ${s.note} »` : ''}
          {:else}{t('al.tl.closed')}{episode.closed_by === 'rule_cut' ? ` · ${t('al.out.cut')}` : episode.resolved_alone ? ` · ${t('al.tl.alone')}` : ''}{/if}
        </li>
      {/each}
    </ol>
    <p><a class="go" href={eventsHref} data-testid="alert-events">{t('al.tl.events')} ↗</a></p>
    {#if link}<p class="small muted" data-testid="alert-detail-link">{tn('al.link.touch', link.touch, { touch: link.touch, of: link.of })} · <a class="go" href={`/c/${enc(cluster)}/alerts?a=${link.root_episode}`} data-testid="alert-detail-root">{t('al.link.root')} ↗</a></p>{/if}
  </div>
  <div class="col" data-testid="alert-remedies">
    <RemedyBox {issue} {cluster} base={`/c/${enc(cluster)}`} past={episode.closed > 0} />
  </div>
  {#if episode.opened > 0}<div class="wide"><JustBefore {cluster} kind={about.kind} name={about.name} before={episode.opened} /></div>{/if}
</div>

<style>
  .detail {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    min-width: 0;
    border-top: 1px solid var(--border);
    padding-top: var(--s3);
    overflow-wrap: anywhere;
  }
  .wide {
    min-width: 0;
  }
  h4 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  p {
    margin: var(--s1) 0;
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s3);
    margin: var(--s1) 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
  }
  .comment {
    margin-top: var(--s2);
    padding-left: var(--s2);
    border-left: 2px solid var(--note-border);
    font-size: var(--t2);
  }
  .by {
    font-size: var(--t1);
  }
  .pill,
  .md :global(a) {
    display: inline-block;
    padding: 0 var(--s2);
    margin: 0 var(--s1) 0 0;
    border: 1px solid color-mix(in srgb, var(--accent) 45%, transparent);
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 500;
    text-decoration: none;
    line-height: 1.5;
  }
  .pill:hover,
  .md :global(a:hover),
  .pill:focus-visible,
  .md :global(a:focus-visible) {
    background: var(--accent);
    color: var(--surface);
  }
  .md :global(p) {
    margin: 0;
  }
  .tl {
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
    border-left: 2px solid var(--border-strong);
  }
  .tl li {
    padding: 0 0 var(--s1) var(--s3);
  }
  .tl time {
    display: inline-block;
    min-width: 3.4rem;
    font-family: var(--mono);
    font-size: var(--t1);
    color: var(--muted);
  }
  .go {
    font-weight: 500;
  }
</style>
