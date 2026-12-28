<script lang="ts">
  // The levels of the features finalised on the cluster (KIP-584), in the column when the lock is chosen: a line a feature, and what
  // the few that switch something on enable.
  import CurveIcon from '../../components/CurveIcon.svelte';
  import Icon from '../../components/Icon.svelte';
  import type { ClusterFeature } from '../../lib/api';
  import { t, tk } from '../../lib/i18n';

  // `features`: undefined while not answered, null when not read.
  let { features, past, onclose }: { features: ClusterFeature[] | null | undefined; past: boolean; onclose: () => void } = $props();

  const what = (f: ClusterFeature) => tk(f.name === 'kraft.version' ? `features.what.kraft.version.${f.level}` : `features.what.${f.name}`, {}, '');
  // The order of the mock-up: the version of the metadata, the quorum (a static one is not told by the brokers), then what switches something on.
  const ORDER = ['metadata.version', 'kraft.version', 'group.version', 'transaction.version', 'share.version', 'streams.version', 'eligible.leader.replicas.version'];
  const rank = (n: string) => (ORDER.includes(n) ? ORDER.indexOf(n) : ORDER.length);
  const listed = $derived.by(() => {
    if (!features?.length) return [];
    const all = features.some((f) => f.name === 'kraft.version') ? features : [...features, { name: 'kraft.version', level: 0 }];
    return [...all].sort((a, b) => rank(a.name) - rank(b.name) || (a.name < b.name ? -1 : 1));
  });
</script>

<section data-testid="versions-levels">
  <header>
    <h2><CurveIcon name="configuration" size={18} /> {t('features.title')}</h2>
    <button type="button" aria-label={t('versionsScreen.detail.close')} onclick={onclose} data-testid="versions-levels-close"><Icon name="cross" size={16} /></button>
  </header>
  {#if features === undefined}
    <p class="muted">{t('common.loading')}</p>
  {:else if !features?.length}
    <p class="muted">{t(features ? 'features.none' : past ? 'features.unread.past' : 'features.unread.live')}</p>
  {:else}
    <dl>
      {#each listed as f (f.name)}
        <dt>{f.name}{#if what(f)}<small>{what(f)}</small>{/if}</dt>
        <dd>{f.level}{#if f.level_name}<small>{f.level_name}</small>{/if}</dd>
      {/each}
    </dl>
  {/if}
</section>

<style>
  section {
    margin-bottom: var(--s3);
    min-width: 0;
  }
  header {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
  }
  h2 {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  button {
    border: 0;
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
  dl {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: var(--s2);
    margin: 0;
  }
  dt {
    overflow-wrap: anywhere;
  }
  dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
  }
  small {
    display: block;
    color: var(--muted);
    font-size: var(--t1);
    font-weight: 400;
  }
</style>
