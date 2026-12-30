<script lang="ts">
  // Alerts › Channels: who is told, of what, and does it leave? The figures, the drawing or the table, and beside them what to do and
  // the channel chosen.
  import { untrack, type Snippet } from 'svelte';
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import { alertError } from '../../lib/alerts';
  import type { AlertList } from '../../lib/api';
  import type { ChannelEntry } from '../../lib/channels';
  import { clusters } from '../../lib/clusters.svelte';
  import { shortDate } from '../../lib/format';
  import type { Etat } from '../../lib/frame.svelte';
  import { hour } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { enc, href, router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { settingsApi } from '../../lib/settings';
  import { ChannelsData } from './channels/data.svelte';
  import Detail from './channels/Detail.svelte';
  import Empty from './channels/Empty.svelte';
  import Foot from './channels/Foot.svelte';
  import Lanes from './channels/Lanes.svelte';
  import { read } from './channels/read';
  import Table from './channels/Table.svelte';
  import See from '../../components/frame/See.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { figures, pill, todo, verdict, type Todo, type Words } from './channels/top';
  import { setChannel, write } from './channels/write';
  import { offsetAt } from '../../lib/localDate';

  let {
    cluster,
    list,
    onchanged,
    etat = $bindable(),
    column = $bindable<Snippet | undefined>(),
  }: {
    cluster: string;
    list: AlertList;
    onchanged: () => void;
    /** The state of the channels and « Que faire ? », given to the screen. */
    etat?: Etat;
    /** The channel chosen, drawn by the page that holds the frame. */
    column?: Snippet;
  } = $props();

  const data = new ChannelsData();
  let wide = $state(0);
  let busy = $state(false);
  let notice = $state('');
  let failure = $state('');
  $effect(() => {
    const c = cluster;
    untrack(() => {
      notice = failure = '';
    });
    return data.start(c);
  });

  const words: Words = { t, tn, hour: (ms) => hour(ms / 1000), day: (ms) => shortDate(ms) };
  const stale = $derived(data.out && data.poll.status === 'failed' ? data.readAt : undefined);
  const screen = $derived(read({ list, out: data.out, teams: list.teams ?? null, at: Date.now(), stale, offsetAt }));
  // Before the first answer, nothing says that the sends cannot be read.
  const loading = $derived(!data.out && data.poll.status !== 'failed');
  const canWrite = $derived(!!session.info?.super);
  const canTry = $derived(clusters.operates(cluster));
  const table = $derived(router.query.get('form') === 'table');
  const none = $derived(!screen.channels.length);
  const taken = $derived(Object.values(screen.open).flat().filter((a) => a.episode?.taken).length);
  const chosen = $derived(screen.channels.find((c) => c.id === router.query.get('ch')) ?? screen.channels[0]);

  async function set(change: Partial<ChannelEntry>, of = chosen): Promise<boolean> {
    if (busy || !canWrite || !of) return false;
    busy = true;
    notice = failure = '';
    const got = await setChannel(settingsApi, of.setting, change);
    busy = false;
    if (got.ok) {
      notice = t('chan.saved');
      onchanged();
      data.poll.reload();
    } else failure = t('al.ch.save.failed', { why: alertError(got.error) });
    return got.ok;
  }

  async function setPublic(url: string) {
    if (busy || !canWrite) return;
    busy = true;
    notice = failure = '';
    const got = await write(settingsApi, (n) => (n.public_url = url || undefined));
    busy = false;
    if (got.ok) {
      notice = t('chan.saved');
      onchanged();
    } else failure = t('al.ch.save.failed', { why: alertError(got.error) });
  }

  function linkOf(link: NonNullable<Todo['link']>): { href: string } | undefined {
    const base = `/c/${enc(cluster)}`;
    // The settings are a super administrator's.
    if (link.to === 'settings') return canWrite ? { href: href('/settings', { section: 'alerts' }) } : undefined;
    const org = (lu?: string) => ({ href: href(`${base}/org`, { tab: 'teams', ...(lu ? { lu } : {}) }) });
    if (link.to === 'mails') return { href: href('/courriers') };
    if (link.to === 'now') return { href: href(`${base}/alerts`) };
    return org(link.team ? `team:${link.team}` : undefined);
  }
  const act = $derived(loading ? null : todo(screen, words));
  $effect(() => {
    if (loading) return;
    const { level, words: texte } = pill(screen, words);
    const link = act?.link ? linkOf(act.link) : undefined;
    // A sentence that names a team is written by `suite`, which sets the name apart.
    const advice = act?.name ? { texte: '', suite: advised } : { texte: act?.text ?? '', texteTestid: 'channels-todo', ...link };
    etat = { niveau: level === 'note' ? 'mute' : level, texte, conseils: act ? [advice] : [] };
    return () => (etat = undefined);
  });
  $effect(() => {
    column = chosen ? side : none ? going : undefined;
    return () => (column = undefined);
  });
</script>

{#snippet advised()}
  <span data-testid="channels-todo">{#if act?.name}{@const [before, ...after] = act.text.split(act.name)}{before}<b>{act.name}</b>{after.join(act.name)}{/if}</span>
  {#if act?.link && linkOf(act.link)}<p><See href={linkOf(act.link)!.href} /></p>{/if}
{/snippet}

{#snippet going()}
  <ObjectDetail
    icon="bell"
    title={t('chan.empty.side')}
    rows={[
      { label: t('events.severity.severe').replace(/^./, (x) => x.toUpperCase()), value: screen.open.severe.length },
      { label: t('events.severity.warn').replace(/^./, (x) => x.toUpperCase()), value: screen.open.warn.length },
      { label: t('chan.empty.taken'), value: taken || t('chan.empty.noneTaken') },
    ]}
    links={[
      { href: href(`/c/${enc(cluster)}/alerts`, { view: 'rules' }) },
      { href: linkOf({ to: 'teams' })!.href },
    ]}
  />
{/snippet}

{#snippet side()}
  {#if chosen}<Detail {screen} channel={chosen} {words} {canWrite} {canTry} {busy} onset={set} />{/if}
{/snippet}

<svelte:window bind:innerWidth={wide} />

<div class="channels" data-testid="alert-channels-panel">
  {#if !loading}
    <Indicators testid="channels-top" verdict={verdict(screen, words)} items={figures(screen, words, wide < 1400)} />
  {/if}
  {#if notice}<p class="muted" data-testid="alert-channels-saved">{notice}</p>{/if}
  {#if failure}<p class="banner warn" data-testid="alert-channels-failed">{failure}</p>{/if}
  {#if data.poll.status === 'failed'}
    <p class="banner warn" data-testid="channels-unread">{screen.stale === undefined ? t('chan.unreadWhy', { why: data.poll.message }) : t('chan.staleWhy', { at: words.hour(screen.stale), why: data.poll.message })} <button type="button" class="act" onclick={() => data.retry()}>{t('chan.retry')}</button></p>
  {/if}
  <ChoiceLine
    name="alert-channels"
    question={t('chan.question')}
    vues={[
      { forme: 'drawing', id: 'drawing', testid: 'channels-as-drawing' },
      { forme: 'table', id: 'table', testid: 'channels-as-table' },
    ]}
    vue={table ? 'table' : 'drawing'}
    onvue={(v) => router.set({ form: v === 'table' ? 'table' : null })}
  />
  {#if !canWrite}<p class="muted" data-testid="alert-channels-readonly">{t('chan.d.ask')}</p>{/if}
  <Card testid="channels-card">
    {#if table}
      <Table {screen} chosen={chosen?.id} {words} onpick={(id) => router.set({ ch: id })} />
    {:else if none}
      <Empty {screen} {canWrite}>
        <Foot {screen} {canWrite} {busy} onpublic={setPublic} />
      </Empty>
    {:else}
      <Lanes {screen} chosen={chosen?.id} {words} {canWrite} onpick={(id) => router.set({ ch: id })} onset={(c, change) => void set(change, c)} teams={linkOf({ to: 'teams' })?.href ?? ''}>
        <Foot {screen} {canWrite} {busy} onpublic={setPublic} />
      </Lanes>
    {/if}
  </Card>
</div>

<style>
  .channels {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    min-height: 0;
  }
  .channels > :global(*) {
    flex: none;
  }
  /* Down to the bottom of the window, the drawing taking the height that is left. */
  .channels > :global(.carte) {
    flex: 1 1 auto;
  }
  .channels > :global(.carte .dedans) {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
  }
  p {
    margin: 0;
  }
</style>
