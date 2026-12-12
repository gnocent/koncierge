<script lang="ts">
  // The detail of a topic, or of one of its partitions, on a broker (v34 P2 b25): what the page already knows of it (role, size, writes, ISR, move),
  // with the shortcuts to its topic, its partitions and its groups. It reads nothing; the page gives the replicas of the topic it holds.
  import type { Replica } from '../../lib/api';
  import { bytes, num, rate } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { enc } from '../../lib/router.svelte';
  import { keep } from '../../lib/links';
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';

  /** The partitions listed at most; the others are counted, never silently dropped. */
  const MAX_PARTS = 24;

  let {
    cluster,
    id,
    topic,
    partition = null,
    items,
    onpick,
    onclose,
  }: {
    cluster: string;
    id: number;
    topic: string;
    /** The partition asked for; null: the whole topic on this broker. */
    partition?: number | null;
    /** The replicas of this topic on this broker, as the page read them. */
    items: Replica[];
    onpick: (topic: string, partition: number | null) => void;
    onclose: () => void;
  } = $props();

  const one = $derived(partition === null ? null : (items.find((r) => r.partition === partition) ?? null));
  const sorted = $derived([...items].sort((a, b) => a.partition - b.partition));
  const count = (role: Replica['role']) => items.filter((r) => r.role === role).length;
  const sized = $derived(items.filter((r) => r.size !== undefined));
  const total = $derived(sized.reduce((n, r) => n + (r.size ?? 0), 0));
  const moving = $derived(items.filter((r) => r.moving).length);
  const roleText = (r: Replica) => t(`replica.role.${r.role}` as Key);

  const base = $derived(`/c/${enc(cluster)}/t/${enc(topic)}`);
  // All three leave the screen: all go under « Open ».
  const shortcuts = $derived([
    { id: 'topic', label: t('phys.rsheet.topic'), picto: 'cylinder' as const, href: keep(base, { broker: String(id) }) },
    { id: 'partitions', label: t('phys.rsheet.partitions'), picto: 'copies' as const, href: keep(base, { tab: 'partitions', partition: partition === null ? undefined : String(partition), broker: String(id) }) },
    { id: 'groups', label: t('phys.rsheet.groups'), picto: 'people' as const, href: keep(base, { tab: 'consumers', broker: String(id) }) },
  ]);
  const ouvrir = $derived<Entree[]>(shortcuts.map((s) => ({ key: s.id, picto: s.picto, label: s.label, href: s.href, testid: `replica-sheet-${s.id}`, pictoTestid: `replica-sheet-${s.id}-icon` })));
  const name = $derived(partition === null ? topic : t('phys.rsheet.partOf', { topic, n: partition }));
</script>

<section class="sheet" aria-label={t('phys.rsheet.aria', { name })} data-testid="replica-sheet" data-topic={topic} data-partition={partition ?? ''}>
  <header>
    <h2><CurveIcon name="cylinder" size={18} /> <span class="mono cut">{name}</span></h2>
    <span class="spacer"></span>
    <button type="button" class="close" aria-label={t('phys.rsheet.close')} onclick={onclose} data-testid="replica-sheet-close"><Icon name="cross" size={16} /></button>
  </header>

  {#if items.length === 0}
    <p class="muted" data-testid="replica-sheet-none">{t('phys.rsheet.none', { id })}</p>
  {:else if partition !== null && !one}
    <p class="muted" data-testid="replica-sheet-none">{t('phys.rsheet.noPart', { n: partition, id })}</p>
    <p><button type="button" class="link" onclick={() => onpick(topic, null)} data-testid="replica-sheet-whole">{t('phys.rsheet.whole')}</button></p>
  {:else if one}
    <dl class="facts" data-testid="replica-sheet-facts">
      <dt>{t('phys.rsheet.role')}</dt><dd data-testid="replica-sheet-role" data-role={one.role}>{roleText(one)}</dd>
      <dt>{t('phys.rsheet.isr')}</dt><dd data-testid="replica-sheet-isr">{one.role === 'out_of_isr' || one.role === 'adding' ? t('phys.rsheet.no') : t('phys.rsheet.yes')}</dd>
      <dt>{t('phys.rsheet.size')}</dt><dd data-testid="replica-sheet-size">{one.size ? bytes(one.size) : t('phys.rsheet.sizeNone')}</dd>
      {#if one.rate !== undefined}<dt>{t('phys.rsheet.rate')}</dt><dd>{t('replica.rate', { n: rate(one.rate) })}</dd>{/if}
      <dt>{t('broker.moving')}</dt><dd data-testid="replica-sheet-moving">{one.moving ? t('phys.rsheet.yes') : t('phys.rsheet.no')}</dd>
    </dl>
    <p><button type="button" class="link" onclick={() => onpick(topic, null)} data-testid="replica-sheet-whole">{t('phys.rsheet.whole')}</button></p>
  {:else}
    <dl class="facts" data-testid="replica-sheet-facts">
      <dt>{t('broker.total')}</dt><dd data-testid="replica-sheet-count">{num(items.length)}</dd>
      <dt>{t('broker.leaders')}</dt><dd>{num(count('leader'))}</dd>
      <dt>{t('broker.followers')}</dt><dd>{num(count('follower'))}</dd>
      <dt>{t('broker.outOfIsr')}</dt><dd data-testid="replica-sheet-out-of-isr">{num(count('out_of_isr'))}</dd>
      <dt>{t('broker.moving')}</dt><dd>{num(moving)}</dd>
      <dt>{t('phys.rsheet.size')}</dt><dd data-testid="replica-sheet-size">{sized.length === 0 ? t('phys.rsheet.sizeNone') : `${sized.length < items.length ? '≈ ' : ''}${bytes(total)}`}</dd>
    </dl>
    <div class="parts" role="group" aria-label={t('phys.rsheet.parts')} data-testid="replica-sheet-parts">
      {#each sorted.slice(0, MAX_PARTS) as r (r.partition)}
        <button type="button" class="part {r.role}" onclick={() => onpick(topic, r.partition)} data-testid="replica-sheet-part-{r.partition}" title={roleText(r)}>{r.partition}</button>
      {/each}
    </div>
    {#if sorted.length > MAX_PARTS}<p class="muted small" data-testid="replica-sheet-more">{t('phys.rsheet.more', { n: num(sorted.length - MAX_PARTS) })}</p>{/if}
  {/if}

  <div class="go"><ObjectMenu {ouvrir} cle={`${topic}${partition === null ? '' : `/${partition}`}`} titre={name} testid="replica-sheet-menu" /></div>
</section>

<style>
  .sheet {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    max-height: 24rem;
    overflow-y: auto;
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .cut {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .spacer {
    flex: 1;
  }
  p {
    margin: 0;
  }
  .small {
    font-size: var(--t1);
  }
  .close {
    display: inline-flex;
    align-items: center;
    padding: var(--s1);
    border: 0;
    border-radius: var(--r1);
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
  .facts {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t2);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    font-variant-numeric: tabular-nums;
    font-weight: 600;
  }
  .parts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .part {
    min-width: 2rem;
    padding: 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t1);
    cursor: pointer;
  }
  .part.leader {
    border-color: var(--accent);
    color: var(--accent);
  }
  .part.out_of_isr {
    border-color: var(--bad);
    color: var(--bad-ink);
  }
  .link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font-size: var(--t2);
    cursor: pointer;
  }
  .go {
    display: flex;
  }
</style>
