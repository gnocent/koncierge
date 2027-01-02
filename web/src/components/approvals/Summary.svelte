<script lang="ts">
  import { targetOf } from '../../pages/approvals/shape';
  import See from '../frame/See.svelte';
  // What a request is, in a few lines at the head of the column: the action, its object, who asked, until when, what it reaches and why.
  import CurveIcon from '../CurveIcon.svelte';
  import { kindPicto } from '../../pages/approvals/picto';
  import type { ApprovalRequest } from '../../lib/api';
  import { quoted } from '../../lib/format';
  import { t } from '../../lib/i18n';

  let {
    cluster,
    request,
    kind,
    when,
    now,
    touches,
    sheet = false,
  }: {
    cluster: string;
    request: ApprovalRequest;
    /** The words of the action. */
    kind: string;
    when: (ms?: number) => string;
    now: number;
    /** What the action reaches, in words; nothing when the preview does not say. */
    touches?: string;
    /** The head of the open sheet, which the tests read by these names. */
    sheet?: boolean;
  } = $props();

  const waiting = $derived(request.state === 'pending');
  const topic = $derived(request.kind.startsWith('topic.') && request.kind !== 'topic.create' ? `/c/${encodeURIComponent(cluster)}/t/${encodeURIComponent(request.target)}` : '');
</script>

<div class="summary" data-testid={sheet ? undefined : 'approval-summary'}>
  <h2 data-testid="approval-title"><span class="kind"><CurveIcon name={kindPicto(request.kind)} size={20} /> {kind}</span><span class="hidden">{' · '}</span><b>{targetOf(request)}</b></h2>
  <dl>
    <dt>{t('aps.sum.by')}</dt>
    <dd data-testid="approval-author"><span class="hidden">{t('approval.d.author', { user: '' })}</span>{request.author}</dd>
    <dt>{t('aps.sum.since')}</dt>
    <dd>{when(request.created)}</dd>
    {#if waiting}
      <dt>{t('aps.sum.expires')}</dt>
      <dd class:bad={request.expires - now < 3_600_000}>{when(request.expires)}</dd>
    {/if}
    {#if touches}
      <dt>{t('aps.sum.touches')}</dt>
      <dd>{touches}</dd>
    {/if}
  </dl>
  <p data-testid="approval-reason">{request.reason ? quoted(request.reason) : t('approval.d.noreason')}</p>
  {#if topic}<p><See href={topic} /></p>{/if}
</div>

<style>
  h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
    overflow-wrap: anywhere;
  }
  .kind {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s1);
    font-weight: 500;
  }
  .hidden {
    position: absolute;
    opacity: 0;
    pointer-events: none;
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t2);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  dd.bad {
    color: var(--bad-ink);
  }
  p {
    margin: var(--s2) 0 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
</style>
