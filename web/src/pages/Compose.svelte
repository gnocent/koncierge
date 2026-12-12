<script lang="ts">
  // The page « Courriers » (figures 3, 6, 9 and 12 a of the mock-up): the drafts of the person side by side, the one in hand open, and the
  // link that offers to start a mail from a template. Nothing is created before a click: the link only describes what it would start.
  // The address keeps what matters: ?draft= (the draft open), ?tab= (draft or sent), ?id= (a sent mail), and what a link carries
  // (?tpl=, ?cluster=, ?object=, ?episode=, ?at=), which holds no text.
  import { onMount, untrack } from 'svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import Templates from '../components/compose/Templates.svelte';
  import Pieces from '../components/compose/Pieces.svelte';
  import Sheet from '../components/compose/Sheet.svelte';
  import SentTimeline from '../components/compose/SentTimeline.svelte';
  import SentPicked from '../components/compose/SentPicked.svelte';
  import { draft } from '../lib/draft.svelte';
  import { fullDate, shortTime, timeOfDay } from '../lib/format';
  import { clusters } from '../lib/clusters.svelte';
  import { t, tk, tn } from '../lib/i18n';
  import { href, router } from '../lib/router.svelte';
  import type { Etat } from '../lib/frame.svelte';
  import { alertsApi, composeApi, homeApi, type MessageDraft, type MessageRecipient, type MessageSent } from '../lib/api';
  import { templatePhotos } from '../lib/composeIncident';
  import { issueTitle } from '../lib/issues';
  import { alertPhoto, issuePhoto } from '../lib/photo';
  import { pauseReason, replayReason } from '../lib/actions';
  import type { FollowedAlert } from '../lib/api';

  const DAY = 86_400_000;
  /** An untouched draft is erased after this long (decision 14 of the plan). */
  const KEPT = 30 * DAY;
  const TEMPLATES = ['incident', 'dossier', 'free'] as const;

  const q = $derived(router.query);
  const tab = $derived(q.get('tab') === 'sent' ? 'sent' : 'draft');
  const tpl = $derived(q.get('tpl') ?? '');
  const linked = $derived(tpl !== '' && tpl !== 'new');
  const known = $derived((TEMPLATES as readonly string[]).includes(tpl));
  const asked = $derived(Number(q.get('draft')) || 0);
  const list = $derived(draft.drafts ?? []);
  // The draft in hand: the one the address names when it is one of the person's, else the current one.
  // Without it in the address, the draft in hand is held by the page once it is known: a send that changes the current draft does not swap the sheet under its result.
  let held = $state(0);
  /** The draft whose sheet may be shown: the one that was read after what was typed on it was kept. */
  let ready = $state(0);
  let wanted = 0;
  const open = $derived(list.find((d) => d.id === asked) ?? list.find((d) => d.id === held) ?? draft.current);
  const openId = $derived(open?.id ?? 0);
  $effect(() => {
    const id = openId;
    untrack(() => {
      wanted = id;
      ready = 0;
      if (id) void draft.whole(id).catch(() => {}).finally(() => { if (wanted === id) ready = id; });
    });
  });
  $effect(() => {
    const c = draft.current?.id ?? 0;
    if (!asked && !held && c) held = c;
  });

  const link = $derived.by(() => {
    const cluster = q.get('cluster') ?? '';
    const episode = q.get('episode') ?? '';
    const at = Number(q.get('at'));
    return {
      template: known ? t(`compose.tpl.${tpl as (typeof TEMPLATES)[number]}`) : '',
      object: q.get('object') || (episode ? `${t('compose.kind.alert')} ${episode}` : '—'),
      cluster: cluster ? (clusters.byId(cluster)?.name ?? cluster) : '—',
      date: Number.isFinite(at) && at > 0 ? timeOfDay(at) : '—',
    };
  });

  /** The cluster a template takes its photos on: the link's, else the one picked on the page (the only one when there is one). */
  let picked = $state('');
  const chosen = $derived(q.get('cluster') || picked || (clusters.list.length === 1 ? clusters.list[0].id : ''));
  const choices = $derived(clusters.list.map((c) => ({ value: c.id, text: c.name })));

  /** An alert as the template reads it: its object, the date it opened, the title its card shows and its photo. */
  async function readEpisode(c: string, id: number) {
    const e = await alertsApi.alertEpisode(c, id);
    const subject = e.kind === 'move_paused' ? pauseReason(e.subject ?? '') : e.kind === 'replay_paused' ? replayReason(e.subject ?? '') : (e.subject ?? '');
    const title = `${tk(`alerts.kind.${e.kind}`, {}, e.kind)}${subject ? ` · ${subject}` : ''}`;
    const as = { since: e.opened, items: e.items, episode: e } as unknown as FollowedAlert;
    return { object: e.subject ?? e.items?.[0] ?? '', at: e.opened, title, photo: alertPhoto(as, c, title, e.opened) };
  }

  /** The send picked on the frise and the names of the teams, which the frise reads: the detail is drawn on the right. */
  let sentPicked = $state<MessageSent[]>([]);
  let recipients = $state<MessageRecipient[]>([]);
  let sentFailure = $state<{ reserved: boolean; msg: string } | null>(null);

  let failure = $state('');
  let busy = $state(false);

  /** The address once the link is used or ignored: the link's parameters leave, the draft stays. */
  function afterLink(id?: number) {
    router.set({ tpl: null, cluster: null, object: null, episode: null, team: null, at: null, draft: id ?? (asked || null) });
  }

  onMount(() => {
    if (draft.drafts === null) void draft.refresh();
  });
  /** The address names a draft that is not the person's (erased, or another's): said, and the current one stays open. */
  const unknown = $derived(asked > 0 && draft.drafts !== null && !list.some((d) => d.id === asked));

  async function begin(which = tpl) {
    if (busy) return;
    // What the link carries is read now: the address is cleared as soon as the draft exists.
    const cluster = chosen;
    const episode = Number(q.get('episode'));
    const team = q.get('team') ?? '';
    const object = q.get('object') ?? '';
    const at = Number(q.get('at')) > 0 ? Number(q.get('at')) : Date.now();
    const takes = which === 'incident' || which === 'dossier';
    if (takes && !cluster) {
      // No cluster to take the photos on: the person chooses one, nothing is created.
      router.set({ tpl: 'new' });
      return;
    }
    busy = true;
    failure = '';
    try {
      const more: { channels?: string[]; about?: { cluster: string; episode: number }[] } = {};
      if (cluster && episode > 0) more.about = [{ cluster, episode }];
      if (team) {
        const ch = `team:${team}:mail`;
        const known = await composeApi.messageRecipients().then((r) => r.items.some((x) => x.channel === ch)).catch(() => false);
        if (known) more.channels = [ch];
      }
      // The template takes its photos at the date of the alert (or of the link), from what the collection has read; a reading that fails leaves its photos out, said.
      // A reading that fails never rejects: it is read before the draft exists, so that the draft is made with its subject at once.
      const read = {
        issues: async (c: string, a: number) => {
          const r = await homeApi.issues(c, a);
          return { items: r.items ?? [], at: r.at };
        },
        events: (c: string, f: number, e: number) => alertsApi.events(c, f, e, {}, 200),
        configs: (c: string, f: number, e: number) => alertsApi.events(c, f, e, { types: 'topic_config_changed,broker_config_changed,connector.config_changed' }, 200),
        episode: readEpisode,
        photo: issuePhoto,
        title: issueTitle,
      };
      const taken = takes ? await templatePhotos({ template: which, cluster, object, at, episode: episode > 0 ? episode : undefined }, read, shortTime, timeOfDay, (k, v) => tk(k, v ?? {}, k)) : null;
      const d = await draft.start(which, more);
      afterLink(d.id); // the link is left as soon as the draft exists: a failure below never starts a second one
      if (taken) {
        // The subject first, then the photos, each added to this draft (not to the one in hand, which the person may have changed meanwhile).
        if (taken.subject) await draft.save(d.id, { lang: d.lang, template: d.template, subject: taken.subject, body: d.body, channels: d.channels, about: d.about });
        const refused: string[] = [];
        for (const p of taken.photos) {
          try {
            await draft.gesture(d.id, () => composeApi.addMessagePhoto(d.id, p)); // on the line of the draft, then read again: the revision of the screen follows
          } catch (e) {
            refused.push(e instanceof Error ? e.message : String(e));
          }
        }
        await draft.refresh();
        // What the page could not read and what the server refused are said together, in the existing band: a photo never goes missing in silence.
        failure = [
          taken.missed.length ? t('compose.tpl.missed', { what: taken.missed.map((k) => t(k === 'issues' ? 'compose.kind.issue' : k === 'episode' ? 'compose.kind.alert' : 'compose.kind.events')).join(', ') }) : '',
          refused.length ? t('compose.tpl.refused', { n: refused.length, msg: refused[0] }) : '',
        ]
          .filter(Boolean)
          .join(' ');
      }
    } catch (e) {
      const code = (e as { code?: string }).code;
      failure = code === 'too_many_drafts' ? t('compose.draft.tooMany') : t('compose.draft.failed', { msg: e instanceof Error ? e.message : String(e) });
    } finally {
      busy = false;
    }
  }

  // A draft named by the address that is not the current one is made current and read whole (its photos).
  $effect(() => {
    if (asked && draft.currentId !== asked && list.some((d) => d.id === asked)) untrack(() => void draft.show(asked));
  });

  /** The draft whose erasing is asked (nothing is erased before the second click). */
  let erasing = $state(0);
  async function erase(id: number) {
    failure = '';
    try {
      await composeApi.deleteMessageDraft(id);
    } catch (e) {
      failure = t('compose.draft.failed', { msg: e instanceof Error ? e.message : String(e) });
      return;
    } finally {
      erasing = 0;
    }
    draft.forget(id);
    held = 0;
    router.set({ draft: null });
  }

  // The draft picked is read whole (its photos) by the effect above, which the address sets off.
  const pick = (d: MessageDraft) => router.set({ draft: d.id });

  const subject = (d: MessageDraft) => d.subject || t('compose.tray.noSubject');
  /** The number of photos of a draft: the one the list gives, or the photos of the draft read whole. */
  const photos = (d: MessageDraft): number => d.pieces?.length ?? d.n_pieces ?? 0;
  // The state of the screen: a reading that failed, said in place as well (the drafts of the person, the journal of the sends).
  const etat = $derived.by<Etat | undefined>(() => {
    if (tab === 'draft') {
      return draft.drafts === null && draft.failed ? { niveau: 'bad', texte: t('compose.draft.unreadable', { msg: draft.failed }), court: t('compose.pill.unreadable') } : undefined;
    }
    if (!sentFailure) return undefined;
    return sentFailure.reserved
      ? { niveau: 'mute', texte: t('compose.sent.reserved'), court: t('compose.pill.reserved') }
      : { niveau: 'bad', texte: t('compose.sent.failed', { msg: sentFailure.msg }), court: t('compose.pill.failed') };
  });

  /** The panes of line 2, as links: the address keeps what it holds but the sent mail (?id=), the link parameters (as afterLink: a
   *  pane pushed with them would bring the link back, and a second draft, by the Back button) and says the pane by ?tab=. */
  const LINK = ['tpl', 'cluster', 'object', 'episode', 'team', 'at'];
  const paneHref = (v: 'draft' | 'sent') => {
    const p: Record<string, string> = {};
    q.forEach((val, k) => { if (k !== 'tab' && k !== 'id' && !LINK.includes(k)) p[k] = val; });
    if (v === 'sent') p.tab = 'sent';
    return href('/courriers', p);
  };
</script>

{#snippet droite()}<SentPicked picked={sentPicked} {recipients} />{/snippet}
<Screen id="courriers" {etat} droite={tab === 'sent' && sentPicked.length ? droite : undefined}>
{#snippet titre()}<h1><CurveIcon name="mail" size={22} testid="compose-picto" />{t('compose.page.title')}</h1>{/snippet}
{#snippet volets()}
  <PanelTabs
    items={[
      { id: 'draft', titre: t('compose.tab.draft'), href: paneHref('draft'), testid: 'compose-tab-draft' },
      { id: 'sent', titre: t('compose.tab.sent'), href: paneHref('sent'), testid: 'compose-tab-sent' },
    ]}
    courant={tab}
  />
{/snippet}
<div class="page">

  {#if tab === 'draft'}
    {#if linked}
      <section class="panel" data-testid="compose-link">
        {#if known}
          <p class="ban info">
            <CurveIcon name="mail" size={18} testid="compose-link-picto" />
            <span><b>{t('compose.link.title')}</b> : {t('compose.link.what', link)}</span>
          </p>
          <div class="row">
            <button type="button" class="go" disabled={busy} data-testid="compose-link-start" onclick={() => begin()}>{t('compose.link.start')}</button>
            <button type="button" data-testid="compose-link-ignore" onclick={() => afterLink()}>{t('compose.link.ignore')}</button>
          </div>
        {:else}
          <p class="ban info" data-testid="compose-link-bad">
            <CurveIcon name="caution" size={18} testid="compose-link-picto" />
            <span>{t('compose.link.bad')}</span>
          </p>
          <div class="row"><button type="button" data-testid="compose-link-ignore" onclick={() => afterLink()}>{t('compose.link.ignore')}</button></div>
        {/if}
        {#if failure}<p class="ban warn" role="alert" data-testid="compose-failure">{failure}</p>{/if}
      </section>
    {/if}

    {#if tpl === 'new'}
      <Templates {busy} onstart={begin} cluster={chosen} {choices} onpick={(c) => (picked = c)} />
      {#if failure}<p class="ban warn" role="alert" data-testid="compose-failure">{failure}</p>{/if}
    {/if}
    <!-- Once the link has left the address the draft is open: what the start could not take (a reading that failed, a photo refused) stays said here. -->
    {#if failure && !linked && tpl !== 'new'}<p class="ban warn" role="alert" data-testid="compose-failure">{failure}</p>{/if}

    {#if draft.drafts === null && draft.failed}
      <p class="ban warn" role="alert" data-testid="compose-unreadable">{t('compose.draft.unreadable', { msg: draft.failed })} <button type="button" data-testid="compose-retry" onclick={() => draft.refresh()}>{t('compose.draft.retry')}</button></p>
    {:else if draft.drafts === null}
      <p class="muted" data-testid="compose-loading">{t('common.loading')}</p>
    {:else if list.length === 0}
      {#if !linked}
        <p class="empty" data-testid="compose-empty">
          <CurveIcon name="mail" size={34} testid="compose-empty-picto" /><br />{t('compose.draft.empty')}
        </p>
      {/if}
    {:else}
      {#if unknown}<p class="ban warn" role="alert" data-testid="compose-unknown">{t('compose.draft.unknown')}</p>{/if}
      {#if open}
        <div class="work" data-testid="compose-work">
          <aside class="left"><Pieces d={open} /></aside>
          <section class="right">
            {#key open.id}{#if ready === open.id}<Sheet d={open} />{/if}{/key}
            <div class="acts">
              <a href="/courriers?tpl=new" data-testid="compose-change-template">{t('compose.draft.changeTemplate')}</a>
              {#if erasing === open.id}
                <span role="alert" data-testid="compose-erase-ask">{t('compose.draft.deleteAsk')}</span>
                <button type="button" class="danger" data-testid="compose-erase-yes" onclick={() => erase(open.id)}>{t('compose.draft.delete')}</button>
                <button type="button" data-testid="compose-erase-no" onclick={() => (erasing = 0)}>{t('compose.draft.keep')}</button>
              {:else}
                <button type="button" data-testid="compose-erase" onclick={() => (erasing = open.id)}>{t('compose.draft.delete')}</button>
              {/if}
            </div>
          </section>
        </div>
      {/if}
      {#if list.length > 1}
      <h2>{t('compose.draft.pick')}</h2>
      <div class="tpls" role="group" aria-label={t('compose.draft.pick')} data-testid="compose-drafts">
        {#each list as d (d.id)}
          <button type="button" class="tpl" aria-pressed={open?.id === d.id} data-testid="compose-draft" data-draft={d.id} onclick={() => pick(d)}>
            <svg class="env" viewBox="0 0 200 88" aria-hidden="true">
              <rect x="30" y="8" width="140" height="72" rx="6" fill="#fff" stroke="#8b96b5" />
              {#each Array.from({ length: Math.min(photos(d), 3) }, (_, i) => i) as i (i)}
                <rect x={42 + i * 40} y="36" width="30" height="24" rx="3" fill="#c9d0e6" />
              {/each}
              <path d="M42 22H140" stroke="#171d2b" stroke-width="5" />
            </svg>
            <b>{subject(d)}</b>
            <small>
              {#if d.pieces || d.n_pieces !== undefined}{photos(d) ? tn('compose.draft.line', photos(d), { when: timeOfDay(d.updated), n: photos(d) }) : t('compose.draft.lineEmpty', { when: timeOfDay(d.updated) })}{' · '}{/if}{t('compose.draft.expires', { date: fullDate(d.updated + KEPT) })}
            </small>
          </button>
        {/each}
      </div>
            {/if}
      <p class="note">{t('compose.draft.expiresNote')}</p>
    {/if}
  {:else}
    <h2>{t('compose.sent.title')}</h2>
    <SentTimeline bind:picked={sentPicked} bind:recipients bind:failure={sentFailure} />
  {/if}
</div>
</Screen>

<style>
  .page {
    padding: 0 var(--s5);
  }
  h1 {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  h2 {
    margin: var(--s5) 0 var(--s2);
    font-size: var(--t3);
  }
  /* The top of the content is the frame's: the title of the first tab has no margin of its own. */
  .page > h2:first-child {
    margin-top: 0;
  }
  .panel {
    max-width: 46rem;
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s4);
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    box-shadow: var(--shadow);
  }
  .ban {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    margin: 0 0 var(--s2);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    font-size: var(--t1);
  }
  .ban.info {
    border-color: var(--accent-ring);
    background: color-mix(in srgb, var(--accent) 7%, var(--surface));
  }
  .ban.warn {
    border-color: color-mix(in srgb, var(--warn) 60%, transparent);
    background: color-mix(in srgb, var(--warn) 10%, var(--surface));
  }
  .row {
    display: flex;
    gap: var(--s2);
    flex-wrap: wrap;
  }
  .go {
    font-weight: 600;
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
  }
  .work {
    display: grid;
    grid-template-columns: minmax(15rem, 23rem) minmax(0, 1fr);
    gap: var(--s4);
    align-items: start;
    margin-bottom: var(--s4);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    align-items: center;
    margin-top: var(--s3);
  }
  .left,
  .right {
    min-width: 0;
  }
  .empty {
    max-width: 34rem;
    margin: 0 auto var(--s5);
    text-align: center;
    color: var(--muted);
  }
  .tpls {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(15rem, 1fr));
    gap: var(--s2);
  }
  .tpl {
    display: grid;
    gap: var(--s2);
    justify-items: start;
    align-content: start;
    padding: var(--s3) var(--s4);
    text-align: left;
    min-width: 0;
  }
  .tpl b {
    overflow-wrap: anywhere;
  }
  .tpl small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .tpl[aria-pressed='true'] small {
    color: inherit;
  }
  .env {
    width: 100%;
    height: 60px;
  }
  .note {
    margin: var(--s2) 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
