<script lang="ts">
  // The next actions: one line per problem or risk to come, across the whole fleet, in the order the server gave (the environment
  // first, the clusters that cannot be seen, the marked objects, then the level). It orders nothing; it words and links.
  import type { FleetAction, Issue } from '../../lib/api';
  import { lineTarget } from '../../lib/fleet';
  import { fleetView } from '../../lib/fleetView.svelte';
  import { issueTitle } from '../../lib/issues';
  import { t, type Key } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import Info from '../Info.svelte';
  import GoMark from './GoMark.svelte';

  const shown = 8;
  let all = $state(false);

  const actions = $derived(fleetView.fleet?.actions);
  const lines = $derived(all ? (actions?.items ?? []) : (actions?.items ?? []).slice(0, shown));

  function title(a: FleetAction): string {
    if (a.kind === 'cluster_unreachable' || a.kind === 'cluster_failed' || a.kind === 'cluster_never') return t(`fleet.action.${a.kind}` as Key);
    return issueTitle(a as unknown as Issue);
  }
  const go = (a: FleetAction) => {
    const to = lineTarget(a.cluster, a);
    return href(to.path, to.query);
  };
</script>

{#if actions}
  <section class="panel actions" aria-label={t('fleet.actions.title')} data-testid="fleet-actions">
    <!-- The bubble is beside the heading, not in it: its text would become part of the name of the heading. -->
    <div class="hd">
      <h2>{t('fleet.actions.title')} <span class="muted">{actions.total}</span></h2>
      <Info text={t('fleet.actions.help')} />
    </div>
    {#if lines.length === 0}
      <p class="muted" data-testid="fleet-actions-none">{t('fleet.actions.none')}</p>
    {:else}
      <ol>
        {#each lines as a (a.cluster + a.id)}
          <li data-testid="fleet-action" data-cluster={a.cluster} data-level={a.level} data-kind={a.kind} data-critical={a.critical ? 'true' : undefined}>
            <span class="env" data-env={a.environment || 'none'}>{t(`home.environment.${a.environment || 'none'}` as Key)}</span>
            <span class="lv" data-level={a.level}>{t(`fleet.level.${a.level}` as Key)}</span>
            <a href={go(a)}><span class="cl">{a.cluster_name}</span> · {title(a)} <GoMark cluster={a.cluster} path={lineTarget(a.cluster, a).path} /></a>
            {#if a.critical}<span class="crit" data-testid="fleet-action-critical">{t('fleet.actions.critical')}</span>{/if}
          </li>
        {/each}
      </ol>
      {#if actions.items.length > shown}
        <button class="more" onclick={() => (all = !all)} data-testid="fleet-actions-all">{all ? t('fleet.actions.less') : t('fleet.actions.all', { n: actions.total })}</button>
      {/if}
    {/if}
  </section>
{/if}

<style>
  .actions {
    margin-bottom: var(--s3);
  }
  .hd {
    display: flex;
    align-items: center;
    margin: 0 0 var(--s1);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  ol {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
  }
  li {
    display: flex;
    align-items: baseline;
    gap: var(--s2);
    flex-wrap: wrap;
  }
  .env,
  .lv {
    font-size: var(--t1);
    color: var(--muted);
    min-width: 5.5rem;
  }
  .lv[data-level='severe'] {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .lv[data-level='warn'] {
    color: var(--warn-ink);
  }
  .crit {
    font-size: var(--t1);
    padding: 0 var(--s1);
    border-radius: 999px;
    box-shadow: inset 0 0 0 1px var(--border-strong);
  }
  .more {
    margin-top: var(--s1);
  }
</style>
