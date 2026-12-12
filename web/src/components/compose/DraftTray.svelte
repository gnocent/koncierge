<script lang="ts">
  import { menuOuvert } from '../../lib/menu';
  // The camera of the header, on every screen (figure 2): an icon alone, the number of photos beside it when a mail is in progress. A
  // click opens the tray: the mail in progress, and a new mail. It writes nothing by itself.
  import CurveIcon from '../CurveIcon.svelte';
  import { draft } from '../../lib/draft.svelte';
  import { timeOfDay } from '../../lib/format';
  import { clusters } from '../../lib/clusters.svelte';
  import { t, tn } from '../../lib/i18n';
  import { viewPhoto } from '../../lib/photoView';
  import { router } from '../../lib/router.svelte';

  let open = $state(false);
  let root = $state<HTMLDivElement | null>(null);
  let toggle = $state<HTMLButtonElement | null>(null);

  const cur = $derived(draft.current);
  /** The new mail carries the cluster and the date of the screen in view, so that its templates take their photos there; on a screen without one the page asks. */
  const newHref = $derived.by(() => {
    const c = router.route.params.cluster;
    const at = router.num('at');
    return `/courriers?tpl=new${c ? `&cluster=${encodeURIComponent(c)}` : ''}${c && at ? `&at=${at}` : ''}`;
  });
  let said = $state<{ text: string; ok: boolean } | null>(null);
  let busy = $state(false);

  /** The date of the last reading of the cluster in view (`read_at` of its summary, kept when it no longer answers; of every cluster on the home): 0 when none is known, and the screen is then not photographed. */
  const readingAt = (cluster?: string): number => Math.max(0, ...(cluster ? [clusters.byId(cluster)] : clusters.list).map((c) => c?.read_at ?? 0));

  /** The photo of the screen in view, taken now; null for a screen that is not photographed. */
  const view = () => {
    const r = router.route;
    const cluster = r.params.cluster;
    if (!router.num('at') && readingAt(cluster) === 0) return null;
    return viewPhoto({ name: r.name, params: r.params, path: router.path, query: router.query, clusterName: cluster ? (clusters.byId(cluster)?.name ?? cluster) : '', at: router.num('at') ?? readingAt(cluster) });
  };
  const photographed = $derived(open && view() !== null);

  async function take() {
    const body = view();
    if (!body || busy) return;
    if ((draft.current?.pieces ?? []).some((p) => p.title === body.title && p.link === body.link && p.at === body.at)) {
      said = { text: t('compose.photo.twice'), ok: false };
      return;
    }
    busy = true;
    const r = await draft.add(body);
    busy = false;
    if (r.ok) said = { text: t('compose.photo.added'), ok: true };
    else if (r.code === 'too_many_pieces') said = { text: t('compose.photo.tooMany'), ok: false };
    else said = { text: t('compose.photo.failed', { msg: r.msg }), ok: false };
  }

  function outside(e: MouseEvent) {
    if (open && !root?.contains(e.target as Node)) open = false;
  }

  function escape(e: KeyboardEvent) {
    if (e.key !== 'Escape' || !open || menuOuvert()) return;
    e.stopPropagation();
    open = false;
    toggle?.focus();
  }
</script>

<svelte:window onclick={outside} onkeydowncapture={escape} />

<div class="tray" bind:this={root}>
  <button
    type="button"
    class="act cam"
    class:has={draft.count > 0}
    bind:this={toggle}
    aria-expanded={open}
    aria-haspopup="true"
    aria-label={draft.count > 0 ? `${t('compose.header')} · ${tn('compose.header.count', draft.count, { n: draft.count })}` : t('compose.header')}
    title={t('compose.header')}
    data-testid="header-photo-toggle"
    onclick={() => ((open = !open), (said = null))}
  >
    <CurveIcon name="camera" size={20} testid="header-photo-icon" />
    {#if draft.count > 0}<span class="n" data-testid="header-photo-count">{draft.count}</span>{/if}
  </button>
  {#if open}
    <div class="pop" role="group" aria-label={t('compose.header')} data-testid="header-photo-tray">
      {#if photographed}
        <button type="button" class="item" disabled={busy} data-testid="tray-this-view" onclick={take}>
          <CurveIcon name="camera" size={20} testid="tray-picto" />
          <span>
            <b>{t('compose.tray.thisView')}</b>
            <small>{t('compose.tray.thisView.hint')}</small>
          </span>
        </button>
        {#if said}<p class="said" class:bad={!said.ok} role="status" data-testid="tray-said">{said.text}</p>{/if}
      {/if}
      {#if cur}
        <a href={`/courriers?draft=${cur.id}`} data-testid="tray-current" onclick={() => (open = false)}>
          <CurveIcon name="mail" size={20} testid="tray-picto" />
          <span>
            <b>{cur.subject || t('compose.tray.noSubject')}</b>
            <small>{t('compose.tray.current')} · {tn('compose.sheet.photos', draft.count, { n: draft.count })} · {timeOfDay(cur.updated)}</small>
          </span>
        </a>
      {/if}
      <a href={newHref} data-testid="tray-new" onclick={() => (open = false)}>
        <CurveIcon name="note" size={20} testid="tray-picto" />
        <span>
          <b>{t('compose.tray.new')}</b>
          <small>{t('compose.tray.new.hint')}</small>
        </span>
      </a>
    </div>
  {/if}
</div>

<style>
  .tray {
    position: relative;
    display: inline-flex;
    flex: none;
  }
  .cam {
    justify-content: center;
  }
  .n {
    font-size: var(--t1);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .pop {
    position: absolute;
    top: calc(100% + 6px);
    right: 0;
    z-index: 30;
    display: grid;
    gap: var(--s1);
    width: max-content;
    min-width: 20rem;
    max-width: min(26rem, 90vw);
    padding: var(--s1);
    background: var(--surface);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    box-shadow: var(--shadow-3);
  }
  .pop a,
  .pop .item {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    color: var(--text);
    text-decoration: none;
  }
  .pop .item {
    border: 0;
    background: none;
    text-align: left;
    font-family: inherit;
    font-size: inherit;
    font-weight: inherit;
    line-height: inherit;
    cursor: pointer;
  }
  .said {
    margin: 0 var(--s2);
    font-size: var(--t1);
    color: var(--ok);
  }
  .said.bad {
    color: var(--muted);
  }
  .pop a:hover,
  .pop a:focus-visible,
  .pop .item:hover,
  .pop .item:focus-visible {
    background: var(--accent-soft);
  }
  .pop span {
    display: grid;
    min-width: 0;
  }
  .pop b {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 500;
  }
  .pop small {
    color: var(--muted);
    font-size: var(--t1);
  }
</style>
