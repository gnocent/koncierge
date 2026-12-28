<script lang="ts">
  import { visite } from '../lib/aide/visite.svelte';
  import { PANEL, onEscape } from '../lib/keys';
  import BrandMark from './BrandMark.svelte';
  import Icon from './Icon.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import { tip } from '../lib/tip';
  import { router, href, enc } from '../lib/router.svelte';
  import { prefs } from '../lib/prefs.svelte';
  import { SEND_DELAY_SECONDS } from '../lib/dictation.svelte';
  import { voix } from '../lib/aide/voix.svelte';
  import { offsetText } from '../lib/localDate';
  import { shortDate, shortTime } from '../lib/format';
  import { t, tk } from '../lib/i18n';
  import PasswordDialog from './PasswordDialog.svelte';
  import AboutDialog from './AboutDialog.svelte';
  import TokensDialog from './TokensDialog.svelte';
  import { assistant } from '../lib/assistant.svelte';
  import { session } from '../lib/session.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { frameCounts, offreOf } from '../lib/frame.svelte';
  import Domains from './frame/Domains.svelte';
  import { screenOf } from '../lib/tree';
  import Blocks from './Blocks.svelte';
  import Search from './Search.svelte';
  import HealthBadge from './HealthBadge.svelte';
  import DraftTray from './compose/DraftTray.svelte';

  const cluster = $derived(router.route.params.cluster);
  const at = $derived(router.query.get('at'));
  // The v34 frame: the header is line 1, with the five domains (the screen in view says which one is lit).
  const domaine = $derived(screenOf(router.route.name, router.query, router.route.params)?.domaine);

  // The star of the personal dashboard: always there, so that someone without a board finds it; it then opens the empty board.
  const starOn = $derived(router.route.name === (cluster ? 'dashboard' : 'dashboardGlobal'));

  let passwordOpen = $state(false);
  let tokensOpen = $state(false);
  let aboutOpen = $state(false);
  let menu = $state<HTMLDetailsElement | null>(null);
  // The hours are written in the zone said here, once: the clock of the browser with its offset, or UTC.
  const zones = $derived([
    { value: 'local' as const, text: offsetText(Date.now()) },
    { value: 'utc' as const, text: 'UTC' },
  ]);
  const zoneName = () => {
    try {
      return Intl.DateTimeFormat().resolvedOptions().timeZone;
    } catch {
      return '';
    }
  };
  const themeLabel = $derived(t(prefs.theme === 'auto' ? 'theme.auto' : prefs.theme === 'light' ? 'theme.light' : 'theme.dark'));

  // The clusters as blocks in a panel under the button, which says the current one.
  let picker = $state<HTMLDivElement | null>(null);
  let toggle = $state<HTMLButtonElement | null>(null);
  let pickerOpen = $state(false);
  const info = $derived(cluster ? clusters.byId(cluster) : undefined);
  const current = $derived(cluster ? (info?.name ?? cluster) : '');
  const choices = $derived(clusters.list.map((c) => ({ value: c.id, text: c.name })));
  // The role shown is the one on the cluster in view, the one of the session elsewhere.
  const role = $derived(cluster ? clusters.roleOn(cluster) : session.info?.role);
  // The journal is for the operators of a cluster.
  const journals = $derived((cluster ? [{ id: cluster, name: '' }] : clusters.list).filter((c) => clusters.operates(c.id)));

  // Switching cluster keeps the date: the same moment, seen elsewhere.
  function pick(id: string) {
    pickerOpen = false;
    toggle?.focus();
    if (id !== cluster) router.go(href(`/c/${enc(id)}`, { at, win: router.query.get('win') }));
  }

  // Without authentication the menu has the three preferences only, and no name.
  const named = $derived(session.info?.mode !== 'none' && !!session.info?.user);
  const shut = () => menu && (menu.open = false);
  // Signed in through the identity provider: the menu says by whom, what gave the role, and until when. A line without its data is not shown.
  const sso = $derived(session.info?.signed_in_by === 'oidc' ? session.info : null);
  const ssoHost = $derived.by(() => {
    const raw = sso?.oidc_issuer ?? '';
    if (!raw) return '';
    try {
      return new URL(raw).host;
    } catch {
      return raw;
    }
  });
  const ssoClusters = $derived((sso?.cluster_roles ?? []).filter((c) => c.cluster && c.role));

  function closeMenu(e: MouseEvent) {
    if (menu?.open && !menu.contains(e.target as Node)) menu.open = false;
    if (pickerOpen && !picker?.contains(e.target as Node)) pickerOpen = false;
  }

  // Escape shuts the panel and only that: the screen keeps its own.
  // It registers as it opens: of two panels, the last opened is the first to close.
  $effect(() => {
    if (!pickerOpen) return;
    return onEscape(PANEL, () => {
      if (picker?.contains(document.activeElement)) toggle?.focus();
      pickerOpen = false;
      return true;
    });
  });
</script>

<svelte:window onclick={closeMenu} />

<header class="ln1">
  <a class="brand" href="/">
    <BrandMark size={28} />
    <span>{t('app.title')}</span>
  </a>
  <div class="nav">
    <div class="cluster" bind:this={picker}>
      <button
        type="button"
        class="picker"
        bind:this={toggle}
        aria-expanded={pickerOpen}
        disabled={!choices.length}
        onclick={() => (pickerOpen = !pickerOpen)}
        data-testid="cluster-toggle"
      >
        {#if cluster}<CurveIcon name="cluster" size={16} testid="header-picto" />{/if}
        <!-- A long name is cut, whole in its bubble; the rest never is. -->
        <span class="cn" class:ph={!cluster} use:tip={cluster ? current : ''}>{current || t('header.pickCluster')}</span>
        <!-- The identifier is said only when it is not the name. -->
        {#if cluster && cluster !== current}<span class="cid">{cluster}</span>{/if}
        {#if info?.sim}<span class="badge">{t('home.sim')}</span>{/if}
        {#if info && !info.actions}
          <span class="badge ro" use:tip={t('cluster.readonlyHelp')} data-testid="cluster-readonly"><CurveIcon name="lock" size={14} testid="header-picto" /><span class="lbl">{t('cluster.readonly')}</span></span>
        {/if}
        <span aria-hidden="true">▾</span>
      </button>
      {#if pickerOpen}
        <div class="panel" data-testid="cluster-panel">
          <Blocks label={t('header.cluster')} {choices} value={cluster ?? null} onchange={pick} name="cluster-pick" />
        </div>
      {/if}
    </div>
  </div>
  <Domains {cluster} courant={domaine} offre={cluster ? offreOf(cluster) : {}} alertCount={frameCounts.alertCount} pending={info?.pending_approvals ?? 0} />
  <Search {cluster} />
  <div class="spacer"></div>
  <a
    class="star"
    class:act={starOn}
    href={cluster ? `/c/${enc(cluster)}/dashboard` : '/dashboard'}
    aria-current={starOn ? 'page' : undefined}
    aria-label={cluster ? t('dashboard.star.cluster', { cluster: current }) : t('dashboard.star.global')}
    use:tip={cluster ? t('dashboard.star.cluster', { cluster: current }) : t('dashboard.star.global')}
    data-testid="dashboard-star"
  >
    <CurveIcon name="star" size={22} testid="header-picto" />
  </a>
  {#if session.info?.assistant?.panel}
    <button class="assist" aria-pressed={assistant.open} onclick={() => assistant.toggle()} data-testid="assistant-toggle"><span class="ico" aria-hidden="true">✦</span><span class="lbl">{t('assistant.title')}</span></button>
  {/if}
  <HealthBadge />
  <DraftTray />
  {#if session.info?.mode === 'none' && cluster}
    <a class="journal" href={`/c/${enc(cluster)}/journal`} data-testid="menu-journal">{t('journal.title')}</a>
    <a class="journal" href="/audit" data-testid="menu-audit">{t('audit.title')}</a>
  {/if}
  <details class="user" bind:this={menu}>
    <summary aria-label={t('user.menu')}>
      <Icon name="user" />
      {#if named}
        <span class="name">{session.info?.user}</span>
        {#if role}<span class="badge">{tk(`role.${role}`)}</span>{/if}
        {#if session.info?.super}<span class="badge super">{t('settings.superBadge')}</span>{/if}
      {/if}
      <span aria-hidden="true">▾</span>
    </summary>
    <div class="menu">
      {#if named}
        <span class="who" data-testid="menu-who">{[session.info?.user, role ? tk(`role.${role}`) : '', session.info?.super ? t('settings.superBadge') : ''].filter(Boolean).join(' · ')}</span>
        {#if sso}
          <div class="origin" data-testid="menu-origin">
            {#if ssoHost}
              <div class="l" data-testid="menu-origin-issuer"><span>{t('user.by')}</span><span title={sso.oidc_issuer}>{ssoHost}</span></div>
            {/if}
            {#if sso.role_group}
              <div class="l" data-testid="menu-origin-group"><span>{t('user.group')}</span><span class="mono cut" title={sso.role_group}>{sso.role_group}</span></div>
            {/if}
            {#each ssoClusters.slice(0, 3) as c (c.cluster)}
              <div class="l" data-testid="menu-origin-cluster">
                <span>{t('user.onCluster', { name: c.cluster })}</span>
                <span>{c.group ? t('user.roleBy', { role: tk(`role.${c.role}`) }) : tk(`role.${c.role}`)}{#if c.group}&nbsp;<span class="mono cut" title={c.group}>{c.group}</span>{/if}</span>
              </div>
            {/each}
            {#if ssoClusters.length > 3}
              <div class="l" data-testid="menu-origin-more"><span>{t('user.more', { n: ssoClusters.length - 3 })}</span></div>
            {/if}
            {#if sso.expires_ms}
              <div class="l" data-testid="menu-origin-until"><span>{t('user.until')}</span><span>{t('user.untilAt', { date: shortDate(sso.expires_ms), time: shortTime(sso.expires_ms) })}</span></div>
            {/if}
          </div>
        {/if}
      {/if}
      <!-- The preferences stay open on a click: the menu shows what was chosen. -->
      <span class="zone" use:tip={t('tz.help', { zone: zoneName() })} data-testid="zone-pick">
        <Blocks label={t('tz.label')} choices={zones} value={prefs.zone} onchange={(v) => prefs.setZone(v)} name="zone" bare />
      </span>
      <button class="theme" use:tip={themeLabel} aria-label={themeLabel} onclick={() => prefs.cycleTheme()}>
        {prefs.theme === 'auto' ? '◐' : prefs.theme === 'light' ? '☀' : '☾'}
        <span>{themeLabel}</span>
      </button>
      <label class="mesh"><input type="checkbox" checked={prefs.mesh} onchange={(e) => prefs.setMesh(e.currentTarget.checked)} data-testid="menu-mesh" />{t('mesh.label')}</label>
      {#if assistant.dictation}
        <label class="mesh hf"><input type="checkbox" checked={prefs.handsFree} onchange={(e) => prefs.setHandsFree(e.currentTarget.checked)} data-testid="menu-handsfree" /><span>{t('assistant.handsfree')}<small>{t('assistant.handsfree.hint', { n: SEND_DELAY_SECONDS })}</small></span></label>
      {/if}
      {#if voix.disponible}
        <label class="mesh hf"><input type="checkbox" checked={prefs.voix} onchange={(e) => { prefs.setVoix(e.currentTarget.checked); if (e.currentTarget.checked) voix.rearmer(); else voix.arreter(); }} data-testid="menu-voix" /><span>{t('aide.voix')}<small>{t('aide.voix.indice')}</small></span></label>
      {/if}
      <button class="lang" onclick={() => prefs.setLang(prefs.lang === 'fr' ? 'en' : 'fr')}>{t('lang.switch')}</button>
      {#if named && session.info}
        {#if clusters.list.some((c) => clusters.operates(c.id))}
          <a href="/audit" onclick={shut} data-testid="menu-audit">{t('audit.title')}</a>
        {/if}
        <a href="/audit?mine=1" onclick={shut} data-testid="menu-mine">{t('audit.mine.title')}</a>
        {#each journals as c (c.id)}
          <a href={`/c/${enc(c.id)}/journal`} onclick={shut} data-testid="menu-journal">{c.name ? t('journal.of', { name: c.name }) : t('journal.title')}</a>
        {/each}
        {#if session.info.mode === 'local'}
          <button
            onclick={() => {
              if (menu) menu.open = false;
              passwordOpen = true;
            }}>{t('user.changePassword')}</button
          >
        {/if}
        {#if session.info.assistant?.mcp}
          <button
            data-testid="menu-tokens"
            onclick={() => {
              shut();
              tokensOpen = true;
            }}>{t('user.tokens')}</button
          >
        {/if}
        {#if session.info.super}
          <a href="/settings" onclick={shut} data-testid="menu-settings"><Icon name="shield" /> {t('settings.title')}</a>
        {/if}
        <button onclick={() => session.logout()}>{t('user.logout')}</button>
      {/if}
      <button data-testid="menu-visite" onclick={() => { shut(); visite.commencer(); }}>{t('aide.visite')}</button>
      <button class="about" data-testid="menu-about" onclick={() => { shut(); aboutOpen = true; }}>
        <span>{t('about.menu')}</span>{#if session.info?.version}<span class="muted ver">{session.info.version}</span>{/if}
      </button>
    </div>
  </details>
</header>
{#if passwordOpen}<PasswordDialog onclose={() => (passwordOpen = false)} />{/if}
{#if aboutOpen}<AboutDialog onclose={() => { aboutOpen = false; menu?.querySelector('summary')?.focus(); }} />{/if}
{#if tokensOpen}<TokensDialog onclose={() => (tokensOpen = false)} />{/if}

<style>
  header {
    display: flex;
    align-items: center;
    gap: 1rem;
    box-sizing: border-box;
    height: var(--ln1-h);
    padding: 0 1.25rem;
    background: linear-gradient(90deg, var(--glass), var(--tint) 55%, var(--tint-2)), var(--glass);
    backdrop-filter: blur(16px) saturate(1.6);
    border-bottom: 1px solid var(--border);
    box-shadow: var(--shadow);
    position: sticky;
    top: 0;
    /* Above the panel of the assistant (25), which begins under line 1: the menus of line 1 open over it. */
    z-index: 26;
    view-transition-name: site-header;
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 1.45rem;
    font-weight: 700;
    letter-spacing: -0.02em;
    color: var(--text);
  }
  .brand:hover {
    text-decoration: none;
  }
  .brand span {
    color: var(--text);
  }
  .nav {
    /* It gives way (to its ellipsis) only once the search is at its smallest (Search.svelte). */
    display: flex;
    min-width: 0;
    gap: 0.5rem;
    align-items: center;
    flex-wrap: nowrap;
  }
  .cluster {
    position: relative;
    min-width: 0;
  }
  .picker {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    max-width: 100%;
    font-weight: 600;
    border-radius: 999px;
    padding: 0.2rem 0.65rem;
    background: var(--layer);
    min-width: 0;
  }
  /* The identifier gives way first, then the name, both to their ellipsis: the badges are never cut. */
  .cn {
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 3rem;
    text-align: left;
  }
  .cn.ph {
    min-width: max-content;
  }
  .cid {
    flex: 0 1000 auto;
    min-width: 3ch;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font: 0.78rem var(--mono);
    color: var(--muted);
  }
  .picker :global(svg),
  .picker .badge,
  .picker [aria-hidden='true'] {
    flex: none;
  }
  .badge.ro {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
  }
  /* Under 1500 px the lock alone says it (its bubble says the rest): beside the domains in French, its words left no room for the name. */
  @media (max-width: 1499px) {
    .badge.ro .lbl {
      display: none;
    }
  }
  /* The two blocks of the zone stay on one line, in the menu of the account. */
  .who {
    padding: var(--s1) var(--s2);
    color: var(--muted);
    font-size: var(--t1);
    border-bottom: 1px solid var(--border);
    margin-bottom: var(--s1);
  }
  /* Under 1700 px (the width at which everything holds in words) line 1 keeps the room for the domains: the account is its icon; under 1400 px
     the brand is its mark alone, and always visible; the words stay for the readers of screens (the menu says the name and the role). */
  @media (max-width: 1400px) {
    /* the mark goes back to its small size: at 1280 px the search keeps its 100 px */
    .brand :global(.mark) {
      width: 20px;
      height: 20px;
    }
    .brand span {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  }
  @media (max-width: 1700px) {
    .user summary .name,
    .user summary .badge {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
    }
    .user summary,
    .brand {
      position: relative;
    }
  }
  .zone {
    white-space: nowrap;
    padding: var(--s1) var(--s2);
  }
  .picker[aria-expanded='true'] {
    border-color: var(--accent);
  }
  .spacer {
    flex: 1;
  }
  .user {
    position: relative;
  }
  .user summary {
    list-style: none;
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    cursor: pointer;
    font-size: 0.85rem;
    padding: 0.32rem 0.7rem;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: linear-gradient(180deg, var(--glass-hi), var(--glass));
    box-shadow: inset 0 1px 0 var(--hairline);
    transition: border-color var(--fast) var(--ease);
  }
  .user summary::-webkit-details-marker {
    display: none;
  }
  .user summary:hover,
  .user[open] summary {
    border-color: var(--accent);
  }
  .menu,
  .panel {
    position: absolute;
    top: calc(100% + 4px);
    padding: 0.25rem;
    /* Plain: under the header, which blurs what is behind it, a glass of its own lets the page show through the entries. */
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-3);
    animation: rise var(--fast) var(--ease);
    z-index: 30;
  }
  .menu {
    right: 0;
    min-width: 14rem;
    display: flex;
    flex-direction: column;
    /* One journal per cluster: with many clusters the menu scrolls instead of leaving the screen, the sign-out button with it. */
    max-height: calc(100vh - 4rem);
    overflow-y: auto;
  }
  /* Past a dozen clusters or so, the blocks wrap onto further lines. */
  .panel {
    left: 0;
    width: max-content;
    max-width: min(42rem, 90vw);
    padding: 0.4rem 0.5rem;
  }
  /* On a phone the menu hangs from the header, whatever the place of its button: it never leaves the screen. */
  @media (max-width: 700px) {
    .user {
      position: static;
    }
    .menu {
      right: var(--s2);
      max-width: calc(100vw - 2 * var(--s2));
    }
  }
  .menu a,
  .menu > button,
  .menu > label.mesh {
    color: var(--text);
    font-size: inherit;
    text-align: left;
    border: none;
    background: none;
    box-shadow: none;
    padding: 0.4rem 0.6rem;
    border-radius: var(--radius);
  }
  .menu > label.mesh {
    display: flex;
    align-items: center;
    gap: var(--s2);
    cursor: pointer;
  }
  .menu > label.hf small {
    display: block;
    color: var(--muted);
    font-size: 0.75rem;
  }
  .menu > button.about {
    display: flex;
    justify-content: space-between;
    gap: 1rem;
  }
  .menu a:hover,
  .menu > button:hover,
  .menu > label.mesh:hover {
    text-decoration: none;
    background: var(--surface-2);
  }
  .origin {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    padding: 0.25rem 0.6rem 0.4rem;
    font-size: 0.85rem;
    color: var(--muted);
    border-bottom: 1px solid var(--border);
    margin-bottom: 0.25rem;
    /* Wide enough for a label, a group name and a date each on one line. */
    min-width: 18rem;
  }
  .origin .l > span:first-child {
    white-space: nowrap;
  }
  .origin .l {
    display: flex;
    justify-content: space-between;
    gap: 0.6rem;
  }
  .origin .l > span:last-child {
    color: var(--text);
    text-align: right;
    min-width: 0;
    white-space: nowrap;
  }
  .origin .cut {
    display: inline-block;
    max-width: 11rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: bottom;
  }
  .badge.super {
    background: color-mix(in srgb, var(--warn) 22%, var(--surface));
    border-color: color-mix(in srgb, var(--warn) 55%, var(--border));
    color: var(--warn-ink);
  }
  .star {
    display: inline-flex;
    align-items: center;
    padding: 2px;
    border-radius: 50%;
  }
  .star.act {
    background: var(--accent-soft);
    box-shadow: 0 0 0 1px var(--accent-ring);
  }
  .journal,
  .assist {
    font-size: 0.85rem;
  }
  .assist .ico {
    display: none;
  }
  /* On a phone the assistant is its sign (the word stays for the readers of screens): the button of the cluster keeps room to be pressed. */
  @media (max-width: 700px) {
    .picker {
      overflow: hidden;
    }
    .assist .ico {
      display: inline;
    }
    .assist .lbl {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  }
</style>
