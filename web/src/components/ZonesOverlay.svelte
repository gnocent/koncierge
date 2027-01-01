<script lang="ts">
  // The overlay of the zones (?zones=1, v33.1): over the real screen, an outline and a badge for each zone of the register that a selector
  // finds, coloured by what becomes of it in the v34. It never takes the pointer outside the badges, the card and the panel.
  import { PANEL, onEscape } from '../lib/keys';
  import { onMount, tick } from 'svelte';
  import { router } from '../lib/router.svelte';
  import { t, type Key } from '../lib/i18n';
  import { allZones, zoneLabel } from '../lib/zones';
  import { zonesMode } from '../lib/zones/mode.svelte';
  import { api, ApiError, type ZoneLabel } from '../lib/api';
  import ZoneCard from './ZoneCard.svelte';
  import type { Zone, ZoneState } from '../lib/zones/types';

  type Box = { key: string; zone: Zone; x: number; y: number; w: number; h: number; shift: number };

  const STATES: ZoneState[] = ['garde', 'deplacee', 'evolue', 'fusion', 'nouvelle'];
  const MAX_PER_ZONE = 20;

  let boxes = $state<Box[]>([]);
  let found = $state<Zone[]>([]);
  let hidden = $state(false);
  let listOpen = $state(false);
  let openKey = $state<string | null>(null);
  let root: HTMLElement | undefined = $state();
  // The labels of the user, by zone id; read-only when the server refuses them (403: not a super administrator).
  let labels = $state<Record<string, ZoneLabel>>({});
  let readonly = $state(false);
  let onlyUnlabelled = $state(false);
  let copied = $state<'' | 'ok' | 'by'>('');
  let copyText = $state('');

  const counts = $derived(STATES.map((s) => [s, found.filter((z) => z.state === s).length] as const).filter(([, n]) => n > 0));
  const missing = $derived(allZones.filter((z) => z.sel.length > 0 && !zonesMode.seen.includes(z.id)));
  const card = $derived(boxes.find((b) => b.key === openKey));
  const shown = $derived(onlyUnlabelled ? boxes.filter((b) => !labels[b.zone.id]) : boxes);
  const labelled = $derived(found.filter((z) => labels[z.id]).length);
  // The colour of a zone: the state chosen by the user when there is one, else the one of the register.
  const colour = (z: Zone): ZoneState => labels[z.id]?.state ?? z.state;

  async function copy() {
    copyText = JSON.stringify(labels, null, 2);
    try {
      await navigator.clipboard.writeText(copyText);
      copied = 'ok';
    } catch {
      copied = 'by';
    }
  }

  function visible(el: Element, r: DOMRect): boolean {
    if (r.width < 2 || r.height < 2) return false;
    if (r.bottom < 0 || r.right < 0 || r.top > innerHeight || r.left > innerWidth) return false;
    return (el as HTMLElement).checkVisibility?.() ?? true;
  }

  function measure() {
    const out: Box[] = [];
    const ids = new Set<string>();
    const seenAt = new Map<string, number>();
    for (const zone of allZones) {
      let n = 0;
      for (const sel of zone.sel) {
        let els: Element[] = [];
        try {
          els = [...document.querySelectorAll(sel)];
        } catch {
          continue; // a selector the browser does not read: the zone is not found
        }
        for (const el of els) {
          if (root?.contains(el) || n >= MAX_PER_ZONE) continue;
          const r = el.getBoundingClientRect();
          if (!visible(el, r)) continue;
          const at = `${Math.round(r.left)},${Math.round(r.top)}`;
          const shift = seenAt.get(at) ?? 0;
          seenAt.set(at, shift + 1);
          out.push({ key: `${zone.id}#${n}`, zone, x: r.left, y: r.top, w: r.width, h: r.height, shift });
          n++;
        }
      }
      if (n > 0) ids.add(zone.id);
    }
    boxes = out;
    found = allZones.filter((z) => ids.has(z.id));
    zonesMode.see([...ids]);
  }

  // One measure per frame at most for the scroll and the resizing; the observer of the page at most once in 500 ms.
  let frame = 0;
  function soon() {
    if (frame) return;
    frame = requestAnimationFrame(() => {
      frame = 0;
      measure();
    });
  }
  let last = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  function throttled() {
    const wait = 500 - (Date.now() - last);
    if (wait <= 0) {
      last = Date.now();
      soon();
    } else if (!timer) {
      timer = setTimeout(() => {
        timer = undefined;
        last = Date.now();
        soon();
      }, wait);
    }
  }

  onMount(() => {
    api.zoneLabels().then(
      (l) => (labels = l),
      (e) => {
        // 403, or 404 when the route is hidden from an account that is not a super administrator
        if (e instanceof ApiError && (e.status === 403 || e.status === 404)) readonly = true;
      },
    );
    const unheard = onEscape(PANEL, () => {
      if (openKey === null) return false;
      openKey = null;
      return true;
    });
    const obs = new MutationObserver((records) => {
      if (records.every((m) => root && (root === m.target || root.contains(m.target)))) return;
      throttled();
    });
    obs.observe(document.body, { childList: true, subtree: true, attributes: true, characterData: true });
    addEventListener('scroll', soon, true);
    addEventListener('resize', soon);
    soon();
    return () => {
      obs.disconnect();
      unheard();
      removeEventListener('scroll', soon, true);
      removeEventListener('resize', soon);
      if (frame) cancelAnimationFrame(frame);
      clearTimeout(timer);
    };
  });

  // A navigation: the new screen is drawn a moment later, the observer then follows.
  $effect(() => {
    void router.path;
    void router.search;
    openKey = null;
    tick().then(soon);
  });

  const stateName = (s: ZoneState) => t(`zones.state.${s}` as Key);
</script>

<div class="zones" bind:this={root} data-testid="zones-overlay" data-zones-root>
  {#each shown as b (b.key)}
    <div class="outline {colour(b.zone)}" style="left:{b.x}px;top:{b.y}px;width:{b.w}px;height:{b.h}px" data-testid="zone-outline" data-zone={b.zone.id}></div>
  {/each}
  {#if !hidden}
    {#each shown as b (b.key)}
      <button
        class="badge {colour(b.zone)}"
        class:mine={labels[b.zone.id]}
        style="left:{Math.max(0, b.x)}px;top:{Math.max(0, b.y) + b.shift * 20}px"
        aria-expanded={openKey === b.key}
        onclick={() => (openKey = openKey === b.key ? null : b.key)}
        data-testid="zone-badge"
        data-mine={labels[b.zone.id] ? '1' : undefined}
        data-zone={b.zone.id}>{labels[b.zone.id] ? '● ' : ''}{b.zone.id} → {zoneLabel(b.zone)}</button>
    {/each}
  {/if}
  {#if card}
    <div class="card" style="left:{Math.min(Math.max(0, card.x), innerWidth - 340)}px;top:{Math.max(8, Math.min(Math.max(0, card.y) + 24 + card.shift * 20, innerHeight - 480))}px" data-testid="zone-card">
      {#key card.zone.id}
        <ZoneCard
          zone={card.zone}
          label={labels[card.zone.id]}
          {readonly}
          onclose={() => (openKey = null)}
          onsaved={(l) => {
            const { [card.zone.id]: _, ...rest } = labels;
            labels = l ? { ...rest, [card.zone.id]: l } : rest;
          }}
          onreadonly={() => (readonly = true)} />
      {/key}
    </div>
  {/if}
  <aside class="panel" data-testid="zones-panel">
    <strong>{t('zones.panel.title')}</strong>
    {#if counts.length}
      <ul class="counts">
        {#each counts as [s, n] (s)}<li><span class="dot {s}"></span>{stateName(s)}&nbsp;: {n}</li>{/each}
      </ul>
    {:else}
      <p class="muted">{t('zones.panel.none')}</p>
    {/if}
    <p class="muted" data-testid="zones-labelled">{t('zones.panel.labelled', { n: labelled, total: found.length })}</p>
    <label class="only"><input type="checkbox" bind:checked={onlyUnlabelled} data-testid="zones-only-unlabelled" /> {t('zones.panel.onlyUnlabelled')}</label>
    <div class="row">
      <button onclick={copy} data-testid="zones-copy">{t('zones.panel.copy')}</button>
    </div>
    {#if copied === 'ok'}<p class="muted" data-testid="zones-copied">{t('zones.panel.copied')}</p>{/if}
    {#if copied === 'by'}
      <p class="muted">{t('zones.panel.copyBy')}</p>
      <textarea readonly rows="4" value={copyText} onfocus={(e) => e.currentTarget.select()} data-testid="zones-copy-text"></textarea>
    {/if}
    <div class="row">
      <button onclick={() => (hidden = !hidden)} data-testid="zones-hide">{t(hidden ? 'zones.panel.show' : 'zones.panel.hide')}</button>
      <button onclick={() => zonesMode.set(false)} data-testid="zones-off">{t('zones.panel.off')}</button>
    </div>
    <button class="fold" aria-expanded={listOpen} onclick={() => (listOpen = !listOpen)} data-testid="zones-missing">{t('zones.panel.missing', { n: missing.length })}</button>
    {#if listOpen}
      <ul class="missing">
        {#each missing as z (z.id)}<li>{z.id} · {z.name}</li>{/each}
      </ul>
    {/if}
  </aside>
</div>

<style>
  .zones {
    position: fixed;
    inset: 0;
    z-index: 900;
    pointer-events: none;
    --z-garde: #7a8394;
    --z-deplacee: #2563eb;
    --z-evolue: #e8590c;
    --z-fusion: #7c3aed;
    --z-nouvelle: #1c7a52;
  }
  .outline {
    position: fixed;
    box-sizing: border-box;
    border: 2px dashed var(--c);
    pointer-events: none;
  }
  .garde { --c: var(--z-garde); }
  .deplacee { --c: var(--z-deplacee); }
  .evolue { --c: var(--z-evolue); }
  .fusion { --c: var(--z-fusion); }
  .nouvelle { --c: var(--z-nouvelle); }
  .badge {
    position: fixed;
    pointer-events: auto;
    max-width: 420px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 0.7rem;
    line-height: 1.2;
    padding: 1px 6px;
    border: 0;
    border-radius: 0 0 4px 0;
    background: var(--c);
    color: #fff;
    cursor: pointer;
  }
  .card {
    position: fixed;
    pointer-events: auto;
    width: 330px;
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--border-strong);
    border-radius: 6px;
    box-shadow: 0 6px 24px rgb(0 0 0 / 25%);
    padding: 0.5rem 0.7rem;
    font-size: 0.82rem;
    max-height: calc(100vh - 16px);
    overflow: auto;
  }
  .only {
    display: block;
    margin: 0.3rem 0;
  }
  .panel textarea {
    width: 100%;
    box-sizing: border-box;
    font-size: 0.7rem;
  }
  .badge.mine {
    box-shadow: 0 0 0 2px var(--surface), 0 0 0 4px var(--c);
    font-weight: 600;
  }
  .panel {
    position: fixed;
    right: 0.75rem;
    bottom: 0.75rem;
    pointer-events: auto;
    max-width: 280px;
    max-height: 60vh;
    overflow: auto;
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--border-strong);
    border-radius: 6px;
    box-shadow: 0 6px 24px rgb(0 0 0 / 25%);
    padding: 0.5rem 0.7rem;
    font-size: 0.8rem;
  }
  .counts,
  .missing {
    list-style: none;
    margin: 0.3rem 0;
    padding: 0;
  }
  .missing {
    font-size: 0.74rem;
  }
  .row {
    display: flex;
    gap: 0.4rem;
    flex-wrap: wrap;
    margin: 0.3rem 0;
  }
  .fold {
    display: block;
    border: 0;
    background: none;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font-size: 0.78rem;
  }
  .muted {
    color: var(--muted);
    margin: 0.3rem 0;
  }
</style>
