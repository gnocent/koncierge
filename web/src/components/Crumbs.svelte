<script lang="ts">
  // Where one is in the hierarchy (cluster → rack → host → broker →
  // topic → partition), and the way back up: a clear "zoom out" button to
  // the level above, then the whole path, each level a link. A level that
  // names an object says its kind first, in small grey words: topic orders,
  // group billing, partition 3.
  import { t } from '../lib/i18n';
  import Icon from './Icon.svelte';

  interface Level {
    label: string;
    href: string;
    /** The kind of what it names, when it names an object. */
    type?: string;
  }

  let {
    trail,
    current,
    currentType,
    compact = false,
    bare = false,
  }: {
    /** The levels above the current one, from the cluster down. */
    trail: Level[];
    current?: string;
    currentType?: string;
    /** The line of an object: the link to the parent alone, then « › » (the path above it is the zoom's own). */
    compact?: boolean;
    /** The parent is the object the title names (a partition under its topic): the link says « Zoom arrière » alone, the name stays in its aria-label. */
    bare?: boolean;
  } = $props();

  const parent = $derived(trail[trail.length - 1]);
</script>

<nav class="crumbs" aria-label={t('crumbs.label')}>
  {#if parent}
    {@const up = t('crumbs.up', { name: parent.type ? `${parent.type} ${parent.label}` : parent.label })}
    {@const name = parent.type ? `${parent.type} ${parent.label}` : parent.label}
    <a class="up" href={parent.href} aria-label={up}>
      <Icon name="zoomout" size={18} />
      {#if bare}<span class="lead">{t('crumbs.upShort')}</span>{:else}<span class="lead">{up.endsWith(name) ? up.slice(0, up.length - name.length) : ''}</span><span class="dest">{name}</span>{/if}
    </a>
  {/if}
  {#if compact}
    {#if parent}<span class="sep">›</span>{/if}
    {#if current !== undefined}<span class="trail">{#if currentType}<span class="type">{`${currentType} `}</span>{/if}<strong>{current}</strong><span class="sep">›</span></span>{/if}
  {:else}
  <span class="trail">
    {#each trail as lv, i (i)}
      {#if i > 0}<span class="sep">/</span>{/if}{#if lv.type}<span class="type">{`${lv.type} `}</span>{/if}<a href={lv.href}>{lv.label}</a>
    {/each}
    {#if current !== undefined}{#if trail.length}<span class="sep">/</span>{/if}{#if currentType}<span class="type">{`${currentType} `}</span>{/if}<strong>{current}</strong>{/if}
  </span>
  {/if}
</nav>

<style>
  .crumbs {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem 0.9rem;
    margin-bottom: 0.45rem;
  }
  .up {
    display: inline-flex;
    align-items: center;
    gap: 0.45rem;
    padding: 0.2rem 0.75rem 0.2rem 0.5rem;
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    background: var(--panel);
    color: var(--text);
    font-weight: 500;
    transition: border-color var(--fast) var(--ease);
  }
  .up:hover {
    text-decoration: none;
    border-color: var(--accent);
  }
  .up:active {
    transform: scale(0.97);
  }
  .trail {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0.35rem;
    color: var(--muted);
  }
  .sep {
    opacity: 0.6;
  }
  /* The kind before a name: small and grey, the name stays the thing read. */
  .type {
    margin-right: -0.1rem;
    font-size: 0.78rem;
    color: var(--muted);
  }
  .trail strong {
    color: var(--text);
  }
</style>
