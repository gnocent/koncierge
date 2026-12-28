<script lang="ts">
  // The mark "critical" of a topic or a group, as the header of its page shows it: a badge when it is set (its bubble says what it is
  // for) and, for the operators of the cluster, a discreet switch that sets or removes it. It is Koncierge's own: nothing is written to
  // Kafka, so there is no plan to confirm.
  import { ApiError, api } from '../lib/api';
  import { t } from '../lib/i18n';
  import { tip } from '../lib/tip';
  import CurveIcon from './CurveIcon.svelte';

  let {
    cluster,
    kind,
    name,
    critical,
    editable,
    onchanged,
    badge = true,
    link,
  }: {
    cluster: string;
    kind: 'topic' | 'group';
    name: string;
    critical: boolean;
    editable: boolean;
    /** The mark as the server kept it. */
    onchanged: (critical: boolean) => void;
    /** False where the badge is already said elsewhere on the page. */
    badge?: boolean;
    /** Said as a link instead of the switch and its track. */
    link?: string;
  } = $props();

  let busy = $state(false);
  let failure = $state('');

  async function toggle() {
    busy = true;
    failure = '';
    try {
      const want = !critical;
      const kept = kind === 'topic' ? await api.setTopicCritical(cluster, name, want) : await api.setGroupCritical(cluster, name, want);
      onchanged(kept.critical);
    } catch (err) {
      // One sentence per case, in the language of the screen: the message of the server is English.
      const status = err instanceof ApiError ? err.status : 0;
      failure = t(status === 403 ? 'critical.error.role' : status === 404 ? 'critical.error.unknown' : 'critical.error.other');
    } finally {
      busy = false;
    }
  }
</script>

{#if critical && badge}
  <span class="crit" data-testid="critical-badge" use:tip={t('critical.tip')}><CurveIcon name="critical" size={14} testid="critical-picto" /> {t('critical.badge')}</span>
{/if}
{#if editable}
  <button type="button" class={link ? 'act' : 'switch'} role="switch" aria-checked={critical} disabled={busy} onclick={toggle} data-testid="critical-switch" use:tip={t('critical.tip')}>
    {#if link}{link}{:else}<i aria-hidden="true"></i>{t('critical.switch')}{/if}
  </button>
{/if}
{#if failure}<span class="muted fail" role="alert" data-testid="critical-error">{failure}</span>{/if}

<style>
  .crit {
    display: inline-flex;
    margin-left: var(--s1);
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    background: var(--well);
    color: var(--text);
    font-size: var(--t1);
    font-weight: 600;
    white-space: nowrap;
  }
  .switch {
    display: inline-flex;
    margin-left: var(--s1);
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s1);
    border: 0;
    background: none;
    color: var(--muted);
    font-size: var(--t1);
    white-space: nowrap;
    cursor: pointer;
  }
  .switch:hover:not(:disabled) {
    color: var(--text);
  }
  /* The track and its knob: on says it with the accent, off stays quiet. */
  .switch i {
    position: relative;
    width: 1.5rem;
    height: 0.85rem;
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    background: var(--well);
  }
  .switch i::after {
    content: '';
    position: absolute;
    top: 1px;
    left: 1px;
    width: 0.65rem;
    height: 0.65rem;
    border-radius: 50%;
    background: var(--muted);
    transition: transform 0.12s;
  }
  .switch[aria-checked='true'] i {
    border-color: var(--accent);
  }
  .switch[aria-checked='true'] i::after {
    background: var(--accent);
    transform: translateX(0.65rem);
  }
  .fail {
    font-size: var(--t1);
  }
</style>
