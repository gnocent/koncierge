<script lang="ts">
  // Topic › Configuration: how long are the messages kept, and what was set? The answer and the figures, the line of choice, then what is
  // really kept; the schemas, the access, the masking and the batches take the place of the card.
  import { tick, untrack } from 'svelte';
  import Access from '../../../components/Access.svelte';
  import ConfigEditor from '../../../components/ConfigEditor.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import FilterLine from '../../../components/frame/FilterLine.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import TopicBatches from '../../../components/TopicBatches.svelte';
  import TopicMasking from '../../../components/TopicMasking.svelte';
  import ExportButton from '../../../components/ExportButton.svelte';
  import TopicSchemas from '../../../components/TopicSchemas.svelte';
  import { textWidth } from '../../../lib/fitText';
  import { advice, type Gesture } from './advice';
  import { calculation, proposal } from '../../../lib/retentionEffective';
  import { session } from '../../../lib/session.svelte';
  import { api, type ConfigAnswer, type TopicReader } from '../../../lib/api';
  import { snapshotJob, type Format } from '../../../lib/export';
  import { dateTime } from '../../../lib/format';
  import { clusters } from '../../../lib/clusters.svelte';
  import { t, tn } from '../../../lib/i18n';
  import { Poll } from '../../../lib/poll.svelte';
  import { enc, href, router } from '../../../lib/router.svelte';
  import type { TabProps } from '../tabs';
  import Boxes from './Boxes.svelte';
  import { boxesFrame, type Only } from './boxes';
  import Detail from './Detail.svelte';
  import { again } from '../../../lib/again.svelte';
  import { settingsFacts } from './facts';
  import { keptFrame, keptMin } from './kept';
  import Kept from './Kept.svelte';
  import { valueSay } from './say';
  import { settingRows } from './table';
  import Table from './Table.svelte';
  import { topline } from './top';

  let { cluster, name, base, keep, at, topic, mute, shut, withSchemas, configSeed, seedDone, masking, maskingDenied, hidden, droite = $bindable(), pied = $bindable(), conseils = $bindable(), edit = $bindable() }: TabProps = $props();

  let config = $state.raw<ConfigAnswer | null>(null);
  let readers = $state.raw<TopicReader[] | null>(null);
  const poll = new Poll();
  $effect(() => {
    const [c, n, d] = [cluster, name, at];
    untrack(() => {
      config = null;
      readers = null;
      poll.reset();
      poll.start(
        async (signal) => {
          // The settings are read from the cluster now: a past date only knows those the topic holds.
          const [cfg, groups] = await Promise.all([d === undefined ? api.topicConfig(c, n, signal) : null, api.topicGroups(c, n, d, signal).catch(() => null)]);
          if (signal.aborted) return;
          config = cfg;
          readers = groups;
        },
        d === undefined,
        60_000,
      );
    });
    return () => poll.stop();
  });
  const failed = $derived(poll.status === 'failed');

  const facts = $derived(settingsFacts({ topic, config, readers, past: at !== undefined }));
  const stale = $derived(mute ?? facts.stale ?? undefined);
  const top = $derived(topline({ facts, stale: stale === undefined ? undefined : stale / 1000, now: Date.now() / 1000, past: at !== undefined, words: { t, tn } }));

  const asked = $derived(router.query.get('view'));
  const view = $derived(asked === 'access' || asked === 'masking' || asked === 'batches' || (asked === 'schemas' && withSchemas) ? asked : null);
  const asks = $derived(router.query.get('only'));
  const only = $derived<Only | undefined>(asks === 'set' || asks === 'default' ? asks : undefined);
  const all = $derived(router.query.get('all') === '1');
  const lu = $derived(router.query.get('lu'));
  const chosen = $derived(facts.settings.find((s) => lu === `setting:${s.key}`)?.key ?? facts.settings[0]?.key ?? '');
  const pick = (key: string) => router.set({ lu: `setting:${key}` }, false);
  // What can be written: nothing at a past date, on a shut cluster, or while the settings cannot be read.
  const blocked = $derived(config?.reason ? t(`action.config.blocked.${config.reason}`) : '');
  const writes = $derived(shut === null && at === undefined);
  let editor = $state<ConfigEditor>();
  // A setting sent back to its default takes the form over from the plan, until another plan arrives.
  let reverted = $state.raw<Record<string, null>>();
  $effect(() => {
    void configSeed;
    reverted = undefined;
  });
  // « Modifier » beside the schemas, the access or the masking goes back to the settings, then opens the form.
  async function change() {
    if (view !== null) {
      router.set({ view: null });
      await tick();
    }
    editor?.begin();
  }
  $effect(() => {
    edit = writes ? { run: () => void change(), blocked: blocked || undefined } : undefined;
    return () => {
      edit = undefined;
    };
  });
  const detailed = $derived(view === null ? facts.settings.find((s) => s.key === chosen) : undefined);
  $effect(() => {
    droite = detailed ? detail : undefined;
    return () => {
      droite = undefined;
    };
  });

  const table = $derived(router.query.get('form') === 'table');
  const q = $derived(router.query.get('q') ?? '');
  // The settings shown, at the filters of the screen; a sensitive value is not in what the API serves.
  const shownKeys = $derived(view === null ? settingRows({ facts, only, q: table ? q : '', words: { t, tn } }).map((r) => r.setting) : []);
  const exported = (format: Format, when: number) =>
    snapshotJob({
      cluster,
      view: 'topic-config',
      at: when,
      filters: { topic: name, only, q: (table && q) || undefined },
      format: format === 'json' ? 'json' : 'csv',
      items: () => shownKeys.map((s) => ({ key: s.key, value: s.sensitive ? undefined : s.value, source: s.source, default: s.sensitive ? undefined : s.default?.value })),
    });
  $effect(() => {
    pied = shownKeys.length ? foot : undefined;
    return () => {
      pied = undefined;
    };
  });

  // « Que faire ? »: nothing on a past date, nor beside the schemas, the access, the masking or the batches.
  const HREF = { koncierge: () => href('/koncierge/health'), rights: () => (session.info?.super ? href('/koncierge/rights') : undefined) };
  function gesture(g: Gesture) {
    if (g.kind === 'link') return { href: HREF[g.to]() };
    const said = topic.retention ? [proposal(topic.retention)?.text, calculation(topic.retention)].filter(Boolean).join(' ') : '';
    // Who cannot write is told why, and given no button.
    if (shut !== null) return { bulle: said };
    if (blocked) return { bulle: said, suite: why };
    return { bulle: said, testid: 'retention-propose', action: { texte: g.label, run: () => editor?.edit({ key: 'retention.bytes', value: String(g.bytes), source: 'DYNAMIC_TOPIC_CONFIG' }) } };
  }
  $effect(() => {
    const known = at === undefined && view === null && (config !== null || failed);
    conseils = !known ? [] : advice({ facts, reader: shut === 'reader', stale: stale === undefined ? undefined : stale / 1000, words: { t, tn } }).map((a) => ({ texte: a.texte, texteTestid: a.testid ?? 'topic-settings-advice', ...(a.gesture ? gesture(a.gesture) : {}) }));
    return () => {
      conseils = undefined;
    };
  });

  const framed = (w: number) => boxesFrame({ facts, w, only, all, value: (s) => valueSay(s, s.key, { t, tn }), measure: (text) => textWidth(text, '13px sans-serif') });
  // At the narrowest width the screen is drawn for: the lines below the boxes are then at their most.
  const nominal = $derived(framed(970));
  const above = $derived(facts.partitions.length ? keptMin(facts) + 14 : 34);
  const filters = $derived(
    (['set', 'default'] as const).flatMap((id) => {
      const n = id === 'set' ? facts.mine.length : facts.rest.length;
      return n || only === id ? [{ id, texte: t(id === 'set' ? 'tset.box.setHere' : 'tset.box.atDefault'), compte: String(n), signe: id === 'set' ? solid : dashed, on: only === id, testid: `config-only-${id}` }] : [];
    }),
  );
  const legend = $derived([
    ...(facts.partitions.length ? [{ signe: time, texte: t('tset.kept.sign.kept') }, ...(facts.early ? [{ signe: early, texte: t('tset.kept.sign.early') }] : []), { signe: used, texte: t('tset.kept.sign.used') }] : []),
    ...(facts.settings.length ? [{ signe: standard, texte: t('tset.box.default') }] : []),
  ]);

  const rows = $derived(table ? settingRows({ facts, only, q, words: { t, tn } }) : []);
  const forms = [
    { forme: 'drawing' as const, id: 'drawing', testid: 'config-form-drawing' },
    { forme: 'table' as const, id: 'table', testid: 'config-form-table' },
  ];
  const choices = $derived([
    { value: 'settings', text: t('tset.axis.settings'), tag: facts.mine.length ? String(facts.mine.length) : undefined, testid: 'config-view-settings' },
    ...(withSchemas ? [{ value: 'schemas', text: t('topic.tab.schemas'), testid: 'topic-tab-schemas' }] : []),
    { value: 'access', text: t('topic.tab.access'), testid: 'topic-tab-access' },
    { value: 'masking', text: t('topic.tab.masking'), tag: hidden ? String(hidden) : undefined, tagTestid: 'masking-count', testid: 'topic-tab-masking' },
  ]);
  const { escape, outside } = again({ narrow: () => null, widen: () => null });
</script>

<svelte:window onkeydown={escape} />

{#snippet detail()}
  {#if detailed}
    {@const s = detailed}
    <Detail {s} {facts} {name} {base} {keep} past={at !== undefined} onchange={writes && !blocked ? () => editor?.edit(s) : undefined} onrevert={writes && !blocked ? () => (reverted = { [s.key]: null }) : undefined} />
  {/if}
{/snippet}
{#snippet foot()}
  <ExportButton {cluster} view="topic-config" title={t('bset.export.title')} {at} filters={{ topic: name }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exported} what={t('bset.export.what')} />
{/snippet}
{#snippet why()}<span class="muted" data-testid="retention-propose-blocked">{blocked}</span>{/snippet}
{#snippet head()}<div class="head"><span>{tn('tset.table.count', facts.settings.length)}</span>{@render find()}</div>{/snippet}
{#snippet find()}<FilterLine compact groupes={[]} actifs={[]} onchange={() => {}} libre={{ titre: t('tset.table.find'), valeur: q, onchange: (v) => router.set({ q: v || null }), testid: 'config-search' }} />{/snippet}
{#snippet solid()}<svg width="18" height="12" viewBox="0 0 18 12" aria-hidden="true"><rect class="s-set" x="0.7" y="0.7" width="16.6" height="10.6" rx="3" /></svg>{/snippet}
{#snippet dashed()}<svg width="18" height="12" viewBox="0 0 18 12" aria-hidden="true"><rect class="s-set s-dash" x="0.7" y="0.7" width="16.6" height="10.6" rx="3" /></svg>{/snippet}
{#snippet standard()}<svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><path class="s-set s-dash" d="M6 0v12" /></svg>{/snippet}
{#snippet rest()}<button type="button" class="more" onclick={() => router.set({ all: '1' }, false)} data-testid="config-rest">{tn('tset.box.showRest', nominal.hidden)}</button>{/snippet}
{#snippet time()}<svg width="24" height="12" viewBox="0 0 24 12" aria-hidden="true"><rect class="s-time" x="0.7" y="0.7" width="22" height="10.6" rx="3" /></svg>{/snippet}
{#snippet early()}<svg width="24" height="12" viewBox="0 0 24 12" aria-hidden="true"><rect width="24" height="12" rx="3" fill="url(#gd-stuck)" /></svg>{/snippet}
{#snippet used()}<svg width="24" height="12" viewBox="0 0 24 12" aria-hidden="true"><rect class="s-used" x="0.7" y="0.7" width="22" height="10.6" rx="3" /></svg>{/snippet}

<div class="figures"><Indicators testid="topic-settings-top" verdict={top.verdict} items={top.items} /></div>
{#if failed && (config || at !== undefined)}
  <p class="failed" role="alert">{poll.message}<button type="button" onclick={() => poll.reload()}>{t('tset.kept.retry')}</button></p>
{/if}
<ChoiceLine name="topic-settings-axis" question={t('topic.tab.config')} axes={choices} axe={view === 'batches' || view === null ? 'settings' : view} onaxe={(v) => router.set({ view: v === 'settings' ? null : v }, false)}
  vues={view === null ? forms : undefined}
  vue={table ? 'table' : 'drawing'}
  onvue={(id) => router.set({ form: id === 'table' ? 'table' : null }, false)} />
{#if view === null && facts.denied && !facts.refused}
  <p class="denied" role="status" data-testid="config-refused">
    {t('config.denied.right', { right: config?.right ?? 'DescribeConfigs' })}
    {facts.collected === null ? '' : t('config.denied.known', { date: dateTime(facts.collected) })}
    {#if session.info?.super}<a href={href('/koncierge/rights')} data-testid="config-denied-rights">{t('kr.nav.rights')}</a>{/if}
  </p>
{/if}
{#if asked === 'schemas' && !withSchemas}<p class="muted" data-testid="config-schemas-absent">{t('donnees.set.schemasAbsent')}</p>{/if}

{#if view === null}
  {#if writes}<div class="editor"><ConfigEditor bind:this={editor} {cluster} topic={name} {blocked} seed={reverted ?? configSeed} bare onclose={() => ((reverted = undefined), seedDone())} /></div>{/if}
  <Card
    testid="topic-settings"
    plein={!table}
    outils={table && facts.settings.length ? head : undefined}
    legende={!table && (config || at !== undefined) ? legend : []}
    filtres={config || at !== undefined ? filters : []}
    onfiltre={(id) => router.set({ only: only === id ? null : id }, false)}
    apres={!table && nominal.hidden > 0 ? rest : undefined}
  >
    {#if !config && at === undefined && !failed}
      <Empty testid="topic-settings-reading" phrase={t('tset.kept.reading')} />
    {:else if !config && at === undefined}
      <Empty testid="topic-settings-failed" phrase={poll.message} action={{ texte: t('tset.kept.retry'), testid: 'topic-settings-retry', onclick: () => poll.reload() }} />
    {:else if table && facts.refused}
      <Empty testid="config-refused" phrase={t('tset.box.refused')} />
    {:else if table}
      <Table {rows} {chosen} onpick={pick} />
    {:else if !facts.partitions.length && !facts.settings.length && !facts.refused}
      <Empty testid="topic-settings-unmeasured" phrase={t(at === undefined ? 'tset.top.unmeasuredWhy' : 'tset.top.pastWhy')} />
    {:else}
      <DrawDefs />
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="held" onclick={outside}>
      <DrawBox label={t('tset.kept.label')} minH={above + nominal.height + 8} minW={900}>
        {#snippet children(w, h)}
          {@const boxes = framed(w)}
          {#if facts.partitions.length}
            <g transform="translate(0 10)"><Kept f={keptFrame({ facts, w, h: Math.max(keptMin(facts), h - boxes.height - 22) })} {facts} /></g>
          {:else}
            <text class="unmeasured" x="14" y="22">{t(at === undefined ? 'tset.top.unmeasuredWhy' : 'tset.top.pastWhy')}</text>
          {/if}
          <g transform="translate(0 {h - boxes.height - 6})"><Boxes f={boxes} {facts} {w} {chosen} onpick={pick} /></g>
        {/snippet}
      </DrawBox>
      </div>
    {/if}
  </Card>
{:else}
  <div class="other">
    {#if view === 'schemas'}
      <TopicSchemas {cluster} {base} {name} />
    {:else if view === 'access'}
      <Access {cluster} {base} type="topic" {name} dots act={shut === null && clusters.changesSecurity(cluster)} />
    {:else if view === 'masking'}
      <TopicMasking {masking} denied={maskingDenied} />
    {:else}
      <TopicBatches {cluster} {name} {at} bare flowHref={keep(`${base}/flow`, { topic: name })} />
    {/if}
  </div>
{/if}

<style>
  .held {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .figures,
  .editor {
    flex: none;
    min-width: 0;
  }
  .editor:empty {
    display: none;
  }
  .other {
    flex: 1;
    min-height: 0;
    min-width: 0;
    overflow: auto;
  }
  .denied {
    margin: 0;
    color: var(--warn-ink);
    font-size: var(--t2);
  }
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
  .head {
    display: flex;
    flex: 1;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
    min-width: 0;
    color: var(--muted);
    font-size: var(--t2);
  }
  .s-set {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.4;
  }
  .s-dash {
    stroke-dasharray: 3 2;
  }
  .more {
    margin-right: var(--s3);
    padding: 0;
    border: none;
    background: none;
    color: var(--accent);
    font-weight: 600;
    font-size: var(--t2);
  }
  .unmeasured {
    fill: var(--muted);
    font-size: var(--t2);
  }
  .s-time {
    fill: color-mix(in srgb, var(--series-1) 30%, transparent);
    stroke: var(--series-1);
  }
  .s-used {
    fill: color-mix(in srgb, var(--kept) 30%, transparent);
    stroke: var(--kept);
  }
</style>
