<script lang="ts">
  // The column on the right of the frieze: what the thing chosen is, and the ways to it. An annotation is read whole.
  import Ways from '../../components/frame/Ways.svelte';
  import type { Way } from '../../lib/ways';
  import EventNote from '../../components/EventNote.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import { fitMiddle } from '../../lib/fitText';
  import { t } from '../../lib/i18n';
  import type { Said } from './detail';

  let { cluster, said, links, onchanged }: { cluster: string; said: Said | 'gone'; links: Way[]; onchanged: () => void } = $props();
  // A long value is cut in its middle, and read whole in the bubble.
  const short = (s: string) => fitMiddle(s, 190, '13px sans-serif');
</script>

<section class="detail" data-testid="events-detail">
  {#if said === 'gone'}
    <p class="muted" data-testid="events-detail-gone">{t('evb.detail.gone')}</p>
  {:else}
    <h3 title={said.title}><CurveIcon name={said.icon} size={18} />{fitMiddle(said.title, 220, '600 16px sans-serif')}</h3>
    {#if said.of === 'note'}
      <ul><EventNote {cluster} note={said.note} {onchanged} /></ul>
    {:else}
      <dl>
        {#each said.rows as r (r.label)}
          <dt class:whole={r.whole}>{r.label}</dt>
          <dd class:bad={r.bad} class:whole={r.whole} title={r.value}>{r.whole ? r.value : short(r.value)}</dd>
        {/each}
      </dl>
    {/if}
  {/if}
  <Ways ways={links} />
</section>

<style>
  h3 {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s2);
  }
  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: var(--s1) var(--s3);
    margin: 0 0 var(--s3);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    font-weight: 600;
    text-align: right;
    overflow-wrap: anywhere;
  }
  .whole {
    grid-column: 1 / -1;
    text-align: left;
  }
  ul {
    margin: 0 0 var(--s3);
    padding: 0;
    list-style: none;
  }
  .bad {
    color: var(--bad);
  }
</style>
