<script lang="ts">
  import { untrack } from 'svelte';
  import { router } from './lib/router.svelte';
  import { prefs } from './lib/prefs.svelte';
  import { session } from './lib/session.svelte';
  import { clusters } from './lib/clusters.svelte';
  import { t } from './lib/i18n';
  import { pageMark } from './lib/pageMark';
  import Mesh from './components/frame/Mesh.svelte';
  import Header from './components/Header.svelte';
  import Home from './pages/Home.svelte';
  import Cluster from './pages/Cluster.svelte';
  import Login from './pages/Login.svelte';
  import Settings from './pages/Settings.svelte';
  import NewCluster from './pages/NewCluster.svelte';
  import Audit from './pages/Audit.svelte';
  import DashboardPage from './components/dashboard/DashboardPage.svelte';
  import Compose from './pages/Compose.svelte';
  import KonciergeHealth from './pages/health-koncierge/Board.svelte';
  import KonciergeRights from './pages/KonciergeRights.svelte';
  import Bricks from './pages/Bricks.svelte';
  import RescueStrip from './components/RescueStrip.svelte';
  import RestartStrip from './components/RestartStrip.svelte';
  import ServerDownStrip from './components/ServerDownStrip.svelte';
  import RemedyOrigin from './components/remedy/RemedyOrigin.svelte';
  import { health } from './lib/health.svelte';
  import { draft } from './lib/draft.svelte';
  import ZonesOverlay from './components/ZonesOverlay.svelte';
  import { zonesMode } from './lib/zones/mode.svelte';
  import Screen from './components/frame/Screen.svelte';
  import { screenOf } from './lib/tree';
  import Explication from './components/aide/Explication.svelte';
  import CarteVisite from './components/aide/CarteVisite.svelte';
  import { explications } from './lib/aide';
  import { etapesDe, explicationDe } from './lib/aide/registre';
  import { lecteur } from './lib/aide/lecteur.svelte';

  session.load();

  $effect(() => {
    document.documentElement.dataset.theme = prefs.dark ? 'dark' : 'light';
    document.documentElement.lang = prefs.lang;
  });

  // The standalone views: they have their own Screen, the generic one does not wrap them.
  const ownScreen = new Set(['bricks', 'settings', 'newCluster', 'courriers', 'home', 'login', 'konciergeHealth', 'konciergeRights', 'audit', 'dashboardGlobal']);
  const clusterViews = new Set(['cluster', 'rack', 'machine', 'broker', 'dashboard', 'flow', 'org', 'topic', 'group', 'journal', 'events', 'compare', 'alerts', 'moves', 'operations', 'versions', 'spread', 'replays', 'messages', 'cleanup', 'approvals', 'checks', 'security', 'schemas', 'connect', 'connector', 'streams', 'stream']);
  const signedIn = $derived(session.loaded && !session.needsLogin);
  const r = $derived(router.route);

  // The header selector needs the clusters as soon as one is signed in.
  $effect(() => {
    if (signedIn) clusters.load();
  });
  // The pastille of the header reads the health of Koncierge from the moment one is signed in, and stops with the session.
  $effect(() => {
    if (!signedIn) return;
    health.start();
    return () => health.stop();
  });
  // The mail in progress is read once, as soon as one is signed in: the camera of the header and every button « Photo » read it.
  $effect(() => {
    if (signedIn) untrack(() => void draft.refresh());
  });
  // ?hl= names a zone of the screen (data-anchor) that the assistant points
  // at: when the explanation of the screen has it, the explanation opens on
  // that zone; otherwise it is brought into view and outlined a moment. Either
  // way the parameter leaves the address, so that nothing scrolls there again.
  $effect(() => {
    const hl = router.query.get('hl');
    if (!hl) return;
    const named = untrack(() => {
      const ecran = screenOf(r.name, router.query, r.params);
      const explication = ecran && explicationDe(explications, ecran.id, router.query);
      const etapes = explication ? etapesDe(explication, prefs.lang) : [];
      return { etapes, at: etapes.findIndex((e) => e.ancre === hl) };
    });
    if (named.at >= 0) {
      lecteur.ouvrir(named.etapes, { source: 'bouton' });
      lecteur.aller(named.at);
      router.set({ hl: null });
      return;
    }
    let tries = 0;
    let timer: ReturnType<typeof setTimeout>;
    const find = () => {
      const el = document.querySelector(`[data-anchor="${CSS.escape(hl)}"]`);
      if (el) {
        el.scrollIntoView({ block: 'center', behavior: 'smooth' });
        el.classList.add('anchor-hl');
        setTimeout(() => el.classList.remove('anchor-hl'), 4000);
        router.set({ hl: null });
      } else if (++tries < 40) timer = setTimeout(find, 150);
    };
    find();
    return () => clearTimeout(timer);
  });
  // ?zones=1 draws the zones of the register over the screens (and keeps it for the session), ?zones=0 stops it.
  $effect(() => {
    zonesMode.apply(router.query.get('zones'));
  });
  // Once signed in, /login has nothing to show: the home instead.
  $effect(() => {
    if (signedIn && r.name === 'login') router.go('/', true);
  });
</script>

<!-- The name of every information bubble (Info.svelte). -->
<span id="info-name" hidden>{t('info.name')}</span>
{#if !session.loaded}
  <p class="muted boot" data-testid="boot">{session.failed ? t('session.unreachable') : t('common.loading')}</p>
{:else if session.needsLogin}
  <Login />
{:else}
  {#snippet strips()}
  {#if health.down}<ServerDownStrip />{/if}
  {#if session.info?.rescue}<RescueStrip />{/if}
  {#if session.info?.super}<RestartStrip />{/if}
  {#if session.info?.mode === 'none'}<div class="nobanner">{t('auth.noneBanner')}</div>{/if}
  {/snippet}
  <!-- The frame: the server banners are above line 1, in the flow of the page. -->
  {@render strips()}
  <Mesh />
  <Header />
  <div class="workspace">
  <main class:frozen={health.down}>
    <RemedyOrigin />
    {#snippet pages()}
    {#if r.name === 'home' || r.name === 'login'}
      <Home />
    {:else if clusterViews.has(r.name)}
      <Cluster
        view={r.name}
        cluster={r.params.cluster}
        rack={r.params.rack}
        machine={r.params.machine}
        broker={r.params.broker === undefined ? undefined : Number(r.params.broker)}
        topic={r.params.topic}
        group={r.params.group}
        app={r.params.app}
        connect={r.params.connect}
        connector={r.params.connector}
      />
    {:else if r.name === 'settings'}
      <Settings />
    {:else if r.name === 'newCluster'}
      <NewCluster />
    {:else if r.name === 'audit'}
      <Audit screenId={screenOf('audit', router.query, r.params)?.id ?? ''} />
    {:else if r.name === 'dashboardGlobal'}
      <DashboardPage scope="global" screenId={screenOf('dashboardGlobal', router.query, r.params)?.id ?? ''} />
    {:else if r.name === 'courriers'}
      <Compose />
    {:else if r.name === 'konciergeHealth'}
      <KonciergeHealth />
    {:else if r.name === 'konciergeRights'}
      <KonciergeRights />
    {:else if r.name === 'bricks'}
      <Bricks />
    {:else}
      <p class="muted" data-testid="page-unknown" use:pageMark={'unknown'}>{t('notfound')} <a href={r.params.cluster ? `/c/${r.params.cluster}` : '/'}>{t(r.params.cluster ? 'notfound.map' : 'notfound.fleet')}</a></p>
    {/if}
    {/snippet}
    {#snippet ownTitle()}{/snippet}
    {#if !clusterViews.has(r.name) && !ownScreen.has(r.name)}
      <!-- The pages of a cluster have their own Screen (Cluster.svelte); the others are shown in a generic one. -->
      <Screen id={screenOf(r.name === 'login' ? 'home' : r.name, router.query, r.params)?.id ?? ''} titre={ownTitle}>
        {@render pages()}
      </Screen>
    {:else}
      {@render pages()}
    {/if}
  </main>
  </div>
  <Explication />
  <CarteVisite />
  {#if zonesMode.on}<ZonesOverlay />{/if}
{/if}

<style>
  .workspace {
    display: flex;
    align-items: flex-start;
  }
  main {
    flex: 1;
    min-width: 0;
    padding: 1rem 1.25rem 3rem;
    max-width: 2400px;
    margin: 0 auto;
  }
  /* The fixed foot is already cleared by the padding of `body` (app.css): no second room under the content. */
  :global(:root[data-page-foot]) main {
    padding-bottom: 0;
  }
  /* One line on a screen as tall as the window: room under it would only make the page scroll. */
  :global(:root[data-page-unknown]) main {
    padding-bottom: 0;
  }
  /* In the frame the screen starts under line 1: the header of the screen and the content bring their own room. */
  main {
    padding-top: 0;
  }
  /* Discreet line under the header: a state of the instance, not an alarm. */
  .nobanner {
    background: var(--layer);
    color: var(--muted);
    border-bottom: 1px solid var(--border);
    text-align: center;
    font-size: 0.82rem;
    padding: 0.2rem;
  }
  /* The server does not answer: what is shown stays readable, hatched, for it is the last state received. */
  main.frozen {
    position: relative;
  }
  main.frozen::after {
    content: '';
    position: absolute;
    inset: 0;
    background: repeating-linear-gradient(135deg, transparent 0 12px, color-mix(in srgb, var(--muted) 9%, transparent) 12px 24px);
    pointer-events: none;
  }
  .boot {
    padding: 2rem;
  }
</style>
