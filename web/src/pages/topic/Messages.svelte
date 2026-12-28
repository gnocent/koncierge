<script lang="ts">
  // The messages of the topic: the reader and the writer of Données › Messages, with their tabs on the page (`mode` in the address).
  // The reader says who reads the messages; the topic is the one of the page.
  import type { Snippet } from 'svelte';
  import Card from '../../components/frame/Card.svelte';
  import PanelTabs, { type PanelTab } from '../../components/frame/PanelTabs.svelte';
  import SavedReads from '../../components/messages/SavedReads.svelte';
  import { clusters } from '../../lib/clusters.svelte';
  import type { Etat } from '../../lib/frame.svelte';
  import { t, type Key } from '../../lib/i18n';
  import { keptKeyFormat } from '../../lib/messages/keyFormat';
  import { enc, href, router } from '../../lib/router.svelte';
  import Produce from '../messages/produce/Produce.svelte';
  import { addressOf } from '../messages/read/ask';
  import Keys from '../messages/read/Keys.svelte';
  import PreviousSaved from '../messages/read/PreviousSaved.svelte';
  import Read from '../messages/read/Read.svelte';

  let { cluster, name, at, droite = $bindable(), pied = $bindable(), conseils = $bindable() }: {
    cluster: string;
    name: string;
    at: number | undefined;
    droite?: Snippet;
    pied?: Snippet;
    conseils?: Etat['conseils'];
  } = $props();

  const MODES = ['read', 'produce', 'keys', 'saved'] as const;
  type Mode = (typeof MODES)[number];
  const TITLES: Record<Mode, Key> = { read: 'msgs.mode.read', produce: 'msgs.mode.produce', keys: 'msgkeys.title', saved: 'msgsaved.title' };
  // A link that names a saved reading and fills nothing goes through the saved readings, which fill the sentence.
  const asked = $derived(router.query.has('saved') && router.query.get('wait') !== '1' ? 'saved' : router.query.get('mode'));
  const mode = $derived<Mode>(MODES.find((m) => m === asked) ?? 'read');
  const info = $derived(clusters.byId(cluster));
  const closedWhy = $derived<'past' | 'role' | 'setting' | null>(at !== undefined ? 'past' : !clusters.operates(cluster) ? 'role' : info?.actions_produce ? null : 'setting');
  const panes = $derived<PanelTab[]>([
    ...MODES.map((m) => ({ id: m, titre: t(TITLES[m]), href: href(router.path, { ...Object.fromEntries(router.query), mode: m === 'read' ? null : m, saved: null }), testid: `messages-mode-${m}` })),
    // Who operates the cluster reads the journal of the readings.
    ...(clusters.operates(cluster) ? [{ id: 'journal', titre: t('msgs.journal'), href: href(`/c/${enc(cluster)}/journal`, { show: 'reads', object: name, period: '7d' }), testid: 'topic-reads' }] : []),
  ]);

  const advise = (text: string | null | undefined) => (conseils = text ? [{ texte: text }] : undefined);
  // What the column and « Que faire ? » hold is of the mode in view.
  $effect(() => {
    void mode;
    return () => ((droite = undefined), (conseils = undefined));
  });
</script>

<div class="ask">
  <h2>{t('mread.topic.question')}</h2>
  <PanelTabs items={panes} courant={mode} />
</div>
<div class="held" data-testid="topic-messages">
  {#if mode === 'produce'}
    {#if closedWhy}
      <p class="reason" data-testid="messages-produce-closed">
        {closedWhy === 'past'
          ? t('action.past')
          : closedWhy === 'role'
            ? t('msgs.produce.role', { cluster: info?.name ?? cluster, role: t(`role.${clusters.roleOn(cluster) ?? 'reader'}`) })
            : t('msgs.produce.closed', { cluster: info?.name ?? cluster })}
      </p>
    {:else}
      {#key `${cluster}/${name}`}
        <Produce {cluster} {name} recent={[]} onchoose={() => {}} onadvice={advise} bind:aside={droite} />
      {/key}
    {/if}
  {:else if mode === 'read'}
    {#key `${cluster}/${name}`}
      <Read topic {cluster} {name} {at} recent={[]} onchoose={() => {}} onadvice={advise} bind:droite bind:exporter={pied} />
    {/key}
  {:else if mode === 'keys'}
    {#key `${cluster}/${name}`}
      <Card testid="messages-keys" titre={name}><Keys {cluster} {name} current={router.num('partition')} /></Card>
    {/key}
  {:else}
    {#key `${cluster}/${name}`}
      <Card testid="messages-saved" titre={name}><PreviousSaved {cluster} {name} /><SavedReads {cluster} {name} addr={addressOf(router.query, keptKeyFormat(cluster, name))} open /></Card>
    {/key}
  {/if}
</div>

<style>
  .ask {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s3);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .held {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-height: 0;
  }
  .held > :global(*) {
    flex: none;
  }
  .held > :global(:last-child) {
    flex: 1;
    min-height: 0;
  }
  .reason {
    margin: 0;
    font-size: var(--t1);
    color: var(--warn-ink);
  }
</style>
