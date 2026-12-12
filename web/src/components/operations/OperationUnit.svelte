<script lang="ts">
  // One unit: when it stopped, came back and was whole again, how often it restarted, and the check after the restart face to the
  // state it started from. A verdict is said as « comme avant », « pas pire », « pas encore » or « pire »: never a score.
  import type { OperationUnit, UnitDef } from '../../lib/api';
  import { timeOfDay } from '../../lib/format';
  import { t, tn, type PluralKey } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { unitStateLabel } from '../../lib/operations';
  import RestartReady from '../versions/RestartReady.svelte';
  import OperationCheck from './OperationCheck.svelte';

  let {
    def,
    unit,
    cluster,
    canMark,
    busy,
    onmark,
  }: {
    cluster: string;
    def: UnitDef;
    unit: OperationUnit | undefined;
    /** An operator, and the operation is in progress. */
    canMark: boolean;
    busy: boolean;
    onmark: () => void;
  } = $props();

  let asking = $state(false);
  // Read at a date, the unit does not answer « ready to restart? »: the answer is about now.
  const atDate = $derived(!!router.query.get('at'));
  const asked = $derived(def.kind === 'machine' ? { machine: def.machine ?? def.id } : def.kind === 'rack' ? { rack: def.rack } : { broker: def.brokers[0] ?? 0 });
  const phase = $derived(unit?.state ?? 'pending');
  const times = $derived(
    [unit?.down ? `${t('operation.report.seq.down')} ${timeOfDay(unit.down)}` : '', unit?.back ? `${t('operation.report.seq.back')} ${timeOfDay(unit.back)}` : '', unit?.synced ? `${t('operation.report.seq.synced')} ${timeOfDay(unit.synced)}` : '']
      .filter(Boolean)
      .join(' · '),
  );
</script>

<section class="unit" data-testid="operation-unit-panel" data-unit={def.id} data-state={phase}>
  <header>
    <h3 class="mono">{def.id}</h3>
    <span class="muted small">{t('operation.map.brokers', { ids: def.brokers.join(', ') })}</span>
    <span class="pill {phase}" data-testid="operation-unit-state">{unitStateLabel(phase)}</span>
    {#if unit?.deduced}<span class="pill deduced" data-testid="operation-unit-deduced">{t('operation.unitState.deduced')}</span>{/if}
    <span class="spacer"></span>
    {#if !atDate}<button type="button" class="act" aria-pressed={asking} onclick={() => (asking = !asking)} data-testid="operation-unit-ready">{t('ready.title')}</button>{/if}
    {#if canMark && phase !== 'marked' && phase !== 'down'}
      <button type="button" class="act" disabled={busy} onclick={onmark} data-testid="operation-unit-mark">{t('operation.unit.mark')}</button>
    {/if}
  </header>
  {#if times}<p class="small" data-testid="operation-unit-times">{times}{#if unit?.restarts && unit.restarts > 1} · {tn('operation.unit.restarts' as PluralKey, unit.restarts)}{/if}</p>{/if}
  {#if unit?.deduced}<p class="small muted">{t('operation.unit.deduced')}</p>{/if}
  {#if unit?.overlap}<p class="small warn" data-testid="operation-unit-overlap">{t('operation.unit.overlap')}</p>{/if}
  {#if unit?.early}<p class="small warn" data-testid="operation-unit-early">{t('operation.unit.early')}</p>{/if}
  {#if unit?.marked_by}<p class="small muted">{t('operation.unit.marked', { who: unit.marked_by })}</p>{/if}
  {#if unit?.checks}<OperationCheck checks={unit.checks} />{/if}
  {#if asking && !atDate}{#key def.id}<RestartReady cluster={cluster} unit={asked} onclose={() => (asking = false)} />{/key}{/if}
</section>

<style>
  .unit {
    margin-top: var(--s2);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  h3 {
    margin: 0;
    font-size: var(--t2);
  }
  p {
    margin: var(--s1) 0 0;
  }
  .warn {
    color: var(--warn-ink);
  }
  .pill {
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
    font-size: var(--t1);
  }
  .pill.checked,
  .pill.marked {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  .pill.down,
  .pill.worse {
    color: var(--bad-ink);
    border-color: var(--bad);
  }
  .pill.catching_up,
  .pill.deduced {
    color: var(--warn-ink);
    border-color: var(--warn);
  }
</style>
