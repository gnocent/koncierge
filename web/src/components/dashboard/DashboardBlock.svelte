<script lang="ts">
  // One block of the personal dashboard: head (title, cluster pastille in the global board, ↗), description, gestures at hover/focus,
  // and the states (dated, cluster unreachable, object gone, not accessible, read error). Its data is read from the server here, no cache.
  // Two entries: the board (`onwrite` given: gestures, data read) and the proposals of the empty board (`data` and `onadd` given: no gesture, "Add").
  import { untrack } from 'svelte';
  import { dashboardApi, type DashboardBlock, type DashboardBlockData, type DashboardView, type InaccessibleBlock } from '../../lib/api';
  import { describe, titleOf } from '../../lib/dashboardDescribe';
  import { STALE_MS, objectHref } from '../../lib/dashboardPage';
  import { dateTime, timeOfDay } from '../../lib/format';
    import { t, tn } from '../../lib/i18n';
  import { fitMiddle } from '../../lib/fitText';
  import { fitHead } from '../../lib/dashboardFit';
  import { tip } from '../../lib/tip';
  import BlockBody from './BlockBody.svelte';

  let {
    block,
    scope,
    locked = false,
    data: given,
    onwrite,
    onadd,
    onedit,
    tick = 0,
    wall = false,
  }: {
    block: DashboardBlock | InaccessibleBlock;
    /** "global" or a cluster id. */
    scope: string;
    /** The page is writing a gesture: « Remove » waits. */
    locked?: boolean;
    /** Data already in hand (the proposals): nothing is read. */
    data?: DashboardBlockData;
    /** Called with the document a gesture returned; its presence turns the gestures on. */
    onwrite?: (view: DashboardView) => void | Promise<void>;
    /** Shows « Ajouter » and calls it. */
    onadd?: () => void;
    /** Opens the sheet « Edit the block » on this block; its presence shows the button (never on an inaccessible block). */
    onedit?: () => void;
    /** Counts the refreshes asked from outside (the wall): a change reads the data again, the drawing stays. */
    tick?: number;
    /** On the wall, read from afar: the sizes grow with it. */
    wall?: boolean;
  } = $props();

  const uid = $props.id();
  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as never, v) };
  const cluster = $derived(scope === 'global' ? undefined : scope);
  const full = $derived('inaccessible' in block ? undefined : block);
  // What the data depends on: when it changes the block is read again.
  const content = $derived(full ? JSON.stringify([full.id, full.object, full.selection, full.measure, full.reduce, full.window, full.clusters, full.form, full.measure_y, full.measure_size, full.measures]) : '');
  const key = $derived(full ? JSON.stringify([content, tick]) : '');
  let lastContent: string | undefined;

  let read = $state.raw<DashboardBlockData | undefined>(undefined);
  let failure = $state('');
  let busy = $state(false);
  const data = $derived(given ?? read);
  const desc = $derived(full ? describe(full, tr, !!data?.worst) : '');
  // Over too many brokers the parts of a marimekko are the racks, which only its answer says.
  const title = $derived(!full ? '' : full.form === 'marimekko' && !full.title && data?.marimekko?.by === 'rack' ? tr.t('dashboard.marimekko.title.rack') : titleOf(full, tr));

  $effect(() => {
    void key;
    // Only the content key restarts the read: the rest (a new document after a gesture) is read untracked.
    const f = untrack(() => full);
    if (untrack(() => given) || !f) return;
    const ac = new AbortController();
    // Same content, only `tick` moved: the data in hand stays on screen until the new ones arrive (a failed refresh keeps them).
    const c = untrack(() => content);
    const refresh = c === lastContent;
    lastContent = c;
    if (!refresh) {
      read = undefined;
      failure = '';
    }
    dashboardApi.dashboardBlockData(f.id, untrack(() => cluster), ac.signal).then(
      (d) => {
        read = d;
        failure = '';
      },
      (e) => {
        if (!ac.signal.aborted && !refresh) failure = e instanceof Error ? e.message : String(e);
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
    // Not the shorthand: it reads « » under tabular figures, and the title is then measured with the last font of another text.
    const read = () => {
      const g = getComputedStyle(el);
      font = `${g.fontWeight} ${g.fontSize} ${g.fontFamily}`;
    };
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
              <linearGradient id="{uid}-r" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="16" y2="16"><stop offset="0" style="stop-color: color-mix(in srgb, var(--bad) 55%, white)" /><stop offset="1" style="stop-color: var(--bad)" /></linearGradient>
              <linearGradient id="{uid}-e" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="16" y2="16"><stop offset="0" style="stop-color: color-mix(in srgb, var(--accent) 55%, white)" /><stop offset="1" style="stop-color: var(--accent)" /></linearGradient>
              <linearGradient id="{uid}-n" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="16" y2="16"><stop offset="0" style="stop-color: #fde9a8" /><stop offset="1" style="stop-color: #f2b632" /></linearGradient>
            </defs>
          </svg>
          {#if full && onedit}
            <button type="button" data-testid="dashboard-edit" data-block-id={block.id} aria-label={t('dashboard.menu.edit')} use:tip={t('dashboard.menu.edit')} disabled={busy || locked} onclick={onedit}>
              <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M2.5 13.5 3 10 10.5 2.5l2.5 2.5L5.5 12.5Z" fill="url(#{uid}-e)" /><path d="m10.5 2.5 1.2-1.2a1.2 1.2 0 0 1 1.7 0l.8.8a1.2 1.2 0 0 1 0 1.7L13 5Z" fill="url(#{uid}-n)" /><path d="M2.5 13.5 3 10l2.5 2.5Z" fill="#5b4a2a" /></svg>
            </button>
          {/if}
          <button type="button" data-testid="dashboard-remove" aria-label={t('dashboard.gesture.remove')} use:tip={t('dashboard.gesture.remove')} disabled={busy || locked} onclick={() => act(() => dashboardApi.dashboardRemoveBlock(block.id, cluster))}>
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
      {#if full}<BlockBody block={full} {data} {wall} />{/if}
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
    font-variant-numeric: tabular-nums;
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
    font-size: var(--t1);
    color: var(--muted);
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
