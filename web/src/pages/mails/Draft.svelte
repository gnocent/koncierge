<script lang="ts">
  // The draft in hand: the drafts of the person, the photos and the sheet of the one open, and the link that offers to start a mail from a
  // template. Nothing is created before a click: the link only describes what it would start. The address keeps ?draft= and what a link
  // carries (?tpl=, ?cluster=, ?object=, ?episode=, ?at=), which holds no text.
  import { onMount, untrack, type Snippet } from 'svelte';
  import ActionBar from '../../components/frame/ActionBar.svelte';
  import Card from '../../components/frame/Card.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import Templates from '../../components/compose/Templates.svelte';
  import Pieces from '../../components/compose/Pieces.svelte';
  import Sheet from '../../components/compose/Sheet.svelte';
  import { draft } from '../../lib/draft.svelte';
  import { fullDate, shortTime, timeOfDay } from '../../lib/format';
  import { clusters } from '../../lib/clusters.svelte';
  import { t, tk, tn } from '../../lib/i18n';
  import { href, router } from '../../lib/router.svelte';
  import type { Etat } from '../../lib/frame.svelte';
  import { alertsApi, composeApi, homeApi, type MessageDraft } from '../../lib/api';
  import { checksOf, fateOf, sheetShown, toOf } from './draft.ts';
  import { templatePhotos } from '../../lib/composeIncident';
  import { issueTitle } from '../../lib/issues';
  import { alertPhoto, issuePhoto } from '../../lib/photo';
  import { pauseReason, replayReason } from '../../lib/actions';
  import type { FollowedAlert, MessagePreview, MessageRecipient } from '../../lib/api';

  let { titre, volets }: { titre: Snippet; volets: Snippet } = $props();

  const DAY = 86_400_000;
  /** An untouched draft is erased after this long (decision 14 of the plan). */
  const KEPT = 30 * DAY;
  const TEMPLATES = ['incident', 'dossier', 'free'] as const;

  const q = $derived(router.query);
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
  /** The draft a template is filling: its sheet waits for it. */
  let filling = $state(0);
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

  let failure = $state('');
  let busy = $state(false);

  /** The address once the link is used or ignored: the link's parameters leave, the draft stays. */
  function afterLink(id?: number) {
    router.set({ tab: 'draft', tpl: null, cluster: null, object: null, episode: null, team: null, at: null, draft: id ?? (asked || null) });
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
      filling = d.id;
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
      filling = 0;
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
    router.set({ tab: 'draft', draft: null });
  }

  // The draft picked is read whole (its photos) by the effect above, which the address sets off.
  const pick = (d: MessageDraft) => router.set({ draft: d.id });

  const subject = (d: MessageDraft) => d.subject || t('compose.tray.noSubject');
  /** What the chip of a draft says on hover: its photos when known, and when it is erased. */
  const hint = (d: MessageDraft): string =>
    [d.pieces || d.n_pieces !== undefined ? (photos(d) ? tn('compose.draft.line', photos(d), { when: timeOfDay(d.updated), n: photos(d) }) : t('compose.draft.lineEmpty', { when: timeOfDay(d.updated) })) : '', t('compose.draft.expires', { date: fullDate(d.updated + KEPT) })]
      .filter(Boolean)
      .join(' · ');
  /** The number of photos of a draft: the one the list gives, or the photos of the draft read whole. */
  const photos = (d: MessageDraft): number => d.pieces?.length ?? d.n_pieces ?? 0;
  /** The sheet as the server last made it for the draft in hand; null while none could be made. */
  let preview = $state<MessagePreview | null>(null);
  $effect(() => {
    void openId;
    preview = null;
  });
  const sent = $derived((open?.sent_ms ?? 0) > 0);
  /** Undefined until read: an empty list is « no relay set », a list not read is not. */
  let recipients = $state<MessageRecipient[] | undefined>();
  const to = $derived(open ? toOf(preview?.channels ?? open.channels, recipients) : []);
  const checks = $derived(open ? checksOf(open.subject, preview, recipients ? recipients.length > 0 : undefined, sent) : []);
  const toName = (r: { channel: string; team?: string }) => (r.channel === 'mail' ? t('compose.to.alerts') : (r.team ?? r.channel.split(':')[1] ?? r.channel));
  /** Photos are taken on the screens: the cluster the draft is about, else the only one, else the fleet. */
  const photoHref = $derived.by(() => {
    const c = open?.about?.[0]?.cluster ?? (clusters.list.length === 1 ? clusters.list[0].id : '');
    return c ? `/c/${encodeURIComponent(c)}` : '/';
  });
  const kept = $derived((open?.pieces ?? []).filter((p) => p.kept).length);
  const left = $derived((open?.pieces ?? []).length - kept);
  const model = $derived(open && (TEMPLATES as readonly string[]).includes(open.template) ? t(`compose.tpl.${open.template as (typeof TEMPLATES)[number]}`) : '—');
  const FATE = { unsent: 'unsent', sent: 'gone', sending: 'sending', unknown: 'unknown' } as const;
  const fate = $derived(open ? fateOf(open) : 'unsent');
  const verdict = $derived({ niveau: fate === 'unsent' || fate === 'unknown' ? ('warn' as const) : ('mute' as const), nom: t(`mlb.draft.${FATE[fate]}`), texte: t(`mlb.draft.${FATE[fate]}.text`) });
  const tiles = $derived.by(() => {
    if (!open) return [];
    const tile = (id: string, valeur: string, libelle: string) => ({ id, testid: `draft-top-${id}`, valeur, libelle });
    return [
      tile('drafts', String(list.length), tn('mlb.draft.tile.drafts', list.length)),
      // Not read is not none: the photos are those of the draft read whole, the recipients those of the sheet.
      ...(open.pieces ? [tile('photos', String(kept), left ? tn('mlb.draft.tile.left', left, { n: left }) : tn('mlb.draft.tile.photos', kept))] : []),
      ...(preview && preview.count > 0 ? [tile('people', String(preview.count), tn('mlb.draft.tile.people', preview.count))] : []),
      tile('changed', timeOfDay(open.updated), t('mlb.draft.tile.changed')),
    ];
  });

  // The state of the screen: a reading of the drafts that failed, said in place as well; else the draft in hand.
  const etat = $derived.by<Etat | undefined>(() => {
    if (draft.drafts === null && draft.failed) return { niveau: 'bad', texte: t('compose.draft.unreadable', { msg: draft.failed }), court: t('compose.pill.unreadable') };
    // Read and with no draft in it is not « not read yet ».
    if (!open) return draft.drafts ? { niveau: 'mute', texte: '', rien: t('frame.todo.none') } : undefined;
    return { niveau: verdict.niveau, texte: verdict.texte, court: verdict.nom, conseils: [{ texte: t(fate === 'unsent' ? 'mlb.draft.todo' : `mlb.draft.todo.${fate}`) }] };
  });
  const write = () => router.set({ tab: 'draft', tpl: 'new', id: null, ch: null });
</script>

{#snippet bar()}
  <ActionBar items={[{ id: 'new', libelle: t('mlb.new'), onclick: write, primaire: true, testid: 'mails-new' }]} />
{/snippet}
{#snippet side()}
  {#if open}
    <div class="side" data-testid="draft-side">
      <h2>{subject(open)}</h2>
      <dl>
        <dt>{t('mlb.draft.model')}</dt>
        <dd>{model}</dd>
        <dt>{t('mlb.draft.lang')}</dt>
        <dd>{t(`mlb.draft.lang.${open.lang}`)}</dd>
        <dt>{t('mlb.draft.erases')}</dt>
        <dd>{fullDate(open.updated + KEPT)}</dd>
      </dl>
      <a href="/courriers?tpl=new" data-testid="compose-change-template">{t('compose.draft.changeTemplate')}</a>
      {#if erasing === open.id}
        <span role="alert" data-testid="compose-erase-ask">{t('compose.draft.deleteAsk')}</span>
        <div class="row">
          <button type="button" class="danger" data-testid="compose-erase-yes" onclick={() => erase(open.id)}>{t('compose.draft.delete')}</button>
          <button type="button" data-testid="compose-erase-no" onclick={() => (erasing = 0)}>{t('compose.draft.keep')}</button>
        </div>
      {:else}
        <button type="button" data-testid="compose-erase" onclick={() => (erasing = open.id)}>{t('compose.draft.delete')}</button>
      {/if}
    </div>
  {/if}
{/snippet}

<Screen id="courriers" {titre} {volets} {etat} actions={bar} droite={open ? side : undefined} droiteSansTitre conseilsEnTete tient>
<div class="page">

    {#if linked}
      <section class="panel" data-testid="compose-link">
        {#if known}
          <p class="ban info">
            <CurveIcon name="mail" size={18} testid="compose-link-picto" />
            <span><b>{t('compose.link.title')}</b>&nbsp;: {t('compose.link.what', link)}</span>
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
      {#if !linked && tpl !== 'new'}
        <Card testid="compose-card">
          <Empty testid="compose-empty" picto="mail" phrase={t('compose.draft.empty')} action={{ texte: t('mlb.new'), testid: 'compose-empty-new', onclick: write }} />
        </Card>
      {/if}
    {:else}
      {#if unknown}<p class="ban warn" role="alert" data-testid="compose-unknown">{t('compose.draft.unknown')}</p>{/if}
      {#if open}<div class="gap"><Indicators testid="draft-top" {verdict} items={tiles} /></div>{/if}
      {#if list.length > 1}
        <div class="chips" role="group" aria-label={t('compose.draft.pick')} data-testid="compose-drafts">
          <b>{t('compose.draft.pick')}</b>
          {#each list as d (d.id)}
            <button type="button" aria-pressed={open?.id === d.id} data-testid="compose-draft" data-draft={d.id} title={`${subject(d)} · ${hint(d)}`} onclick={() => pick(d)}>
              <svg class="env" viewBox="0 0 40 28" width="40" height="28" aria-hidden="true">
                <rect x="1" y="1" width="38" height="26" rx="3" />
                <path d="M2 3 20 14 38 3" />
                {#each Array.from({ length: Math.min(photos(d), 3) }, (_, i) => i) as i (i)}<rect class="shot" x={6 + i * 10} y="17" width="8" height="6" rx="1" />{/each}
              </svg>
              <span class="what"><span>{subject(d)}</span> <small>{hint(d)}</small></span>
            </button>
          {/each}
        </div>
      {/if}
      {#if open}
        <Card testid="compose-card">
          <div class="work" data-testid="compose-work">
            <aside class="left">
              <Pieces d={open} />
              {#if !sent}
                <a class="add" href={photoHref} title={t('mlb.draft.add.hint')} data-testid="compose-add-photo"><CurveIcon name="camera" size={16} testid="compose-add-picto" />{t('mlb.draft.add')}</a>
                <p class="note">{t('mlb.draft.add.hint')}</p>
              {/if}
            </aside>
            <section class="right">
              {#key open.id}{#if sheetShown(open.id, ready, filling)}<Sheet d={open} onread={(p) => (preview = p)} onrecipients={(r) => (recipients = r)} />{/if}{/key}
            </section>
            <aside class="who">
              <h2>{t('mlb.draft.who')}</h2>
              <ul class="to" data-testid="draft-who">
                {#each to as r (r.channel)}
                  <li><CurveIcon name="mail" size={18} testid="draft-who-picto" /><span><b>{toName(r)}</b>{#if r.addresses !== undefined}<small>{tn('mlb.row.addresses', r.addresses)}</small>{/if}</span></li>
                {:else}
                  <li class="none">{t('compose.to.none')}</li>
                {/each}
              </ul>
              {#if !sent}
                <div class="checks" data-testid="draft-checks">
                  <h3>{t('mlb.draft.before')}</h3>
                  <ul>
                    {#each checks as c (c.id)}
                      <li class={c.state} class:last={c.id === 'read'} data-check={c.id} data-state={c.state}>
                        <i aria-hidden="true">{c.state === 'ok' ? '✓' : c.state === 'no' && c.id !== 'read' ? '✗' : ''}</i>
                        {c.id === 'people' && preview && preview.count > 0 ? `${preview.count} ${tn('mlb.draft.check.people', preview.count)}` : t(`mlb.draft.check.${c.id}.${c.state}`)}
                      </li>
                    {/each}
                  </ul>
                </div>
              {/if}
            </aside>
          </div>
        </Card>
      {/if}
      <p class="note">{t('compose.draft.expiresNote')}</p>
    {/if}
</div>
</Screen>

<style>
  .page { padding: 0; }
  .panel { max-width: 46rem; padding: var(--s2) var(--s3); margin-bottom: var(--s4); background: var(--panel); border: 1px solid var(--border); border-radius: var(--r2); box-shadow: var(--shadow); }
  .ban { display: flex; gap: var(--s2); align-items: flex-start; margin: 0 0 var(--s2); padding: var(--s2); border: 1px solid var(--border); border-radius: var(--r1); font-size: var(--t1); }
  .ban.info { border-color: var(--accent-ring); background: color-mix(in srgb, var(--accent) 7%, var(--surface)); }
  .ban.warn { border-color: color-mix(in srgb, var(--warn) 60%, transparent); background: color-mix(in srgb, var(--warn) 10%, var(--surface)); }
  .row { display: flex; gap: var(--s2); flex-wrap: wrap; }
  .go { font-weight: 600; color: var(--pick-ink); background: var(--pick-bg); border-color: var(--pick-border); }
  .gap { margin-bottom: var(--s2); }
  .chips { display: flex; flex-wrap: wrap; align-items: center; gap: var(--s2); margin-bottom: var(--s2); }
  .chips button { display: flex; align-items: center; gap: var(--s2); min-width: 0; max-width: 100%; }
  .what { display: grid; min-width: 0; text-align: left; }
  .what > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 24rem; }
  .what small { font-size: var(--t1); }
  .env { flex: none; fill: none; stroke: currentColor; stroke-width: 1.2; }
  .env .shot { fill: color-mix(in srgb, var(--accent) 35%, var(--surface)); stroke: none; }
  .add { display: flex; align-items: center; gap: var(--s2); margin-top: var(--s2); padding: var(--s2) var(--s3); border: 1px dashed var(--accent); border-radius: var(--r2); text-decoration: none; }
  .who h2, .who h3 { margin: 0 0 var(--s2); font-size: var(--t3); }
  .who ul { display: grid; gap: var(--s2); margin: 0; padding: 0; list-style: none; }
  .to li { display: flex; gap: var(--s2); padding: var(--s2) var(--s3); border: 1px solid var(--border); border-radius: var(--r2); min-width: 0; }
  .to span { display: grid; min-width: 0; overflow-wrap: anywhere; }
  .to small, .to .none { color: var(--muted); font-size: var(--t1); }
  .checks { margin-top: var(--s3); padding: var(--s3); border: 1px solid var(--border-strong); border-radius: var(--r2); }
  .checks li { display: flex; align-items: center; gap: var(--s2); }
  .checks i { display: grid; place-items: center; flex: none; width: 1.2rem; height: 1.2rem; border: 1px solid var(--muted); border-radius: var(--r1); font-style: normal; }
  .checks .ok i { color: var(--ok); border-color: var(--ok); background: color-mix(in srgb, var(--ok) 14%, var(--surface)); }
  .checks .no i { color: var(--bad); border-color: var(--bad); }
  .checks .last.no { color: var(--warn); }
  .checks .last.no i { border-style: dashed; border-color: var(--warn); }
  .checks .unknown { color: var(--muted); }
  .checks .unknown i { border-style: dashed; }
  .work { display: grid; grid-template-columns: minmax(12rem, 17rem) minmax(0, 1fr) minmax(11rem, 15rem); gap: var(--s4); align-items: start; padding: var(--s3); }
  .left, .right, .who { min-width: 0; }
  .side { display: grid; gap: var(--s2); justify-items: start; }
  .side h2 { margin: 0; font-size: var(--t3); overflow-wrap: anywhere; }
  .side dl { display: grid; grid-template-columns: auto 1fr; gap: var(--s1) var(--s3); justify-self: stretch; margin: 0; }
  .side dt { color: var(--muted); }
  .side dd { margin: 0; text-align: right; }
  .note { margin: var(--s2) 0; font-size: var(--t1); color: var(--muted); }
  /* The screen holds in the window: a long sheet scrolls in its card, the columns beside it stay in sight. */
  @media (min-width: 1101px) and (min-height: 700px) {
    .page { display: flex; flex-direction: column; min-height: 0; }
    .page > :global(*) { flex: none; }
    .page > :global(.carte:has(.work)) { flex: 1; min-height: 0; }
    .page > :global([data-testid='compose-templates']) { flex: 0 1 auto; min-height: 0; overflow: auto; }
    .page :global(.carte > .dedans) { display: flex; flex-direction: column; }
    .work { flex: 1; min-height: 0; grid-template-rows: minmax(0, 1fr); align-items: stretch; }
    .left, .right, .who { min-height: 0; overflow: auto; }
  }
  @media (max-width: 1100px) {
    .work { grid-template-columns: minmax(0, 1fr); }
    .what > span { white-space: normal; overflow-wrap: anywhere; }
  }
</style>
