<script lang="ts">
  // The column on the right of the Health of a broker on the axis Write: the detail of the place chosen on the path (the step in cause by default),
  // then the ways out. Only what is measured is said.
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import Ways from '../../../components/frame/Ways.svelte';
  import type { Way } from '../../../lib/ways';
  import { breakable, measured } from '../../../lib/boldNames';
  import type { Picto } from '../../../lib/pictos';
  import type { WriteBroker, Writes } from '../../../lib/api/writes';
  import { t, tnk, type Key } from '../../../lib/i18n';
  import { stepDetail, type Place } from './writeSteps';

  let { broker, writes, place, now, to, resources, replicas, onways, ways }: {
    broker: WriteBroker;
    writes: Writes;
    place: Place;
    now: number;
    /** Where the broker that is waited for is seen, and the other ways out of the pane. */
    to: { id: number; href: string } | null;
    resources: string;
    replicas: string;
    onways: (w: Way[]) => void;
    ways: Way[];
  } = $props();

  const words = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tnk(k, n, v) };
  const detail = $derived(stepDetail(place, broker, writes, words, now));
  const PICTOS: Record<Place, Picto> = { producers: 'net-in', network: 'plug', queue: 'queue', leader: 'disk', copies: 'copies', response: 'reply' };
  $effect(() => {
    onways(ways);
    return () => onways([]);
  });
</script>

<div class="side" data-testid="broker-write-side" data-place={place}>
  <h3><CurveIcon name={PICTOS[place]} size={18} /><span data-testid="write-detail-title">{detail.title}</span></h3>
  {#if detail.rows.length}
    <dl>
      {#each detail.rows as r (r.id)}<dt>{r.label}</dt><dd class={r.tone} data-testid="write-detail-{r.id}">{#each breakable(measured(r.value)) as part, i (i)}{#if i}<wbr />{/if}{part}{/each}</dd>{/each}
    </dl>
  {/if}
  <Ways
    ways={[
      ...(to ? [{ href: to.href, icon: 'broker' as Picto, name: t('wr.detail.toBroker', { id: to.id }), testid: 'write-to-broker' }] : []),
      ...(detail.resources ? [{ href: resources, name: t('wr.detail.disk'), icon: 'disk' as Picto, testid: 'write-to-resources' }] : []),
      { href: replicas, testid: 'broker-health-replicas' },
    ]}
  />
</div>

<style>
  .side {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  h3 {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0;
    font-size: var(--t3);
  }
  dl {
    display: grid;
    grid-template-columns: minmax(0, auto) minmax(7.5em, 1fr);
    gap: var(--s1) var(--s2);
    margin: 0;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
  }
  .warn {
    color: var(--warn-ink);
  }
</style>
