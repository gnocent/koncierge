<script lang="ts">
  // The version of Kafka and the features that its cluster finalized (KIP-584), as levels: one line a feature, one notch a level up
  // to the level finalized (above 6 notches, the number and the name of the level), and what the feature switches on as a pill.
  // Same properties, same rules and same identifiers as `ClusterFeatures` (the table, last view of the block): the specs change only their address.
  import type { ClusterFeature } from '../../lib/api';
  import { t, type Key } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  // `features`: undefined before the answer (nothing is drawn), null when they could not be read.
  let { features, at }: { features: ClusterFeature[] | null | undefined; at: number | undefined } = $props();

  const WHAT: Record<string, Key> = {
    'group.version': 'features.what.group.version',
    'share.version': 'features.what.share.version',
    'streams.version': 'features.what.streams.version',
    'eligible.leader.replicas.version': 'features.what.eligible.leader.replicas.version',
  };
  // The order of the mock-up: the metadata version, the quorum, the features that switch something on, then the others by name.
  const ORDER = ['metadata.version', 'kraft.version', 'group.version', 'transaction.version', 'share.version', 'streams.version', 'eligible.leader.replicas.version'];
  const NOTCHES = 6;
  const rows = $derived.by((): ClusterFeature[] => {
    const list = features ?? [];
    if (!list.length) return list;
    const all = list.some((f) => f.name === 'kraft.version') ? list : [...list, { name: 'kraft.version', level: 0 }];
    const rank = (n: string) => (ORDER.includes(n) ? ORDER.indexOf(n) : ORDER.length);
    return [...all].sort((a, b) => rank(a.name) - rank(b.name) || (a.name < b.name ? -1 : 1));
  });
  const what = (f: ClusterFeature) => (f.name === 'kraft.version' ? (f.level <= 1 ? t(`features.what.kraft.version.${f.level}` as Key) : '') : WHAT[f.name] ? t(WHAT[f.name]) : '');
  const guessed = $derived(/^(\d+\.\d+)/.exec(features?.find((f) => f.name === 'metadata.version')?.level_name ?? '')?.[1]);
</script>

{#if features !== undefined}
  <section class="features" data-testid="features">
    <h3>
      {t('features.title')}
      {#if guessed}<span class="muted small" data-testid="features-version">{t('features.version', { v: guessed })}</span>{/if}
    </h3>
    {#if features === null}
      <p class="muted small" data-testid="features-unread" use:tip={t(at === undefined ? 'features.unread.live' : 'features.unread.past')}><i>{t('features.unread')}</i></p>
    {:else if features.length === 0}
      <p class="muted small" data-testid="features-none"><i>{t('features.none')}</i></p>
    {:else}
      <ul class="levels">
        {#each rows as f (f.name)}
          <li data-testid="feature-{f.name}">
            <span class="name">{f.name}</span>
            <span class="frieze" role="img" aria-label={t('phys.features.level', { n: f.level })}>
              {#if f.level <= NOTCHES}
                {#each Array.from({ length: NOTCHES }, (_, i) => i) as i}<i class="notch" class:on={i < f.level}></i>{/each}
              {/if}
            </span>
            <span class="badge">{f.level}</span>
            {#if f.level_name}<span class="muted small">{f.level_name}</span>{/if}
            {#if what(f)}<span class="pill small">{what(f)}</span>{/if}
          </li>
        {/each}
      </ul>
    {/if}
  </section>
{/if}

<style>
  h3 {
    margin: 0 0 var(--s2);
  }
  p {
    margin: 0;
  }
  .small {
    font-size: var(--t1);
    font-weight: 400;
  }
  .levels {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: grid;
    grid-template-columns: minmax(14rem, 18rem) 5.5rem auto auto 1fr;
    align-items: center;
    gap: var(--s2);
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .frieze {
    display: inline-flex;
    gap: var(--s1);
    min-height: 0.7rem;
  }
  .notch {
    width: 0.8rem;
    height: 0.7rem;
    border-radius: var(--r1);
    border: 1px solid var(--border);
  }
  .notch.on {
    background: var(--accent);
    border-color: var(--accent);
  }
  .pill {
    justify-self: start;
    padding: 0 var(--s2);
    border: 1px solid var(--ok);
    border-radius: 999px;
    color: var(--ok-ink);
  }
</style>
