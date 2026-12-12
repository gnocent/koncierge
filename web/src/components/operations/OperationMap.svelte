<script lang="ts">
  // The units of an operation, by rack: where each one is (to do, stopped, catching up, checked), which ones not to touch and
  // which ones could go next. Beyond 64 brokers the units are small cells, the detail in their bubble. A unit opens its check.
  import type { OperationAdvice, OperationUnit, UnitDef } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { unitStateLabel } from '../../lib/operations';
  import { tip } from '../../lib/tip';

  let {
    defs,
    units,
    advice,
    selected,
    onselect,
    brokerHref,
    mapHref,
  }: {
    defs: UnitDef[];
    units: OperationUnit[];
    advice?: OperationAdvice;
    selected?: string;
    onselect: (unit: string) => void;
    brokerHref: (id: number) => string;
    mapHref: string;
  } = $props();

  const DENSE = 64;
  const row = $derived(new Map(units.map((u) => [u.unit, u])));
  const brokers = $derived(defs.reduce((n, d) => n + d.brokers.length, 0));
  const dense = $derived(brokers > DENSE);
  const racks = $derived([...new Set(defs.map((d) => d.rack))]);
  const touch = $derived(new Set(advice?.touch ?? []));
  const next = $derived(new Set(advice?.go ?? []));
  const unsafe = $derived(new Set((advice?.candidates ?? []).filter((c) => !c.safe).map((c) => c.unit)));

  const stateOf = (d: UnitDef) => row.get(d.id)?.state ?? 'pending';
  const name = (d: UnitDef) => (d.kind === 'broker' ? t('operation.map.broker', { id: d.id }).replace(' ↗', '') : d.id);
  const says = (d: UnitDef) => {
    const u = row.get(d.id);
    const parts = [name(d), t('operation.map.brokers', { ids: d.brokers.join(', ') }), unitStateLabel(stateOf(d))];
    if (u?.deduced) parts.push(t('operation.unitState.deduced'));
    if (touch.has(d.id)) parts.push(t('operation.unitState.touch'));
    else if (next.has(d.id)) parts.push(t('operation.unitState.next'));
    else if (unsafe.has(d.id) && stateOf(d) === 'pending') parts.push(t('operation.unitState.unsafe'));
    return parts.join(' · ');
  };
</script>

<div class="map" class:dense data-testid="operation-map" data-units={defs.length}>
  {#if dense}<p class="muted small">{t('operation.map.dense')}</p>{/if}
  <div class="racks" style:--n={Math.min(racks.length || 1, 4)}>
    {#each racks as rack (rack)}
      <section class="rack">
        {#if rack}<h4>{rack}</h4>{/if}
        <div class="tiles">
          {#each defs.filter((d) => d.rack === rack) as d (d.id)}
            {@const state = stateOf(d)}
            <button
              type="button"
              class="unit {state}"
              class:touch={touch.has(d.id)}
              class:next={next.has(d.id)}
              aria-pressed={selected === d.id}
              aria-label={says(d)}
              use:tip={says(d)}
              onclick={() => onselect(d.id)}
              data-testid="operation-unit"
              data-unit={d.id}
              data-state={state}
              data-touch={touch.has(d.id)}
              data-next={next.has(d.id)}
            >
              {#if !dense}
                <span class="n">{name(d)}</span>
                <span class="b muted">{d.kind === 'broker' ? '' : d.brokers.join(' ')}</span>
                <span class="st">{unitStateLabel(state)}{#if row.get(d.id)?.deduced} · {t('operation.unitState.deduced')}{/if}</span>
                {#if touch.has(d.id)}<span class="tag">{t('operation.unitState.touch')}</span>
                {:else if next.has(d.id)}<span class="tag ok">{t('operation.unitState.next')}</span>{/if}
              {/if}
            </button>
          {/each}
        </div>
      </section>
    {/each}
  </div>
  <p class="small links">
    <a href={mapHref} data-testid="operation-map-link">{t('operation.map.cluster')}</a>
    {#if defs.length === 1 || (defs.length <= 12 && defs.every((d) => d.kind === 'broker'))}
      {#each defs as d (d.id)}<a href={brokerHref(Number(d.id))}>{t('operation.map.broker', { id: num(Number(d.id)) })}</a>{/each}
    {/if}
  </p>
</div>

<style>
  .racks {
    display: grid;
    grid-template-columns: repeat(var(--n), minmax(0, 1fr));
    gap: var(--s2);
  }
  h4 {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(9rem, 1fr));
    gap: var(--s1);
  }
  .dense .tiles {
    grid-template-columns: repeat(auto-fill, minmax(1.3rem, 1fr));
  }
  .unit {
    display: flex;
    flex-direction: column;
    gap: 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--panel);
    color: var(--text);
    text-align: left;
    font-size: var(--t1);
  }
  .dense .unit {
    min-height: 1.3rem;
    padding: 0;
  }
  .unit[aria-pressed='true'] {
    outline: 2px solid var(--accent);
  }
  .unit.down {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 12%, var(--panel));
  }
  .unit.catching_up {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 12%, var(--panel));
  }
  .unit.checked,
  .unit.marked {
    border-color: var(--ok);
    background: color-mix(in srgb, var(--ok) 10%, var(--panel));
  }
  .unit.worse {
    border-color: var(--bad);
    border-style: dashed;
  }
  .unit.next {
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--ok) 45%, transparent);
  }
  .n {
    font-weight: 600;
  }
  .tag {
    font-size: var(--t1);
    color: var(--warn-ink);
  }
  .tag.ok {
    color: var(--ok-ink);
  }
  .links {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: var(--s1) 0 0;
  }
  @media (max-width: 700px) {
    .racks {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
