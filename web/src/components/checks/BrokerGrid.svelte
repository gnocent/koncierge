<script lang="ts">
  // The drawing of « Réglages des brokers » (and of the listeners): one column per broker laid out by rack, one row per setting that
  // differs. The value stands in the box; the majority's boxes are quiet, a box that departs is warm; a broker whose configuration was
  // not read keeps its column, hatched. The settings that do not differ are folded in one line. Gradients and hatches, never a flat fill.
  import { brokerGrid, midCut, type BrokerLayout } from '../../lib/checks';
  import type { CheckFinding } from '../../lib/api';
  import { t, tn, type Key } from '../../lib/i18n';

  let { findings, layout, compared, tracked = 0 }: { findings: CheckFinding[]; layout: BrokerLayout[]; compared: number[]; tracked?: number } = $props();

  // A column keeps at least COL_MIN px (the word « absent » or a three-digit value); the columns share the width of the frame, and from
  // about 13 brokers at 1280 px (150 + 13 x (56 + 4) > the 970 px of the frame) the grid scrolls in its own frame, never the page.
  const COL_MIN = 56;
  const VALUE_MAX = 7;
  const model = $derived(brokerGrid(findings, layout, compared, tracked));
  const columns = $derived(model.racks.flatMap((r) => r.columns));
  const grid = $derived(`grid-template-columns: minmax(150px, 1.2fr) repeat(${columns.length}, minmax(${COL_MIN}px, 1fr))`);
  const text = (v: string, absent: boolean) => (absent ? t('checks.absent') : v === '' ? '—' : midCut(v, VALUE_MAX));
</script>

<div class="wrap" data-testid="checks-broker-grid" data-brokers={columns.length} data-rows={model.rows.length}>
  <div class="scroll">
    <div class="g" style={grid} role="table">
      <div class="corner small muted">{model.identical > 0 ? t('checks.brokers.tracked', { n: model.rows.length + model.identical }) : ''}</div>
      {#each model.racks as r (r.rack)}
        <div class="rack small" style="grid-column: span {r.columns.length}" data-testid="checks-grid-rack">{r.rack ? t('checks.brokers.rack', { rack: r.rack }) : t('checks.brokers.noRack')}</div>
      {/each}
      <div class="corner small muted">{t('checks.brokers.broker')}</div>
      {#each columns as c (c.id)}
        <div class="bid mono" class:unread={!c.read} data-testid="checks-grid-broker" data-read={c.read}>{c.id}</div>
      {/each}
      {#each model.rows as r (r.key)}
        <div class="key" data-testid="checks-grid-row" data-key={r.key} data-tie={r.tie}>
          <b class="mono" title={r.key}>{r.tie ? t('checks.brokers.tie', { key: midCut(r.key, 24) }) : midCut(r.key, 30)}</b>
          {#if !r.tie}<span class="small muted">{t('checks.brokers.majority', { value: text(r.majority.value, r.majority.absent), count: r.majority.count, of: r.of })}</span>{/if}
        </div>
        {#each columns as c (c.id)}
          {@const cell = r.cells[c.id]}
          {#if !c.read}
            <div class="cell unread" data-testid="checks-grid-cell" data-kind="unread" title={t('checks.brokers.unread', { id: c.id })}></div>
          {:else if cell}
            <div class="cell {cell.kind}" class:absent={cell.absent} data-testid="checks-grid-cell" data-kind={cell.kind} title={cell.value}>{text(cell.value, cell.absent)}</div>
          {:else}
            <div class="cell"></div>
          {/if}
        {/each}
      {/each}
    </div>
  </div>
  {#if model.rows.some((r) => r.tie)}<p class="muted small" data-testid="checks-grid-tie">{t('checks.brokers.tieText')}</p>{/if}
  {#if model.identical > 0}
    <p class="same small muted" data-testid="checks-grid-same">{model.identical} {t('checks.brokers.same', { n: model.read })}</p>
  {/if}
  {#each model.unread as id (id)}
    <p class="small muted" data-testid="checks-grid-unread">{t('checks.brokers.unread', { id })}</p>
  {/each}
</div>

<style>
  .wrap {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin-top: var(--s2);
    min-width: 0;
  }
  .scroll {
    overflow-x: auto;
    padding-bottom: var(--s1);
  }
  .g {
    display: grid;
    gap: var(--s1);
    align-items: stretch;
  }
  .mono {
    font-family: var(--mono);
  }
  .rack {
    padding: 0 var(--s1);
    border-radius: var(--r2);
    font-weight: 600;
    text-align: center;
    background: linear-gradient(90deg, color-mix(in srgb, var(--mute) 22%, transparent), color-mix(in srgb, var(--mute) 6%, transparent));
  }
  .bid {
    text-align: center;
    font-weight: 600;
  }
  .key {
    display: flex;
    flex-direction: column;
    justify-content: center;
    min-width: 0;
  }
  .cell {
    display: flex;
    align-items: center;
    justify-content: center;
    min-height: 30px;
    padding: 0 var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    font-family: var(--mono);
    font-size: var(--t1);
    white-space: nowrap;
    min-width: 0;
    overflow: hidden;
  }
  .cell.majority {
    color: var(--muted);
    background: linear-gradient(180deg, color-mix(in srgb, var(--mute) 14%, transparent), color-mix(in srgb, var(--mute) 4%, transparent));
  }
  .cell.outlier,
  .cell.tie {
    font-weight: 600;
    border-color: var(--warn);
    color: var(--warn-ink);
    background: linear-gradient(180deg, color-mix(in srgb, var(--warn) 55%, transparent), color-mix(in srgb, var(--warn) 18%, transparent));
  }
  .cell.absent {
    font-style: italic;
    border-style: dashed;
  }
  .cell.unread,
  .bid.unread {
    border-style: dashed;
    background: var(--mute-hatch);
    color: var(--muted);
  }
  .bid.unread {
    border: 1px dashed var(--mute);
    border-radius: var(--r2);
  }
  .same {
    padding: var(--s1) var(--s2);
    border: 1px dashed var(--mute);
    border-radius: var(--r2);
    background: var(--mute-hatch);
  }
</style>
