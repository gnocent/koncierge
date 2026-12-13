<script lang="ts">
  import { untrack } from 'svelte';
  import { router } from './lib/router.svelte';
  import { prefs } from './lib/prefs.svelte';
  import { session } from './lib/session.svelte';
  import { clusters } from './lib/clusters.svelte';
  import { t } from './lib/i18n';
  import Mesh from './components/frame/Mesh.svelte';
  import Header from './components/Header.svelte';
  import Home from './pages/Home.svelte';
  import Cluster from './pages/Cluster.svelte';
  import Login from './pages/Login.svelte';
  import Settings from './pages/Settings.svelte';
  import Audit from './pages/Audit.svelte';
  import Compose from './pages/Compose.svelte';
  import KonciergeHealth from './pages/KonciergeHealth.svelte';
  import KonciergeRights from './pages/KonciergeRights.svelte';
  import Bricks from './pages/Bricks.svelte';
  import AssistantPanel from './components/AssistantPanel.svelte';
  import RescueStrip from './components/RescueStrip.svelte';
  import RestartStrip from './components/RestartStrip.svelte';
  import ServerDownStrip from './components/ServerDownStrip.svelte';
  import RemedyOrigin from './components/remedy/RemedyOrigin.svelte';
  import { assistant } from './lib/assistant.svelte';
  import { health } from './lib/health.svelte';
  import { draft } from './lib/draft.svelte';
  import ZonesOverlay from './components/ZonesOverlay.svelte';
  import { zonesMode } from './lib/zones/mode.svelte';
  import Screen from './components/frame/Screen.svelte';
  import { screenOf } from './lib/tree';

  session.load();

  $effect(() => {
    document.documentElement.dataset.theme = prefs.dark ? 'dark' : 'light';
    document.documentElement.lang = prefs.lang;
  });

  // The standalone views: they have their own Screen, the generic one does not wrap them.
  const ownScreen = new Set(['bricks', 'settings', 'courriers', 'home', 'login', 'konciergeHealth', 'konciergeRights', 'audit']);
  const clusterViews = new Set(['cluster', 'rack', 'machine', 'broker', 'flow', 'org', 'topic', 'group', 'journal', 'events', 'compare', 'alerts', 'moves', 'operations', 'versions', 'spread', 'replays', 'messages', 'approvals', 'security', 'schemas', 'connect', 'connector', 'streams', 'stream']);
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
  // at: once it is drawn, it is brought into view and outlined a moment, and
  // the parameter leaves the address, so that nothing scrolls there again.
  $effect(() => {
    const hl = router.query.get('hl');
    if (!hl) return;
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
  <div class="workspace" class:assisting={session.info?.assistant?.panel && assistant.open}>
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
    {:else if r.name === 'audit'}
      <Audit screenId={screenOf('audit', router.query, r.params)?.id ?? ''} />
    {:else if r.name === 'courriers'}
      <Compose />
    {:else if r.name === 'konciergeHealth'}
      <KonciergeHealth />
    {:else if r.name === 'konciergeRights'}
      <KonciergeRights />
    {:else if r.name === 'bricks'}
      <Bricks />
    {:else}
      <p class="muted">{t('notfound')}</p>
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
  {#if session.info?.assistant?.panel && assistant.open}<AssistantPanel />{/if}
  </div>
  {#if zonesMode.on}<ZonesOverlay />{/if}
{/if}

<style>
  .workspace {
    display: flex;
    align-items: flex-start;
  }
  /* The panel floats on the right: the screens keep clear of it. */
  .workspace.assisting {
    padding-right: calc(var(--assist-w) + 1.5rem);
  }
  @media (max-width: 1100px) {
    .workspace.assisting {
      padding-right: 0;
    }
  }
  main {
    flex: 1;
    min-width: 0;
    padding: 1rem 1.25rem 3rem;
    max-width: 2400px;
    margin: 0 auto;
  }
  /* The fixed foot is already cleared by the padding of `body` (app.css): no second room under the content. */
  :global(:root:has(footer.foot)) main {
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
