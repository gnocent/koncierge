<script lang="ts">
  // The messages of a cluster: the topic chosen here, then its reading or the writing of messages. Opening the screen reads nothing:
  // every reading is logged. The topic and everything that is read are in the address: permalinks.
  import type { Snippet } from 'svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import Card from '../components/frame/Card.svelte';
  import PanelTabs, { type PanelTab } from '../components/frame/PanelTabs.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import SavedReads from '../components/messages/SavedReads.svelte';
  import { api } from '../lib/api';
  import type { TopicDetail } from '../lib/api/topics';
  import Closed from './messages/produce/Closed.svelte';
  import Produce from './messages/produce/Produce.svelte';
  import Keys from './messages/read/Keys.svelte';
  import { addressOf } from './messages/read/ask';
  import PreviousSaved from './messages/read/PreviousSaved.svelte';
  import Read from './messages/read/Read.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { t, type Key } from '../lib/i18n';
  import { keptKeyFormat } from '../lib/messages/keyFormat';
  import { topicPhoto } from '../lib/photoObjects';
  import { photoSay } from '../lib/photoSay';
  import { enc, href, router } from '../lib/router.svelte';
  import type { Etat } from '../lib/frame.svelte';

  let { cluster, screenId, fil, banners }: { cluster: string; screenId: string; fil?: { label: string; type?: string; href: string }[]; banners?: Snippet } = $props();

  // What one does with messages, as tabs: reading, writing, analysing the keys, the saved readings; the journal of the readings is a link
  // away. Writing is open to who operates a cluster that allows it; otherwise its tab says why, and no form is mounted.
  const MODES = ['read', 'produce', 'keys', 'saved'] as const;
  type Mode = (typeof MODES)[number];
  const TITLES: Record<Mode, Key> = { read: 'msgs.mode.read', produce: 'msgs.mode.produce', keys: 'msgkeys.title', saved: 'msgsaved.title' };
  const info = $derived(clusters.byId(cluster));
  const closedWhy = $derived<'role' | 'setting' | null>(!clusters.operates(cluster) ? 'role' : info?.actions_produce ? null : 'setting');
  // A link that names a saved reading and fills nothing (the one the assistant gives) goes through the saved readings, which fill the sentence.
  const asked = $derived(router.query.has('saved') && router.query.get('wait') !== '1' ? 'saved' : router.query.get('mode'));
  const mode = $derived<Mode>(MODES.find((m) => m === asked) ?? 'read');
  const tab = (m: Mode) => href(router.path, { ...Object.fromEntries(router.query), mode: m === 'read' ? null : m, saved: null });

  const topic = $derived(router.query.get('topic') ?? '');
  const at = $derived(router.num('at'));
  const panes = $derived<PanelTab[]>([
    ...MODES.map((m) => ({ id: m, titre: t(TITLES[m]), href: tab(m), testid: `messages-mode-${m}` })),
    // Who operates the cluster reads the journal of the readings.
    ...(clusters.operates(cluster)
      ? [{ id: 'journal', titre: t('msgs.journal'), href: href(`/c/${enc(cluster)}/journal`, { show: 'reads', object: topic || null, period: '7d' }), testid: 'messages-mode-journal' }]
      : []),
  ]);

  // What the reader says to do with what it read.
  let advised = $state<string | null>(null);
  let shut = $state<'denied' | 'closed'>();
  let droite = $state<Snippet>();
  let beside = $state<Snippet>();
  let exporter = $state<Snippet>();
  let typing = $state('');
  const etat = $derived<Etat>(
    mode === 'read' && shut
      ? { niveau: 'bad', texte: t(`mread.top.${shut}`), conseils: advised ? [{ texte: advised }] : [] }
      : mode !== 'produce'
      ? { niveau: 'ok', texte: t('donnees.msgs.state.ok'), conseils: [{ texte: advised ?? t('donnees.msgs.state.advice') }] }
      : closedWhy
        ? { niveau: 'bad', texte: t('mprod.state.closed'), conseils: typing ? [{ texte: typing }] : [] }
        : { niveau: 'ok', texte: t('mprod.state.open'), conseils: typing ? [{ texte: typing }] : [] },
  );

  // The foot of the column, for the topic chosen: its photo and its annotation, and its place on the machines. Writing reads the topic
  // itself and hands it over.
  let detail = $state.raw<TopicDetail | null>(null);
  let noteHost = $state<HTMLElement>();
  const writes = $derived(mode === 'produce');
  $effect(() => {
    const [c, n] = [cluster, topic];
    detail = null;
    if (!n || writes || at !== undefined) return;
    const ctrl = new AbortController();
    api
      .topic(c, n, undefined, ctrl.signal)
      .then((r) => !ctrl.signal.aborted && (detail = r))
      .catch(() => {});
    return () => ctrl.abort();
  });

  // --- the topics: the last ones read (the picker searches among all of them) --------------------
  const RECENT = 4;
  const memory = $derived(`koncierge.messages.recent.${cluster}`);
  let recent = $state<string[]>([]);
  $effect(() => {
    const key = memory;
    try {
      const list = JSON.parse(localStorage.getItem(key) ?? '[]');
      recent = Array.isArray(list) ? list.filter((x) => typeof x === 'string').slice(0, RECENT) : [];
    } catch {
      recent = [];
    }
  });

  // A new topic leaves the position and the filters of the old one; the cap and the view stay.
  const LEAVE = ['partition', 'cursor', 'last', 'offset', 'from', 'until', 'until_offset', 'around', 'before', 'after', 'key', 'value', 'header', 'field', 'decoded', 'where', 'tail', 'group', 'wait', 'm'];
  function choose(name: string) {
    router.set({ topic: name, ...Object.fromEntries(LEAVE.map((k) => [k, null])) }, false);
    try {
      localStorage.setItem(memory, JSON.stringify([name, ...recent.filter((x) => x !== name)].slice(0, RECENT)));
    } catch {
      // The memory of the last topics is a convenience: without it the list stays short.
    }
    recent = [name, ...recent.filter((x) => x !== name)].slice(0, RECENT);
  }
</script>

{#snippet foot()}
  <ObjectActs {cluster} object={{ kind: 'topic', name: topic }} photo={detail ? () => topicPhoto(detail!, cluster, photoSay) : undefined} host={noteHost} />
  {@render exporter?.()}
{/snippet}

{#snippet tabs()}
  <PanelTabs items={panes} courant={mode} />
{/snippet}

<Screen id={screenId} {fil} {etat} volets={tabs} tient ongletsAuTitre conseilsEnTete={mode === 'read' || mode === 'produce'} droite={mode === 'read' ? droite : mode === 'produce' ? beside : undefined} voies={topic ? [{ href: href(`/c/${enc(cluster)}/flow`, { topic, view: 'physical' }), testid: 'messages-physical', title: t('flow.viewHelp') }] : undefined} pied={topic && at === undefined ? foot : undefined}>
{@render banners?.()}
<div class="note-host" bind:this={noteHost}></div>
<div class="screen-of" class:held={mode === 'read' || mode === 'produce'} data-testid="messages-screen">
  {#if closedWhy && mode !== 'produce'}
    <p class="reason" data-testid="messages-produce-closed">
      {closedWhy === 'role'
        ? t('msgs.produce.role', { cluster: info?.name ?? cluster, role: t(`role.${clusters.roleOn(cluster) ?? 'reader'}`) })
        : t('msgs.produce.closed', { cluster: info?.name ?? cluster })}
    </p>
  {/if}
  {#if mode === 'produce'}
    {#if closedWhy}
      {#key `${cluster}/${topic}`}
        <Closed {cluster} why={closedWhy} name={topic} {recent} onchoose={choose} onadvice={(text) => (typing = text)} bind:aside={beside} ondetail={(d) => (detail = d)} />
      {/key}
    {:else}
      {#key `${cluster}/${topic}`}
        <Produce {cluster} name={topic} {recent} onchoose={choose} onadvice={(text) => (typing = text)} bind:aside={beside} ondetail={(d) => (detail = d)} />
      {/key}
    {/if}
  {:else if mode === 'read' || !topic}
    {#key `${cluster}/${topic}`}
      <Read {cluster} name={topic} {at} {recent} onchoose={choose} onadvice={(a, refused) => ((advised = a), (shut = refused))} bind:droite bind:exporter />
    {/key}
  {:else if mode === 'keys'}
    {#key `${cluster}/${topic}`}
      <Card testid="messages-keys" titre={topic}><Keys {cluster} name={topic} current={router.num('partition')} /></Card>
    {/key}
  {:else}
    {#key `${cluster}/${topic}`}
      <Card testid="messages-saved" titre={topic}><PreviousSaved {cluster} name={topic} /><SavedReads {cluster} name={topic} addr={addressOf(router.query, keptKeyFormat(cluster, topic))} open /></Card>
    {/key}
  {/if}
</div>
</Screen>

<style>
  /* The wrapper says which screen this is, and leaves the column of the screen as it is. */
  .screen-of {
    display: contents;
  }
  /* The reader holds in the window: its card, last, takes the height that is left. */
  .screen-of.held {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-height: 0;
  }
  .screen-of.held > :global(*) {
    flex: none;
  }
  .screen-of.held > :global(:last-child) {
    flex: 1;
    min-height: 0;
  }
  .reason {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    color: var(--warn-ink);
  }
</style>
