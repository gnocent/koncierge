<script lang="ts">
  // The page that shows every brick of the frame (`components/frame`) with its awkward cases: nominal, empty, long label, closed. It has its
  // own `Screen`, whose panes switch what the page shows. Every example carries a stable `data-testid` (`bricks-<brick>-<case>`) for the specs.
  // The contract has no empty case for `ViewSwitch` (2 to 4 views) nor for `StatePill` (always one level): their cases are « two views » and the levels.
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import StatePill from '../components/frame/StatePill.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import { t, type Key } from '../lib/i18n';

  const PANES = ['main', 'empty'] as const;
  let pane = $state<(typeof PANES)[number]>('main');

  const act = (id: string, extra: Partial<ActionItem> = {}): ActionItem => ({
    id,
    libelle: t(`bricks.act.${id}` as Key),
    testid: `bricks-act-${id}`,
    ...extra,
  });
  const nominal: ActionItem[] = [act('create', { primaire: true, icone: 'bolt' }), act('refresh'), act('compare'), act('rename'), act('move'), act('archive'), act('delete', { danger: true }), act('purge', { danger: true })];
  const long: ActionItem[] = [{ id: 'long', libelle: t('bricks.act.long'), court: t('bricks.act.long.short'), testid: 'bricks-act-long' }, act('refresh')];
  const closed: ActionItem[] = [act('closed', { ferme: t('bricks.act.closed.why') }), act('refresh')];

  const tab = (id: string, n?: number): { id: string; titre: string; href: string; n?: number; testid: string } => ({
    id,
    titre: t(`bricks.tab.${id}` as Key),
    href: `#bricks-${id}`,
    n,
    testid: `bricks-tab-${id}`,
  });
  const tabs = [tab('overview'), tab('partitions', 12), tab('config')];
  const tabsLong = [tab('overview'), tab('long', 3)];

  const views = [
    { id: 'messages', titre: t('bricks.view.messages'), picto: 'messages' as const, testid: 'bricks-view-messages' },
    { id: 'queue', titre: t('bricks.view.queue'), picto: 'queue' as const, testid: 'bricks-view-queue' },
    { id: 'table', titre: t('bricks.view.table'), picto: 'configuration' as const, testid: 'bricks-view-table' },
  ];
  let view = $state('messages');

  const groupes = [
    { id: 'state', titre: t('bricks.group.state'), options: [{ id: 'ok', titre: t('bricks.opt.ok') }, { id: 'bad', titre: t('bricks.opt.bad') }] },
    { id: 'kind', titre: t('bricks.group.kind'), options: [{ id: 'internal', titre: t('bricks.opt.internal') }, { id: 'compacted', titre: t('bricks.opt.compacted') }] },
  ];
  const groupesLong = [{ id: 'kind', titre: t('bricks.group.kind'), options: [{ id: 'long', titre: t('bricks.opt.long') }] }];
  const testids = Object.fromEntries(groupes.concat(groupesLong).flatMap((g) => g.options.map((o) => [`${g.id}:${o.id}`, `bricks-filter-${g.id}-${o.id}`])));
  let actifs = $state<string[]>(['state:bad']);
  let actifsLong = $state<string[]>(['kind:long']);
  let actifsVide = $state<string[]>([]);

  const ind = (id: string, valeur: string, extra: Partial<Indicateur> = {}): Indicateur => ({ id, valeur, libelle: t(`bricks.ind.${id}` as Key), href: `#bricks-${id}`, testid: `bricks-ind-${id}`, ...extra });
  const indicateurs = [ind('topics', '1 284'), ind('lag', '3,2 M', { tendance: 'up', niveau: 'warn' }), ind('under', '0', { niveau: 'ok' }), ind('rate', '48 200', { tendance: 'flat' })];
  const indicateursOff = [ind('lag', '3,2 M', { niveau: 'warn', tendance: 'up', indisponible: true }), ind('rate', '48 200', { indisponible: true, bulle: t('bricks.ind.offWhy') }), ind('topics', '1 284')];
  const indicateursLong = [ind('long', '7', { niveau: 'bad', tendance: 'down' }), ind('topics', '1 284')];
</script>

<Screen id="bricks" aide={t('bricks.help')}>
  {#snippet titre()}<h1 data-testid="bricks-title">{t('bricks.title')}</h1>{/snippet}
  {#snippet volets()}
    <div class="panes" role="group" aria-label={t('frame.panes.label')}>
      {#each PANES as p (p)}
        <button aria-pressed={pane === p} onclick={() => (pane = p)} data-testid={`bricks-pane-${p}`}>{t(`bricks.pane.${p}` as Key)}</button>
      {/each}
    </div>
  {/snippet}

  <div class="bricks" data-testid="bricks-pane-body" data-pane={pane}>
    {#if pane === 'main'}
      <section aria-labelledby="b-actionbar">
        <h2 id="b-actionbar">{t('bricks.actionbar')}</h2>
        <h3>{t('bricks.case.nominal')}</h3>
        <div class="ex" data-testid="bricks-actionbar-nominal"><ActionBar items={nominal} /></div>
        <h3>{t('bricks.case.wrap')}</h3>
        <div class="ex narrow" data-testid="bricks-actionbar-wrap"><ActionBar items={nominal} /></div>
        <h3>{t('bricks.case.long')}</h3>
        <div class="ex" data-testid="bricks-actionbar-long"><ActionBar items={long} /></div>
        <h3>{t('bricks.case.closed')}</h3>
        <div class="ex" data-testid="bricks-actionbar-closed"><ActionBar items={closed} /></div>
      </section>

      <section aria-labelledby="b-panetabs">
        <h2 id="b-panetabs">{t('bricks.panetabs')}</h2>
        <h3>{t('bricks.case.nominal')}</h3>
        <div class="ex" data-testid="bricks-panetabs-nominal"><PanelTabs items={tabs} courant="partitions" /></div>
        <h3>{t('bricks.case.long')}</h3>
        <div class="ex narrow" data-testid="bricks-panetabs-long"><PanelTabs items={tabsLong} courant="long" /></div>
      </section>

      <section aria-labelledby="b-viewswitch">
        <h2 id="b-viewswitch">{t('bricks.viewswitch')}</h2>
        <h3>{t('bricks.case.nominal')}</h3>
        <div class="ex" data-testid="bricks-viewswitch-nominal"><ViewSwitch items={views} valeur={view} onchange={(id) => (view = id)} /></div>
        <h3>{t('bricks.case.two')}</h3>
        <div class="ex" data-testid="bricks-viewswitch-two"><ViewSwitch items={views.slice(0, 2)} valeur="queue" onchange={() => {}} /></div>
      </section>

      <section aria-labelledby="b-filterline">
        <h2 id="b-filterline">{t('bricks.filterline')}</h2>
        <h3>{t('bricks.case.nominal')}</h3>
        <div class="ex" data-testid="bricks-filterline-nominal"><FilterLine {groupes} {actifs} onchange={(a) => (actifs = a)} {testids} /></div>
        <h3>{t('bricks.case.long')}</h3>
        <div class="ex narrow" data-testid="bricks-filterline-long"><FilterLine groupes={groupesLong} actifs={actifsLong} onchange={(a) => (actifsLong = a)} {testids} /></div>
      </section>

      <section aria-labelledby="b-indicators">
        <h2 id="b-indicators">{t('bricks.indicators')}</h2>
        <h3>{t('bricks.case.nominal')}</h3>
        <div class="ex" data-testid="bricks-indicators-nominal"><Indicators items={indicateurs} /></div>
        <h3>{t('bricks.case.long')}</h3>
        <div class="ex narrow" data-testid="bricks-indicators-long"><Indicators items={indicateursLong} /></div>
        <h3>{t('bricks.case.unavailable')}</h3>
        <div class="ex" data-testid="bricks-indicators-off"><Indicators items={indicateursOff} /></div>
      </section>

      <section aria-labelledby="b-statepill">
        <h2 id="b-statepill">{t('bricks.statepill')}</h2>
        <h3>{t('bricks.case.nominal')}</h3>
        <div class="ex pills" data-testid="bricks-statepill-nominal">
          <StatePill niveau="ok" texte={t('bricks.pill.ok')} />
          <StatePill niveau="warn" texte={t('bricks.pill.warn')} />
          <StatePill niveau="bad" texte={t('bricks.pill.bad')} />
          <StatePill niveau="mute" texte={t('bricks.pill.mute')} />
        </div>
        <h3>{t('bricks.case.long')}</h3>
        <div class="ex narrow" data-testid="bricks-statepill-long"><StatePill niveau="bad" texte={t('bricks.pill.long')} /></div>
      </section>
    {:else}
      <section aria-labelledby="b-empty">
        <h2 id="b-empty">{t('bricks.case.empty')}</h2>
        <h3>{t('bricks.actionbar')}</h3>
        <div class="ex" data-testid="bricks-actionbar-empty"><ActionBar items={[]} /></div>
        <h3>{t('bricks.panetabs')}</h3>
        <div class="ex" data-testid="bricks-panetabs-empty"><PanelTabs items={[]} courant="" /></div>
        <h3>{t('bricks.filterline')}</h3>
        <div class="ex" data-testid="bricks-filterline-empty"><FilterLine groupes={[]} actifs={actifsVide} onchange={(a) => (actifsVide = a)} /></div>
        <h3>{t('bricks.indicators')}</h3>
        <div class="ex" data-testid="bricks-indicators-empty"><Indicators items={[]} /></div>
        <p class="none" data-testid="bricks-empty-note">{t('bricks.none')}</p>
      </section>
    {/if}
  </div>
</Screen>

<style>
  .bricks {
    padding: 0 var(--s4) var(--s4);
  }
  /* No margin over the first title: the content starts at the constant of the frame. */
  .bricks > section:first-child > h2 {
    margin-top: 0;
  }
  h2 {
    margin: var(--s4) 0 var(--s2);
    font-size: var(--t3);
  }
  h3 {
    margin: var(--s3) 0 var(--s1);
    font-size: var(--t2);
    font-weight: 500;
    color: var(--muted);
  }
  .ex {
    padding: var(--s3);
    border: 1px dashed var(--border);
    border-radius: var(--r1);
  }
  /* A narrow container: the bar wraps, the labels are cut. */
  .narrow {
    max-width: 280px;
  }
  .pills {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .panes {
    display: flex;
    gap: var(--s1);
  }
  .panes button {
    min-height: 32px;
    padding: var(--s1) var(--s3);
    border-radius: var(--r1);
    border: 1px solid var(--border-strong);
    background: var(--surface);
    color: var(--text);
    font-size: var(--t2);
    cursor: pointer;
  }
  .panes button[aria-pressed='true'] {
    background: var(--accent-soft);
    border-color: var(--accent);
    color: var(--accent);
  }
  .none {
    color: var(--muted);
  }
</style>
