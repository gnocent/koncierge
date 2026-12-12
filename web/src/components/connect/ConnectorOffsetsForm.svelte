<script lang="ts">
  // The offsets of a stopped source, changed: one partition at a time (its offset as JSON, shaped by the plugin; `null` erases the
  // partition), or all of them erased (the name of the connector is typed again). The preview reads the offsets at Connect itself and
  // shows each partition before and after; nothing here is sent before it, and Connect refuses a connector that is not stopped.
  import { untrack } from 'svelte';
  import type { ActionBody, ActionPlan, ActionResult, ConnectOffsetEntry } from '../../lib/api';
  import { shapeText } from '../../lib/connect';
  import { t } from '../../lib/i18n';
  import ActionPanel from '../ActionPanel.svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import ManagedLine from './ManagedLine.svelte';

  let {
    cluster,
    connect,
    connector,
    offsets,
    managed,
    onclose,
    ondone,
  }: {
    cluster: string;
    connect: string;
    connector: string;
    /** The offsets as the page shows them: what the editor starts from. */
    offsets: ConnectOffsetEntry[];
    managed?: string;
    onclose: () => void;
    ondone?: (result?: ActionResult, plan?: ActionPlan) => void;
  } = $props();

  type Way = 'edit' | 'reset';
  const choices = $derived<Choice<Way>[]>([
    { value: 'edit', text: t('connect.offsets.way.edit'), tag: t('connect.offsets.way.editTag') },
    { value: 'reset', text: t('connect.offsets.way.reset'), tag: t('connect.offsets.way.resetTag') },
  ]);
  // Nothing is chosen for the person.
  let way = $state<Way | null>(null);
  // The offset of each partition as JSON text, as it is edited.
  let text = $state<string[]>(untrack(() => offsets.map((o) => JSON.stringify(o.offset))));
  const start = untrack(() => offsets.map((o) => JSON.stringify(o.offset)));

  /** The JSON of a row: the value, or the error that stops it. */
  function parsed(i: number): { ok: true; value: Record<string, unknown> | null } | { ok: false } {
    try {
      const v = JSON.parse(text[i] ?? '');
      return v === null || (typeof v === 'object' && !Array.isArray(v)) ? { ok: true, value: v } : { ok: false };
    } catch {
      return { ok: false };
    }
  }
  const bad = $derived(offsets.map((_, i) => !parsed(i).ok));
  const changed = $derived(offsets.map((_, i) => text[i] !== start[i]));

  const request = $derived.by((): ActionBody | null => {
    const where = { kind: 'connector.offsets' as const, connect, connector };
    if (way === 'reset') return { ...where, reset_offsets: true };
    if (way !== 'edit' || bad.some((b, i) => b && changed[i])) return null;
    const edits = offsets.flatMap((o, i) => {
      const p = parsed(i);
      return changed[i] && p.ok ? [{ partition: o.partition, offset: p.value }] : [];
    });
    return edits.length ? { ...where, source_offsets: edits } : null;
  });
  const said = $derived(way === null ? undefined : t(`connect.offsets.said.${way}`));
</script>

<ActionPanel
  {cluster}
  title={t(way === 'reset' ? 'connect.offsets.title.reset' : 'connect.offsets.title.edit', { name: connector })}
  help={t('connect.offsets.help')}
  {request}
  label={way === 'reset' ? t('connect.offsets.confirm.reset') : t('connect.offsets.confirm.edit')}
  live={way === 'reset'}
  {notes}
  {onclose}
  {ondone}
>
  <Blocks label={t('connect.offsets.way')} {choices} value={way} onchange={(v: Way) => (way = v)} {said} name="connect-offsets-way" />
  {#if way === 'edit'}
    {#if offsets.length}
      <div class="rows wide" data-testid="offsets-edit">
        {#each offsets as o, i (i)}
          <label class="row" data-testid="offsets-edit-row">
            <span class="mono part">{shapeText(o.partition)}</span>
            <textarea class="mono" rows="2" spellcheck="false" bind:value={text[i]} aria-invalid={bad[i]} aria-label={t('connect.offsets.editOf', { partition: shapeText(o.partition) })} data-testid="offsets-edit-json"></textarea>
            {#if bad[i]}<span class="err" role="alert" data-testid="offsets-edit-error">{t('connect.offsets.json')}</span>{/if}
          </label>
        {/each}
      </div>
      <p class="muted hint">{t('connect.offsets.editHelp')}</p>
    {:else}
      <p class="muted hint" data-testid="offsets-edit-none">{t('connect.offsets.editNone')}</p>
    {/if}
  {/if}
</ActionPanel>

{#snippet notes()}<ManagedLine {managed} />{/snippet}

<style>
  .rows {
    display: grid;
    gap: var(--s1);
    flex: 1 1 100%;
  }
  .row {
    display: grid;
    gap: var(--s1);
    margin: 0;
  }
  .part {
    font-size: var(--t1);
  }
  textarea {
    width: 100%;
    font-size: var(--t1);
  }
  .hint,
  .err {
    font-size: var(--t1);
  }
  .err {
    color: var(--bad-ink);
  }
</style>
