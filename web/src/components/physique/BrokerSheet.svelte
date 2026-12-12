<script lang="ts">
  // The card of a broker in the column on the right of the home (v34 P1 a14, decision 6): the blade clicked, its rack and its machine, its state, six
  // bars, its mini-curve, « Ouvrir ↗ » and the shortcuts to the other views of the broker. It reads nothing: it shows what the map, the layers and the
  // series of the blades have already read. Its height is capped and it scrolls in its own block, so the list of the problems stays under it.
  import type { MapBroker } from '../../lib/api';
  import type { BrokerFigures, Health } from '../../lib/brokerHealth.svelte';
  import { num, pct } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import type { Layer } from '../../lib/physique/layers';
  import { lamesFor } from '../../lib/physique/lames.svelte';
  import { groupsHref } from '../../lib/topology';
  import { bytesPerSecond } from '../../lib/volume';
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import Spark from '../Spark.svelte';

  let {
    broker: b,
    rack,
    machine,
    base,
    keep,
    figures,
    health = null,
    layers,
    curve,
    simLost = false,
    onclose,
  }: {
    broker: MapBroker;
    rack: string;
    machine: string;
    /** Path of the cluster: /c/<id>. */
    base: string;
    /** Builds a link that keeps the date, the window and the simulation. */
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    figures?: BrokerFigures;
    health?: Health | null;
    layers?: Layer[];
    curve: { cluster: string; at?: number; win?: string | null };
    simLost?: boolean;
    onclose: () => void;
  } = $props();

  const lames = $derived(lamesFor(curve.cluster, curve.at, curve.win));
  const cells = $derived(lames.curves.get(b.id) ?? null);

  const isolated = $derived(!!b.fenced);
  const gone = $derived(b.lost && !isolated);
  const stale = $derived(!!b.stale_since && !b.lost);
  const idle = $derived(gone || simLost);
  const state = $derived(simLost ? 'sim' : isolated ? 'fenced' : gone ? 'lost' : stale ? 'stale' : 'ok');
  const level = $derived(state === 'ok' ? '' : state === 'stale' ? 'mute' : 'bad');

  interface Bar {
    id: string;
    name: string;
    /** 0 to 1; null: no bar. */
    share: number | null;
    text: string;
  }
  const layerBar = (id: string, name: string, format: (v: number) => string): Bar => {
    const l = layers?.find((x) => x.id === id);
    const v = l && !l.off && !idle ? (l.values.get(b.id) ?? null) : null;
    return { id, name, share: v === null || !l ? null : Math.min(1, l.scale > 0 ? v / l.scale : 0), text: v === null || !l ? '—' : `${l.approx ? '≈ ' : ''}${format(v)}` };
  };
  const rate = (n: number | null | undefined, top: number | null | undefined, estimated: boolean | undefined, id: string, name: string): Bar => ({
    id,
    name,
    share: n === null || n === undefined || idle ? null : top && top > 0 ? Math.min(1, n / top) : 0,
    text: n === null || n === undefined || idle ? '—' : `${estimated ? '≈ ' : ''}${bytesPerSecond(n)}`,
  });
  const bars = $derived<Bar[]>([
    { id: 'disk', name: t('phys.sheet.disk'), share: figures?.disk == null || idle ? null : figures.disk, text: figures?.disk == null || idle ? '—' : pct(figures.disk * 100) },
    rate(figures?.produced, health?.max.produced, figures?.producedEstimated, 'in', t('phys.sheet.in')),
    rate(figures?.read, health?.max.read, figures?.readEstimated, 'out', t('phys.sheet.out')),
    layerBar('replication', t('phys.sheet.replication'), bytesPerSecond),
    layerBar('requests', t('phys.sheet.requests'), (v) => t('phys.layer.requests.unit', { n: num(Math.round(v)) })),
    { id: 'leaders', name: t('phys.sheet.leaders'), share: idle || b.replicas <= 0 ? null : Math.min(1, b.leaders / b.replicas), text: idle ? '—' : `${num(b.leaders)} / ${num(b.replicas)}` },
  ]);

  const screen = $derived(keep(`${base}/b/${b.id}`));
  // The shortcuts to the other views of the broker: all leave the screen, so all go under « Open » (nothing stays « In this screen »).
  const ouvrir = $derived<Entree[]>([
    // The screen of the broker: the first of the group, which keeps the identifier it had as a link of the header.
    { key: 'open', picto: 'broker' as const, label: t('phys.sheet.openTip', { id: b.id }), href: screen, testid: 'broker-open' },
    ...[
      { id: 'replicas', label: t('phys.sheet.replicas'), picto: 'copies' as const, href: keep(`${base}/b/${b.id}`, { tab: 'replicas' }) },
      { id: 'health', label: t('phys.sheet.health'), picto: 'gauge' as const, href: keep(`${base}/b/${b.id}`, { tab: 'health' }) },
      { id: 'groups', label: t('phys.sheet.groups'), picto: 'people' as const, href: groupsHref(keep, base, { broker: [b.id] }) },
    ].map((s) => ({ key: s.id, picto: s.picto, label: s.label, href: s.href, testid: `broker-sheet-${s.id}`, pictoTestid: `broker-sheet-${s.id}-icon` })),
  ]);
</script>

<section class="sheet" aria-label={t('phys.sheet.title', { id: b.id })} data-testid="broker-sheet" data-broker={b.id}>
  <header>
    <h2><CurveIcon name="broker" size={18} /> {t('phys.sheet.title', { id: b.id })}</h2>
    <span class="spacer"></span>
    <button type="button" class="close" aria-label={t('phys.sheet.close')} onclick={onclose} data-testid="broker-sheet-close"><Icon name="cross" size={16} /></button>
  </header>
  <p class="where muted" data-testid="broker-sheet-where">{t('phys.sheet.where', { rack: rack || t('phys.sheet.noRack'), machine })}</p>
  <p class="state">
    <span class="pill {level}" data-testid="broker-sheet-state" data-state={state}>{t(`phys.sheet.state.${state}` as 'phys.sheet.state.ok')}</span>
    {#if b.quorum_leader}<span class="pill" data-testid="broker-sheet-controller"><CurveIcon name="brain" size={13} /> {t('phys.sheet.controller')}</span>{/if}
  </p>
  <dl class="bars" aria-label={t('phys.sheet.bars', { id: b.id })} data-testid="broker-sheet-bars">
    {#each bars as bar (bar.id)}
      <dt>{bar.name}</dt>
      <dd class="track" aria-hidden="true">{#if bar.share !== null}<i style:width="{Math.round(bar.share * 100)}%"></i>{/if}</dd>
      <dd class="val" data-testid={`broker-sheet-bar-${bar.id}`}>{bar.text}</dd>
    {/each}
  </dl>
  {#if cells}
    <div class="curve" data-testid="broker-sheet-curve">
      <Spark {cells} from={lames.from} step={lames.step} w={240} h={36} testid="broker-sheet-spark" />
      <span class="muted">{t('phys.sheet.curve')}</span>
    </div>
  {/if}
  <div class="go"><ObjectMenu {ouvrir} cle={`b:${b.id}`} titre={t('phys.sheet.title', { id: b.id })} testid="broker-sheet-menu" /></div>
</section>

<style>
  .sheet {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    max-height: 24rem;
    overflow-y: auto;
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .spacer {
    flex: 1;
  }
  p {
    margin: 0;
  }
  .where {
    font-size: var(--t1);
  }
  .state {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .pill {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border-strong);
    font-size: var(--t1);
  }
  .pill.bad {
    border-color: var(--bad);
    color: var(--bad-ink);
  }
  .pill.mute {
    border-color: var(--mute);
  }
  .close {
    display: inline-flex;
    align-items: center;
    padding: var(--s1);
    border: 0;
    border-radius: var(--r1);
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
  .bars {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    gap: var(--s1) var(--s2);
    align-items: center;
    margin: 0;
    font-size: var(--t1);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
  }
  .track {
    height: 6px;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .track i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .val {
    font-variant-numeric: tabular-nums;
    text-align: right;
    font-weight: 600;
  }
  .curve {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .go {
    display: flex;
  }
</style>
