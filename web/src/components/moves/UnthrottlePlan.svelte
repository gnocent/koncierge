<script lang="ts">
  // Remove the throttles that no job of Koncierge accounts for: the brokers and topics named, their values read again on the cluster
  // at the preview and at the run. No typed name: nothing is lost and the gesture can be done again.
  import { untrack } from 'svelte';
  import type { ActionBody, ActionPlan, ActionResult, UnthrottleOutcome } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import ActionPanel from '../ActionPanel.svelte';

  let {
    cluster,
    topics,
    brokers,
    onclose,
    ondone,
  }: {
    cluster: string;
    topics: string[];
    brokers: number[];
    onclose: () => void;
    ondone: (r: UnthrottleOutcome) => void;
  } = $props();

  const request = $derived<ActionBody | null>(topics.length || brokers.length ? { kind: 'placement.unthrottle', topics, brokers } : null);
  const sent = untrack(() => topics.length + brokers.length);
  const done = (r?: ActionResult, plan?: ActionPlan) => {
    const o = r as unknown as UnthrottleOutcome | undefined;
    if (o && typeof o.status === 'string') ondone(o);
    // No status from the server: what was removed is not known, and a success is never supposed.
    else if (plan) ondone({ status: 'unknown', removed: 0, skipped: 0, refused: [], unknown: sent, not_sent: 0 });
  };
</script>

<ActionPanel {cluster} title={t('outside.unthrottle.title')} help={t('outside.unthrottle.help')} {request} label={t('action.confirm.unthrottle')} previewFirst notify={false} ondone={done} {onclose} />
