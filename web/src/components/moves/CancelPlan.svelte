<script lang="ts">
  // Cancel reassignments that no job of Koncierge started: the partitions named (with the target seen), the preview read again on the
  // cluster, the cluster typed. What it gives back, in words, stays in the panel after the form leaves.
  import { untrack } from 'svelte';
  import type { ActionBody, ActionPlan, ActionResult, CancelOutcome } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import { refusalPhrase } from '../../lib/refusals';
  import ActionPanel from '../ActionPanel.svelte';

  let {
    cluster,
    reassigned,
    onclose,
    ondone,
  }: {
    cluster: string;
    reassigned: NonNullable<ActionBody['reassigned']>;
    onclose: () => void;
    ondone: (r: CancelOutcome) => void;
  } = $props();

  const request = $derived<ActionBody | null>(reassigned.length ? { kind: 'placement.cancel', reassigned } : null);
  const sent = untrack(() => reassigned.reduce((n, x) => n + x.parts.length, 0));
  const done = (r?: ActionResult, plan?: ActionPlan) => {
    const o = r as unknown as CancelOutcome | undefined;
    if (o && typeof o.status === 'string') ondone(o);
    // No status from the server: what was done is not known, and a success is never supposed.
    else if (plan) ondone({ status: 'unknown', cancelled: 0, skipped: 0, refused: [], unknown: sent, not_sent: 0 });
  };
</script>

<ActionPanel {cluster} title={t('outside.cancel.title')} help={t('outside.cancel.help')} {request} label={t('action.confirm.cancelOutside')} previewFirst notify={false} ondone={done} {onclose} />
