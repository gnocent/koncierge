<script lang="ts">
  // « Épingler » under a chart of the assistant: writes the block to the dashboard of its cluster, then a bubble says where it went
  // (and « Voir » opens it), or shows the server's refusal (13th block, 17th row...).
  import { PANEL, onEscape } from '../../lib/keys';
  import { dashboardApi, type DashboardBlock } from '../../lib/api';
  import { onLive, wrote } from '../../lib/dashboard.svelte';
  import { boardPath } from '../../lib/dashboardPage';
  import { newId } from '../../lib/dashboardDraft';
  import { t } from '../../lib/i18n';

  let { block, testid = 'pin-button', compact = false, link = false, keep = false, name }: { block: DashboardBlock; testid?: string; compact?: boolean; link?: boolean; keep?: boolean; name?: string } = $props();

  const uid = $props.id();
  let busy = $state(false);
  // Pinned once: a second click would write the same block again.
  let done = $state(false);
  let bubble = $state<{ ok: true; cluster: string } | { ok: false; msg: string } | null>(null);
  let root: HTMLElement | undefined = $state();
  let btn: HTMLButtonElement | undefined = $state();
  let pop: HTMLElement | undefined = $state();

  // The bubble goes to the top layer, placed from the button's rectangle: a tile and the panel of the assistant clip what overflows them.
  $effect(() => {
    if (!bubble || !pop || !btn) return;
    const r = btn.getBoundingClientRect();
    pop.showPopover();
    const w = pop.offsetWidth;
    pop.style.left = `${Math.max(8, Math.min(r.left, innerWidth - w - 8))}px`;
    pop.style.top = `${r.bottom + 6}px`;
    // Placed once: a scroll would leave it floating away from its button, so it closes.
    const close = () => (bubble = null);
    addEventListener('scroll', close, { capture: true, passive: true });
    return () => {
      removeEventListener('scroll', close, { capture: true });
      if (pop?.matches(':popover-open')) pop.hidePopover();
    };
  });

  async function pin() {
    if (busy) return;
    busy = true;
    const cluster = block.clusters[0];
    try {
      const id = newId();
      await dashboardApi.dashboardPutBlock({ ...block, id }, cluster);
      // On the board of that cluster (the assistant open beside it), the board reads itself again and highlights the block.
      if (location.pathname === boardPath(cluster)) onLive({ scope: cluster, block: id });
      else wrote(cluster);
      done = true;
      bubble = { ok: true, cluster };
    } catch (e) {
      bubble = { ok: false, msg: e instanceof Error ? e.message : String(e) };
    } finally {
      busy = false;
    }
  }
  $effect(() =>
    onEscape(PANEL, () => {
      if (!bubble) return false;
      bubble = null;
      return true;
    }),
  );

</script>

<svelte:window
  onclick={(e) => bubble && !root?.contains(e.target as Node) && (bubble = null)}
/>

<span class="pin" bind:this={root}>
  <button type="button" class="pinb" class:compact class:link class:keep bind:this={btn} data-testid={testid} disabled={busy || done} aria-label={name ? `${t('dashboard.pin')} : ${name}` : undefined} title={name ? t('dashboard.pin') : undefined} onclick={pin}>
    <svg class="ic" viewBox="0 0 24 24" aria-hidden="true">
      <defs>
        <linearGradient id="{uid}-g" x1="0" x2="1" y1="0" y2="1"><stop offset="0" stop-color="#ff8f8f" /><stop offset="1" stop-color="#d12f2f" /></linearGradient>
      </defs>
      <path d="M3.5 20.5l7.2-7.2" stroke="#8a93a6" stroke-width="1.8" stroke-linecap="round" fill="none" />
      <path d="M9.2 9.4l5.4 5.4-2.2 1.2-4.4-4.4z" fill="#cfd5e2" stroke="#6b7488" stroke-width=".8" />
      <ellipse cx="15.6" cy="8.4" rx="6.2" ry="4" transform="rotate(45 15.6 8.4)" fill="url(#{uid}-g)" stroke="#9d1f1f" stroke-width="1" />
      <path d="M13.2 6.2l2 2" stroke="#fff" stroke-opacity=".75" stroke-width="1.4" stroke-linecap="round" fill="none" />
    </svg>
    {name ?? t('dashboard.pin')}
  </button>
  {#if bubble}
    <div class="bulle" class:warn={!bubble.ok} popover="manual" bind:this={pop} role="status" data-testid="pin-bubble">
      {#if bubble.ok}
        {t('dashboard.pinned', { cluster: bubble.cluster })}
        <a href={boardPath(bubble.cluster)} data-testid="pin-open" onclick={() => (bubble = null)}>{t('dashboard.pinned.see')}</a>
      {:else}
        {bubble.msg}
      {/if}
    </div>
  {/if}
</span>

<style>
  .pin {
    position: relative;
    display: inline-block;
  }
  .pinb {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    padding: 0 var(--s3) 0 var(--s2);
    font-size: var(--t1);
    border-color: var(--accent-ring);
    background: linear-gradient(180deg, var(--accent-soft), var(--glass));
  }
  .pinb.compact {
    padding: 0 var(--s1);
  }
  /* Among the links of the column on the right. */
  .pinb.link {
    min-height: 0;
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font-size: var(--t2);
    font-weight: 600;
  }
  .pinb.link:disabled {
    color: var(--muted);
  }
  .link .ic {
    display: none;
  }
  /* In the row that keeps an eye on a thing (see Keep): its drawing and its word, bare. */
  .pinb.keep {
    gap: var(--s1);
    min-height: 24px;
    height: 24px;
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    color: var(--text);
    font-size: var(--t2);
    font-weight: 500;
  }
  .pinb.keep:disabled {
    color: var(--muted);
  }
  @media (max-width: 800px) {
    .pinb.keep {
      min-height: 40px;
      height: 40px;
    }
  }
  .ic {
    width: 16px;
    height: 16px;
  }
  .bulle {
    position: fixed;
    inset: auto;
    margin: 0;
    z-index: 2;
    width: max-content;
    max-width: 18rem;
    background: var(--note);
    border: 1px solid var(--note-border);
    color: var(--note-ink);
    border-radius: var(--r1);
    padding: var(--s1) var(--s2);
    font-family: var(--font);
    font-size: var(--t1);
    line-height: 1.35;
    box-shadow: var(--shadow-3);
  }
  .bulle.warn {
    border-left: 3px solid var(--warn);
  }
  .bulle::before {
    content: '';
    position: absolute;
    left: 24px;
    top: -5px;
    width: 8px;
    height: 8px;
    background: var(--note);
    border-left: 1px solid var(--note-border);
    border-top: 1px solid var(--note-border);
    transform: rotate(45deg);
  }
</style>
