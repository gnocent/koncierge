<script lang="ts">
  // The right column of the History tab of a broker: what the change chosen says, by its type, then the ways out.
  import Ways from '../../../components/frame/Ways.svelte';
  import JustBefore from '../../../components/JustBefore.svelte';
  import type { BrokerChange } from '../../../lib/api/health';
  import { t, tn } from '../../../lib/i18n';
  import type { Way } from '../../../lib/ways';
  import { pictos } from '../../../lib/pictos';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { session } from '../../../lib/session.svelte';
  import { rowsOf, TITLE_OF } from './side';

  let { chosen, cluster, id, at, now, long, before, hrefOf, onchanged }: {
    chosen: BrokerChange | null;
    cluster: string;
    id: number;
    at: number | undefined;
    /** The end of the period (ms). */
    now: number;
    long: boolean;
    before: number | undefined;
    hrefOf: (pane: string) => string;
    onchanged: () => void;
  } = $props();

  const rows = $derived(chosen ? rowsOf(chosen, { words: { t, tn }, long, now }) : []);
  const metric = $derived(!chosen ? null : chosen.kind === 'stop' || chosen.kind === 'isr' ? 'broker.out_of_isr' : chosen.kind === 'disk' || chosen.kind === 'dirs' ? 'broker.disk_ratio' : null);
  const operator = $derived(!!session.info?.super && at === undefined);
  const ways = $derived<Way[]>([
    { href: hrefOf(chosen?.kind === 'config' ? 'config' : 'replicas') },
    ...(chosen?.kind === 'stop' || chosen?.kind === 'joined' ? [{ href: hrefOf('restarts') }] : []),
    ...(operator && metric ? [{ href: href(`/c/${enc(cluster)}/alerts`, { view: 'rules', new: '1', metric, scope: 'broker', object: String(id) }) }] : []),
  ]);
</script>

<div class="side" data-testid="broker-past-side">
  {#if chosen}
    <h3><svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke-width="1.4" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos[TITLE_OF[chosen.kind].picto]}</svg>{t(TITLE_OF[chosen.kind].key)}</h3>
    <dl>
      {#each rows as [label, value, tone] (label)}<dt>{label}</dt><dd class={tone}>{value}</dd>{/each}
    </dl>
    <p class="acts"><button class="act" type="button" aria-pressed={before === chosen.from} data-testid="broker-past-before" onclick={() => router.set({ before: before === chosen.from ? null : String(chosen.from) }, false)}>{t('bpast.side.before')}</button></p>
    <Ways {ways} />
  {/if}
  {#if before}<JustBefore {cluster} kind="broker" name={String(id)} {before} refresh={0} {onchanged} />{/if}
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
    grid-template-columns: auto 1fr;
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
  .bad {
    color: var(--bad-ink);
  }
  .acts {
    display: flex;
    margin: 0;
  }
</style>
