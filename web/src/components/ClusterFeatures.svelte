<script lang="ts">
  // The version of Kafka and the features that its cluster finalized (KIP-584), as the summary of the cluster
  // says them: one line a feature above level 0 (the others are at 0), the level in a badge and, for the few
  // that switch a family of groups or the ELR on, what it enables. The version is guessed from the name of the
  // level of metadata.version ("4.4-IV2" is a 4.4), when it is known. Nothing is read of a date in the past.
  import type { ClusterFeature } from '../lib/api';
  import { t, type Key } from '../lib/i18n';
  import { tip } from '../lib/tip';

  // `features` is read by the page of the cluster, with its six blocks: undefined before the answer (nothing is drawn), null when they
  // could not be read.
  let { features, at }: { features: ClusterFeature[] | null | undefined; at: number | undefined } = $props();

  const WHAT: Record<string, Key> = {
    'group.version': 'features.what.group.version',
    'share.version': 'features.what.share.version',
    'streams.version': 'features.what.streams.version',
    'eligible.leader.replicas.version': 'features.what.eligible.leader.replicas.version',
  };
  // The order of the mock-up (kafka4.html § 4): the version of the metadata, the quorum, then the features that switch something on, and
  // the others by name. A feature that the broker does not give is at level 0: the quorum is always said, a static one when it is absent.
  const ORDER = ['metadata.version', 'kraft.version', 'group.version', 'transaction.version', 'share.version', 'streams.version', 'eligible.leader.replicas.version'];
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
  <section class="panel features" data-testid="features">
    <h3>
      {t('features.title')}
      {#if guessed}<span class="muted small" data-testid="features-version">{t('features.version', { v: guessed })}</span>{/if}
    </h3>
    {#if features === null}
      <p class="muted small" data-testid="features-unread" use:tip={t(at === undefined ? 'features.unread.live' : 'features.unread.past')}><i>{t('features.unread')}</i></p>
    {:else if features.length === 0}
      <p class="muted small" data-testid="features-none"><i>{t('features.none')}</i></p>
    {:else}
      <table class="data kv">
        <tbody>
          {#each rows as f (f.name)}
            <tr data-testid="feature-{f.name}">
              <td>{f.name}</td>
              <td>
                <span class="badge">{f.level}</span>
                {#if f.level_name}<span class="muted small">{f.level_name}</span>{/if}
              </td>
              <td class="muted small">{what(f)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </section>
{/if}

<style>
  h3 {
    margin: 0 0 var(--s1);
  }
  p {
    margin: 0;
  }
  .small {
    font-size: var(--t1);
    font-weight: 400;
  }
</style>
