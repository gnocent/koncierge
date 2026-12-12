<script lang="ts">
  // The log directories of a broker: how full each is and, in the last reading, what it holds. With several directories a click
  // opens Réplicas filtered on it (`?tab=replicas&dir=`); two directories that share a disk, by their figures, are said.
  import type { LogDir } from '../lib/api';
  import { bytes, num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import type { Thresholds } from '../lib/limits';
  import { router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import Icon from './Icon.svelte';

  let { dirs, limits, live }: { dirs: LogDir[] | null; limits: Thresholds; /** The last reading: only then a directory can be told by what it holds. */ live: boolean } = $props();

  const list = $derived(dirs ?? []);
  const active = $derived(live ? router.query.get('dir') : null);
  /** Several directories and sizes read: the click is offered. */
  const pickable = $derived(live && list.length > 1);
  const shared = $derived(list.filter((d) => d.same_disk));
  const leaf = (p: string) => p.replace(/\/+$/, '').split('/').pop() || p;
  // A click opens the pane Réplicas with the filter of the directory (the cross there removes it).
  const pick = (d: LogDir) => router.set({ tab: 'replicas', dir: d.dir, view: null }, false);
  const curve = () => router.set({ view: null }, false);
</script>

<section class="panel zone" data-anchor="disks" data-testid="broker-disks">
  <header>
    <h2>{t('broker.disks')}</h2>
    <button type="button" class="link" data-testid="disk-curve" onclick={curve} use:tip={t('phys.disk.curveTip')}>{t('phys.disk.curve')}</button>
  </header>
  {#each list as d (d.dir)}
    {@const f = d.total > 0 ? 1 - d.usable / d.total : 0}
    {#snippet body()}
      <span class="mono path" use:tip={d.dir}>{d.dir}</span>
      {#if d.offline}
        <span class="badge bad">{t('disks.offline')}</span>
        <span class="muted small">{t('disks.offlineBody')}</span>
      {:else if d.total > 0}
        <span class="gauge" aria-hidden="true"><i class:warn={f >= limits.warn} class:bad={f >= limits.bad} style:--w={f}></i></span>
        <span class="muted small">
          {t('broker.diskUsage', { used: bytes(d.total - d.usable), total: bytes(d.total) })}{#if d.replicas !== undefined}{' · '}{tn('disks.holds', d.replicas)}{#if d.led !== undefined}, {t('disks.led', { n: num(d.led) })}{/if}{/if}
        </span>
      {:else if d.err}
        <span class="muted small">{d.err}</span>
      {/if}
    {/snippet}
    {#if pickable && !d.offline}
      <button type="button" class="disk pick" class:on={active === d.dir} aria-pressed={active === d.dir} data-testid="disk-dir" data-dir={d.dir} onclick={() => pick(d)} use:tip={t('disks.pick')}>{@render body()}</button>
    {:else}
      <div class="disk" data-testid="disk-dir" data-dir={d.dir}>{@render body()}</div>
    {/if}
  {:else}
    <p class="muted small">{t('broker.noDisk')}</p>
  {/each}
  {#if live && shared.length > 1}
    <div class="banner info" data-testid="disks-same">
      <Icon name="info" size={16} />
      <span>
        <b>{t('disks.same', { names: shared.map((d) => leaf(d.dir)).join(', ') })}</b>
        {t('disks.sameWhy', { total: bytes(shared[0].total), free: bytes(shared[0].usable) })}
      </span>
    </div>
  {/if}
</section>

<style>
  header {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    gap: var(--s2);
  }
  .link {
    background: none;
    border: 0;
    padding: 0;
    color: var(--accent, inherit);
    font-family: inherit;
    font-weight: inherit;
    line-height: inherit;
    font-size: var(--t1);
    cursor: pointer;
    text-decoration: underline;
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .small {
    font-size: var(--t1);
  }
  .disk {
    display: grid;
    gap: var(--s1);
    margin-bottom: var(--s2);
    min-width: 0;
  }
  button.disk {
    width: 100%;
    padding: var(--s1) var(--s1);
    text-align: left;
    background: none;
    border: 1px solid transparent;
    border-radius: var(--r1);
    cursor: pointer;
    color: inherit;
    font-family: inherit;
    font-weight: inherit;
    line-height: inherit;
    font-size: inherit;
  }
  button.disk:hover {
    border-color: var(--border);
  }
  button.disk.on {
    border-color: var(--accent, var(--border));
    background: color-mix(in srgb, var(--accent, var(--border)) 12%, transparent);
  }
  .path {
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .gauge {
    position: relative;
    height: 4px;
    overflow: hidden;
    border-radius: 999px;
    background: var(--border);
  }
  .gauge i {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: scaleX(var(--w));
    background: var(--disk);
  }
  .gauge i.warn {
    background: var(--warn);
  }
  .gauge i.bad {
    background: var(--bad);
  }
  .banner {
    display: flex;
    gap: var(--s1);
    align-items: flex-start;
    margin-top: var(--s1);
    font-size: var(--t1);
  }
</style>
