<script lang="ts">
  // The page that shows every brick of the frame (`components/frame`) with its awkward cases: nominal, empty, long label, closed. It has its
  // own `Screen`, whose panes switch what the page shows. Every example carries a stable `data-testid` (`bricks-<brick>-<case>`) for the specs.
  // The contract has no empty case for `ViewSwitch` (2 to 4 views) nor for `StatePill` (always one level): their cases are « two views » and the levels.
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Card from '../components/frame/Card.svelte';
  import ChoiceLine, { type Vue } from '../components/frame/ChoiceLine.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import DataTable, { type Column } from '../components/frame/DataTable.svelte';
  import Empty from '../components/frame/Empty.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import DrawBench from '../components/group/draw/DrawBench.svelte';
  import DrawBenchSigns from '../components/group/draw/DrawBenchSigns.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import StatePill from '../components/frame/StatePill.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import type { Format, Job } from '../lib/export';
  import { t, type Key } from '../lib/i18n';
  import ObjectDetail from '../components/group/draw/ObjectDetail.svelte';
  import UnitFoot from '../components/frame/UnitFoot.svelte';
  import { router } from '../lib/router.svelte';
  import { unitFoot } from '../lib/unitFoot.svelte';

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
    { id: 'table', titre: t('bricks.view.table'), picto: 'table' as const, testid: 'bricks-view-table' },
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

  const verdict = { niveau: 'warn' as const, nom: t('bricks.verdict.name'), texte: t('bricks.verdict.text'), bulle: t('bricks.verdict.why') };

  const axes = [
    { value: 'machine', text: t('bricks.axis.machine'), tag: t('bricks.axis.answer') },
    { value: 'rack', text: t('bricks.axis.rack') },
  ];
  const vues: Vue[] = [
    { forme: 'drawing', id: 'drawing', testid: 'bricks-choiceline-drawing' },
    { forme: 'table', id: 'table', testid: 'bricks-choiceline-table' },
  ];
  let axe = $state('machine');
  let vue = $state('drawing');
  const offAxes = [axes[0], { ...axes[1], off: true, why: t('bricks.added.why') }];
  const units = [
    { value: 'msg', text: t('bricks.added.messages') },
    { value: 'bytes', text: t('bricks.added.bytes') },
  ];
  $effect(() => unitFoot.declare({ options: units, value: router.query.get('unit') ?? 'msg' }));

  type Row = { id: string; partitions: number; lag: number; bad: boolean; owner: string };
  const rows: Row[] = Array.from({ length: 20 }, (_, i) => ({
    id: `topic-${String(i + 1).padStart(2, '0')}`,
    partitions: 3 + ((i * 7) % 24),
    lag: (i * 7919) % 5000,
    bad: i % 6 === 0,
    owner: `team-${'abc'[i % 3]}`,
  }));
  const columns: Column<Row>[] = [
    { id: 'name', label: t('bricks.col.name'), sort: 'name', text: (r) => r.id },
    { id: 'partitions', label: t('bricks.col.partitions'), sort: 'partitions', num: true, text: (r) => r.partitions },
    { id: 'lag', label: t('bricks.col.lag'), sort: 'lag', num: true, text: (r) => r.lag },
    { id: 'state', label: t('bricks.group.state'), text: (r) => t(r.bad ? 'bricks.opt.bad' : 'bricks.opt.ok'), tone: (r) => (r.bad ? 'bad' : 'ok') },
    { id: 'owner', label: t('bricks.col.owner'), text: (r) => r.owner },
  ];
  let sort = $state('name');
  let down = $state(false);
  let chosenRow = $state<string | undefined>(undefined);
  const sorted = $derived(
    [...rows].sort((a, b) => {
      const d = sort === 'partitions' ? a.partitions - b.partitions : sort === 'lag' ? a.lag - b.lag : a.id.localeCompare(b.id);
      return down ? -d : d;
    }),
  );
  const cardGroups = [
    {
      id: 'state',
      titre: t('bricks.group.state'),
      options: [
        { id: 'ok', titre: t('bricks.opt.ok'), n: 16 },
        { id: 'bad', titre: t('bricks.opt.bad'), n: 4 },
      ],
    },
  ];
  let cardActive = $state<string[]>(['state:bad']);
  let cardText = $state('');
  let emptied = $state(0);
  // The export of the foot: a file of the rows of the table, nothing is read.
  const sample = (format: Format): Job => ({
    run: async () => ({
      name: `koncierge-bricks.${format}`,
      blob: new Blob([format === 'csv' ? rows.map((r) => r.id).join('\n') : JSON.stringify(rows)]),
      rows: rows.length,
    }),
  });
</script>

{#snippet period()}<button type="button">{t('bricks.added.period')}</button>{/snippet}

{#snippet pied()}
  <button type="button" class="act" data-testid="bricks-foot-photo"><CurveIcon name="camera" size={15} />{t('bricks.foot.photo')}</button>
  <button type="button" class="act" data-testid="bricks-foot-note"><CurveIcon name="annotation" size={15} />{t('bricks.foot.note')}</button>
  <ExportButton cluster="demo" view="bricks" title={t('bricks.foot.export')} at={undefined} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={sample} />
{/snippet}

{#snippet sign(tone: string)}<span class="dot {tone}"></span>{/snippet}
{#snippet signOk()}{@render sign('ok')}{/snippet}
{#snippet signWarn()}{@render sign('warn')}{/snippet}
{#snippet signBad()}{@render sign('bad')}{/snippet}

<Screen id="bricks" aide={t('bricks.help')} {pied}>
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
        <h3>{t('bricks.case.verdict')}</h3>
        <div class="ex" data-testid="bricks-indicators-verdict"><Indicators items={indicateurs} {verdict} testid="bricks-verdict" /></div>
      </section>

      <section aria-labelledby="b-choiceline">
        <h2 id="b-choiceline">{t('bricks.choiceline')}</h2>
        <h3>{t('bricks.case.nominal')}</h3>
        <div class="ex" data-testid="bricks-choiceline-nominal">
          <ChoiceLine name="bricks-choice" question={t('bricks.axis.question')} {axes} {axe} onaxe={(v) => (axe = v)} {vues} {vue} onvue={(id) => (vue = id)} />
        </div>
        <h3>{t('bricks.case.single')}</h3>
        <div class="ex" data-testid="bricks-choiceline-single"><ChoiceLine name="bricks-single" axes={axes.slice(0, 1)} axe="machine" vues={vues.slice(0, 1)} vue="drawing" /></div>
      </section>

      <section aria-labelledby="b-added">
        <h2 id="b-added">{t('bricks.added')}</h2>
        <div class="ex" data-testid="bricks-added-choiceline">
          <ChoiceLine name="bricks-added" question={period} axes={offAxes} axe="machine" {vues} {vue} onvue={(id) => (vue = id)} />
        </div>
        <div class="ex narrow" data-testid="bricks-added-detail">
          <ObjectDetail
            icon="queue"
            title={t('bricks.added.title')}
            rows={[
              { label: t('bricks.col.partitions'), before: '168', value: '72', mark: 'ok' },
              { label: t('bricks.col.lag'), value: '3 200', mark: 'warn' },
              { label: t('bricks.group.state'), value: t('bricks.opt.bad'), mark: 'bad', tone: 'bad' },
              { label: t('bricks.col.owner'), value: '—', mark: 'unknown' },
            ]}
            actions={[{ text: t('bricks.act.refresh'), onclick: () => {}, primary: true }, { text: t('bricks.act.delete'), onclick: () => {}, danger: true }]}
            links={[]}
          />
        </div>
        <div class="ex" data-testid="bricks-added-empty">
          <Empty testid="bricks-added-empty-screen" phrase={t('bricks.empty.filtered')}>
            {#snippet exemple()}{t('bricks.added.example')}{/snippet}
          </Empty>
        </div>
        <div class="ex" data-testid="bricks-added-unit"><UnitFoot /></div>
      </section>

      <section aria-labelledby="b-card">
        <h2 id="b-card">{t('bricks.card')}</h2>
        <h3>{t('bricks.case.nominal')}</h3>
        <div class="ex" data-testid="bricks-card-nominal">
          <Card testid="bricks-card" titre={t('bricks.card.title')} legende={[{ signe: signOk, texte: t('bricks.opt.ok') }, { signe: signWarn, texte: t('bricks.pill.warn') }, { signe: signBad, texte: t('bricks.opt.bad') }]}>
            {#snippet filtre()}
              <FilterLine compact groupes={cardGroups} actifs={cardActive} onchange={(a) => (cardActive = a)} libre={{ titre: t('bricks.card.search'), valeur: cardText, onchange: (v) => (cardText = v), testid: 'bricks-card-search' }} />
            {/snippet}
            <p class="none">{t('bricks.card.body')}</p>
          </Card>
        </div>
      </section>

      <section aria-labelledby="b-datatable">
        <h2 id="b-datatable">{t('bricks.datatable')}</h2>
        <h3>{t('bricks.case.scroll')}</h3>
        <div class="ex tall" data-testid="bricks-datatable-nominal">
          <Card testid="bricks-table-card" titre={t('bricks.card.title')}>
            <DataTable testid="bricks-table" {columns} rows={sorted} cle={(r) => r.id} {sort} {down} onsort={(k, d) => ((sort = k), (down = d))} choisi={chosenRow} onchoisi={(k) => (chosenRow = k)} colonnes="bricks">
              {#snippet name(r)}{r.id}{/snippet}
            </DataTable>
          </Card>
        </div>
      </section>

      <section aria-labelledby="b-emptyblock">
        <h2 id="b-emptyblock">{t('bricks.emptyblock')}</h2>
        <h3>{t('bricks.case.action')}</h3>
        <div class="ex" data-testid="bricks-emptyblock-action">
          <Empty testid="bricks-empty-action" phrase={t('bricks.empty.filtered')} action={{ texte: t('bricks.empty.clear'), testid: 'bricks-empty-clear', onclick: () => emptied++ }} />
          <p class="none" data-testid="bricks-empty-count">{emptied}</p>
        </div>
        <h3>{t('bricks.case.noaction')}</h3>
        <div class="ex" data-testid="bricks-emptyblock-plain"><Empty testid="bricks-empty-plain" phrase={t('bricks.none')} /></div>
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

      <DrawBench />
      <DrawBenchSigns />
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
  /* A card of bounded height: its table scrolls inside it. */
  .tall {
    display: flex;
    flex-direction: column;
    height: 340px;
  }
  .tall > :global(.carte) {
    flex: 1;
  }
  .dot {
    width: 10px;
    height: 10px;
    border-radius: 50%;
  }
  .dot.ok {
    background: var(--ok);
  }
  .dot.warn {
    background: var(--warn);
  }
  .dot.bad {
    background: var(--bad);
  }
</style>
