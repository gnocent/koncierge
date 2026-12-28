<script lang="ts">
  // In the right column, under the figures of the object chosen in a large consumer group: what waits the most in it, then the way to it
  // alone (the filter of the tabs on its name, as a second click on the thing does). No button for an object that is alone already.
  import { writeChoice, type Chosen } from '../../../lib/groupChoice';
  import type { GroupModel, Row } from '../../../lib/groupModel';
  import { span } from '../../../lib/groupSay';
  import { worstOf, zoomOf } from '../../../lib/groupZoom';
  import { t, type Key } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { narrowed } from '../../../lib/zoomOn';

  /** `rows`: the partitions of the object. */
  let { chosen, model, rows }: { chosen: Chosen; model: GroupModel; rows: Row[] } = $props();

  /** Seconds from which an age is bad, not only to watch. */
  const BAD = 300;
  const worst = $derived(model.crowd && chosen.kind !== 'partition' ? worstOf(rows) : { one: false, items: [] });
  // History, and the table of the balance of an ordinary group, are not narrowed by the filter.
  const still = $derived(!model.crowd && (router.query.get('view') === 'activity' || (router.query.get('view') === 'members' && router.query.get('sub') === 'balance')));
  const zoom = $derived(still ? null : zoomOf(chosen, model));
  // A step of the history, as the second click: « Back » undoes it.
  const to = $derived(zoom === null ? null : narrowed(router.query, writeChoice(chosen), { q: zoom }));
</script>

{#if worst.items.length}
  <div class="worst" data-testid="group-zoom-worst">
    <p>{t(worst.one ? 'gfilter.worst.partitions' : 'gfilter.worst.topics')}</p>
    <ul>
      {#each worst.items as w (w.key)}
        <li><span use:tip={worst.one ? '' : w.key}>{w.name}</span><b class:bad={w.behind >= BAD}>{w.open ? t('gfilter.worst.open', { d: span(w.behind) }) : span(w.behind)}</b></li>
      {/each}
    </ul>
  </div>
{/if}
{#if to !== null}
  <button type="button" class="act" data-testid="group-zoom" onclick={() => router.go(`${router.path}?${to}`)}>{t(`gfilter.zoom.${chosen.kind}` as Key)}</button>
{/if}

<style>
  .worst {
    margin: 0 0 var(--s3);
  }
  p {
    margin: 0;
    color: var(--muted);
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    line-height: 22px;
  }
  span {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  b {
    flex: none;
    color: var(--warn-ink);
    font-variant-numeric: tabular-nums;
  }
  b.bad {
    color: var(--bad-ink);
  }
  button {
    margin: 0 0 var(--s3);
  }
</style>
