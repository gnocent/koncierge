<script lang="ts">
  import { room as measured } from '../../lib/room';
  // The health of Koncierge: does it see everything, and will it last? This file puts the panes, the figures and the card
  // together. Everything is read from the memory of the server (lib/health.svelte.ts); nothing here asks a cluster.
  import ActionBar from '../../components/frame/ActionBar.svelte';
  import Card from '../../components/frame/Card.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators, { type Indicateur } from '../../components/frame/Indicators.svelte';
  import PanelTabs from '../../components/frame/PanelTabs.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import DiagnosticDialog from '../../components/DiagnosticDialog.svelte';
  import type { Etat } from '../../lib/frame.svelte';
  import { lineFits } from '../../lib/topFit';
  import { bytes, dateTime, duration, locale, num, timeOfDay, tz } from '../../lib/format';
  import { health } from '../../lib/health.svelte';
  import { href, router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { t, tn } from '../../lib/i18n';
  import type { Tr } from '../../lib/fleetSummary';
  import PhotoButton from '../../components/compose/PhotoButton.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import { exportName, toCSV, toJSON, type Format, type Job } from '../../lib/export';
  import type { HealthSource } from '../../lib/api/platform';
  import Koncierge from './Koncierge.svelte';
  import Others from './Others.svelte';
  import Side from './Side.svelte';
  import Sources from './Sources.svelte';
  import { boxes, chosen, todoOf, columns, CROWD, lines, named, rowCauses, rows, shown, topline, type Say } from './shape';

  let diagnostic = $state(false);
  const data = $derived(health.data);
  const down = $derived(health.down ? health.lastOkAt : 0);
  const summary = $derived(health.summary);

  const day = (ms: number) => {
    const far = ms - Date.now() > 300 * 86_400_000;
    return new Date(ms).toLocaleDateString(locale(), { day: 'numeric', month: 'long', year: far ? 'numeric' : undefined, ...tz() });
  };
  const say: Say = { t: t as Tr['t'], tn: tn as Tr['tn'], age: duration, size: bytes, time: (ms) => timeOfDay(ms), date: day, num };
  // The short words as soon as the long ones would be cut; the long ones then stay in the bubble of each figure.
  let width = $state(0);
  const top = $derived.by(() => {
    if (!data) return null;
    const long = topline(data, down, say);
    if (lineFits(long.verdict, long.items, width)) return { ...long, full: undefined };
    return { ...topline(data, down, say, true), full: long.items };
  });
  // The words of the verdict under it: the two never say another thing.
  const etat = $derived<Etat | undefined>(top ? { niveau: summary.level === 'ok' || summary.level === 'warn' || summary.level === 'bad' ? summary.level : 'mute', texte: top.verdict.nom } : undefined);
  // The drawing takes the room of the card, and is scrolled when its lines ask for more.
  let room = $state({ w: 0, h: 0 });
  const all = $derived(data ? rows(data) : []);
  const at = $derived(columns(room.w));
  // Past the crowd, the clusters that are well stand in boxes under the lines; the field keeps those it names in both.
  let query = $state('');
  const split = $derived(shown(all));
  const list = $derived(named(split.named, query));
  const rest = $derived(named(split.rest, query));
  const causes = $derived(list.map((r) => rowCauses(r, say)));
  const under = $derived(boxes(rest.length, at.large).height);
  const placed = $derived(lines(room.h - under, causes.map((c) => c.length > 0), at.large));
  const height = $derived(Math.max(room.h, placed.end + under + 8));
  const most = $derived(Math.max(0, ...all.map((r) => r.perDay ?? 0)));
  const gathered = $derived(rest.length ? { count: rest.length, perDay: rest.reduce((a, r) => a + (r.perDay ?? 0), 0), y: placed.end + 28 + (under - 32) / 2 } : undefined);
  const items = $derived<Indicateur[]>((top?.items ?? []).map((i, n) => ({ ...i, bulle: top?.full?.[n].libelle, testid: i.id === 'memory' ? 'health-memory' : `health-ind-${i.id}` })));
  // What the right side reads. Without a parameter the screen chooses, and writes nothing in the address.
  const asked = $derived(router.query.get('cluster'));
  const read = $derived(chosen(all, asked, router.query.get('source')));
  let fails = $state(false);
  // A second click on what the address names closes it.
  const pick = (cluster: string, source?: HealthSource) => {
    fails = false;
    const same = asked === cluster && (router.query.get('source') ?? undefined) === source;
    router.set(same ? { cluster: null, source: null } : { cluster, source: source ?? null }, false);
  };

  const exportLines = () => [
    ...(data?.clusters ?? []).flatMap((c) => c.cells.map((x) => ({ kind: 'source', cluster: c.id, source: x.source, state: x.state, level: x.level, age_ms: x.age_ms < 0 ? null : x.age_ms }))),
    ...(data?.errors ?? []).map((e) => ({ kind: 'error', cluster: e.cluster, source: e.source, count: e.count, last_at: e.last_at, error: e.sample })),
  ];
  const exportJob = (format: Format, when: number): Job => ({
    once: true,
    run: async () => {
      // Dated by the reading it holds: a server gone mute leaves an old one.
      const e = { cluster: 'all', view: 'health', at: data?.at ?? when, filters: {}, items: exportLines() };
      const blob = new Blob([format === 'csv' ? toCSV(e) : toJSON(e)], { type: format === 'csv' ? 'text/csv;charset=utf-8' : 'application/json' });
      return { name: exportName(e.cluster, e.view, e.at, format), blob, rows: e.items.length };
    },
  });

  // The page is of no cluster: the photo is filed under the one that is read. A photo of a view is its title and its link.
  const photo = () => {
    const c = read!.row.c;
    return { kind: 'view' as const, clusters: [c.id], object: c.name, at: data!.at, title: t('kh.page.title'), link: `/koncierge/health?cluster=${encodeURIComponent(c.id)}` };
  };

  const legende = $derived([
    { signe: ok, texte: t('kb.sign.ok') },
    { signe: pace, texte: t('kb.sign.pace') },
    { signe: warn, texte: t('kb.sign.warn') },
    { signe: bad, texte: t('kb.sign.bad') },
    { signe: off, texte: t('kb.sign.off') },
    { signe: ribbonSign, texte: t('kb.sign.width') },
  ]);
</script>

{#snippet box(tone: string)}<svg width="24" height="13" viewBox="0 0 24 13"><rect class="box {tone}" x=".75" y=".75" width="22.5" height="11.5" rx="4" /></svg>{/snippet}
{#snippet ok()}{@render box('ok')}{/snippet}
{#snippet warn()}{@render box('warn')}{/snippet}
{#snippet bad()}{@render box('bad')}{/snippet}
{#snippet off()}{@render box('off')}{/snippet}
{#snippet pace()}<svg width="8" height="13" viewBox="0 0 8 13"><path class="pace" d="M4 0v13" /></svg>{/snippet}
{#snippet ribbonSign()}<svg width="26" height="13" viewBox="0 0 26 13"><defs><linearGradient id="kb-sign" x1="0" x2="1"><stop offset="0" class="from" /><stop offset="1" class="to" /></linearGradient></defs><rect y="2" width="26" height="9" rx="2" fill="url(#kb-sign)" /></svg>{/snippet}

{#snippet titre()}<h1>{t('kh.page.title')}</h1>{/snippet}
<!-- Line 2 is for the super administrators, as the bundle is: to anyone else there is no link to the rights. -->
{#snippet panes()}
  <PanelTabs
    items={[
      { id: 'health', titre: t('kr.page.nav.health'), href: href('/koncierge/health'), testid: 'koncierge-tab-health' },
      { id: 'rights', titre: t('kr.nav.rights'), href: href('/koncierge/rights'), testid: 'health-to-rights' },
    ]}
    courant="health"
  />
{/snippet}
{#snippet bar()}
  <ActionBar items={[{ id: 'diagnostic', libelle: t('kh.diag.button'), onclick: () => (diagnostic = true), testid: 'diagnostic-open' }]} />
{/snippet}
{#snippet side()}
  {#if data}<Side {data} {read} todo={todoOf(data, down, say)} {say} {fails} onpick={pick} />{/if}
{/snippet}
{#snippet foot()}
  {#if read}<PhotoButton {photo} title={t('kh.page.title')} object={{ cluster: read.row.c.id, name: read.row.c.name }} testid="health-photo" />{/if}
  <ExportButton cluster="all" view="health" title={t('kb.export.title')} at={undefined} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={async () => exportLines().length} />
{/snippet}
<Screen droite={data ? side : undefined} pied={data ? foot : undefined} droiteSansTitre conseilsEnTete={false} id="sante" {etat} {titre} tient volets={session.info?.super ? panes : undefined} actions={session.info?.super ? bar : undefined} aide={data ? t('kb.help', { since: dateTime(data.started_at) }) : undefined}>
  <div class="page" data-testid="health-page">
    {#if diagnostic}<DiagnosticDialog onclose={() => (diagnostic = false)} />{/if}
    {#if !data || !top}
      <p class="muted">{down ? t('kh.line.down.never') : t('kh.page.loading')}</p>
    {:else}
      <div class="figures" bind:clientWidth={width} data-testid="health-verdict" data-level={top.verdict.niveau}>
        {#snippet band()}<Indicators testid="health-resources" verdict={top.verdict} {items} />{/snippet}
        <!-- A server that no longer answers: the figures are those of the last state it gave. -->
        {#if down}<div data-testid="health-old">{@render band()}</div>{:else}{@render band()}{/if}
      </div>
      <Card testid="health-grid-block" plein {legende}>
        <!-- Without a cluster, Koncierge still has its volume and the day it is full. -->
        <div class="drawing" {@attach measured((w, h) => { room.w = w; room.h = h; })}>
          {#if !data.clusters.length}
            <div class="empty" style:width="{at.R0}px">
              <Empty testid="health-empty" phrase={t('kb.empty.phrase')} action={session.info?.super ? { texte: t('kb.empty.add'), testid: 'health-add-cluster', href: href('/clusters/new') } : undefined} />
            </div>
          {/if}
          {#if data.clusters.length > CROWD}
            <input type="search" class="find" style:width="{at.S0 - at.A - 16}px" placeholder={t('kb.find')} aria-label={t('kb.find')} bind:value={query} data-testid="health-filter" />
          {/if}
          {#if query && !list.length && !rest.length}<p class="muted none">{t('kb.others.none')}</p>{/if}
          {#if room.w}
            <svg width={at.K1 + 14} {height} viewBox="0 0 {at.K1 + 14} {height}" data-testid="health-drawing">
              <Koncierge {data} all={list} {causes} {at} {placed} {height} {say} top={most} {gathered} onfails={() => (fails = !fails)} onpick={pick} />
              {#if data.clusters.length}<Sources all={list} {causes} {at} {placed} {say} down={!!down} crowd={data.clusters.length > CROWD} read={read && { id: read.row.c.id, source: read.cell?.source }} onpick={pick} />{/if}
              {#if rest.length}<Others {rest} {at} y={placed.end} {say} down={!!down} onpick={pick} />{/if}
            </svg>
          {/if}
        </div>
      </Card>
    {/if}
  </div>
</Screen>

<style>
  .page {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
  }
  .page > :global(.carte) {
    flex: 1;
  }
  .page :global(.carte > .dedans) {
    display: flex;
    flex-direction: column;
  }
  .drawing {
    flex: 1;
    min-height: 20rem;
    overflow: auto;
    position: relative;
  }
  .empty {
    position: absolute;
    top: var(--s6);
    left: 0;
  }
  .find {
    position: absolute;
    top: var(--s2);
    left: var(--s3);
  }
  .none {
    position: absolute;
    top: 3rem;
    left: var(--s3);
  }
  svg {
    display: block;
  }
  h1 {
    margin: 0;
    font-size: var(--t4);
  }
  .figures {
    margin-bottom: var(--s2);
  }
  .box {
    stroke-width: 1.5;
  }
  .box.ok {
    fill: color-mix(in srgb, var(--ok) 14%, var(--surface));
    stroke: var(--ok);
  }
  .box.warn {
    fill: color-mix(in srgb, var(--warn) 10%, var(--surface));
    stroke: var(--warn);
  }
  .box.bad {
    fill: color-mix(in srgb, var(--bad) 10%, var(--surface));
    stroke: var(--bad);
  }
  .box.off {
    fill: none;
    stroke: var(--border-strong);
    stroke-dasharray: 3 3;
  }
  .pace {
    stroke: var(--text);
    stroke-opacity: 0.6;
    stroke-width: 1.5;
  }
  .from,
  .to {
    stop-color: var(--series-1);
  }
  .from {
    stop-opacity: 0.35;
  }
</style>
