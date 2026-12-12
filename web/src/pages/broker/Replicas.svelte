<script lang="ts">
  // The Réplicas pane of a broker (lot P2): the indicators of what it holds, then the views of its replicas: Maintenant (the inside of v33), Comparer,
  // Dans le temps and Classement, chosen by `view` in the address (Maintenant is the one without it). Nothing is kept here: the page gives the broker.
  import { untrack, type Snippet } from 'svelte';
  import type { BrokerDetail, Replica } from '../../lib/api';
  import { keep } from '../../lib/links';
  import { enc, router } from '../../lib/router.svelte';
  import { dateTime, num, timeOfDay } from '../../lib/format';
  import { FAMILY_THRESHOLD, MAX_BLOCKS } from '../../lib/replicas';
  import { t } from '../../lib/i18n';
  import BrokerCompare from '../../components/BrokerCompare.svelte';
  import BrokerInside from '../../components/BrokerInside.svelte';
  import ReplicaSheet from '../../components/physique/ReplicaSheet.svelte';
  import ReplicasRank from './ReplicasRank.svelte';
  import ReplicasTime from './ReplicasTime.svelte';
  import Indicators, { type Indicateur } from '../../components/frame/Indicators.svelte';
  import ViewSwitch, { type ViewItem } from '../../components/frame/ViewSwitch.svelte';

  let {
    broker,
    id,
    cluster,
    at,
    replicas,
    moving,
    stale = false,
    onside,
  }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at: number | undefined;
    /** The replicas of the broker, as the page read them. */
    replicas: Replica[];
    moving: number;
    /** Set aside by the collection: the figures are the last it heard. */
    stale?: boolean;
    /** Hands the detail of the topic or the partition chosen to the column on the right (none: nothing is open). */
    onside?: (detail: Snippet | undefined) => void;
  } = $props();

  const VIEWS = ['now', 'compare', 'time', 'rank'] as const;
  type View = (typeof VIEWS)[number];
  const asked = $derived(router.query.get('view'));
  const view = $derived<View>((VIEWS as readonly string[]).includes(asked ?? '') ? (asked as View) : 'now');
  const items = $derived<ViewItem[]>([
    { id: 'now', titre: t('inside.view.now'), picto: 'copies', testid: 'inside-view-now' },
    { id: 'compare', titre: t('inside.view.compare'), picto: 'balance', testid: 'inside-view-compare' },
    { id: 'time', titre: t('inside.view.time'), picto: 'hourglass', testid: 'inside-view-time' },
    { id: 'rank', titre: t('phys.rep.view.rank'), picto: 'queue', testid: 'broker-replicas-view-rank' },
  ]);
  // The same pane, the same date: the indicators lead to the view they count.
  const here = $derived(keep(`/c/${enc(cluster)}/b/${id}`, { tab: 'replicas', dir: at === undefined ? (router.query.get('dir') ?? undefined) : undefined }));
  const band = $derived<Indicateur[]>([
    { id: 'total', valeur: num(broker.replicas), libelle: t('broker.total'), picto: 'copies', niveau: stale ? 'mute' : undefined, href: here, testid: 'broker-replicas-total' },
    { id: 'leaders', valeur: num(broker.leaders), libelle: t('broker.leaders'), picto: 'crown', niveau: stale ? 'mute' : undefined, href: here, testid: 'broker-replicas-leaders' },
    { id: 'followers', valeur: num(broker.followers), libelle: t('broker.followers'), niveau: stale ? 'mute' : undefined, href: here, testid: 'broker-replicas-followers' },
    { id: 'isr', valeur: num(broker.out_of_isr), libelle: t('broker.outOfIsr'), niveau: stale ? 'mute' : broker.out_of_isr > 0 ? 'warn' : 'ok', href: here, testid: 'broker-replicas-out-of-isr' },
    { id: 'moving', valeur: num(moving), libelle: t('broker.moving'), niveau: stale ? 'mute' : undefined, href: here, testid: 'broker-replicas-moving' },
  ]);
  // The detail open is in the address: `rep=<topic>` or `rep=<topic>/<partition>` (a topic name never holds a slash). It goes with the page of the broker:
  // another broker or another cluster, and it closes.
  const rep = $derived(router.query.get('rep'));
  const opened = $derived.by(() => {
    if (!rep) return null;
    const cut = rep.lastIndexOf('/');
    const n = cut < 0 ? NaN : Number(rep.slice(cut + 1));
    return cut >= 0 && Number.isInteger(n) && n >= 0 ? { topic: rep.slice(0, cut), partition: n } : { topic: rep, partition: null };
  });
  const pick = (topic: string, partition: number | null = null) => {
    const next = partition === null ? topic : `${topic}/${partition}`;
    router.set({ rep: rep === next ? null : next });
  };
  let seen = untrack(() => `${cluster}|${id}`);
  $effect(() => {
    const now = `${cluster}|${id}`;
    if (now === seen) return;
    seen = now;
    if (untrack(() => router.query.get('rep'))) router.set({ rep: null });
  });
  $effect(() => {
    onside?.(opened ? detail : undefined);
  });
  $effect(() => () => onside?.(undefined));
  // The states that are not the plain one, each said in a sentence above the views (never a blank pane): a broker lost at the date, a source gone silent,
  // so many replicas that the picture groups them, a date in the past.
  const lost = $derived(!!broker.lost);
  const silent = $derived(stale && broker.stale_since ? { since: timeOfDay(broker.stale_since, true), values: broker.values_at ? timeOfDay(broker.values_at, true) : '' } : null);
  const crowded = $derived(view === 'now' && !lost && replicas.length > FAMILY_THRESHOLD);
  const show = (v: string) => router.set({ view: v === 'now' ? null : v });
</script>

{#snippet detail()}
  {#if opened}
    {#key `${opened.topic}|${opened.partition}`}
      <ReplicaSheet {cluster} {id} topic={opened.topic} partition={opened.partition} items={replicas.filter((r) => r.topic === opened.topic)} onpick={(topic, p) => pick(topic, p)} onclose={() => router.set({ rep: null })} />
    {/key}
  {/if}
{/snippet}

<div class="strip"><Indicators items={band} testid="broker-replicas-indicators" /></div>
<div class="views"><ViewSwitch {items} valeur={view} onchange={show} /></div>

{#if lost}
  <p class="note bad" data-testid="broker-replicas-lost">{t('phys.rep.lost')}</p>
{:else if silent}
  <p class="note" data-testid="broker-replicas-stale">{silent.values ? t('phys.rep.stale', { since: silent.since, values: silent.values }) : t('phys.rep.staleNoValues', { since: silent.since })}</p>
{/if}
{#if at !== undefined}
  <p class="note" data-testid="broker-replicas-past">{t('phys.rep.past', { at: dateTime(at) })}</p>
{/if}
{#if crowded}
  <p class="note" data-testid="broker-replicas-cap" data-replicas={replicas.length}>{t('phys.rep.cap', { n: num(replicas.length), threshold: num(FAMILY_THRESHOLD), blocks: num(MAX_BLOCKS) })}</p>
{/if}

{#if view === 'now' && lost}
  <p class="muted" data-testid="broker-replicas-none">{t('phys.rep.lostNone')}</p>
{:else if view === 'now'}
  <BrokerInside {cluster} {id} {at} {replicas} {moving} logDirs={broker.log_dirs} onopen={(r) => pick(r.topic, r.partition)} onpick={(topic) => pick(topic)} />
{:else if view === 'compare'}
  <section class="panel zone" data-anchor="inside" data-testid="broker-inside-compare"><BrokerCompare {cluster} {id} {at} /></section>
{:else if view === 'time'}
  <ReplicasTime {cluster} {id} {at} />
{:else}
  <ReplicasRank {cluster} {id} {at} onpick={(topic) => pick(topic)} />
{/if}

<style>
  .strip {
    margin-bottom: var(--s3);
  }
  .note {
    margin: 0 0 var(--s3);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    font-size: var(--t2);
  }
  .note.bad {
    border-color: var(--bad);
  }
  .views {
    display: flex;
    justify-content: flex-end;
    margin-bottom: var(--s3);
  }
</style>
