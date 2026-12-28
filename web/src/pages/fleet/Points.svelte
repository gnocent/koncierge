<script lang="ts">
  // The points of attention of the clusters shown, under the one chosen: a few of the others, the gravest first, or all of them
  // once unfolded in place.
  import See from '../../components/frame/See.svelte';
  import type { FleetAction, FleetItem } from '../../lib/api/home';
  import { lineTarget } from '../../lib/fleet';
  import { count } from '../../lib/groupSay';
  import { t } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import { attention, others } from './detail';
  import type { Words } from './says';

  interface Props {
    items: FleetItem[];
    actions: { items: FleetAction[]; total: number };
    chosen: string | null;
    words: Words;
  }

  let { items, actions, chosen, words }: Props = $props();

  let open = $state(false);
  const all = $derived(attention(items, actions, words));
  const own = $derived(all.entries.filter((e) => e.c.id === chosen).length);
  const few = $derived(others(all.entries, chosen, own));
  const shown = $derived(open ? all.entries : few);
  const to = (c: FleetItem, a: FleetAction) => {
    const target = lineTarget(c.id, a);
    return href(target.path, target.query);
  };
</script>

{#if few.length}
  <div class="points" data-testid="fleet-points">
    <h4>{t('park.points.title')} <span data-testid="fleet-points-count">{count(all.n)}</span></h4>
    <ul data-ways>
      {#each shown as e (`${e.c.id} ${e.a.id}`)}
        <li class:bad={e.a.severity === 'severe'} data-kind={e.a.kind}>
          <See row href={to(e.c, e.a)} name={e.point.text} under={[{ text: e.c.name }, ...(e.a.critical ? [{ text: t('park.points.critical') }] : [])]} />
        </li>
      {/each}
    </ul>
    {#if open && all.cut}<p data-testid="fleet-points-cut">{t('park.points.cut', { shown: count(all.entries.length), n: count(all.n) })}</p>{/if}
    {#if all.entries.length > few.length}
      <button type="button" class="fold" aria-expanded={open} onclick={() => (open = !open)} data-testid="fleet-points-all">{t(open ? 'park.points.fold' : 'park.points.all')} {open ? '▴' : '▾'}</button>
    {/if}
  </div>
{/if}

<style>
  .points {
    margin-top: var(--s3);
    padding-top: var(--s3);
    border-top: 1px solid var(--border);
    font-size: var(--t2);
  }
  h4 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
    font-weight: 600;
  }
  h4 span {
    color: var(--muted);
    font-weight: 400;
  }
  ul {
    margin: 0 0 var(--s2);
    padding: 0;
    list-style: none;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    overflow: hidden;
  }
  li + li {
    border-top: 1px solid var(--border);
  }
  li.bad :global(b) {
    color: var(--bad-ink);
  }
  p {
    margin: 0 0 var(--s2);
    color: var(--muted);
  }
  .fold {
    padding: 0;
    border: none;
    background: none;
    box-shadow: none;
    color: var(--muted);
    font-size: var(--t2);
    cursor: pointer;
  }
</style>
