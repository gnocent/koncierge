<script lang="ts">
  // The card of a broker seen by its versions, in the column on the right of the versions screen (v34 P5a v14): its rack and machine, the version it runs,
  // since when, its own history over the period, its stops, « Ouvrir ↗ » and the shortcuts to its restarts and its settings. It reads nothing: it shows
  // what the answer already read by the screen holds.
  import { cutMiddle } from '../../lib/alerts';
  import type { BrokerVersions } from '../../lib/api';
  import { duration, timeOfDay } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import type { VersionRow } from '../../lib/physique/versions';
  import { rankClass, segmentsOf } from '../../lib/versionsPure';
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';

  let {
    row,
    broker,
    labels,
    from,
    to,
    now,
    base,
    keep,
    onclose,
  }: {
    /** The broker as the table of the versions shows it. */
    row: VersionRow;
    /** The same broker in the answer: its stretches and its stops. */
    broker: BrokerVersions;
    /** The versions read, newest first: the colour of a stretch is the rank of its version. */
    labels: string[];
    from: number;
    to: number;
    now: number;
    /** Path of the cluster: /c/<id>. */
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    onclose: () => void;
  } = $props();

  const segs = $derived(segmentsOf([broker], from, to));
  const span = $derived(Math.max(1, to - from));
  const cls = (s: (typeof segs)[number]) => (s.st.kind === 'version' ? rankClass(Math.max(0, labels.indexOf(s.st.label))) : s.st.kind);
  const stateWord = $derived(t(`phys.versions.row.${row.state}` as Key));
  const screen = $derived(keep(`${base}/b/${row.broker}`));
  // Both shortcuts leave the screen: both go under « Open ».
  const shortcuts = $derived([
    { id: 'restarts', label: t('phys.vsheet.restarts'), picto: 'hourglass' as const, href: keep(`${base}/b/${row.broker}`, { tab: 'restarts' }) },
    { id: 'config', label: t('phys.vsheet.config'), picto: 'configuration' as const, href: keep(`${base}/b/${row.broker}`, { tab: 'config' }) },
  ]);
  const ouvrir = $derived<Entree[]>(shortcuts.map((s) => ({ key: s.id, picto: s.picto, label: s.label, href: s.href, testid: `version-sheet-${s.id}`, pictoTestid: `version-sheet-${s.id}-icon` })));
</script>

<section class="sheet" aria-label={t('phys.sheet.title', { id: row.broker })} data-testid="version-sheet" data-broker={row.broker}>
  <header>
    <h2><CurveIcon name="broker" size={18} /> {t('phys.sheet.title', { id: row.broker })}</h2>
    <span class="spacer"></span>
    <a class="open" href={screen} aria-label={t('phys.sheet.openTip', { id: row.broker })} data-testid="version-sheet-open">{t('phys.sheet.open')} ↗</a>
    <button type="button" class="close" aria-label={t('phys.sheet.close')} onclick={onclose} data-testid="version-sheet-close"><Icon name="cross" size={16} /></button>
  </header>
  <p class="where muted" data-testid="version-sheet-where" title={row.machine}>{t('phys.sheet.where', { rack: row.rack || t('phys.sheet.noRack'), machine: cutMiddle(row.machine, 24) })}</p>
  <p class="state">
    <span class="vpill {row.rank >= 0 ? rankClass(row.rank) : row.state}" data-testid="version-sheet-version" data-version={row.version}>{row.rank >= 0 ? row.version : stateWord}</span>
    {#if row.since !== null}<span class="muted" data-testid="version-sheet-since">{t('phys.vsheet.since', { age: duration(Math.max(0, now - row.since)), at: timeOfDay(row.since) })}</span>{:else}<span class="muted" data-testid="version-sheet-since">{t('phys.vsheet.sinceUnknown')}</span>{/if}
  </p>
  <div class="hist" data-testid="version-sheet-history">
    <div class="track" role="img" aria-label={t('phys.vsheet.history')}>
      {#each segs as s}
        <i class={cls(s)} style:left="{(((s.from - from) / span) * 100).toFixed(2)}%" style:width="{(((s.to - s.from) / span) * 100).toFixed(2)}%" data-state={s.st.kind} data-version={s.st.kind === 'version' ? s.st.label : ''}></i>
      {/each}
    </div>
    <div class="axis muted"><span>{timeOfDay(from)}</span><span>{t('phys.vsheet.history')}</span><span>{timeOfDay(to)}</span></div>
  </div>
  <p class="stops" data-testid="version-sheet-stops">
    {#if row.stops === 0}<span class="muted">{t('phys.vsheet.noStop')}</span>{:else}{tn('phys.versions.stops.label', row.stops)}{/if}
  </p>
  <div class="go"><ObjectMenu {ouvrir} cle={`ver:${row.broker}`} titre={t('phys.sheet.title', { id: row.broker })} testid="version-sheet-menu" /></div>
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
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .state {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .vpill {
    display: inline-block;
    padding: 0 var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border-strong);
    font-variant-numeric: tabular-nums;
  }
  .vpill.r0,
  .track i.r0 {
    background: color-mix(in srgb, var(--role-moving) 35%, var(--panel));
  }
  .vpill.r1,
  .track i.r1 {
    background: color-mix(in srgb, var(--role-follower) 45%, var(--panel));
  }
  .vpill.r2,
  .track i.r2 {
    background: color-mix(in srgb, var(--role-leader) 35%, var(--panel));
  }
  .vpill.r3,
  .track i.r3 {
    background: color-mix(in srgb, var(--role-out) 30%, var(--panel));
  }
  .vpill.down,
  .track i.down {
    background: var(--role-out-pattern);
  }
  .vpill.unread {
    border-style: dashed;
    color: var(--muted);
  }
  .track {
    position: relative;
    height: 1.4rem;
    border-radius: var(--r1);
    background: var(--layer);
    overflow: hidden;
  }
  .track i {
    position: absolute;
    top: 0;
    bottom: 0;
    border-right: 1px solid var(--panel);
  }
  .track i.unread {
    border: 1px dashed var(--muted);
  }
  .axis {
    display: flex;
    justify-content: space-between;
    font-size: var(--t1);
  }
  .stops {
    font-size: var(--t1);
  }
  .open {
    color: var(--accent);
    font-size: var(--t2);
  }
  .go {
    display: flex;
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
</style>
