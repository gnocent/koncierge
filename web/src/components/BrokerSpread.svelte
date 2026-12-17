<script lang="ts">
  // The tab « Écarts » of the overview: one measure at a time, the brokers (or the racks) as bars from the widest gap to the narrowest, the dash being
  // the mean of those online. The figures are those of the cards (`BrokerFigures`), so they hold at a past date too. The mean is no target: the aim of a
  // placement rule stays the one of « Rééquilibrer ».
  import type { ClusterMap } from '../lib/api';
  import type { Health } from '../lib/brokerHealth.svelte';
  import { toCSV, toJSON, save, exportName, type Envelope, type Format } from '../lib/export';
  import { bytesPerSecond } from '../lib/heat';
  import { num, pct, rate } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { href as makeHref, router } from '../lib/router.svelte';
    import { cut, evolutionQuery, exportRows, noFigureWhy, SPREAD_MEASURES, sorted, spreadOf, type SpreadBy, type SpreadMeasure, type SpreadRow, type SpreadSort } from '../lib/brokerSpread';
  import Blocks, { type Choice } from './Blocks.svelte';
  import ViewSwitch from './frame/ViewSwitch.svelte';
  import SpreadBars from './physique/SpreadBars.svelte';
  import SpreadTable from './physique/SpreadTable.svelte';

  let { cluster, map, health, volume = 'ok', agents, at, base, link, onopen, openId }: { cluster: string; map: ClusterMap; health: Health | null; volume?: 'idle' | 'reading' | 'failed' | 'ok'; agents: boolean; at: number | undefined; base: string; link: (path: string) => string; onopen?: (id: number) => void; openId?: number | null } = $props();

  const asked = $derived(router.query.get('measure'));
  const measure = $derived<SpreadMeasure>(SPREAD_MEASURES.includes(asked as SpreadMeasure) ? (asked as SpreadMeasure) : 'produced');
  const by = $derived<SpreadBy>(router.query.get('by') === 'rack' ? 'rack' : 'broker');
  const sort = $derived<SpreadSort>(router.query.get('sort') === 'number' ? 'number' : 'gap');

  const pending = $derived(noFigureWhy(measure, at === undefined, volume));
  const noAgent = $derived((measure === 'cpu' || measure === 'ram') && !agents);
  const spread = $derived(health ? spreadOf(health, map, measure, by) : null);
  const view = $derived(spread ? cut(sorted(spread.rows, sort)) : null);

  const fmt = (v: number): string => {
    switch (measure) {
      case 'disk':
      case 'cpu':
      case 'ram':
        return pct(v * 100);
      case 'produced':
      case 'read':
        return bytesPerSecond(v);
      default:
        return num(Math.round(v));
    }
  };
  const unit = $derived(t(`spread.unit.${measure}` as Key) + t(by === 'rack' ? 'spread.line.rack' : 'spread.line.broker'));
  const label = (r: SpreadRow) => (r.id !== undefined ? t('spread.broker', { id: r.id }) : r.key === '' ? t('spread.noRack') : t('spread.rack', { name: r.key }));
  const href = (r: SpreadRow) => (r.id !== undefined ? toActivity(link(`${base}/b/${r.id}`)) : r.key === '' ? null : link(`${base}/rack/${encodeURIComponent(r.key)}`));
  const evoHref = () => makeHref(base, { at: router.query.get('at'), win: router.query.get('win'), map: 'evolution', ...evolutionQuery(measure) });

  // The two views of the block: the bars first (no `as` in the address), then the table of all the measures.
  const as = $derived(router.query.get('as') === 'table' ? 'table' : 'bars');
  const views = $derived([
    { id: 'bars', titre: t('phys.spread.view.bars'), picto: 'balance' as const, testid: 'spread-view-bars' },
    { id: 'table', titre: t('phys.spread.view.table'), picto: 'configuration' as const, testid: 'spread-view-table' },
  ]);
  const pickView = (id: string) => router.set({ as: id === 'bars' ? null : id });
  const tableRows = $derived(health ? exportRows(health, map) : []);
  const tableHref = (id: number) => toActivity(link(`${base}/b/${id}`));

  const set = (k: string, v: string | null) => router.set({ [k]: v });
  const measures = $derived<Choice<SpreadMeasure>[]>(SPREAD_MEASURES.map((m) => ({ value: m, text: t(`evo.m.${m}` as Key) })));
  const bys = $derived<Choice<SpreadBy>[]>([
    { value: 'broker', text: t('spread.by.broker') },
    { value: 'rack', text: t('spread.by.rack') },
  ]);
  const sorts = $derived<Choice<SpreadSort>[]>([
    { value: 'gap', text: t('spread.sort.gap') },
    { value: 'number', text: t('spread.sort.number') },
  ]);

  const out = (format: Format) => {
    if (!health) return;
    const e: Envelope = { cluster, view: 'spread', at: at ?? Date.now(), filters: {}, items: exportRows(health, map) };
    save({ name: exportName(cluster, 'spread', e.at, format), blob: new Blob([format === 'csv' ? toCSV(e) : toJSON(e)], { type: format === 'csv' ? 'text/csv;charset=utf-8' : 'application/json' }) });
  };
  // A link that starts from a rate or a curve leads to the Activity pane of the broker.
  const toActivity = (u: string) => u + (u.includes('?') ? '&' : '?') + 'tab=summary';
</script>

<section class="panel zone" data-testid="spread" data-measure={measure} data-by={by}>
  <header>
    <h2>{t('spread.title')}</h2>
    <span class="spacer"></span>
    <ViewSwitch items={views} valeur={as} onchange={pickView} />
    <button type="button" onclick={() => out('csv')} disabled={!health} data-testid="spread-csv">{t('spread.csv')}</button>
    <button type="button" onclick={() => out('json')} disabled={!health} data-testid="spread-json">{t('spread.json')}</button>
  </header>
  {#if as === 'table'}
    {#if health}
      <SpreadTable rows={tableRows} {agents} brokerHref={tableHref} {onopen} {openId} />
    {:else}
      <p class="muted loading" data-testid="spread-loading">{t('common.loading')}</p>
    {/if}
  {:else}
  <div class="row">
    <Blocks label={t('evo.measure.label')} choices={measures} value={measure} onchange={(m) => set('measure', m === 'produced' ? null : m)} name="spread-measure" />
    <Blocks label={t('spread.by.label')} choices={bys} value={by} onchange={(v) => set('by', v === 'broker' ? null : v)} name="spread-by" />
    <Blocks label={t('spread.sort.label')} choices={sorts} value={sort} onchange={(v) => set('sort', v === 'gap' ? null : v)} name="spread-sort" />
  </div>
  {#if !spread || !view}
    <p class="muted loading" data-testid="spread-loading">{t('common.loading')}</p>
  {:else}
    {#if noAgent}
      <p class="muted small" data-testid="spread-noagent">{t('evo.off.agents')}</p>
    {:else if spread.online === 0 && pending}
      <p class="small muted" data-testid="spread-summary" data-why={pending}>{t(`spread.${pending}`)}</p>
    {:else if spread.online === 0}
      <p class="small muted" data-testid="spread-summary">{t(by === 'rack' ? 'spread.none.rack' : 'spread.none')}</p>
    {:else if spread.online === 1}
      <p class="small muted" data-testid="spread-summary">{t(by === 'rack' ? 'spread.one.rack' : 'spread.one')}</p>
    {:else}
      <p class="small muted" data-testid="spread-summary">
        {tn(by === 'rack' ? 'spread.mean.rack' : 'spread.mean', spread.online, { mean: fmt(spread.mean as number), min: fmt(spread.min as number), max: fmt(spread.max as number) })}
        {#if !spread.mean}{t('spread.zero')}{/if}
      </p>
    {/if}
    <SpreadBars rows={view.shown} {by} {fmt} {label} {href} evoHref={evoHref()} {onopen} {openId} />
    {#if view.others}
      <p class="muted small" data-testid="spread-others">
        {#if Number.isNaN(view.others.min)}{tn('spread.others.nofig', view.others.n)}{:else}{tn('spread.others', view.others.n, { min: fmt(view.others.min), max: fmt(view.others.max) })}{/if}
      </p>
    {/if}
    <p class="muted small">{t('spread.note')}</p>
  {/if}
  {/if}
</section>

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    min-width: 0;
  }
  header {
    display: flex;
    gap: var(--s2);
    align-items: center;
    flex-wrap: wrap;
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .spacer {
    flex: 1;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
  }
</style>
