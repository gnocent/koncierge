<script lang="ts">
  // The bar of the five domains, in line 1 of the frame: each one opens the first screen of its menu and keeps the date and the window.
  // The alerts under way and the requests that wait are counted on Exploitation. Out of a cluster there is no bar.
  import CurveIcon from '../CurveIcon.svelte';
  import { t, type Key } from '../../lib/i18n';
  import { entryHref } from '../../lib/links';
  import { tip } from '../../lib/tip';
  import type { Picto } from '../../lib/pictos';
  import { domaines, menuOf, type Domaine, type Offre } from '../../lib/tree';
  import { api } from '../../lib/api';

  let {
    cluster,
    courant,
    offre = {},
    alertCount = 0,
    pending = 0,
  }: {
    /** The cluster in view; without one the bar is not drawn. */
    cluster?: string;
    /** The domain of the screen in view. */
    courant?: Domaine;
    offre?: Offre;
    alertCount?: number;
    pending?: number;
  } = $props();

  const PICTOS: Partial<Record<Domaine, Picto>> = { physique: 'broker', donnees: 'cylinder', consommation: 'people', exploitation: 'bell', organisation: 'shield' };
  const five = domaines.filter((d) => d !== 'hors');

  // Données opens on Familles, unless the cluster has no family worth the name: none gathers two topics or more (then it opens on Topics).
  let grouped = $state<Record<string, boolean>>({});
  // One request of the families a cluster: the families are drawn from the names of the topics, so a right answer is final.
  // A failure (a cluster not read yet answers 503) is tried again 4 s later, until the first right answer.
  $effect(() => {
    const c = cluster;
    if (!c) return;
    const ctl = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const ask = () =>
      api
        .families(c, { sort: 'topics', desc: true, limit: 1, offset: 0 }, ctl.signal)
        .then((p) => {
          grouped[c] = (p.items?.[0]?.topics ?? 0) >= 2;
        })
        .catch(() => {
          if (!ctl.signal.aborted) timer = setTimeout(ask, 4_000);
        });
    ask();
    return () => {
      ctl.abort();
      clearTimeout(timer);
    };
  });

  function address(d: Domaine): string | undefined {
    const menu = menuOf(d, offre);
    const first = d === 'donnees' && cluster && grouped[cluster] === false ? (menu.find((e) => e.id === 'topics') ?? menu[0]) : menu[0];
    // The display and the measure of the lists (`as`, `by`) cross the domains, as they crossed the flat tabs of the v33.
    return first ? entryHref(first, cluster ?? '', true) : undefined;
  }
</script>

{#if cluster}
  <nav class="domains" aria-label={t('frame.domains.label')}>
    {#each five as d (d)}
      <a href={address(d)} class:active={d === courant} aria-current={d === courant ? 'true' : undefined} data-testid={`dom-${d}`} use:tip={t(`frame.dom.${d}` as Key)}>
        <CurveIcon name={PICTOS[d] ?? 'cluster'} size={16} testid="dom-picto" />
        <span class="lbl">{t(`frame.dom.${d}` as Key)}</span>
        {#if d === 'exploitation'}
          {#if alertCount}<span class="nb" use:tip={t('tab.alerts.count')} data-testid="dom-alerts-count">{alertCount}</span>{/if}
          {#if pending}<span class="nb" use:tip={t('approval.tab.count')} data-testid="dom-approvals-count">{pending}</span>{/if}
        {/if}
      </a>
    {/each}
  </nav>
{/if}

<style>
  /* The words of the domains are never cut: the bar keeps its width on a window of 1240 px and more. */
  .domains {
    display: flex;
    align-items: center;
    gap: var(--s1);
    flex: none;
    overflow-x: auto;
    scrollbar-width: none;
  }
  /* On a narrower window the domains are their pictograms, the word goes to the bubble and to the readers of screens; the bar then gives way
     before the rest and scrolls in itself, never the page: three pictograms at least. */
  @media (max-width: 1239px) {
    .domains {
      flex: 0 1 auto;
      min-width: 96px;
    }
    /* Pictograms alone: the line goes under the chosen one. */
    a.active {
      box-shadow: inset 0 -2px 0 var(--accent);
    }
    a .lbl {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
    a {
      position: relative;
    }
  }
  .domains::-webkit-scrollbar {
    display: none;
  }
  a {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    color: var(--muted);
    font-size: var(--t3);
    font-weight: 500;
    white-space: nowrap;
  }
  a:hover {
    color: var(--text);
    background: var(--row-hover);
    text-decoration: none;
  }
  a.active {
    color: var(--accent);
    background: var(--accent-soft);
    font-weight: 600;
  }
  /* The chosen domain is underlined as well as tinted: the tint alone is faint.
     The pictogram and the counts are not underlined. */
  a.active .lbl {
    text-decoration: underline;
    text-decoration-color: var(--accent);
    text-decoration-thickness: 2px;
    text-underline-offset: 6px;
  }
  .nb {
    margin-left: var(--s1);
    color: var(--muted);
    font-size: var(--t1);
    font-weight: 600;
  }
</style>
