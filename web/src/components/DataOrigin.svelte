<script lang="ts">
  // "Where this data comes from": an icon on the blocks of a cluster, absent as long as everything is in time. It appears only in the
  // exceptional (data old, a source failing, silent agents, a cluster not read), with a dot of the colour of the state; its bubble says
  // the source, the date and the age of the last reading, the rhythm and the known cause. A click leads to the cell on the health page.
  import { health } from '../lib/health.svelte';
  import { originBubble } from '../lib/healthText';
  import { router, href } from '../lib/router.svelte';
  import { t } from '../lib/i18n';
  import { tip } from '../lib/tip';

  let { cluster, floating = false }: { cluster?: string; floating?: boolean } = $props();

  const id = $derived(cluster ?? router.route.params.cluster);
  const found = $derived.by(() => {
    const cl = health.data?.clusters.find((c) => c.id === id);
    if (!cl) return [];
    return cl.cells.filter((c) => c.level === 'warn' || c.level === 'bad').map((cell) => ({ cl, cell }));
  });
  const level = $derived(found.some((f) => f.cell.level === 'bad') ? 'bad' : 'warn');
  const first = $derived(found[0]);
  const bubble = $derived(originBubble(found));
</script>

{#if found.length}
  <a
    class="org {level}"
    class:floating
    href={href('/koncierge/health', { cluster: first.cl.id, source: first.cell.source })}
    use:tip={bubble}
    aria-label={t('kh.origin.aria', { count: found.length })}
    data-testid="data-origin"
    data-level={level}
  >
    <i class="dot"></i>
    <svg viewBox="0 0 24 24" width="14" height="14" aria-hidden="true">
      <ellipse cx="12" cy="6" rx="7" ry="3" class="top" />
      <path d="M5 6v12c0 1.7 3.1 3 7 3s7-1.3 7-3V6" class="side" />
      <path d="M5 12c0 1.7 3.1 3 7 3s7-1.3 7-3" class="side" />
    </svg>
  </a>
{/if}

<style>
  .org {
    --c: var(--warn);
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0.1rem 0.35rem 0.1rem 0.25rem;
    border-radius: 999px;
    border: 1px solid color-mix(in srgb, var(--c) 55%, var(--border));
    background: color-mix(in srgb, var(--c) 10%, var(--surface));
    flex: none;
  }
  /* On the band of a cluster: at its top right corner, over the border. */
  .org.floating {
    position: absolute;
    top: -0.55rem;
    right: 0.5rem;
    z-index: 2;
  }
  .org.bad {
    --c: var(--bad);
  }
  .org:hover {
    text-decoration: none;
    border-color: var(--c);
  }
  .dot {
    width: 0.5rem;
    height: 0.5rem;
    border-radius: 50%;
    background: var(--c);
  }
  .top {
    fill: var(--accent-2);
    stroke: var(--pic-line);
    stroke-width: 1.2;
  }
  .side {
    fill: none;
    stroke: var(--pic-line);
    stroke-width: 1.2;
  }
</style>
