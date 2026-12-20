<script lang="ts">
  // One block of the personal dashboard: head (title, cluster pastille in the global board, ↗), description, gestures at hover/focus,
  // and the states (dated, cluster unreachable, object gone, not accessible, read error). Its data is read from the server here, no cache.
  // Two entries: the board (`onwrite` given: gestures, data read) and the proposals of the empty board (`data` and `onadd` given: no gesture, "Add").
  import { untrack } from 'svelte';
  import { dashboardApi, type DashboardBlock, type DashboardBlockData, type DashboardForm, type DashboardView, type InaccessibleBlock } from '../../lib/api';
  import { describe, titleOf } from '../../lib/dashboardDescribe';
  import { STALE_MS, objectHref, stepSize } from '../../lib/dashboardPage';
  import { dateTime, timeOfDay } from '../../lib/format';
    import { t, tn } from '../../lib/i18n';
  import { fitMiddle } from '../../lib/fitText';
  import { fitHead } from '../../lib/dashboardFit';
  import { tip } from '../../lib/tip';
  import BlockBody from './BlockBody.svelte';

  let {
    block,
    scope,
    index = 0,
    count = 1,
    forms = [],
    data: given,
    onwrite,
    onadd,
  }: {
    block: DashboardBlock | InaccessibleBlock;
    /** "global" or a cluster id. */
    scope: string;
    index?: number;
    count?: number;
    forms?: DashboardForm[];
    /** Data already in hand (the proposals): nothing is read. */
    data?: DashboardBlockData;
    /** Called with the document a gesture returned; its presence turns the gestures on. */
    onwrite?: (view: DashboardView) => void | Promise<void>;
    /** Shows « Ajouter » and calls it. */
    onadd?: () => void;
  } = $props();

  const uid = $props.id();
  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as never, v) };
  const cluster = $derived(scope === 'global' ? undefined : scope);
  const full = $derived('inaccessible' in block ? undefined : block);
  const title = $derived(full ? titleOf(full, tr) : '');
  const desc = $derived(full ? describe(full, tr) : '');
  const form = $derived(forms.find((f) => f.name === block.form));
  // What the data depends on: when it changes the block is read again.
  const key = $derived(full ? JSON.stringify([full.id, full.object, full.selection, full.measure, full.reduce, full.window, full.clusters]) : '');

  let read = $state.raw<DashboardBlockData | undefined>(undefined);
  let failure = $state('');
  let busy = $state(false);
  const data = $derived(given ?? read);

  $effect(() => {
    void key;
    // Only the content key restarts the read: the rest (a new document after a gesture) is read untracked.
    const f = untrack(() => full);
    if (untrack(() => given) || !f) return;
    const ac = new AbortController();
    read = undefined;
    failure = '';
    dashboardApi.dashboardBlockData(f.id, untrack(() => cluster), ac.signal).then(
      (d) => (read = d),
      (e) => {
        if (!ac.signal.aborted) failure = e instanceof Error ? e.message : String(e);
      },
    );
    return () => ac.abort();
  });

  async function act(call: () => Promise<DashboardView>) {
    if (busy) return;
    busy = true;
    failure = '';
    try {
      await onwrite?.(await call());
    } catch (e) {
      failure = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }
  const move = (to: number) => act(() => dashboardApi.dashboardMoveBlock(block.id, to, cluster));
  const resize = (dir: -1 | 1) => {
    const s = stepSize(form, block.w, block.h, dir);
    if (s) void act(() => dashboardApi.dashboardResizeBlock(block.id, s.w, s.h, cluster));
  };

  // `reading`: the first reading of the cluster is under way, not a failure.
  const reading = $derived(data?.state === 'reading');
  const unreachable = $derived(!!data && data.state !== 'ok' && !reading);
  const stale = $derived(!!data && data.at > 0 && Date.now() - data.at > STALE_MS);
  const gone = $derived((data?.objects ?? []).filter((o) => o.gone));
  // A block cluster_state is about several clusters: no pastille, its ↗ leads to the cluster or to the fleet home.
  const pastille = $derived(scope === 'global' && full && full.form !== 'cluster_state' ? full.clusters[0] : undefined);
  const freshShown = $derived(!failure && !!data && !reading && (data.at > 0 || unreachable));
  const freshTip = $derived(
    !data ? '' : unreachable ? [t('dashboard.unreachable'), data.at > 0 ? t('dashboard.lastValues', { time: timeOfDay(data.at) }) : ''].filter(Boolean).join('\n') : t('dashboard.lastCollect', { time: timeOfDay(data.at) }),
  );
  // The whole title, its description and the date of the collection: in the bubble of the title, nothing under it.
  const titleTip = $derived([title, desc, data && data.at > 0 && !unreachable ? t('dashboard.lastCollect', { time: timeOfDay(data.at) }) : ''].filter(Boolean).join('\n'));
  const goneTip = $derived(gone.map((o) => (o.last_at ? t('dashboard.gone', { name: o.name, date: dateTime(o.last_at) }) : t('dashboard.gone.nodate', { name: o.name }))).join('\n'));
  // A short age: the unit of the largest part (12 min), written in the language.
  const shortAge = (ms: number) => {
    const s = Math.max(0, Math.round(ms / 1000));
    return s < 60 ? t('dashboard.age.s', { n: s }) : s < 3600 ? t('dashboard.age.min', { n: Math.floor(s / 60) }) : s < 86_400 ? t('dashboard.age.h', { n: Math.floor(s / 3600) }) : t('dashboard.age.d', { n: Math.floor(s / 86_400) });
  };
  // The title is cut in the middle to the width the head really leaves it (measured), not to a count of characters.
  let bt = $state<HTMLElement>();
  let tw = $state(0);
  let font = $state('');
  // The font is read once the web font is loaded: the measure is made again when it arrives.
  $effect(() => {
    if (!bt) return;
    const el = bt;
    const read = () => (font = getComputedStyle(el).font);
    read();
    let live = true;
    void document.fonts?.ready.then(() => live && read());
    return () => (live = false);
  });
  // The head's own width does not depend on the hover: the layout at hover (title, pastille, bar, ↗) is decided from it.
  let hw = $state(0);
  let goEl = $state<HTMLElement>();
  let pcEl = $state<HTMLElement>();
  let goW = $state(0);
  let pcW = $state(0);
  // The bar is laid out at rest too (transparent, out of the flow): its full width is measured there, at level 0 only.
  let tbEl = $state<HTMLElement>();
  let barW = $state(0);
  $effect(() => {
    if (goEl) goW = goEl.offsetWidth;
  });
  $effect(() => {
    // The pastille is hidden (width 0) at hover when it does not fit: its last width is kept.
    if (pcEl && pcEl.offsetWidth > 0) pcW = pcEl.offsetWidth;
  });
  const head = $derived(fitHead(hw, { goW, pcW: pastille ? pcW : 0, barW }));
  $effect(() => {
    if (tbEl && head.level === 0 && tbEl.offsetWidth > 0) barW = tbEl.offsetWidth;
  });
  const shown = $derived(fitMiddle(title, tw, font));
  const href = $derived(!full ? undefined : full.form === 'cluster_state' ? objectHref(full, '') : (cluster ?? pastille) ? objectHref(full, (cluster ?? pastille)!) : undefined);
</script>

  {#snippet toolbar()}
<div class="tb" role="toolbar" aria-label={title || undefined} bind:this={tbEl}>
          <svg class="defs" width="0" height="0" aria-hidden="true" focusable="false">
            <defs>
              <linearGradient id="{uid}-b" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="16" y2="16"><stop offset="0" style="stop-color: color-mix(in srgb, var(--accent) 55%, white)" /><stop offset="1" style="stop-color: var(--accent)" /></linearGradient>
              <linearGradient id="{uid}-o" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="16" y2="16"><stop offset="0" style="stop-color: color-mix(in srgb, var(--warn) 55%, white)" /><stop offset="1" style="stop-color: var(--warn)" /></linearGradient>
              <linearGradient id="{uid}-g" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="16" y2="16"><stop offset="0" style="stop-color: color-mix(in srgb, var(--ok) 55%, white)" /><stop offset="1" style="stop-color: var(--ok)" /></linearGradient>
              <linearGradient id="{uid}-r" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="16" y2="16"><stop offset="0" style="stop-color: color-mix(in srgb, var(--bad) 55%, white)" /><stop offset="1" style="stop-color: var(--bad)" /></linearGradient>
            </defs>
          </svg>
          <button type="button" data-testid="dashboard-up" aria-label={t('dashboard.gesture.up')} use:tip={t('dashboard.gesture.up')} disabled={busy || index === 0} onclick={() => move(index - 1)}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 2.5 13.5 9H10v4.5H6V9H2.5Z" fill="url(#{uid}-b)" stroke="url(#{uid}-b)" stroke-width="1" stroke-linejoin="round" /></svg>
          </button>
          <button type="button" data-testid="dashboard-down" aria-label={t('dashboard.gesture.down')} use:tip={t('dashboard.gesture.down')} disabled={busy || index >= count - 1} onclick={() => move(index + 1)}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 13.5 13.5 7H10V2.5H6V7H2.5Z" fill="url(#{uid}-b)" stroke="url(#{uid}-b)" stroke-width="1" stroke-linejoin="round" /></svg>
          </button>
          <button type="button" data-testid="dashboard-smaller" aria-label={t('dashboard.gesture.smallerTip')} use:tip={t('dashboard.gesture.smallerTip')} disabled={busy || !stepSize(form, block.w, block.h, -1)} onclick={() => resize(-1)}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M2 2 6.5 6.5M6.5 3.5v3h-3M14 14 9.5 9.5M9.5 12.5v-3h3" fill="none" stroke="url(#{uid}-o)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg>
          </button>
          <button type="button" data-testid="dashboard-bigger" aria-label={t('dashboard.gesture.biggerTip')} use:tip={t('dashboard.gesture.biggerTip')} disabled={busy || !stepSize(form, block.w, block.h, 1)} onclick={() => resize(1)}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6.5 6.5 2 2M2 5V2h3M9.5 9.5 14 14M14 11v3h-3" fill="none" stroke="url(#{uid}-g)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg>
          </button>
          <button type="button" data-testid="dashboard-remove" aria-label={t('dashboard.gesture.remove')} use:tip={t('dashboard.gesture.remove')} disabled={busy} onclick={() => act(() => dashboardApi.dashboardRemoveBlock(block.id, cluster))}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M2.5 4.5h11M6 4.5V2.5h4v2" fill="none" stroke="url(#{uid}-r)" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" /><path d="M4 5.5 4.8 13.5h6.4L12 5.5Z" fill="url(#{uid}-r)" /></svg>
          </button>
        </div>
  {/snippet}

<section class="block" class:grey={unreachable} data-testid="dashboard-block" data-form={block.form} data-state={'inaccessible' in block ? 'inaccessible' : failure ? 'error' : unreachable ? 'unreachable' : 'ok'}>
  {#if 'inaccessible' in block}
    {#if onwrite}
      <header bind:clientWidth={hw} data-fit={head.mode} data-lv={head.level}>
        <span class="bt"></span>
        {@render toolbar()}
      </header>
    {/if}
    <p class="muted" data-testid="dashboard-inaccessible">{t('dashboard.inaccessible')}</p>
  {:else}
    <header bind:clientWidth={hw} data-fit={head.mode} data-lv={head.level}>
      <span class="bt" bind:this={bt} bind:clientWidth={tw} data-testid="dashboard-block-title" use:tip={titleTip}>{shown}</span>
      {#if pastille}<span class="pc" bind:this={pcEl} data-testid="dashboard-pastille">{pastille}</span>{/if}
      {#if freshShown}
        <span class="fresh" class:late={stale || unreachable} data-testid="dashboard-fresh" use:tip={freshTip}>
          {#if unreachable}<span aria-hidden="true">{data!.at > 0 ? t('dashboard.unreachableAgo', { age: shortAge(Date.now() - data!.at) }) : t('dashboard.unreachableShort')}</span>
          {:else if stale}<span aria-hidden="true">{t('dashboard.ago', { age: shortAge(Date.now() - data!.at) })}</span>
          {:else}<i class="dot" aria-hidden="true"></i>{/if}
          <span class="sr">{freshTip}</span>
        </span>
      {/if}
      {#if onwrite}
        {@render toolbar()}
      {/if}
      {#if !given && href}<a class="go" bind:this={goEl} data-testid="dashboard-open" use:tip={t('dashboard.open')} aria-label={`${t('dashboard.open')} : ${title}`} {href}>↗</a>{/if}
    </header>
    {#if failure}
      <p class="warn" data-testid="dashboard-error">{t('common.error', { msg: failure })}</p>
    {:else if data}
      {#if reading}
        <p class="muted" data-testid="dashboard-reading">{t('common.loading')}</p>
      {/if}
      {#if gone.length}
        <p class="muted gone" data-testid="dashboard-gone" use:tip={goneTip}>{tn('dashboard.goneN', gone.length)}</p>
      {/if}
      {#if full}<BlockBody block={full} {data} />{/if}
    {:else}
      <p class="muted">{t('common.loading')}</p>
    {/if}
    {#if onadd}<button type="button" class="add" data-testid="dashboard-add" onclick={onadd}>{t('dashboard.empty.add')}</button>{/if}
  {/if}
</section>

<style>
  .block {
    position: relative;
    display: flex;
    flex-direction: column;
    height: 100%;
    min-width: 0;
    min-height: 0;
    overflow: hidden;
  }
  header {
    position: relative;
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
    flex: none;
  }
  .bt {
    flex: 1 1 0;
    min-width: 0;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
  }
  .pc,
  .fresh {
    flex: none;
    font-size: var(--t2);
    opacity: 0.8;
    margin: 0;
    white-space: nowrap;
  }
  .fresh {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .dot {
    width: 0.6rem;
    height: 0.6rem;
    border-radius: 50%;
    background: radial-gradient(circle at 35% 30%, color-mix(in srgb, var(--ok) 55%, white), var(--ok));
    box-shadow: 0 0 0 1px color-mix(in srgb, var(--ok) 40%, transparent);
  }
  .late {
    color: var(--bad-ink);
    opacity: 1;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .gone {
    margin: 0;
    font-size: var(--t2);
  }
  .go {
    flex: none;
  }
  /* The gestures take the place of the freshness at hover and focus; at rest they stay reachable by the keyboard, out of the flow. */
  .tb {
    flex: none;
    position: absolute;
    right: 0;
    display: flex;
    gap: var(--s1);
    padding: var(--s1);
    border-radius: 999px;
    background: color-mix(in srgb, var(--accent) 14%, var(--surface));
    border: 1px solid color-mix(in srgb, var(--accent) 45%, transparent);
    box-shadow: 0 1px 3px color-mix(in srgb, var(--accent) 35%, transparent);
    opacity: 0;
    pointer-events: none;
  }
  .block:hover .tb,
  .block:focus-within .tb {
    position: static;
    opacity: 1;
    pointer-events: auto;
  }
  .block:hover .fresh,
  .block:focus-within .fresh {
    display: none;
  }
  /* The bar keeps its place at the end, before the ↗; when the room is short it replaces the pastille, then the title, at hover. */
  .block:hover .tb,
  .block:focus-within .tb {
    margin-left: auto;
  }
  .block:hover header[data-fit='nopc'] .pc,
  .block:focus-within header[data-fit='nopc'] .pc,
  .block:hover header[data-fit='bar'] .pc,
  .block:focus-within header[data-fit='bar'] .pc,
  .block:hover header[data-fit='bar'] .bt,
  .block:focus-within header[data-fit='bar'] .bt {
    display: none;
  }
  header[data-lv='1'] .tb,
  header[data-lv='2'] .tb {
    gap: 0;
  }
  header[data-lv='2'] .tb {
    padding: 0;
  }
  header[data-lv='2'] .tb button {
    width: 16px;
    height: 16px;
  }
  header[data-lv='2'] .tb svg:not(.defs) {
    width: 12px;
    height: 12px;
  }
  .defs {
    position: absolute;
  }
  .tb button {
    appearance: none;
    display: grid;
    place-items: center;
    width: 20px;
    height: 20px;
    min-width: 0;
    min-height: 0;
    padding: 0;
    border: 0;
    border-radius: 50%;
    background: transparent;
    cursor: pointer;
  }
  .tb button:hover:not(:disabled),
  .tb button:focus-visible {
    background: color-mix(in srgb, var(--accent) 28%, transparent);
  }
  .tb button:disabled {
    opacity: 0.3;
    cursor: default;
  }
  .tb svg:not(.defs) {
    width: 14px;
    height: 14px;
  }
  .add {
    flex: none;
    margin-top: var(--s1);
    align-self: flex-start;
  }
</style>
