<script lang="ts">
  // The personal dashboard of a cluster (/c/{id}/dashboard) or the global one (/dashboard): header (title, count, Undo) and the grid of 12 columns,
  // each block at the place the server gave it (`layout`).
  import { untrack, type Snippet } from 'svelte';
  import Screen from '../frame/Screen.svelte';
  import DashboardBlock from './DashboardBlock.svelte';
  import { ApiError, NOTHING_TO_UNDO, dashboardApi, type DashboardView } from '../../lib/api';
  import { canUndo, live, scopeKey, setCannotUndo, wrote } from '../../lib/dashboard.svelte';
  import { countText, isStale, placeStyle } from '../../lib/dashboardPage';
  import { t } from '../../lib/i18n';

  let { scope, screenId, fil, banners }: { scope: string; screenId: string; fil?: { label: string; type?: string; href: string }[]; banners?: Snippet } = $props();
  const where = $derived(scope === 'global' ? t('dashboard.scope.global') : scope);
  const cluster = $derived(scope === 'global' ? undefined : scope);
  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as never, v) };

  let view = $state.raw<DashboardView | null>(null);
  let failure = $state('');
  let busy = $state(false);

  /** Number of the last reading asked: an older answer is ignored. */
  let seq = 0;
  /** The block the assistant just wrote (highlighted until its animation ends); `n` alternates the animation to replay it. */
  let lit = $state<{ block: string; n: number } | null>(null);

  /** Reads the board; only the last reading asked counts. A failure shows only while there is no grid to keep. */
  function read(c: string | undefined, then?: (v: DashboardView) => void, signal?: AbortSignal) {
    const mine = ++seq;
    dashboardApi.dashboard(c, signal).then(
      (v) => {
        if (isStale(mine, seq)) return;
        view = v;
        failure = '';
        then?.(v);
      },
      (e) => {
        if (!signal?.aborted && !isStale(mine, seq) && !view) failure = e instanceof Error ? e.message : String(e);
      },
    );
  }

  $effect(() => {
    const c = cluster;
    const ac = new AbortController();
    view = null;
    failure = '';
    untrack(() => read(c, undefined, ac.signal));
    return () => ac.abort();
  });

  /** The assistant wrote on this board: read it again without « Loading », then highlight its block. */
  $effect(() => {
    const l = live.value;
    if (!l || l.scope !== scopeKey(scope)) return;
    untrack(() => read(cluster, (v) => (lit = v.blocks.some((b) => b.id === l.block) ? { block: l.block, n: l.n } : null)));
  });

  /** After a gesture: the document it returned replaces ours, and the shared state is read again. */
  async function written(v: DashboardView) {
    seq++; // a reading still on its way is older than this document
    view = v;
    await wrote(scopeKey(scope));
    await proposals(v);
  }

  /** The server sends the proposals only on a GET of an empty cluster board: after a write that empties it, read it again. */
  async function proposals(v: DashboardView) {
    if (!cluster || v.blocks.length > 0 || v.proposal?.length) return;
    try {
      const fresh = await dashboardApi.dashboard(cluster);
      if (view === v) view = fresh;
    } catch {
      /* the board stays without proposals */
    }
  }

  async function add(b: Parameters<typeof dashboardApi.dashboardPutBlock>[0]) {
    try {
      await written(await dashboardApi.dashboardPutBlock(b, cluster));
    } catch (e) {
      failure = e instanceof Error ? e.message : String(e);
    }
  }

  async function undo() {
    if (busy) return;
    busy = true;
    try {
      await written(await dashboardApi.dashboardUndo(cluster));
    } catch (e) {
      if (e instanceof ApiError && e.code === NOTHING_TO_UNDO) setCannotUndo(scopeKey(scope));
      else failure = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }
</script>

{#snippet title()}<h1 data-testid="dashboard-title">{t('dashboard.title', { scope: where })}</h1>{/snippet}

<Screen id={screenId} {fil} titre={title}>
  {@render banners?.()}
  {#if failure}
    <p class="banner warn">{t('common.error', { msg: failure })}</p>
  {:else if !view}
    <p class="muted loading">{t('common.loading')}</p>
  {:else}
    <div class="dash-head">
      {#if view.blocks.length > 0}<span data-testid="dashboard-count">{countText(view.blocks.length, view.rows, tr)}</span>{/if}
      <button type="button" data-testid="dashboard-undo" disabled={busy || !canUndo(scopeKey(scope))} onclick={undo}>{t('dashboard.undo')}</button>
    </div>
    {#if view.blocks.length === 0}
      <div data-testid="dashboard-empty">
        {#if cluster && view.proposal?.length}
          <p class="muted">{t('dashboard.empty')}</p>
          <div class="props">
            {#each view.proposal as p (p.block.id)}
              <div class="prop" data-testid="dashboard-proposal" style="--rows: {(view.forms.find((f) => f.name === p.block.form)?.default.h ?? p.block.h)}">
                <DashboardBlock block={p.block} {scope} data={p.data} onadd={() => add(p.block)} />
              </div>
            {/each}
          </div>
        {/if}
        <p class="muted" data-testid="dashboard-hint">{t('dashboard.empty.say')} <b>{t('dashboard.empty.example')}</b></p>
      </div>
    {/if}
    <div class="dash-wrap">
    <div class="dash-grid" data-testid="dashboard-grid">
      {#each view.blocks as block, i (block.id)}
        <div
          data-testid="dashboard-cell"
          data-block={block.id}
          data-live={lit?.block === block.id ? '1' : undefined}
          class:live-a={lit?.block === block.id && lit.n % 2 === 0}
          class:live-b={lit?.block === block.id && lit.n % 2 === 1}
          onanimationend={(e) => {
            if (e.target === e.currentTarget && lit?.block === block.id) lit = null;
          }}
          style={placeStyle(view, i)}
        >
          <DashboardBlock {block} {scope} index={i} count={view.blocks.length} forms={view.forms} onwrite={written} />
        </div>
      {/each}
    </div>
    </div>
  {/if}
</Screen>

<style>
  .dash-head {
    display: flex;
    align-items: center;
    gap: var(--s3);
    margin-bottom: var(--s2);
  }
  .props {
    display: flex;
    gap: var(--s2);
    margin: var(--s2) 0 var(--s3);
    container-type: inline-size;
  }
  /* The height of the default size of the form: the cell of the grid (a twelfth of the width) times its rows. */
  .prop {
    flex: 1;
    min-width: 0;
    height: calc((100cqw - 11 * var(--s2)) / 12 * var(--rows) + (var(--rows) - 1) * var(--s2));
    display: flex;
    flex-direction: column;
    border: 1.5px dashed var(--border-strong, #8888);
    border-radius: var(--r1);
    padding: var(--s1);
  }
  /* 12 columns of square cells: the row height is the width of one column. */
  .dash-wrap {
    container-type: inline-size;
  }
  .dash-grid {
    display: grid;
    grid-template-columns: repeat(12, 1fr);
    grid-auto-rows: calc((100cqw - 11 * var(--s2)) / 12);
    gap: var(--s2);
  }
  .dash-grid > div {
    min-width: 0;
    overflow: hidden;
    border: 1px solid var(--border, #8884);
    border-radius: var(--r1);
    padding: var(--s1);
  }
  /* The assistant wrote this block: an accent halo for a moment (two names so that a new event on the same block replays it). */
  .live-a {
    animation: live-a 1.5s ease-out;
  }
  .live-b {
    animation: live-b 1.5s ease-out;
  }
  @keyframes live-a {
    from {
      box-shadow: inset 0 0 0 3px var(--accent, #4a8cff);
    }
    to {
      box-shadow: inset 0 0 0 3px transparent;
    }
  }
  @keyframes live-b {
    from {
      box-shadow: inset 0 0 0 3px var(--accent, #4a8cff);
    }
    to {
      box-shadow: inset 0 0 0 3px transparent;
    }
  }
</style>
