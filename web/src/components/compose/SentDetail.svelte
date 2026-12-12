<script lang="ts">
  // One send as it went (figure 10 of the mock-up, under the frise): the subject, who sent it when and to whom, what it came to, the text that
  // went on demand, and the shortcuts to what it was about: the alert and the clusters the photos were taken of (an address of the interface, never another).
  import type { MessageSent } from '../../lib/api';
  import { timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { clustersOf } from '../../lib/sentFrise';

  interface Props {
    m: MessageSent;
    /** What a channel is called (the team, or the alerts). */
    name: (channel: string) => string;
    /** What the send came to, in the words of the screen of the send. */
    outcome: string;
    open: boolean;
    ontoggle: () => void;
  }
  let { m, name, outcome, open, ontoggle }: Props = $props();

  const objects = $derived(clustersOf(m));
</script>

<div class="one" data-testid="sent-line" data-state={m.state} role="group" aria-label={m.subject}>
  <div class="grow">
    <b data-testid="sent-subject">{m.subject}</b>
    <div class="small muted" data-testid="sent-info">{t('compose.sent.line', { when: timeOfDay(m.at), author: m.author, to: m.channels.map(name).join(', ') || '—', addresses: tn('compose.sent.addresses', m.recipients.length, { n: m.recipients.length }), photos: tn('compose.sheet.photos', m.pieces.length, { n: m.pieces.length }) })}</div>
    <div class="small" data-testid="sent-outcome">{outcome}</div>
    {#if open}<pre data-testid="sent-text">{m.text}</pre>{/if}
  </div>
  {#each m.about as a (a.episode)}<a data-go class="act" href={`/c/${encodeURIComponent(a.cluster)}/alerts?a=${a.episode}`} data-testid="sent-alert-link">{t('compose.result.toAlert')} ↗</a>{/each}
  {#each objects as o (o.link)}<a data-go class="act" href={o.link} title={o.label} data-testid="sent-object-link">{o.label} ↗</a>{/each}
  <button type="button" class="act" aria-expanded={open} data-testid="sent-text-btn" onclick={ontoggle}>{t('compose.sent.text')}</button>
</div>

<style>
  .one { display: flex; gap: var(--s2); align-items: flex-start; padding: var(--s2) var(--s3); margin-top: var(--s1); border: 1px solid var(--border); border-left: 4px solid var(--ok); border-radius: var(--r1); background: var(--panel); }
  .one[data-state='failed'] { border-left-color: var(--bad); }
  .one[data-state='unknown'], .one[data-state='sending'] { border-left-color: var(--warn); }
  .grow { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  pre { white-space: pre-wrap; margin: var(--s2) 0 0; font-size: var(--t1); }
  .act { max-width: 14rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
