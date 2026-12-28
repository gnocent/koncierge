<script lang="ts">
  // The personal dashboard of a cluster (/c/{id}/dashboard) or the global one (/dashboard): header (title, count, Undo) and the grid of 12 columns,
  // each block at the place the server gave it (`layout`).
  import { onMount, tick as nextTick, untrack, type Snippet } from 'svelte';
  import Screen from '../frame/Screen.svelte';
  import DashboardBlock from './DashboardBlock.svelte';
  import DrawDefs from '../group/draw/DrawDefs.svelte';
  import BlockEditor from './BlockEditor.svelte';
  import { ApiError, NOTHING_TO_UNDO, dashboardApi, type DashboardView } from '../../lib/api';
  import { canUndo, live, scopeKey, setCannotUndo, wrote } from '../../lib/dashboard.svelte';
  import { MAX_BLOCKS, NARROW_PX, countText, isStale, placeStyle, wallCell } from '../../lib/dashboardPage';
  import { router } from '../../lib/router.svelte';
  import { t } from '../../lib/i18n';
  import { session } from '../../lib/session.svelte';
  import { isRefused, moveTo, resizeTo, same, stepMove, stepResize, type Bounds, type Cell, type Dir } from '../../lib/dashboardGestures';
  import { dragCell, dragSize, liftShift, moveOffset, passed, sizeOffset, type GridBox } from '../../lib/dashboardDrag';
  import { titleOf } from '../../lib/dashboardDescribe';

  let { scope, screenId, fil, banners }: { scope: string; screenId: string; fil?: { label: string; type?: string; href: string }[]; banners?: Snippet } = $props();
  const where = $derived(scope === 'global' ? t('dashboard.scope.global') : scope);
  const cluster = $derived(scope === 'global' ? undefined : scope);
  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as never, v) };

  let view = $state.raw<DashboardView | null>(null);
  let failure = $state('');
  let busy = $state(false);
  /** Under 900 px: one column, read only. */
  let narrow = $state(typeof matchMedia !== 'undefined' && matchMedia(`(max-width: ${NARROW_PX - 1}px)`).matches);
  onMount(() => {
    const mq = window.matchMedia(`(max-width: ${NARROW_PX - 1}px)`);
    const sync = () => (narrow = mq.matches);
    sync();
    mq.addEventListener('change', sync);
    return () => mq.removeEventListener('change', sync);
  });

  // The wall view (?wall=1, from 900 px): a layer over the screen showing the whole grid on one screen, read only, read again every minute.
  const WALL_REFRESH_MS = 60_000;
  const wallOpen = $derived(router.query.get('wall') === '1' && !narrow && !!view);
  /** True when the wall was opened by the button (one history entry to go back), false when the address came by itself. */
  let viaButton = false;
  let wallBody = $state<HTMLElement>();
  let quitEl = $state<HTMLElement>();
  let wallW = $state(0);
  let wallH = $state(0);
  /** The gap of the wall in px: the computed value of --s2, read from the layer. */
  let wallGap = $state(8);
  /** Counts the minutes of the wall: each one makes the blocks read their data again. */
  let tick = $state(0);
  const wallPx = $derived(wallCell(wallW - 2 * wallGap, wallH - 2 * wallGap, view?.rows ?? 0, wallGap));
  function openWall() {
    viaButton = true;
    router.set({ wall: 1 }, false);
  }
  function quitWall() {
    if (viaButton) history.back();
    else router.set({ wall: null });
  }
  $effect(() => {
    if (!wallOpen) {
      viaButton = false;
      return;
    }
    document.documentElement.style.overflow = 'hidden';
    const id = setInterval(() => {
      tick++;
      read(cluster); // the layout too: a failure keeps the view in hand (read shows an error only while there is no grid)
    }, WALL_REFRESH_MS);
    return () => {
      document.documentElement.style.overflow = '';
      clearInterval(id);
    };
  });
  $effect(() => {
    quitEl?.focus(); // the wall opens with the focus on « Quit »
  });
  $effect(() => {
    void wallW;
    void wallH;
    if (wallBody) wallGap = parseFloat(getComputedStyle(wallBody).rowGap) || 8;
  });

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

  function onWallKey(e: KeyboardEvent) {
    if (!wallOpen) return;
    if (e.key === 'Tab') {
      e.preventDefault();
      quitEl?.focus();
    } else if (e.key === 'Escape') {
      const t = e.target as HTMLElement | null;
      if (t?.closest('input, textarea, select, [contenteditable]')) return; // Escape belongs to the field
      e.preventDefault();
      quitWall();
    }
  }

  /** After a gesture: the document it returned replaces ours, and the shared state is read again. */
  async function written(v: DashboardView) {
    seq++; // a reading still on its way is older than this document
    view = v;
    refusal = null;
    wrote(scopeKey(scope));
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

  /** The input of the gesture rule: the blocks with their sizes (`blocks`) and their cells (`layout`), the inaccessible one included. */
  const cellsOf = (v: DashboardView): Cell[] => v.blocks.map((b, i) => ({ id: b.id, form: b.form, w: b.w, h: b.h, col: v.layout[i].col, row: v.layout[i].row }));
  const boundsOf = (v: DashboardView): Bounds => Object.fromEntries(v.forms.map((f) => [f.name, { min: f.min, max: f.max, default: f.default }]));
  const gesturesOn = $derived(!narrow && !wallOpen);
  const cellLabel = (b: DashboardView['blocks'][number]) =>
    t('dashboard.cell.label', { title: 'inaccessible' in b ? t('dashboard.cell.untitled') : titleOf(b, tr), help: t('dashboard.cell.help') });

  /** The refusal of the last gesture, shown above the grid until the next gesture; null when none. */
  let refusal = $state<'server' | 'rows' | null>(null);

  /** Writes a gesture, puts the view returned, then gives the focus back to `focusId` (null: nowhere); an error reads the board again. */
  async function gesture(call: () => Promise<DashboardView>, focusId: (v: DashboardView) => string | null) {
    if (busy) return; // one gesture at a time
    busy = true;
    refusal = null;
    try {
      const v = await call();
      await written(v);
      preview = null; // the view of the server takes the place of the preview
      const id = focusId(v);
      if (id) {
        await nextTick();
        document.querySelector<HTMLElement>(`[data-testid="dashboard-cell"][data-block="${CSS.escape(id)}"]`)?.focus();
      }
    } catch {
      refusal = 'server';
      preview = null;
      read(cluster);
    } finally {
      busy = false;
    }
  }

  /** The preview of a gesture: id -> cell, for every block (the neighbours pushed included); null outside a gesture and until the view of the server is put. */
  let preview = $state.raw<Record<string, { col: number; row: number; w: number; h: number }> | null>(null);
  /** The gesture on screen (reactive part): the block, its offset under the pointer, the pointer. Null until the 5 px threshold is passed. */
  let lift = $state.raw<{ id: string; kind: 'move' | 'size'; dx: number; dy: number; x: number; y: number; w: number; h: number; refused: boolean } | null>(null);
  let gridEl = $state<HTMLElement>();
  let gridW = $state(0);
  /** The pointer gesture in progress (mechanics, not rendered). */
  /** `off`: the pointer's offset in the block at the press (px); `out`: the last layout the rule accepted; `to`: the block's cell in it; `refused`: the pointer is now on a cell the rule refuses; `x`, `y`: the last pointer. */
  type Grab = { kind: 'move' | 'size'; id: string; pid: number; el: HTMLElement; x0: number; y0: number; x: number; y: number; off: { x: number; y: number }; active: boolean; from: Cell; cells: Cell[]; out: Cell[]; to: Cell; refused: boolean };
  let grab: Grab | null = null;

  const placed = (c: { col: number; row: number; w: number; h: number }) => `grid-column:${c.col + 1} / span ${c.w};grid-row:${c.row + 1} / span ${c.h}`;
  /** The grid area of block `i`: its preview during a gesture (the dragged block stays at its start and follows the pointer), else the place of the server. */
  function cellStyle(i: number, id: string): string {
    const p = preview?.[id];
    const own = lift?.id === id && lift.kind === 'move';
    const base = p && !own ? placed(p) : placeStyle(view!, i);
    return own ? `${base};transform:translate(${lift!.dx}px,${lift!.dy}px)` : base;
  }

  /** The grid on screen as it is now (read at each move: a scroll changes it). */
  function gridBox(): GridBox {
    const r = gridEl!.getBoundingClientRect();
    return { left: r.left, top: r.top, width: r.width, gap: parseFloat(getComputedStyle(gridEl!).columnGap) || 0 };
  }

  /** Starts a pointer gesture on block `id` (nothing happens until the pointer has travelled DRAG_PX). */
  function begin(e: PointerEvent, id: string, el: HTMLElement, kind: 'move' | 'size' = 'move') {
    if (!gesturesOn || busy || grab || !view || e.button !== 0 || e.pointerType === 'touch') return;
    if (kind === 'move' && (e.target as Element).closest('a, button, [data-testid="dashboard-handle"]')) return;
    refusal = null;
    const cells = cellsOf(view);
    const from = cells.find((c) => c.id === id);
    if (!from || !gridEl) return;
    const p = { x: e.clientX, y: e.clientY };
    const off = kind === 'move' ? moveOffset(gridBox(), p, from) : sizeOffset(gridBox(), p, from);
    grab = { kind, id, pid: e.pointerId, el, x0: p.x, y0: p.y, x: p.x, y: p.y, off, active: false, from, cells, out: cells, to: from, refused: false };
    window.addEventListener('pointermove', onGrabMove);
    window.addEventListener('scroll', onGrabScroll, true); // the grid moves under a still pointer
    window.addEventListener('pointerup', onGrabUp);
    window.addEventListener('pointercancel', onGrabCancel);
    window.addEventListener('keydown', onGrabKey, true);
  }

  function onGrabMove(e: PointerEvent) {
    const g = grab;
    if (!g || e.pointerId !== g.pid || !gridEl) return;
    g.x = e.clientX;
    g.y = e.clientY;
    if (!g.active) {
      if (!passed(g.x0, g.y0, g.x, g.y)) return; // a click stays a click
      g.active = true;
      try {
        g.el.setPointerCapture(g.pid);
      } catch {
        /* the pointer is gone */
      }
      document.body.style.userSelect = 'none';
      getSelection()?.removeAllRanges();
    }
    follow(g);
  }
  const onGrabScroll = () => {
    if (grab?.active && gridEl) follow(grab);
  };

  /** Puts the gesture where the pointer is in the grid as it is now; the rule's last accepted layout is kept when the new place is refused. */
  function follow(g: Grab) {
    const box = gridBox();
    const p = { x: g.x, y: g.y };
    let out;
    if (g.kind === 'move') {
      const c = dragCell(box, p, g.off, g.from);
      out = moveTo(g.cells, g.id, c.col, c.row);
    } else {
      if (!view) return;
      const bounds = boundsOf(view);
      if (!bounds[g.from.form]) return;
      const z = dragSize(box, p, g.off, g.from.col, g.from.row, bounds[g.from.form]);
      out = resizeTo(g.cells, bounds, g.id, z.w, z.h);
    }
    g.refused = isRefused(out);
    if (!isRefused(out)) {
      g.out = out;
      g.to = out.find((o) => o.id === g.id) ?? g.to;
      preview = Object.fromEntries(out.map((o) => [o.id, { col: o.col, row: o.row, w: o.w, h: o.h }]));
    }
    const sh = liftShift(box, p, g.off, g.from);
    lift = { id: g.id, kind: g.kind, dx: sh.x, dy: sh.y, x: p.x, y: p.y, w: g.to.w, h: g.to.h, refused: g.refused };
  }

  /** Ends the gesture; returns the gesture if it was a real one (threshold passed), else null (a click). */
  function endGrab(): Grab | null {
    const g = grab;
    grab = null;
    window.removeEventListener('pointermove', onGrabMove);
    window.removeEventListener('scroll', onGrabScroll, true);
    window.removeEventListener('pointerup', onGrabUp);
    window.removeEventListener('pointercancel', onGrabCancel);
    window.removeEventListener('keydown', onGrabKey, true);
    if (!g?.active) return null;
    document.body.style.userSelect = '';
    try {
      g.el.releasePointerCapture(g.pid);
    } catch {
      /* already released */
    }
    lift = null;
    const swallow = (ev: Event) => {
      ev.stopPropagation();
      ev.preventDefault();
    };
    window.addEventListener('click', swallow, true); // the click that follows a drag opens nothing
    setTimeout(() => window.removeEventListener('click', swallow, true), 0);
    return g;
  }

  function cancelGrab() {
    if (endGrab()) preview = null;
  }
  const onGrabCancel = () => cancelGrab();
  function onGrabKey(e: KeyboardEvent) {
    if (e.key !== 'Escape') return;
    e.preventDefault();
    e.stopPropagation();
    cancelGrab();
  }

  function onGrabUp(e: PointerEvent) {
    if (!grab || e.pointerId !== grab.pid) return;
    const g = endGrab();
    if (!g) return;
    const { id, to } = g;
    if (g.refused) {
      preview = null;
      refusal = 'rows';
    } else if (same(g.out, g.cells)) {
      preview = null; // the rule gives back the layout it started from: nothing to write
    } else if (g.kind === 'move') {
      void gesture(() => dashboardApi.dashboardMoveBlockTo(id, to.col, to.row, cluster), () => id);
    } else {
      void gesture(() => dashboardApi.dashboardResizeBlock(id, to.w, to.h, cluster), () => id);
    }
  }

  onMount(() => () => cancelGrab());

  function onCellKey(e: KeyboardEvent, id: string) {
    if (e.target !== e.currentTarget || !view || busy || grab) return;
    const v = view;
    const dirs: Record<string, Dir> = { ArrowLeft: 'left', ArrowRight: 'right', ArrowUp: 'up', ArrowDown: 'down' };
    const dir = dirs[e.key];
    if (dir || e.key === 'Delete') refusal = null;
    if (dir) {
      e.preventDefault();
      const cells = cellsOf(v);
      const bounds = boundsOf(v);
      if (e.shiftKey) {
        const s = stepResize(cells, bounds, id, dir);
        if (s && 'refuse' in s) refusal = 'rows';
        else if (s) void gesture(() => dashboardApi.dashboardResizeBlock(id, s.w, s.h, cluster), () => id);
      } else {
        const p = stepMove(cells, id, dir);
        if (p && 'refuse' in p) refusal = 'rows';
        else if (p) void gesture(() => dashboardApi.dashboardMoveBlockTo(id, p.col, p.row, cluster), () => id);
      }
    } else if (e.key === 'Delete') {
      e.preventDefault();
      const order = cellsOf(v).sort((a, b) => a.row - b.row || a.col - b.col).map((c) => c.id); // reading order
      const at = order.indexOf(id);
      const next = order[at + 1] ?? order[at - 1] ?? null;
      void gesture(() => dashboardApi.dashboardRemoveBlock(id, cluster), () => next);
    }
  }

  // The sheet « Add a block »: the choices live in the sheet; a refusal of the server is raised toward it, which keeps them.
  let sheetOpen = $state(false);
  let addEl = $state<HTMLElement>();
  const full = $derived((view?.blocks.length ?? 0) >= MAX_BLOCKS);
  const canAdd = $derived(!narrow && !wallOpen);
  async function saveBlock(b: Parameters<typeof dashboardApi.dashboardPutBlock>[0]) {
    await written(await dashboardApi.dashboardPutBlock(b, cluster));
    await closeSheet();
  }
  // The sheet « Edit the block »: the block as it was when the button was pressed; the same sheet, pre-filled.
  let editBlock = $state.raw<import('../../lib/api').DashboardBlock>();
  async function closeSheet() {
    const edited = editBlock;
    sheetOpen = false;
    editBlock = undefined;
    await nextTick();
    const own = edited ? [...document.querySelectorAll<HTMLElement>('[data-testid="dashboard-edit"]')].find((e) => e.dataset.blockId === edited.id) : undefined;
    (own ?? addEl)?.focus();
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
    refusal = null;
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

<!-- The wall layer lives in the page, so `inert` on the rest of the page is not possible (it would reach the layer): the focus is kept on « Quit » instead (lot C, deviation). -->
<svelte:window onkeydown={onWallKey} />

<!-- Once for the board, the wall and the preview of the sheet. -->
<DrawDefs />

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
      {#if narrow}
        <span class="muted" data-testid="dashboard-readonly">{t('dashboard.readonly')}</span>
      {:else}
        {#if canAdd}
          <button type="button" data-testid="dashboard-add-block" bind:this={addEl} disabled={full} aria-describedby={full ? 'dashboard-add-why' : undefined} onclick={() => (sheetOpen = true)}>{t('dashboard.menu.add')}</button>
          {#if full}<span class="muted" id="dashboard-add-why" data-testid="dashboard-add-why">{t('dashboard.menu.full', { n: view.blocks.length, max: MAX_BLOCKS })}</span>{/if}
        {/if}
        <button type="button" data-testid="dashboard-undo" disabled={busy || !canUndo(scopeKey(scope))} onclick={undo}>{t('dashboard.undo')}</button>
        {#if view.blocks.length > 0}<button type="button" data-testid="dashboard-wall" onclick={openWall}>{t('dashboard.wall')}</button>{/if}
      {/if}
    </div>
    {#if !narrow && !wallOpen}
      <p class="refusal" data-testid="dashboard-refusal" role="status">{refusal ? t(`dashboard.refusal.${refusal}`) : ''}</p>
    {/if}
    {#if view.blocks.length === 0}
      <div data-testid="dashboard-empty">
        {#if cluster && view.proposal?.length}
          <p class="muted">{t('dashboard.empty')}</p>
          <div class="props">
            {#each view.proposal as p (p.block.id)}
              <div class="prop" data-testid="dashboard-proposal" style="--rows: {(view.forms.find((f) => f.name === p.block.form)?.default.h ?? p.block.h)}">
                <DashboardBlock block={p.block} {scope} data={p.data} onadd={narrow ? undefined : () => add(p.block)} />
              </div>
            {/each}
          </div>
        {/if}
        {#if session.info?.assistant?.panel}<p class="muted" data-testid="dashboard-hint">{t('dashboard.empty.say')} <b>{t('dashboard.empty.example')}</b></p>{/if}
      </div>
    {/if}
    {#if !wallOpen}
    <div class="dash-wrap" bind:clientWidth={gridW}>
    <div class="dash-grid" class:narrow data-testid="dashboard-grid" bind:this={gridEl}>
      {#each view.blocks as block, i (block.id)}
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -- the cell is a keyboard-operable group (arrows, Shift + arrows, Delete); the role is set with it -->
        <div
          data-testid="dashboard-cell"
          data-block={block.id}
          role={gesturesOn ? 'group' : undefined}
          tabindex={gesturesOn ? 0 : undefined}
          aria-label={gesturesOn ? cellLabel(block) : undefined}
          aria-keyshortcuts={gesturesOn ? 'ArrowUp ArrowDown ArrowLeft ArrowRight Shift+ArrowUp Shift+ArrowDown Shift+ArrowLeft Shift+ArrowRight Delete' : undefined}
          onkeydown={gesturesOn ? (e) => onCellKey(e, block.id) : undefined}
          onpointerdown={gesturesOn ? (e) => begin(e, block.id, e.currentTarget) : undefined}
          ondragstart={gesturesOn ? (e) => e.preventDefault() : undefined}
          class:lifted={lift?.id === block.id && lift.kind === 'move'}
          data-live={lit?.block === block.id ? '1' : undefined}
          class:live-a={lit?.block === block.id && lit.n % 2 === 0}
          class:live-b={lit?.block === block.id && lit.n % 2 === 1}
          onanimationend={(e) => {
            if (e.target === e.currentTarget && lit?.block === block.id) lit = null;
          }}
          style={narrow ? `--h:${block.h}` : cellStyle(i, block.id)}
        >
          <DashboardBlock {block} {scope} locked={busy} onwrite={narrow ? undefined : written} onedit={narrow || !canAdd || 'inaccessible' in block ? undefined : () => (editBlock = block)} />
          {#if gesturesOn && !('inaccessible' in block)}
            <span
              class="handle"
              class:on={lift?.id === block.id && lift.kind === 'size'}
              data-testid="dashboard-handle"
              aria-hidden="true"
              onpointerdown={(e) => {
                const cell = e.currentTarget.closest<HTMLElement>('[data-testid="dashboard-cell"]');
                if (cell) begin(e, block.id, cell, 'size');
              }}
            ></span>
          {/if}
        </div>
      {/each}
      {#if lift?.kind === 'move' && preview?.[lift.id]}
        <span class="ghost" data-testid="dashboard-ghost" data-refused={lift.refused ? 'true' : undefined} aria-hidden="true" style={placed(preview[lift.id])}></span>
      {/if}
    </div>
    </div>
    {/if}
  {/if}
</Screen>

{#if lift?.kind === 'size'}
  <span class="size-tip" data-testid="dashboard-size" data-refused={lift.refused ? 'true' : undefined} style="left:{lift.x + 16}px;top:{lift.y + 16}px">{lift.w} × {lift.h}</span>
{/if}

{#if (sheetOpen || editBlock) && view && canAdd}
  <BlockEditor {scope} {cluster} {view} block={editBlock} cell={gridW > 0 ? (gridW - 11 * 8) / 12 : undefined} onsave={saveBlock} onclose={closeSheet} />
{/if}

{#if wallOpen && view}
  <div class="wall" data-testid="dashboard-wall-view">
    <div class="wall-head" data-testid="dashboard-wall-head">
      <span>{t('dashboard.title', { scope: where })}</span>
      <button type="button" class="wall-quit" data-testid="dashboard-wall-quit" bind:this={quitEl} onclick={quitWall}>{t('dashboard.wall.quit')}</button>
    </div>
    <div class="wall-body" bind:this={wallBody} bind:clientWidth={wallW} bind:clientHeight={wallH}>
      {#if view.blocks.length === 0}
        <p class="muted" data-testid="dashboard-wall-empty">{t('dashboard.wall.empty')}</p>
      {:else if wallPx > 0}
        <div
          class="wall-grid"
          style="grid-template-columns: repeat(12, {wallPx}px); grid-auto-rows: {wallPx}px; gap: {wallGap}px; width: {12 * wallPx + 11 * wallGap}px"
        >
          {#each view.blocks as block, i (block.id)}
            <div data-testid="dashboard-wall-cell" style={placeStyle(view, i)}>
              <DashboardBlock {block} {scope} {tick} wall />
            </div>
          {/each}
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .dash-head {
    display: flex;
    align-items: center;
    gap: var(--s3);
    margin-bottom: var(--s2);
  }
  .refusal {
    margin: 0 0 var(--s2);
    color: var(--bad);
    font-size: var(--t1);
  }
  .refusal:empty {
    display: none;
  }
  .wall {
    position: fixed;
    inset: 0;
    z-index: 40;
    display: flex;
    flex-direction: column;
    background: var(--bg);
    overflow: hidden;
  }
  .wall-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
    padding: var(--s1) var(--s2);
    font-size: var(--t2);
  }
  .wall-quit {
    font-size: var(--t1);
    opacity: 0.7;
  }
  .wall-body {
    flex: 1;
    min-height: 0;
    display: flex;
    justify-content: center;
    align-items: flex-start;
    gap: var(--s2);
    padding: var(--s2);
    overflow: hidden;
  }
  .wall-grid {
    display: grid;
    flex: none;
  }
  .wall-grid > div {
    min-width: 0;
    overflow: hidden;
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--surface);
    padding: var(--s1) var(--s2);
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
    border: 1.5px dashed var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    padding: var(--s3);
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
  /* Under 900 px: one column in reading order, each cell the full width and its rows high (a quarter of the width a row, at most 120 px). */
  .dash-grid.narrow {
    grid-template-columns: 1fr;
    grid-auto-rows: auto;
  }
  .dash-grid.narrow > div {
    height: calc(min(var(--h), 4) * min(25cqw, 120px));
  }
  .dash-grid > div:focus-visible {
    outline: 2px solid var(--accent-ring);
    outline-offset: -2px;
  }
  .dash-grid > div {
    position: relative;
    min-width: 0;
    overflow: hidden;
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--surface);
    padding: var(--s3);
  }
  /* The block under the pointer: lifted by a soft shadow, above its neighbours. */
  .dash-grid > div.lifted {
    z-index: 5;
    box-shadow: var(--shadow-3);
  }
  /* The arrival cell of the dragged block: a dashed frame (not a div, so the rule above does not dress it). */
  .ghost {
    border: 1.5px dashed var(--accent);
    border-radius: var(--r1);
    pointer-events: none;
  }
  /* The rule refuses the place under the pointer: the frame stays on the last accepted one, in the refusal colour. */
  .ghost[data-refused='true'] {
    border-color: var(--bad);
  }
  /* The corner handle of a cell: shown on hover and focus of the cell, a soft diagonal gradient (no flat fill). */
  .handle {
    position: absolute;
    right: 0;
    bottom: 0;
    width: var(--s4);
    height: var(--s4);
    border-bottom-right-radius: var(--r1);
    background: linear-gradient(135deg, transparent 40%, color-mix(in srgb, var(--accent) 75%, transparent));
    cursor: nwse-resize;
    opacity: 0;
    touch-action: none;
  }
  .dash-grid > div:hover .handle,
  .dash-grid > div:focus-within .handle,
  .handle.on {
    opacity: 1;
  }
  .size-tip {
    position: fixed;
    z-index: 50;
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: linear-gradient(180deg, var(--panel), color-mix(in srgb, var(--panel) 88%, var(--accent)));
    box-shadow: var(--shadow);
    pointer-events: none;
  }
  .size-tip[data-refused='true'] {
    border: 1.5px dashed var(--bad);
    color: var(--bad);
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
