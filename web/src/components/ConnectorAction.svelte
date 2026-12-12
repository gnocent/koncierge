<script lang="ts" module>
  /** How a restart is made: the connector alone, with all its tasks, or with the tasks that failed only. */
  export type Mode = 'alone' | 'tasks' | 'failed';
</script>

<script lang="ts">
  // One action on a connector of Kafka Connect, or on one of its tasks: pause, resume,
  // restart the connector (alone, with all its tasks, or with the tasks that failed
  // only), restart one task, or delete the connector (the name typed again). The preview
  // reads the connector at Connect itself and says its state and that of the tasks
  // concerned, before and after. None of it touches the configuration of the connector or
  // the offsets of its group; a deletion removes the connector and leaves the offsets.
  import { untrack } from 'svelte';
  import type { ActionBody, ActionPlan, ActionResult } from '../lib/api';
  import { t, type Key } from '../lib/i18n';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import ManagedLine from './connect/ManagedLine.svelte';

  let {
    cluster,
    connect,
    connector,
    kind,
    task = 0,
    managed,
    mode,
    onclose,
    ondone,
  }: {
    cluster: string;
    /** The Connect cluster and the connector. */
    connect: string;
    connector: string;
    /** `task` restarts the task numbered `task`. */
    kind: 'pause' | 'resume' | 'stop' | 'restart' | 'task' | 'delete';
    task?: number;
    /** What the configuration says of who drives the connectors of this Connect cluster; empty: it does not say. */
    managed?: string;
    /** The way of a restart chosen beforehand (from an alert). */
    mode?: Mode;
    onclose: () => void;
    ondone?: (result?: ActionResult, plan?: ActionPlan) => void;
  } = $props();

  const MODES: Mode[] = ['alone', 'tasks', 'failed'];
  // Nothing is chosen for the person: the preview comes with the choice.
  let picked = $state<Mode | null>(untrack(() => mode ?? null));

  const choices = $derived<Choice<Mode>[]>(MODES.map((m) => ({ value: m, text: t(`connect.act.mode.${m}` as Key) })));
  const said = $derived(picked === null ? undefined : t(`connect.act.said.${picked}` as Key));

  const request = $derived.by((): ActionBody | null => {
    const where = { connect, connector };
    switch (kind) {
      case 'pause':
        return { kind: 'connector.pause', ...where };
      case 'resume':
        return { kind: 'connector.resume', ...where };
      case 'stop':
        return { kind: 'connector.stop', ...where };
      case 'task':
        return { kind: 'task.restart', ...where, task };
      case 'delete':
        return { kind: 'connector.delete', ...where };
      default:
        return picked === null ? null : { kind: 'connector.restart', ...where, include_tasks: picked !== 'alone', only_failed: picked === 'failed' };
    }
  });
  const title = $derived(t(`connect.act.title.${kind}` as Key, { name: connector, id: task }));
  const help = $derived(t(`connect.act.help.${kind}` as Key));
  const label = $derived(t(`connect.act.${kind === 'task' ? 'restart' : kind}` as Key));
</script>

{#if kind === 'restart'}
  <ActionPanel {cluster} {title} {help} {request} {label} live {notes} {onclose} {ondone}>
    <Blocks label={t('connect.act.mode')} {choices} value={picked} onchange={(v: Mode) => (picked = v)} {said} name="connect-mode" />
  </ActionPanel>
{:else}
  <ActionPanel {cluster} {title} {help} {request} {label} {notes} {onclose} {ondone} />
{/if}

{#snippet notes()}<ManagedLine {managed} />{/snippet}
