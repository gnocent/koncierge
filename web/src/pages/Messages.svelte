<script lang="ts">
  // The messages of a cluster: the topic chosen here, then the reading of the topic, which is the one of the
  // page of a topic (TopicMessages) without its strip. Opening the tab reads nothing: every reading is
  // logged. The topic and everything that is read are in the address: permalinks.
  import { untrack, type Snippet } from 'svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ProduceBatch from '../components/ProduceBatch.svelte';
  import TopicMessages from '../components/TopicMessages.svelte';
  import TopicPicker from '../components/messages/TopicPicker.svelte';
  import { api, type TopicMasking } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { t } from '../lib/i18n';
  import { router } from '../lib/router.svelte';
  import type { Etat } from '../lib/frame.svelte';

  let { cluster, screenId, fil, banners }: { cluster: string; screenId: string; fil?: { label: string; type?: string; href: string }[]; banners?: Snippet } = $props();

  // The two ways of the page: reading, and the writing of a gesture of messages. The writing is a block that is always there:
  // taken when the person operates the cluster and the cluster opens the writing of messages, switched off with its reason
  // said under the blocks otherwise (the address cannot force it open).
  const MODES = ['read', 'produce'] as const;
  type Mode = (typeof MODES)[number];
  const info = $derived(clusters.byId(cluster));
  const closedWhy = $derived<'role' | 'setting' | null>(!clusters.operates(cluster) ? 'role' : info?.actions_produce ? null : 'setting');
  const mode = $derived<Mode>(router.query.get('mode') === 'produce' && !closedWhy ? 'produce' : 'read');
  const modes = $derived<Choice<Mode>[]>(MODES.map((m) => ({ value: m, text: t(`msgs.mode.${m}` as const), off: m === 'produce' && !!closedWhy })));

  const topic = $derived(router.query.get('topic') ?? '');

  // The state of the screen and the bar: saving and exporting the reading of the topic chosen (the controls that hold them are in the reading).
  let shut = $state<string | undefined>();
  let reading = $state<{ saveReading: () => void; exportResult: () => void } | undefined>();
  const etat = $derived<Etat>({ niveau: 'ok', texte: t('donnees.msgs.state.ok'), conseils: [{ texte: t('donnees.msgs.state.advice') }] });
  const items = $derived<ActionItem[]>(
    [
      { id: 'save', libelle: t('donnees.msgs.save'), testid: 'messages-save-action', icone: 'plus', onclick: () => reading?.saveReading() },
      { id: 'export', libelle: t('donnees.msgs.export'), testid: 'messages-export-action', icone: 'list', onclick: () => reading?.exportResult() },
    ].map((i) => (topic && mode === 'read' && !shut ? i : { ...i, ferme: topic ? (mode === 'read' ? shut : t('msgs.mode.read')) : t('donnees.msgs.noTopic') })),
  );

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
  const LEAVE = ['partition', 'cursor', 'last', 'offset', 'from', 'until', 'until_offset', 'around', 'before', 'after', 'key', 'value', 'header', 'field', 'decoded', 'where', 'tail', 'group', 'wait'];
  function choose(name: string) {
    router.set({ topic: name, ...Object.fromEntries(LEAVE.map((k) => [k, null])) }, false);
    try {
      localStorage.setItem(memory, JSON.stringify([name, ...recent.filter((x) => x !== name)].slice(0, RECENT)));
    } catch {
      // The memory of the last topics is a convenience: without it the list stays short.
    }
    recent = [name, ...recent.filter((x) => x !== name)].slice(0, RECENT);
  }

  // --- what the rules hide of the topic, for this account -----------------------------------
  let masking = $state.raw<TopicMasking | null>(null);
  // The effect depends on this boolean, not on the list of the clusters: a refresh of the list that changes nothing asks nothing again.
  const mayMasking = $derived(clusters.readsMasking(cluster));
  $effect(() => {
    const [c, n, may] = [cluster, topic, mayMasking];
    masking = null;
    if (!n || !may) return;
    const ctrl = new AbortController();
    untrack(() =>
      api
        .topicMasking(c, n, ctrl.signal)
        .then((r) => {
          if (!ctrl.signal.aborted) masking = r;
        })
        .catch(() => {}),
    );
    return () => ctrl.abort();
  });
</script>

{#snippet acts()}
  <ActionBar {items} />
{/snippet}

<Screen id={screenId} {fil} {etat} actions={acts}>
{@render banners?.()}
<section class="panel zone" aria-label={t('msgs.title')} data-testid="messages-screen">
  <header>
    <Blocks label={t('msgs.mode')} name="messages-mode" choices={modes} value={mode} onchange={(m) => router.set({ mode: m === 'produce' ? m : null }, false)} />
  </header>
  {#if closedWhy}
    <p class="reason small" data-testid="messages-produce-closed">
      {closedWhy === 'role'
        ? t('msgs.produce.role', { cluster: info?.name ?? cluster, role: t(`role.${clusters.roleOn(cluster) ?? 'reader'}`) })
        : t('msgs.produce.closed', { cluster: info?.name ?? cluster })}
    </p>
  {/if}
  <p class="muted small lead">{t(mode === 'produce' ? 'msgs.leadProduce' : 'msgs.lead')}</p>
  <TopicPicker {cluster} {recent} chosen={topic} onchoose={choose} />
</section>

{#if !topic}
  <p class="muted hint" data-testid="messages-pick">{t(mode === 'produce' ? 'msgs.pickProduce' : 'msgs.pick')}</p>
{:else if mode === 'read'}
  {#key `${cluster}/${topic}`}
    <TopicMessages bind:this={reading} {cluster} name={topic} at={undefined} canWrite={false} {masking} screen bind:shut />
  {/key}
{:else}
  {#key `${cluster}/${topic}`}
    <ProduceBatch {cluster} {topic} onclose={() => router.set({ mode: null }, false)} />
  {/key}
{/if}
</Screen>

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
    min-width: 0;
  }
  .zone header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s1);
  }
  .lead {
    margin: 0 0 var(--s2);
  }
  .small {
    font-size: var(--t1);
  }
  .hint {
    margin: var(--s1) 0;
  }
  .reason {
    margin: 0 0 var(--s1);
    color: var(--warn-ink);
  }
</style>
