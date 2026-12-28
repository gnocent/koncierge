<script lang="ts">
  import Keep from '../components/frame/Keep.svelte';
  // The settings of the server, for the super administrators: a verdict and five figures, then one card. The sections kept in the database are blocks on the left, each with how it
  // is put in force and whether the saved text is the one in force; the last block, "Bootstrap (YAML file)", is what the configuration file
  // keeps, read only. A section opens as its form when it has one (the default tab) and as its YAML text, which is the tab "YAML (expert)".
  // To anyone else the page does not exist: the address says "not found", as the server does for every route of the settings.
  import { onDestroy, untrack } from 'svelte';
  import Icon from '../components/Icon.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import Card from '../components/frame/Card.svelte';
  import Indicators from '../components/frame/Indicators.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import SettingsExchange from '../components/SettingsExchange.svelte';
  import SettingsFallback from '../components/SettingsFallback.svelte';
  import SettingsPlatform from '../components/SettingsPlatform.svelte';
  import SettingsSection from '../components/SettingsSection.svelte';
  import { advice, type Advice } from './settings/advice';
  import History from './settings/History.svelte';
  import { shown } from './settings/adviceDefaults';
  import { isDefaulted } from './settings/defaults';
  import File from './settings/File.svelte';
  import Nav from './settings/Nav.svelte';
  import { panel } from './settings/panel.svelte';
  import { OF_SECTION, addressOf, clusterFacts, figures, unguarded, listed, untouched, waitingClusters, type View } from './settings/facts';
  import type { MessagePhotoBody } from '../lib/api';
  import type { SectionText } from '../lib/settings';
  import PhotoButton from '../components/compose/PhotoButton.svelte';
  import { sectionForms } from '../components/settingsForms';
  import { dateTime, timeOfDay } from '../lib/format';
  import { t, tk, tn } from '../lib/i18n';
  import type { Etat } from '../lib/frame.svelte';
  import { href, router } from '../lib/router.svelte';
  import { session } from '../lib/session.svelte';
  import { platformState } from '../lib/platformState.svelte';
  import { dropForms, peekForm } from '../lib/settingsForm.svelte';
  import { settingsState } from '../lib/settingsState.svelte';
  import { failedOf, inRepair, settingsApi, stateLine, type SettingsSection as Section } from '../lib/settings';

  const isSuper = $derived(!!session.info?.super);
  shown.now = () => panel.said;

  const overview = $derived(settingsState.overview);
  let lostCall = $state(false);
  const failure = $derived(settingsState.failure || (lostCall ? t('settings.notfound.call') : ''));
  // Line 2 exists only when it has panes: the three views are there once the overview is read.
  const panes = $derived(isSuper && !!overview && !failure);
  let drafts = $state.raw<Record<string, { text: string; from: SectionText }>>({});

  async function refresh() {
    if (!(await settingsState.refresh())) lost();
  }

  /** A 404 on a route of the settings: the role may be gone (the file was changed and the server restarted); the session says. */
  function lost() {
    void session.load().then(() => {
      lostCall = !!session.info?.super;
    });
  }

  $effect(() => {
    if (isSuper) untrack(() => void refresh());
  });

  // The drafts of the forms go with the page.
  onDestroy(dropForms);

  // The order of the blocks. What the file keeps for the start (the server, the authentication) is the last block, apart; a section that
  // the file keeps because it writes a secret inline stays where it belongs, read only.
  const ORDER = ['clusters', 'teams', 'masking', 'alerts', 'auth.ldap', 'assistant', 'export'];
  const rank = (k: string) => (ORDER.includes(k) ? ORDER.indexOf(k) : ORDER.length);
  const ordered = $derived(
    listed(overview?.sections ?? []).sort((a, b) => rank(a.key) - rank(b.key)),
  );
  const inBase = $derived(ordered.filter((s) => s.where === 'database'));
  const address = $derived(addressOf(router.query));
  const view = $derived(address.view);
  // A view keeps the rest of the address (the section, the tab), and drops what belongs to the view left.
  const viewHref = (v: View) => {
    const q = Object.fromEntries(router.query.entries());
    return href('/settings', { ...q, view: v === 'sections' ? null : v, version: null, against: null });
  };
  const wanted = $derived(address.section);
  const bootstrap = $derived(wanted === 'bootstrap');
  // The platform accesses are not a section of the file: secrets kept in the database, with routes of their own that exist in the directory
  // mode with the MCP server on only.
  const platformView = $derived(wanted === 'platform');
  const platformOff = $derived<'local' | 'mcp' | null>(session.info?.mode !== 'ldap' ? 'local' : !session.info?.assistant?.mcp ? 'mcp' : null);
  $effect(() => {
    if (isSuper && !platformOff) untrack(() => void platformState.refresh());
  });
  const picked = $derived(bootstrap || platformView ? undefined : (inBase.find((s) => s.key === wanted) ?? inBase[0]));
  // The form of the section, and which tab shows: the form by default, the YAML text when it is asked for (or when a link names a line of it).
  const Form = $derived(picked ? sectionForms[picked.key] : undefined);
  const tab = $derived<'form' | 'yaml'>(Form && !address.yaml ? 'form' : 'yaml');

  const pick = (key: string) => router.set({ ...OF_SECTION, section: key, view: null, version: null, against: null });
  const showTab = (v: 'form' | 'yaml') => router.set({ tab: v === 'yaml' ? 'yaml' : null, line: null, ...(v === 'form' ? { edit: null } : {}) });
  const name = (key: string) => tk(`settings.name.${key}`);

  // No sections of the database in force (the file alone is read, or no version held at the start): only an import repairs.
  const repair = $derived(!!overview && inRepair(overview));
  const fallback = $derived(overview?.fallback);
  const failed = $derived(overview ? failedOf(overview) : []);

  // What runs, for the figures: the value in force of a section, else its saved value, which is then the same. Read again after a change.
  let running = $state.raw<{ clusters?: unknown; teams?: unknown; inForce?: Record<string, unknown> }>({});
  let written_ = $state.raw<unknown>();
  async function readRunning(key: string) {
    try {
      const got = (await settingsApi.section(key)) as { value?: unknown; in_force?: unknown; section: Section };
      if (key === 'clusters') written_ = got.value;
      // `in_force` null: nothing of this section runs. A list that runs empty is then an empty list.
      const value = got.in_force !== undefined ? got.in_force : (got.section.state ?? 'applied') === 'applied' ? got.value : undefined;
      return { value, list: value === null ? [] : value };
    } catch {
      return { value: undefined, list: undefined };
    }
  }
  $effect(() => {
    if (!isSuper || !overview) return;
    // Beside the two lists, the sections whose saved text is not in force: what runs there is not what is saved.
    const waiting = listed(overview.sections).filter((s) => s.where === 'database' && (s.state ?? 'applied') !== 'applied').map((s) => s.key);
    const keys = [...new Set(['clusters', 'teams', ...waiting])];
    untrack(
      () =>
        void Promise.all(keys.map(readRunning)).then((got) => {
          running = { clusters: got[0].list, teams: got[1].list, inForce: Object.fromEntries(keys.map((k, i) => [k, got[i].value])) };
          panel.running = got[0].list;
        }),
    );
  });
  // The most families a cluster asks a second agreement for: the sign of the legend says it.
  const families = $derived(Math.max(0, ...(Array.isArray(running.clusters) ? running.clusters.map((c) => clusterFacts(c).families.length) : [])));
  // Between the narrow layout and a wide window, the figures take their short form rather than be cut.
  let wide = $state(0);
  const band = $derived(overview ? figures({ ...running, sections: overview.sections }, t, tn, wide > 820 && wide <= 1360) : []);

  const about = $derived({
    draft: view === 'sections' ? panel.draft : undefined,
    unguarded: view === 'sections' && picked?.key === 'clusters' && Array.isArray(running.clusters) ? unguarded(running.clusters.map(clusterFacts)) : undefined,
  });
  // The clusters written otherwise than they run.
  const changed = $derived.by(() => {
    // A text without the section is a text without clusters.
    if (!Array.isArray(running.clusters) || written_ === undefined) return 0;
    return waitingClusters(running.clusters, written_);
  });

  const written = (ts: number) => (Date.now() - ts < 86_400_000 ? t('settingsFrame.verdict.at', { time: timeOfDay(ts) }) : dateTime(ts));
  const head = $derived(isSuper && overview && !failure ? advice({ ...overview, seen: panel.seen } as typeof overview, t, overview.version ? written(overview.version.ts) : '', about, tn) : undefined);
  // The history with nothing to do says that going back erases nothing.
  const past = $derived<Advice[] | undefined>(
    view !== 'sections' && head?.niveau === 'ok' && !head.conseils.length && overview
      ? [{ texte: view === 'versions' ? t('settingsPast.advice', { n: overview.applied }) : panel.trial === undefined ? t('settingsPast.ex.advice') : panel.trial === 'refused' ? t('settingsPast.ex.advice.refused') : panel.trial === 0 ? t('settingsPast.ex.advice.nothing') : tn('settingsPast.ex.advice.trial', panel.trial, { next: overview.saved + 1 }) }]
      : undefined,
  );
  const etat = $derived<Etat | undefined>(head && { niveau: head.niveau, texte: head.nom, conseils: (past ?? head.conseils).map((c) => ({ ...c, suite: c.commandes ? commands : undefined })) });
  const verdict = $derived(
    // What is wrong with the server stays said: a try does not cover it.
    view === 'exchange' && panel.trial !== undefined && head?.niveau !== 'bad' && head?.niveau !== 'warn'
      ? {
          niveau: panel.trial === 'refused' ? ('warn' as const) : ('note' as const),
          nom: panel.trial === 'refused' ? t('settingsPast.ex.trial.refused') : panel.trial === 0 ? t('settingsPast.ex.trial.nothing') : tn('settingsPast.ex.trial', panel.trial),
          texte: t('settingsPast.ex.trial.text'),
        }
      : head && { niveau: head.niveau, nom: head.nom, texte: head.texte, bulle: head.bulle },
  );
  // The sections drawn; their form is opened by `edit`.
  const drawn = $derived(['clusters', 'alerts', 'teams'].includes(picked?.key ?? '') && tab === 'form' && !address.edit);
  const boxes = $derived(drawn && picked?.key === 'clusters');
  // A section still at its default is drawn too, until its form is asked for.
  const sketched = $derived(!!picked && (picked.key === 'clusters' || (untouched(picked) && isDefaulted(picked.key))) && !address.edit);
  const atDefault = $derived(sketched && tab === 'form' && picked!.key !== 'clusters');
  // The YAML text has the header of a drawing: its title, the two views, and nothing else.
  const asText = $derived(!!picked && !!Form && tab === 'yaml');
  const editing = $derived(picked?.key === 'clusters' && tab === 'form' && address.edit ? panel.editing : undefined);
  const bare = $derived(drawn || atDefault || asText || !!editing);
  const dessin = $derived(sketched || drawn || (asText && ['clusters', 'teams', 'alerts'].includes(picked!.key)));
  const itemed = $derived(asText && (picked!.key === 'clusters' || picked!.key === 'teams'));
  // The page is of no cluster: its photo is one of the fleet, named by what is open.
  const shot = $derived(
    `${t('settings.title')} · ${
      view !== 'sections' ? t(`settings.view.${view}`) : platformView ? t('settings.platform.name') : bootstrap ? t('settingsFrame.nav.boot') : picked?.key === 'clusters' && panel.chosen ? panel.chosen : picked ? name(picked.key) : ''
    }`,
  );
  function photo(): MessagePhotoBody {
    const lines = [`${head!.nom} · ${head!.texte}`, ...band.map((f) => `${f.valeur} ${f.libelle}`)].map((l) => l.slice(0, 300));
    const lu = picked?.key === 'clusters' && view === 'sections' && panel.chosen ? `&lu=${encodeURIComponent(panel.chosen)}` : '';
    const link = view !== 'sections' ? `/settings?view=${view}` : `/settings?section=${wanted ?? picked?.key ?? ''}${lu}`;
    return { kind: 'fleet', clusters: [], object: '', at: Date.now(), title: shot.slice(0, 200), lines, link };
  }
  const pickedLine = $derived(picked ? stateLine(picked) : null);
  const modeTag = (s: Section) => (s.apply === 'hot' ? 'settings.applies.tag.hot' : s.apply === 'partial' ? 'settings.applies.tag.partial' : 'settings.applies.tag.restart');
</script>

  {#snippet titre()}
    <!-- To anyone but a super administrator the page does not exist: its title is not said either. -->
    {#if isSuper}<h1 class="ph"><Icon name="shield" /> {t('settings.title')}</h1>{:else}<h1 class="ph">{t('notfound')}</h1>{/if}
  {/snippet}
  {#snippet volets()}
    {#if panes && overview}
      <PanelTabs
        items={[
          { id: 'sections', titre: t('settings.view.sections'), href: viewHref('sections'), testid: 'settings-view-sections' },
          { id: 'versions', titre: t('settings.view.versions'), href: viewHref('versions'), n: overview.saved, testid: 'settings-view-versions' },
          { id: 'exchange', titre: t('settings.view.exchange'), href: viewHref('exchange'), testid: 'settings-view-exchange' },
        ]}
        courant={view}
      />
    {/if}
  {/snippet}
  {#snippet nav()}
    <Nav sections={ordered} picked={view !== 'sections' ? undefined : platformView ? 'platform' : bootstrap ? 'bootstrap' : picked?.key} platform={{ off: platformOff, count: platformState.list?.length }} onpick={pick} waiting={changed} />
  {/snippet}
  {#snippet boxed()}<span class="sample boxed"></span>{/snippet}
  {#snippet kept()}<span class="sample kept"></span>{/snippet}
  {#snippet unset()}<span class="sample unset"></span>{/snippet}
  {#snippet foot()}
    {#if head}<PhotoButton {photo} title={shot} testid="settings-photo" />{/if}
    <div class="export"><Keep items={[{ icon: 'sheet', name: t('settingsFrame.foot.export'), href: viewHref('exchange'), testid: 'settings-foot-export' }]} /></div>
  {/snippet}
  {#snippet column()}{@render panel.side?.()}{/snippet}
  {#snippet flash()}<svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><path d="M9 1 3 9.200h4.400L5.800 15 12 6.600H7.600z" fill="none" stroke="currentColor" stroke-width="1.3" /></svg>{/snippet}
  {#snippet round()}<svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><path d="M12.600 5.400a5.600 5.600 0 1 0 1 3.600M13 2v3.600H9.400" fill="none" stroke="currentColor" stroke-width="1.6" /></svg>{/snippet}
  {#snippet write()}<CurveIcon name="gesture" size={16} testid="settings-legend-write" />{/snippet}
  {#snippet security()}<CurveIcon name="shield" size={16} testid="settings-legend-security" />{/snippet}
  {#snippet produce()}<CurveIcon name="messages" size={16} testid="settings-legend-produce" />{/snippet}
  {#snippet approval()}<CurveIcon name="stamp" size={16} testid="settings-legend-approval" />{#if families > 1}<b>{families}</b>{/if}{/snippet}
  {#snippet shut()}<span class="shut"></span>{/snippet}
  {#snippet onscreen()}<span class="onscreen"></span>{/snippet}
  {#snippet firstline()}<b class="muted">14</b>{/snippet}
  <!-- Behind a drawn header the line of a text in force is said to the readers only; the title says it on hover. -->
  {#snippet stateOf()}
    {#if picked && pickedLine}
      <p class="state {pickedLine.tone}" class:sr={bare && (picked.state ?? 'applied') === 'applied'} data-testid="settings-state" data-state={picked.state}>{pickedLine.text}</p>
    {/if}
  {/snippet}
  {#snippet commands()}
    {#each head?.conseils.flatMap((c) => c.commandes ?? []) ?? [] as line (line)}<code class="cmd mono">{line}</code>{/each}
  {/snippet}
 <svelte:window bind:innerWidth={wide} />
 <!-- The verdict at the head of the body says the state: no pill repeats it beside the title. -->
 <div class="unpilled">
 <Screen id="reglages" {etat} {titre} aide={isSuper ? t('settings.lead') : undefined} volets={panes ? volets : undefined} tient={panes || !isSuper} conseilsEnTete={isSuper} droite={panes && panel.side ? column : undefined} droiteSansTitre pied={panes ? foot : undefined}>
{#if !isSuper}
  <div class="nf" data-testid="settings-notfound">
    <h3>{t('notfound')}</h3>
    <p class="muted">{t('settings.notfound', { name: session.info?.user ?? '' })}</p>
    <a href="/">{t('settings.notfound.back')}</a>
  </div>
{:else}
  {#if failure}
    <p class="bad" role="alert">{t('common.error', { msg: failure })}</p>
  {:else if !overview}
    <p class="muted loading">{t('common.loading')}</p>
  {:else}
    <div class="top" data-testid="settings-versions-line">
      <Indicators items={band} {verdict} testid="settings-indicators" />
    </div>

    {#if overview.from_yaml}
      <div class="banner" role="status" data-testid="settings-from-yaml">
        <div>
          <b>{t('settings.fromYaml.title')}</b> {t('settings.fromYaml.body')}
          {#if overview.masking_closed}<br /><b data-testid="settings-masking-closed">{t('settings.maskingClosed')}</b>{/if}
        </div>
      </div>
    {/if}

    {#if fallback}
      <SettingsFallback {fallback} saved={overview.saved} applied={overview.applied} maskingClosed={!!overview.masking_closed && !overview.from_yaml} />
    {/if}

    {#if !overview.from_yaml && failed.length}
      <div class="banner bad" role="alert" data-testid="settings-apply-failed">
        <div>
          <b>{t('settings.failed.title')}</b>
          {t('settings.failed.body')}
          {#each failed as f (f.key)}<span class="chip">{tk(`settings.name.${f.key}`)}</span>{' '}{/each}
        </div>
      </div>
    {/if}

    <Card
      testid="settings-card"
      plein
      apres={view === 'sections' ? panel.foot : undefined}
      legende={view === 'versions'
        ? [
            { signe: flash, texte: t('settingsFrame.when.now') },
            { signe: round, texte: t('settingsFrame.when.restart') },
            { signe: boxed, texte: t('settingsPast.legend.changed') },
            { signe: kept, texte: t('settingsPast.legend.kept') },
            { signe: unset, texte: t('settingsPast.legend.default') },
          ]
        : view === 'exchange'
        ? [
            { signe: flash, texte: t('settingsFrame.when.now') },
            { signe: round, texte: t('settingsFrame.when.restart') },
          ]
        : [
            { signe: flash, texte: t('settingsFrame.when.now') },
            { signe: round, texte: t('settingsFrame.when.restart') },
            ...(itemed
              ? [
                  { signe: onscreen, texte: t('settingsDefaults.yaml.legend.seen') },
                  { signe: firstline, texte: t('settingsDefaults.yaml.legend.line') },
                ]
              : []),
            ...(drawn && !boxes ? panel.signs : []),
            ...(boxes
              ? [
                  { signe: write, texte: t('settingsFrame.right.write') },
                  { signe: security, texte: t('settingsFrame.right.security') },
                  { signe: produce, texte: t('settingsFrame.right.produce') },
                  { signe: approval, texte: families > 1 ? tn('settingsFrame.right.approval.families', families) : t('settingsFrame.right.approval') },
                  { signe: shut, texte: t('settingsFrame.right.shut') },
                ]
              : []),
          ]}
    >
    <div class="inside" >
    {#if view === 'versions'}
      <History {overview} locked={repair} {nav} onchange={refresh} onlost={lost} />
    {:else if view === 'exchange'}
      <SettingsExchange {overview} {ordered} {nav} onchange={refresh} onlost={lost} />
    {:else}
      <div class="layout">
        {@render nav()}

        {#if platformView}
          <SettingsPlatform unavailable={platformOff} />
        {:else if bootstrap}
          <section class="pane tall" aria-label={t('settings.form.boot.title')}>
            <div class="phd">
              <h3>{t('settingsFrame.nav.boot')}</h3>
              <span class="spacer"></span>
              <span title={t('settings.tag.readOnly')}><CurveIcon name="lock" size={22} testid="settings-boot-lock" /></span>
            </div>
            <File onlost={lost} />
          </section>
        {:else if picked}
          <section class="pane" class:bare class:tall={atDefault} aria-label={name(picked.key)}>
            <div class="phd">
              {#if editing}
                <div>
                  <h3 title="{picked.key} · {tk(`settings.note.${picked.key}`, {}, '')} {pickedLine?.text ?? ''}">{editing.name || t('settings.form.clusters.newOne')}</h3>
                  <span class="nt">{t('settingsForms.changed', { env: t(`home.environment.${(editing.env as 'production') || 'none'}`).toLowerCase() })}</span>
                </div>
              {:else}
                <h3 title={bare ? [picked.key, pickedLine?.text, tk(`settings.note.${picked.key}`, {}, '')].filter(Boolean).join(' · ') : picked.key}>{name(picked.key)}</h3>
              {/if}
              {#if !bare}
                <code class="mono key">{picked.key}</code>
                <span class="tg {picked.apply === 'restart' ? 'cold' : 'hot'}">{t(modeTag(picked))}</span>
              {/if}
              {#if drawn && panel.tool}<span class="add">{@render panel.tool()}</span>{/if}
              {#if atDefault && !picked.read_only && !repair}
                <button type="button" class="add go" onclick={() => router.set({ edit: '1' })} data-testid="settings-start">{t('settingsDefaults.start')}</button>
              {/if}
              {#if boxes}
                <button type="button" class="add" onclick={() => router.go('/clusters/new')} disabled={picked.read_only || repair} data-testid="settings-cluster-add">{t('settings.form.clusters.add')}</button>
              {/if}
            </div>
            {#if !bare}{@render stateOf()}{/if}
            {#if !bare}<p class="nt">{tk(`settings.note.${picked.key}`, {}, '')} {tab === 'yaml' ? t('settings.note.yaml') : ''}</p>{/if}
            {#if Form}
              <div class="views">
              {@render panel.tools?.()}
              <ViewSwitch
                noms
                items={[
                  { id: 'form', titre: t(dessin ? 'settingsFrame.tab.draw' : 'settings.form.tab.form'), picto: dessin ? 'drawing' : 'configuration', testid: 'settings-tab-form' },
                  { id: 'yaml', titre: dessin ? 'YAML' : t('settings.form.tab.yaml'), picto: 'note', testid: 'settings-tab-yaml' },
                ]}
                valeur={tab}
                onchange={(v) => showTab(v as 'form' | 'yaml')}
              />
              </div>
              {#if bare}{@render stateOf()}{/if}
              {#if tab === 'form' && drafts[picked.key] !== undefined}
                <p class="nt" data-testid="settings-yaml-draft">{t('settings.form.yamlDraft')}</p>
              {:else if tab === 'yaml' && peekForm(picked.key)?.dirty}
                <p class="nt" data-testid="settings-form-draft">{t('settings.form.formDraft')}</p>
              {/if}
            {/if}
            {#key picked.key + tab}
              {#if tab === 'form' && Form}
                <Form info={picked} locked={repair} onchange={refresh} onlost={lost} onsee={(n) => router.set({ view: 'versions', version: n, against: null })} />
              {:else}
                <SettingsSection
                  info={picked}
                  locked={repair}
                  draft={drafts[picked.key]}
                  ondraft={(draft) => {
                    const k = picked.key;
                    const { [k]: _, ...rest } = drafts;
                    drafts = draft === null ? rest : { ...rest, [k]: draft };
                  }}
                  onchange={refresh}
                  onlost={lost}
                  onsee={(n) => router.set({ view: 'versions', version: n, against: null })}
                />
              {/if}
            {/key}
          </section>
        {/if}
      </div>
    {/if}
    </div>
    </Card>
  {/if}
{/if}
</Screen>
 </div>

<style>
  .unpilled {
    display: contents;
  }
  .unpilled :global(.entete .pill) {
    display: none;
  }
  h1 {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .top {
    margin-bottom: var(--s2);
  }
  .views {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  /* The commands of a draft, on the line of the legend. */
  .unpilled :global(.pied .apres) {
    flex: 0 1 auto;
    white-space: normal;
  }
  .inside {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 100%;
  }
  .cmd {
    display: block;
    margin-top: var(--s1);
    overflow-wrap: anywhere;
  }
  /* One rule from the head of the card to its legend parts the sections from the one open. */
  .layout {
    display: grid;
    flex: 1 0 auto;
    grid-template-columns: 18rem minmax(0, 1fr);
    align-items: stretch;
  }
  .layout > :global(*) {
    padding: var(--s3);
  }
  .layout > :global(:first-child) {
    border-right: 1px solid var(--border);
  }
  @media (max-width: 820px) {
    .layout {
      grid-template-columns: minmax(0, 1fr);
    }
    .layout > :global(:first-child) {
      border-right: 0;
      border-bottom: 1px solid var(--border);
    }
  }
  .add {
    margin-left: auto;
  }
  .sample {
    display: inline-block;
    width: 1.5rem;
  }
  .sample.boxed {
    height: 0.9rem;
    border: 1.3px solid var(--mute);
    border-radius: var(--r1);
  }
  .sample.kept {
    border-top: 3px solid color-mix(in srgb, var(--mute) 55%, transparent);
  }
  .sample.unset {
    border-top: 2px dotted var(--border-strong);
  }
  .add.go {
    background: var(--go-bg);
    color: var(--go-ink);
    border-color: var(--go-border);
    font-weight: 600;
  }
  /* The export of the foot, at the size of the photo beside it. */
  .export :global(.keep) {
    margin: 0;
  }
  .export :global(a) {
    font-size: var(--t1);
  }
  .onscreen {
    display: inline-block;
    width: 1.4rem;
    height: 0.9rem;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--accent-soft);
  }
  .pane.tall {
    align-content: stretch;
    grid-template-rows: min-content;
  }
  .state.sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .shut {
    display: inline-block;
    width: 1rem;
    height: 1rem;
    border: 1px dashed var(--border-strong);
    border-radius: var(--r1);
  }
  .banner {
    display: flex;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    background: var(--note);
    border: 1px solid var(--note-border);
    border-left: 4px solid var(--warn);
    border-radius: var(--r1);
    color: var(--note-ink);
    font-size: var(--t1);
    margin: 0 0 var(--s3);
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .chip {
    display: inline-block;
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 500;
  }
  .tg {
    display: inline-flex;
    align-items: center;
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
    white-space: nowrap;
    line-height: 1.5;
    width: max-content;
    max-width: 100%;
  }
  .tg.hot {
    background: color-mix(in srgb, var(--ok) 14%, var(--surface));
    border-color: color-mix(in srgb, var(--ok) 40%, var(--border));
    color: var(--ok-ink);
  }
  .tg.pend {
    background: color-mix(in srgb, var(--warn) 18%, var(--surface));
    border-color: color-mix(in srgb, var(--warn) 55%, var(--border));
    color: var(--warn-ink);
    font-weight: 600;
  }
  .tg.cold {
    color: var(--muted);
  }
  .tg.bad {
    background: color-mix(in srgb, var(--bad) 12%, var(--surface));
    border-color: color-mix(in srgb, var(--bad) 50%, var(--border));
    color: var(--bad-ink);
    font-weight: 600;
  }
  .state {
    margin: 0;
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .state.bad {
    color: var(--bad-ink);
  }
  .state.pend {
    color: var(--warn-ink);
  }
  .pane {
    min-width: 0;
    display: grid;
    gap: var(--s2);
    align-content: start;
  }
  /* The drawing: the views stand on the line of the title. */
  .pane.bare {
    grid-template-columns: minmax(0, 1fr) auto;
  }
  .pane.bare > :global(*) {
    grid-column: 1 / -1;
  }
  .pane.bare > .phd {
    grid-column: 1;
    grid-row: 1;
  }
  .pane.bare > .views {
    grid-column: 2;
    grid-row: 1;
  }
  /* On a narrow screen the views take a line of their own. */
  @media (max-width: 600px) {
    .pane.bare > .phd,
    .pane.bare > .views {
      grid-column: 1 / -1;
      grid-row: auto;
    }
  }
  .phd {
    display: flex;
    align-items: center;
    gap: var(--s2);
    flex-wrap: wrap;
  }
  .phd h3 {
    margin: 0;
    font-size: var(--t3);
  }
  .key {
    color: var(--muted);
  }
  .nt {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
    max-width: 46rem;
  }
  .nf {
    display: grid;
    gap: var(--s1);
    justify-items: start;
    align-content: start;
    padding: var(--s2) 0;
  }
  .nf h3 {
    margin: 0;
  }
</style>
