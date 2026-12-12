<script lang="ts">
  // The settings of the server, for the super administrators. The sections kept in the database are blocks on the left, each with how it
  // is put in force and whether the saved text is the one in force; the last block, "Bootstrap (YAML file)", is what the configuration file
  // keeps, read only. A section opens as its form when it has one (the default tab) and as its YAML text, which is the tab "YAML (expert)".
  // To anyone else the page does not exist: the address says "not found", as the server does for every route of the settings.
  import { onDestroy, untrack } from 'svelte';
  import Icon from '../components/Icon.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import SettingsBootstrap from '../components/SettingsBootstrap.svelte';
  import SettingsExchange from '../components/SettingsExchange.svelte';
  import SettingsFallback from '../components/SettingsFallback.svelte';
  import SettingsPlatform from '../components/SettingsPlatform.svelte';
  import SettingsSection from '../components/SettingsSection.svelte';
  import SettingsVersions from '../components/SettingsVersions.svelte';
  import { sectionForms } from '../components/settingsForms';
  import { t, tk, tn, type PluralKey } from '../lib/i18n';
  import type { Etat } from '../lib/frame.svelte';
  import { href, router } from '../lib/router.svelte';
  import { session } from '../lib/session.svelte';
  import { platformState } from '../lib/platformState.svelte';
  import { dropForms, peekForm } from '../lib/settingsForm.svelte';
  import { settingsState } from '../lib/settingsState.svelte';
  import { failedOf, inRepair, standing, stateLine, waitingOf, type SettingsSection as Section } from '../lib/settings';

  const isSuper = $derived(!!session.info?.super);

  const overview = $derived(settingsState.overview);
  let lostCall = $state(false);
  const failure = $derived(settingsState.failure || (lostCall ? t('settings.notfound.call') : ''));
  // Line 2 exists only when it has panes: the three views are there once the overview is read.
  const panes = $derived(isSuper && !!overview && !failure);
  let drafts = $state.raw<Record<string, string>>({});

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
    (overview?.sections ?? [])
      .filter((s) => s.where === 'database' || s.reason === 'secret_inline')
      .sort((a, b) => rank(a.key) - rank(b.key)),
  );
  const inBase = $derived(ordered.filter((s) => s.where === 'database'));
  type View = 'sections' | 'versions' | 'exchange';
  const view = $derived<View>(['versions', 'exchange'].includes(router.query.get('view') ?? '') ? (router.query.get('view') as View) : 'sections');
  // A view keeps the rest of the address (the section, the tab), and drops what belongs to the view left.
  const viewHref = (v: View) => {
    const q = Object.fromEntries(router.query.entries());
    return href('/settings', { ...q, view: v === 'sections' ? null : v, version: null, against: null });
  };
  const wanted = $derived(router.query.get('section'));
  const bootstrap = $derived(wanted === 'bootstrap');
  // The platform accesses are not a section of the file: secrets kept in the database, with routes of their own that exist in the directory
  // mode with the MCP server on only.
  const platformView = $derived(wanted === 'platform');
  const platformOff = $derived<'local' | 'mcp' | null>(session.info?.mode !== 'ldap' ? 'local' : !session.info?.assistant?.mcp ? 'mcp' : null);
  $effect(() => {
    if (isSuper && !platformOff) untrack(() => void platformState.refresh());
  });
  const platformSub = $derived(
    platformOff ? t(platformOff === 'local' ? 'settings.platform.sub.local' : 'settings.platform.sub.mcp') : platformState.list ? tn('settings.platform.count', platformState.list.length) : '',
  );
  const picked = $derived(bootstrap || platformView ? undefined : (inBase.find((s) => s.key === wanted) ?? inBase[0]));
  // The form of the section, and which tab shows: the form by default, the YAML text when it is asked for (or when a link names a line of it).
  const Form = $derived(picked ? sectionForms[picked.key] : undefined);
  const tab = $derived<'form' | 'yaml'>(Form && router.query.get('tab') !== 'yaml' && !router.query.get('line') ? 'form' : 'yaml');

  const pick = (key: string) => router.set({ section: key, tab: null, line: null });
  const showTab = (v: 'form' | 'yaml') => router.set({ tab: v === 'yaml' ? 'yaml' : null, line: null });
  const name = (key: string) => tk(`settings.name.${key}`);

  /** How many it holds, in its words; nothing for the sections that count nothing. */
  function sub(s: Section): string {
    if (!s.present) return t('settings.absent');
    if (s.count === undefined) return '';
    return tn(`settings.count.${s.key}` as PluralKey, s.count);
  }

  const waiting = $derived(overview ? waitingOf(overview) : []);
  // No sections of the database in force (the file alone is read, or no version held at the start): only an import repairs.
  const repair = $derived(!!overview && inRepair(overview));
  const fallback = $derived(overview?.fallback);
  const failed = $derived(overview ? failedOf(overview) : []);
  // The state of the screen: the failed application of a section, else a restart that waits. The banners stay at the head of the body.
  const etat = $derived.by<Etat | undefined>(() => {
    if (!isSuper || !overview || overview.from_yaml) return undefined;
    if (failed.length) {
      return { niveau: 'bad', texte: t('settings.failed.title'), conseils: [{ texte: `${t('settings.failed.body')} ${failed.map((f) => tk(`settings.name.${f.key}`)).join(', ')}` }] };
    }
    if (overview.restart_required && !fallback?.current_refused) {
      return {
        niveau: 'warn',
        texte: t('settings.restart.title'),
        conseils: [{ texte: t('settings.restart.how'), href: href('/settings', { view: 'versions', version: overview.saved, against: overview.applied || null }), lien: `${t('settings.restart.see')} ↗` }],
      };
    }
    return undefined;
  });
  const pickedLine = $derived(picked ? stateLine(picked) : null);
  const modeTag = (s: Section) => (s.apply === 'hot' ? 'settings.applies.tag.hot' : s.apply === 'partial' ? 'settings.applies.tag.partial' : 'settings.applies.tag.restart');
  /** What a section kept in the file says of itself: that it writes a secret inline (the paths, never the values). */
  const fileSub = (s: Section) => t('settings.sub.secret', { fields: (s.fields ?? []).join(', ') });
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
<Screen id="reglages" {etat} {titre} volets={panes ? volets : undefined}>
{#if !isSuper}
  <div class="nf" data-testid="settings-notfound">
    <h3>{t('notfound')}</h3>
    <p class="muted">{t('settings.notfound', { name: session.info?.user ?? '' })}</p>
    <a href="/">{t('settings.notfound.back')}</a>
  </div>
{:else}
  <p class="muted small lead">{t('settings.lead')}</p>

  {#if failure}
    <p class="bad" role="alert">{t('common.error', { msg: failure })}</p>
  {:else if !overview}
    <p class="muted loading">{t('common.loading')}</p>
  {:else}
    <div class="row line">
      <span class="spacer"></span>
      <span class="muted small" data-testid="settings-versions-line">
        {#if overview.saved === 0}{t('settings.version.none')}
        {:else if fallback?.degraded && fallback.current_refused}{t('settings.version.degraded', { saved: overview.saved })}
        {:else if fallback?.current_refused}{t('settings.version.refused', { saved: overview.saved, applied: fallback.applied })}
        {:else if overview.applied === overview.saved}{t('settings.version.same', { n: overview.saved })}
        {:else if overview.pending.length === 0}{t('settings.version.sameText', { saved: overview.saved, applied: overview.applied })}
        {:else}{t('settings.version.differ', { saved: overview.saved, applied: overview.applied || '—' })}{/if}
      </span>
    </div>

    {#if overview.from_yaml}
      <div class="banner" role="status" data-testid="settings-from-yaml">
        <div>
          <b>{t('settings.fromYaml.title')}</b> {t('settings.fromYaml.body')}
          {#if overview.masking_closed}<br /><b data-testid="settings-masking-closed">{t('settings.maskingClosed')}</b>{/if}
        </div>
      </div>
    {:else if overview.restart_required && !fallback?.current_refused}
      <div class="banner" role="status" data-testid="settings-restart">
        <div>
          <b>{t('settings.restart.title')}</b>
          {t('settings.restart.body', { saved: overview.saved, applied: overview.applied || '—' })}
          {#each waiting as k (k)}<span class="chip">{tk(`settings.name.${k}`)}</span>{' '}{/each}
          <br /><span class="muted">{t('settings.restart.how')}</span>
          <a href="/settings?view=versions&version={overview.saved}{overview.applied ? `&against=${overview.applied}` : ''}">{t('settings.restart.see')}</a>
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

    {#if view === 'versions'}
      <SettingsVersions {overview} locked={repair} onchange={refresh} onlost={lost} />
    {:else if view === 'exchange'}
      <SettingsExchange {overview} onchange={refresh} onlost={lost} />
    {:else}
      <div class="layout">
        <nav class="secnav" aria-label={t('settings.sections')} data-testid="settings-sections">
          <div class="blocks">
            {#each ordered as s (s.key)}
              {#if s.where === 'database'}
                <button type="button" class="sec" class:ro={s.read_only} aria-pressed={picked?.key === s.key} data-section={s.key} onclick={() => pick(s.key)}>
                  <span class="top"><b>{name(s.key)}</b></span>
                  <span class="sub">{sub(s)}</span>
                  <span class="tg {standing(s).tone}" data-state={s.state}>{standing(s).tag}</span>
                </button>
              {:else}
                <span class="sec file" data-testid="settings-ro-{s.key}">
                  <span class="top"><b>{name(s.key)}</b></span>
                  <span class="sub">{fileSub(s)}</span>
                </span>
              {/if}
            {/each}
            <button type="button" class="sec ro" aria-pressed={bootstrap} data-testid="settings-nav-bootstrap" onclick={() => pick('bootstrap')}>
              <span class="top"><b>{t('settings.form.boot.title')}</b></span>
              <span class="sub">{t('settings.tag.readOnly')}</span>
              <span class="tg cold">{t('settings.form.boot.tag')}</span>
            </button>
          </div>
          <p class="sechd">{t('settings.platform.group')} <span class="muted">{t('settings.platform.groupNote')}</span></p>
          <div class="blocks-outside">
            <button type="button" class="sec" class:ro={!!platformOff} aria-pressed={platformView} data-testid="settings-nav-platform" onclick={() => pick('platform')}>
              <span class="top"><b>{t('settings.platform.name')}</b></span>
              <span class="sub">{platformSub}</span>
              {#if !platformOff}<span class="tg hot">{t('settings.tag.hot')}</span>{/if}
            </button>
          </div>
          <p class="legend">
            <span class="tg hot">{t('settings.tag.hot')}</span> {t('settings.legend.hot')} ·
            <span class="tg cold">{t('settings.tag.cold')}</span> {t('settings.legend.cold')} ·
            <span class="tg pend">{t('settings.tag.pend')}</span> {t('settings.legend.pend')}
          </p>
        </nav>

        {#if platformView}
          <SettingsPlatform unavailable={platformOff} />
        {:else if bootstrap}
          <section class="pane" aria-label={t('settings.form.boot.title')}>
            <div class="phd">
              <h3>{t('settings.form.boot.title')}</h3>
              <span class="spacer"></span>
              <span class="muted small">{t('settings.tag.readOnly')}</span>
            </div>
            <SettingsBootstrap onlost={lost} />
          </section>
        {:else if picked}
          <section class="pane" aria-label={name(picked.key)}>
            <div class="phd">
              <h3>{name(picked.key)}</h3>
              <code class="mono key">{picked.key}</code>
              <span class="tg {picked.apply === 'restart' ? 'cold' : 'hot'}">{t(modeTag(picked))}</span>
            </div>
            {#if pickedLine}
              <p class="state {pickedLine.tone}" data-testid="settings-state" data-state={picked.state}>{pickedLine.text}</p>
            {/if}
            <p class="nt">{tk(`settings.note.${picked.key}`, {}, '')} {tab === 'yaml' ? t('settings.note.yaml') : ''}</p>
            {#if Form}
              <ViewSwitch
                items={[
                  { id: 'form', titre: t('settings.form.tab.form'), picto: 'configuration', testid: 'settings-tab-form' },
                  { id: 'yaml', titre: t('settings.form.tab.yaml'), picto: 'note', testid: 'settings-tab-yaml' },
                ]}
                valeur={tab}
                onchange={(v) => showTab(v as 'form' | 'yaml')}
              />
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
                  ondraft={(text) => {
                    const k = picked.key;
                    const { [k]: _, ...rest } = drafts;
                    drafts = text === null ? rest : { ...rest, [k]: text };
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
  {/if}
{/if}
</Screen>

<style>
  h1 {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .lead {
    max-width: 44rem;
    margin: 0 0 var(--s2);
  }
  .small {
    font-size: var(--t1);
  }
  .line {
    margin: 0 0 var(--s2);
  }
  .layout {
    display: grid;
    grid-template-columns: 17rem minmax(0, 1fr);
    gap: var(--s4);
    align-items: start;
  }
  @media (max-width: 820px) {
    .layout {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .blocks,
  .blocks-outside {
    display: grid;
    gap: var(--s1);
    grid-template-columns: minmax(0, 1fr);
  }
  @media (max-width: 820px) {
    .blocks,
    .blocks-outside {
      grid-template-columns: repeat(auto-fill, minmax(min(100%, 13.5rem), 1fr));
    }
  }
  .sec {
    display: grid;
    gap: var(--s1) var(--s2);
    text-align: left;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    min-width: 0;
  }
  .sec .top {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .sec .sub {
    font-size: var(--t1);
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  button.sec[aria-pressed='true'] .sub {
    color: inherit;
    opacity: 0.8;
  }
  button.sec.ro {
    border-style: dashed;
  }
  .sec.file {
    border: 1px dashed var(--border-strong);
    color: var(--muted);
    font-size: var(--t1);
  }
  .sec.file .sub {
    white-space: normal;
    overflow-wrap: anywhere;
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
  .banner .muted {
    color: inherit;
    opacity: 0.85;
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
  .sechd {
    font-size: var(--t1);
    margin: var(--s3) 0 var(--s1);
    font-weight: 600;
  }
  .legend {
    font-size: var(--t1);
    color: var(--muted);
    margin: var(--s2) 0 0;
    line-height: 2;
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
  .banner.bad {
    background: color-mix(in srgb, var(--bad) 8%, var(--panel));
    border-color: color-mix(in srgb, var(--bad) 45%, var(--border));
    border-left-color: var(--bad);
    color: inherit;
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
  button.sec[aria-pressed='true'] .tg {
    background: var(--surface);
  }
  .pane {
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    padding: var(--s3) var(--s3);
    min-width: 0;
    display: grid;
    gap: var(--s2);
    align-content: start;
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
    padding: var(--s2) 0;
  }
  .nf h3 {
    margin: 0;
  }
  @media (max-width: 480px) {
    .pane {
      padding: var(--s2) var(--s2);
    }
  }
</style>
