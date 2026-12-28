<script lang="ts">
  import { room as measured } from '../../lib/room';
  // Exploitation › Contrôles: is my configuration sound? One read, the latest of the collection: the past is not judged.
  import { untrack, type Snippet } from 'svelte';
  import PhotoButton from '../../components/compose/PhotoButton.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import ObjectActs from '../../components/ObjectActs.svelte';
  import Card from '../../components/frame/Card.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import { checksApi, type CheckId, type ChecksFull } from '../../lib/api/checks';
  import { listJob, type Format } from '../../lib/export';
  import { duration, timeOfDay } from '../../lib/format';
  import { keep } from '../../lib/links';
  import { viewPhoto } from '../../lib/photoView';
  import type { Etat } from '../../lib/frame.svelte';
  import { t, tn, type Key } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { again } from '../../lib/again.svelte';
  import { router } from '../../lib/router.svelte';
  import { readAddress } from './address';
  import { clusters } from '../../lib/clusters.svelte';
  import Side from './Side.svelte';
  import { advice, lines, shown as shownOn } from './side';
  import Brokers from './Brokers.svelte';
  import Copies from './Copies.svelte';
  import Families from './Families.svelte';
  import Few from './Few.svelte';
  import Mark from './Mark.svelte';
  import Rows, { type Box } from './Rows.svelte';
  import { BROKER_ROWS, FEW_TOPICS, figures, isStale, pill, racksOf, verdict, type Context, type Mark as Sign } from './shape';

  let { cluster, screenId, fil, banners }: { cluster: string; screenId: string; fil?: { label: string; type?: string; href: string }[]; banners?: Snippet } = $props();

  /** The pace at which the configuration is read again. */
  const EVERY_MS = 30_000;
  const poll = new Poll();
  let report = $state.raw<ChecksFull | null>(null);
  $effect(() => {
    const c = cluster;
    return untrack(() => {
      report = null;
      poll.reset();
      poll.start(
        async (signal) => {
          const r = await checksApi.checksFull(c, signal);
          if (!signal.aborted) report = r;
        },
        true,
        EVERY_MS,
      );
      return () => poll.stop();
    });
  });

  const failed = $derived(poll.status === 'failed');
  const context = $derived<Context>({ words: { t: (k, v) => t(k as Key, v), tn: (k, n, v) => tn(k as Parameters<typeof tn>[0], n, v) }, clock: (ms) => timeOfDay(ms), duration, failed });
  const stale = $derived(!!report && isStale(report, failed));
  const address = $derived(readAddress(router.query));
  const shown = $derived(report ? shownOn(report, address) : undefined);
  const todo = $derived(report ? advice(report, context, stale) : undefined);
  const etat = $derived<Etat | undefined>(
    report && todo ? { ...pill(report, context), conseils: [{ texte: todo.texte, gras: todo.gras, texteTestid: 'checks-advice', ...(todo.health ? { href: keep('/koncierge/health', { cluster }) } : {}) }] } : undefined,
  );

  const name = $derived(clusters.list.find((c) => c.id === cluster)?.name ?? cluster);
  const noted = $derived(shown?.kind === 'broker' ? { kind: 'broker', name: String(shown.id) } : shown?.kind === 'topic' ? { kind: 'topic', name: shown.name } : { kind: 'cluster', name });
  let noteHost = $state<HTMLElement>();
  const photo = () => (report ? viewPhoto({ name: router.route.name, params: router.route.params, path: router.path, query: router.query, clusterName: name, at: report.at }) : null);
  const exportJob = (format: Format, at: number) =>
    listJob({ cluster, view: 'checks', at, filters: {}, format: format === 'json' ? 'json' : 'csv', first: 0, read: async () => ({ items: lines(report!), total: lines(report!).length }) });
  const items = $derived(report ? figures(report, context).map((f) => ({ ...f, testid: `checks-figure-${f.id}` })) : []);
  const answer = $derived(report ? verdict(report, context) : undefined);

  const legend = $derived.by(() => {
    if (!report) return undefined;
    const has = (s: 'severe' | 'warn' | 'info') => report!.checks.some((c) => c.level === s);
    const out = [{ signe: passed, texte: stale ? t('cb.key.passedAt', { time: timeOfDay(report.at) }) : t('cb.key.passed') }];
    if (has('severe')) out.push({ signe: severe, texte: t('cb.key.severe') });
    if (has('warn')) out.push({ signe: warned, texte: t('cb.key.warn') });
    if (has('info')) out.push({ signe: told, texte: t('cb.key.info') });
    if (report.population.brokers.some((b) => b.config === 'unread')) out.push({ signe: unread, texte: t('cb.key.unread') });
    if (report.checks.some((c) => c.state === 'found')) out.push({ signe: apartKey, texte: t('cb.key.apart') });
    const fams = report.population.families;
    if (fams.some((f) => f.state === 'no_majority')) out.push({ signe: torn, texte: t('cb.key.torn') });
    if (fams.some((f) => f.state === 'small')) out.push({ signe: small, texte: t('cb.key.smallNone') });
    return out;
  });

  const read = (lu: string) => router.set({ lu }, false);
  /** The whole of one check on the right. */
  const whole = (control: CheckId) => router.set({ control, lu: null }, false);

  let room = $state({ w: 0, h: 0 });
  // Under 48 px a rack shows no broker: with very many racks the drawing scrolls sideways.
  const racks = $derived(report ? racksOf(report.population.brokers).length : 0);
  const leastWidth = $derived(racks > 4 ? 478 + 60 * racks : 0);
  // Nothing narrows to one element: a second click does nothing; Escape and a click in the empty let go of the choice.
  const gestures = again({ narrow: () => null, widen: () => null, params: ['lu', 'control'] });
  let inner = $state(1440);
</script>

{#snippet key(mark: Sign)}<svg width="15" height="16" viewBox="0 0 15 16" aria-hidden="true"><Mark x={0.5} y={8} {mark} label="" /></svg>{/snippet}
{#snippet passed()}{@render key(stale ? 'past' : 'ok')}{/snippet}
{#snippet severe()}{@render key('bad')}{/snippet}
{#snippet warned()}{@render key('warn')}{/snippet}
{#snippet told()}{@render key('info')}{/snippet}
{#snippet unread()}{@render key('unsure')}{/snippet}
{#snippet apartKey()}<svg width="15" height="16" viewBox="0 0 15 16" aria-hidden="true"><rect x="1" y="1.5" width="13" height="13" rx="4" fill="var(--surface)" stroke="var(--text)" stroke-width="1.6" /></svg>{/snippet}
{#snippet torn()}<svg width="15" height="16" viewBox="0 0 15 16" aria-hidden="true"><rect x="1" y="1.5" width="13" height="13" rx="3" fill="url(#gd-missing)" stroke="var(--muted)" /></svg>{/snippet}
{#snippet small()}<svg width="15" height="16" viewBox="0 0 15 16" aria-hidden="true"><rect x="2" y="2.5" width="11" height="11" rx="2" fill="var(--surface)" stroke="var(--muted)" stroke-dasharray="2 1.5" /></svg>{/snippet}

{#snippet population(box: Box)}
  {#if report}
    {@const few = report.population.topics_total <= FEW_TOPICS}
    {#if BROKER_ROWS.includes(box.check)}
      <Brokers {box} {report} {stale} {context} narrow={inner <= 1280} />
    {:else if box.check === 'min_isr_one'}
      <Copies {report} {box} {stale} narrow={inner <= 1280} onpick={read} onrow={() => whole(box.check)} />
    {:else if box.check === 'family_outlier' && few}
      <Few {box} {report} {stale} {context} />
    {:else if box.check === 'family_outlier'}
      <Families {report} {box} {stale} {context} narrow={inner <= 1280} chosen={router.query.get('lu')} onpick={read} onrow={() => whole(box.check)} />
    {/if}
  {/if}
{/snippet}

{#snippet column()}
  {#if report && shown}
    <Side {cluster} {report} {shown} {context} onread={read} />
  {/if}
{/snippet}
{#snippet foot()}
  {#if report}
    {#if photo()}<PhotoButton photo={() => photo()!} title={name} object={{ cluster, name: cluster }} testid="checks-photo" />{/if}
    {#key `${noted.kind}:${noted.name}`}<ObjectActs {cluster} object={noted} host={noteHost} />{/key}
    <ExportButton {cluster} view="checks" title={t('export.title.list')} at={undefined} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={async () => lines(report!).length} what={t('export.what.list')} />
  {/if}
{/snippet}

<svelte:window bind:innerWidth={inner} onkeydown={gestures.escape} />

<Screen id={screenId} {fil} {etat} tient conseilsEnTete pied={foot} voies={shown?.kind === 'broker' || shown?.kind === 'topic' ? [] : [{ href: keep(`/c/${encodeURIComponent(cluster)}/flow`, { view: 'physical' }), testid: 'checks-flow-physical', title: t('flow.viewHelp') }]} droite={report ? column : undefined} droiteSansTitre>
  {@render banners?.()}
  <div class="note-host" bind:this={noteHost} data-testid="note-host"></div>
  {#if report}
    <Indicators {items} verdict={answer} testid="checks-band" />
  {/if}
  <Card testid="checks" plein={!!report} legende={legend}>
    {#if report}
      <DrawDefs />
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="room" onclick={gestures.outside} {@attach measured((w, h) => { room.w = w; room.h = h; })}>
        {#if room.w > 0}
          <Rows {report} {population} w={Math.max(room.w, 900, leastWidth)} h={room.h} narrow={inner <= 1280} {stale} {context} chosen={address.control} onpick={whole} />
        {/if}
      </div>
    {:else if failed}
      <Empty testid="checks-failed" phrase={t('cb.failed', { msg: poll.message })} action={{ texte: t('cb.retry'), testid: 'checks-retry', onclick: () => poll.reload() }} />
    {:else if poll.status === 'nodata'}
      <Empty testid="no-data" phrase={t('fi.etat.before')} />
    {:else}
      <p class="muted loading">{t(poll.status === 'waiting' ? 'panel.firstReading' : 'common.loading')}</p>
    {/if}
  </Card>
</Screen>

<style>
  /* The drawing is as high as the card, which scrolls when it needs more. */
  .room {
    height: 100%;
    min-height: 0;
    overflow-x: auto;
  }
</style>
