<script lang="ts">
  // One action, in the page of its object: what is asked, then the preview the
  // server computes without writing anything, then a click. Nothing here writes
  // before that click, and a blocker or a missing name leaves the button off.
  // A destructive action takes its name typed again, the cluster in full view.
  // On a cluster that submits the family of the action to a second operator, the
  // same preview ends on "Submit for approval": nothing runs, a request is made.
  import { onMount, type Snippet } from 'svelte';
  import { approvalSentence, noteText } from '../lib/actions';
  import { actionRun } from '../lib/actionRun.svelte';
  import type { ACLView, ActionBody, ActionPlan, ActionResult } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { copyText } from '../lib/clipboard';
  import { t } from '../lib/i18n';
  import { notice } from '../lib/notice.svelte';
  import { session } from '../lib/session.svelte';
  import { tip } from '../lib/tip';
  import { enc, href } from '../lib/router.svelte';
  import SchemaReaders from './SchemaReaders.svelte';
  import ActionPlanView from './ActionPlanView.svelte';
  import GroupActiveGuide from './GroupActiveGuide.svelte';
  import KafkaCommand from './KafkaCommand.svelte';
  import Icon from './Icon.svelte';
  import { remedyOrigin } from '../lib/plan.svelte';
  import { oterRappel, poserRappel } from '../lib/apercu.svelte';
  import { pageMark } from '../lib/pageMark';

  let {
    cluster,
    title,
    request,
    label,
    help,
    said,
    reload = true,
    live = false,
    steady = false,
    long = false,
    previewFirst = false,
    previewLabel,
    notify = true,
    fresh = 0,
    atRun,
    secrets = [],
    children,
    notes,
    onclose,
    ondone,
    onplan,
  }: {
    cluster: string;
    title: string;
    /** What the form says, null while it says nothing usable. */
    request: ActionBody | null;
    /** The words of the confirmation button: given the plan shown, for one that counts what it will do. */
    label: string | ((plan: ActionPlan) => string);
    /** What the action changes and what it does not, in one sentence. */
    help?: string;
    /** A sentence on the plan shown, above the confirmation button, when it has something to say. */
    said?: (plan: ActionPlan) => string;
    /** Reads the views again afterwards; off when the object is gone. */
    reload?: boolean;
    /** A form that may be higher than the window (many clusters, many topics to choose from): its button stays in it. */
    long?: boolean;
    /** A form of blocks only: the preview comes at once, and again at each change. */
    live?: boolean;
    /** Keeps the previous drawing, pale, while the preview that a click of this drawing asked for is computed: the copy of rights only. */
    steady?: boolean;
    /** A form filled by a plan of the assistant: its preview comes once, as soon as it says something usable. */
    previewFirst?: boolean;
    /** The words of the button that asks for the preview, when "see the preview" is not what it does (a form that shows a plan already: refresh it). */
    previewLabel?: string;
    /** Says what was done in the notice of the screens; off for a form that says it itself, in the place where it stays. */
    notify?: boolean;
    /** A number that, when it changes, makes the panel forget its preview and what follows it: the form goes on with a new gesture. */
    fresh?: number;
    /** What only the execution takes, as a password: it is no part of the preview, and the plan stays valid when it is typed. */
    atRun?: Partial<ActionBody>;
    /** The names of the settings that the form types masked (the fields that the server says are secrets): their values show as a fixed text in the equivalent call, as those that the plan says are secrets do. */
    secrets?: string[];
    /** The form. Without one, the preview comes at once. */
    children?: Snippet;
    /** Lines under the notes of the preview (a gesture of Connect says there whether a repository drives the connector). */
    notes?: Snippet;
    onclose: () => void;
    /** Called once it is done, with what the cluster gave back (a password made for an account, shown once by whoever asks for it), the plan that ran, and for a gesture of messages whether the answer is the result of a first call read again. */
    ondone?: (result?: ActionResult, plan?: ActionPlan, replayed?: boolean) => void;
    /** Told the preview that is shown, and null when none is: a form that points out in its fields what the blockers say. */
    onplan?: (plan: ActionPlan | null) => void;
  } = $props();

  // The form leaves, applied or cancelled: the banner of "what to do" that proposed it leaves with it.
  function leave() {
    if (el) oterRappel(el);
    remedyOrigin.current = null;
    onclose();
  }

  let el = $state<HTMLElement>();

  onMount(() => {
    notice.clear();
    el?.scrollIntoView({ block: 'nearest' });
  });

  // After the mount above: the first preview follows it.
  const act = actionRun({
    get cluster() { return cluster; },
    get request() { return request; },
    get form() { return !!children; },
    get reload() { return reload; },
    get live() { return live; },
    get steady() { return steady; },
    get previewFirst() { return previewFirst; },
    get notify() { return notify; },
    get fresh() { return fresh; },
    get atRun() { return atRun; },
    get secrets() { return secrets; },
    leave,
    get ondone() { return ondone; },
    get onplan() { return onplan; },
  });
  const { preview, run, reread, startAgain } = act;
  const name = $derived(act.name);
  const families = $derived(act.families);
  const body = $derived(act.body);
  const shown = $derived(act.shown);
  const stale = $derived(act.stale);
  const refused = $derived(act.refused);
  const backward = $derived(act.backward);
  const blocked = $derived(act.blocked);
  const ofAGroup = $derived(act.ofAGroup);
  const gap = $derived(act.gap);
  const gapText = $derived(act.gapText);
  const ready = $derived(act.ready);
  const target = $derived(act.target);
  const targetFamilies = $derived(act.targetFamilies);
  const submitsHere = $derived(act.submitsHere);
  const submitsThere = $derived(act.submitsThere);
  const submits = $derived(act.submits);
  const hint = $derived(act.hint);
  const call = $derived(act.call);
  const busy = $derived(act.busy);
  const failure = $derived(act.failure);
  const changed = $derived(act.changed);
  const moved = $derived(act.moved);
  const refused_ = $derived(act.kafka);
  const unknown = $derived(act.unknown);
  const finished = $derived(act.finished);
  const sent = $derived(act.sent);
  const force = $derived(act.force);
  // What the plan shown has to say beside its button, when the form has something to add.
  const aside = $derived(shown && said ? said(shown) : '');

  let copiedName = $state(false);
  let copied = $state(false);
  // The text of the equivalent call that was copied: the button says so until the text changes.
  let copiedCall = $state('');
  // Which of the two equivalent commands shows, when the plan has the one of Kafka: the call to Koncierge comes first.
  let way = $state<'api' | 'kafka'>('api');
  async function copyName() {
    if (shown?.confirm) copiedName = await copyText(shown.confirm);
  }

  async function copyCall() {
    if (call && (await copyText(call.text))) copiedCall = call.text;
  }

  async function copyPassword() {
    const pw = sent?.password ?? unknown?.password;
    if (pw) copied = await copyText(pw);
  }

  const toggleForce = (e: Event) => act.setForce((e.currentTarget as HTMLInputElement).checked);

  function submit(e: SubmitEvent) {
    e.preventDefault();
    act.submit();
  }

  // The right column reminds of the preview while one is shown (not once the request is sent: the preview is gone), unless this panel stands in the column itself (the reminder would fold its form).
  $effect(() => {
    const root = el;
    if (!shown || sent || !root || root.closest('[data-testid="side-panel"]')) return;
    poserRappel(root, {
      titre: title,
      cluster: target ? (clusters.byId(target)?.name ?? target) : name,
      voir: () => {
        const target = root.querySelector<HTMLElement>('[data-testid="action-preview"]');
        if (!target) return;
        target.tabIndex = -1;
        target.scrollIntoView({ block: 'nearest' });
        target.focus({ preventScroll: true });
      },
    });
    return () => oterRappel(root);
  });
</script>

<section class="panel action rise" class:danger={shown?.destructive} aria-label={title} data-testid="action-panel" use:pageMark={'gesture'} bind:this={el}>
  <header>
    <h2>{title}</h2>
    <span class="on" data-testid="action-where"><Icon name="cluster" size={13} /> {name}</span>
    {#if sent}<span class="badge sent" data-testid="approval-sent-badge">{t('approval.sent')}</span>{/if}
    <span class="spacer"></span>
    <button class="close" aria-label={t('common.close')} onclick={leave} data-testid="action-cancel">×</button>
  </header>

  {#if sent}
    <div class="submitted" role="status" data-testid="approval-sent">
      {#if sent.password}
        <p class="made">
          {t('approval.password', { user: sent.approval.target })}
          <code class="mono" data-testid="approval-password">{sent.password}</code>
          <button type="button" onclick={copyPassword} data-testid="approval-password-copy">{copied ? t('secret.copied') : t('secret.copy')}</button>
        </p>
        <p class="banner warn" data-testid="approval-password-once">{t('approval.password.once')}</p>
      {/if}
      <p>
        <span data-testid="approval-sent-text">{t('approval.sent.text', { id: sent.approval.id })}</span>
        <a href={href(`/c/${enc(cluster)}/approvals`, { approval: sent.approval.id })} data-testid="approval-sent-link">{t('approval.sent.link')}</a>
      </p>
    </div>
  {:else}
    {@render working()}
  {/if}
</section>

{#snippet working()}
  {#if help}<p class="help" data-testid="action-help">{help}</p>{/if}

  {#if children}
    <form class="ask" novalidate onsubmit={submit} data-testid="action-form">
      {@render children()}
      <!-- A live form asks by itself; when that failed, the button asks again. -->
      {#if !live || failure}<div class:send={long}><button type="submit" class="see" disabled={!request || busy !== null} data-testid="action-preview-button">{previewLabel ?? t('action.preview')}</button></div>{/if}
    </form>
  {/if}

  {#if failure}<p class="banner warn" role="alert" data-testid="action-error">{failure}</p>{/if}
  <!-- The refusal for another cluster: alone when no preview is shown, and under the preview, where its button
       stays and runs nothing, when the run is what was refused. -->
  {#snippet refusal(c: { expected: string; received: string })}
    <p class="banner bad" role="alert" data-testid="action-cluster-changed">
      <b>{c.expected && c.received ? t('action.clusterChanged', { cluster: name, expected: c.expected, received: c.received }) : t('action.clusterChanged.noIds', { cluster: name })}</b>
      <span class="mono muted small">cluster_changed</span>
    </p>
  {/snippet}
  {#if changed && !shown}
    {@render refusal(changed)}
    <p class="muted hint" data-testid="action-hint">{t('action.clusterChanged.hint')}</p>
  {/if}
  {#snippet lost(u: { audit?: number; password?: string; call: { cluster: string; body: { kind: string } } })}
    {@const produce = u.call.body.kind === 'message.produce'}
    <div class="banner warn unknown" role="alert" data-testid="action-unknown">
      <p><b>{t('action.unknown.title')}</b> {t(produce ? 'action.unknown.text' : 'action.unknown.gesture')}</p>
      {#if u.password}
        <p class="made">
          {t('action.unknown.password')}
          <code class="mono" data-testid="unknown-password">{u.password}</code>
          <button type="button" onclick={copyPassword} data-testid="unknown-password-copy">{copied ? t('secret.copied') : t('secret.copy')}</button>
        </p>
      {/if}
      {#if u.audit}<p class="muted small" data-testid="action-unknown-audit">{t('action.unknown.audit', { id: u.audit })} <span class="mono">produce_result_unknown</span></p>{/if}
      <p class="tools">
        {#if produce}
          <button type="button" onclick={reread} disabled={busy !== null} data-testid="action-unknown-read">{busy === 'run' ? t('action.running') : t('action.unknown.read')}</button>
        {/if}
        <button type="button" onclick={startAgain} disabled={busy !== null} data-testid="action-unknown-again">{t('action.unknown.again')}</button>
        <a href={href(`/c/${enc(u.call.cluster)}/journal`)} data-testid="action-unknown-journal">{t('action.unknown.journal')} ↗</a>
      </p>
    </div>
  {/snippet}
  <!-- A lost answer is said with or without a preview: the form may have changed while the run was in flight. -->
  {#if unknown && !shown}{@render lost(unknown)}{/if}
  {#if moved}<p class="banner warn" role="status" data-testid="action-stale" data-kind={moved}>{t(moved === 'blocked' ? 'action.stale.blocked' : 'action.stale')}</p>{/if}
  {#if refused_}
    <div class="banner bad" role="alert" data-testid="action-kafka-refused">
      <p><b>{t('action.refused.title')}</b> <span class="mono" data-testid="action-kafka-code">{refused_.code}</span></p>
      <p>{refused_.text}</p>
      <p data-testid="action-kafka-state">{refused_.written ? t('action.refused.partial', { written: String(refused_.written), total: String(refused_.total) }) : refused_.nothing}</p>
    </div>
  {/if}
  {#if busy === 'plan' && !shown}<p class="muted loading">{t('action.previewing')}</p>{/if}

  {#if shown}
    <div class="preview" class:stale data-testid="action-preview" data-kind={shown.kind} aria-busy={stale}>
      <h3>{t('action.previewTitle')}</h3>
      {#each shown.blockers as n (n.code + n.detail)}
        <p class="note blocker" data-testid={`action-blocker-${n.code}`}><Icon name="cross" size={15} /> <span use:tip={n.reason ? n.detail : undefined}>{noteText('blocker', n, { cluster, placement: shown.kind.startsWith('placement.') })}</span>{#if n.code === 'demotion_overlaps' || n.code === 'demoted_not_back'} <a href={href(`/c/${enc(cluster)}/operations`)} data-testid="action-blocker-away-link">{t('placement.away.see')} ↗</a>{/if}{#if n.code === 'throttle_in_use'} <a href={href(`/c/${enc(cluster)}/moves`)} data-testid="action-blocker-outside-link"><Icon name="move" size={13} /> {t('outside.title')} ↗</a>{/if}</p>
      {/each}
      {#each shown.warnings as n (n.code + n.detail)}
        {#if !(n.code === 'acl_copy_more' && (shown.after as ACLView | undefined)?.copy)}
        <p class="note warning" data-testid={`action-warning-${n.code}`}><Icon name="losses" size={15} /> <span use:tip={n.reason ? n.detail : undefined}>{noteText('warning', n, { cluster, placement: shown.kind.startsWith('placement.') })}</span>{#if n.code === 'disk_over_target' && session.info?.super} <a href="/settings?section=alerts" data-testid="action-warning-objective-link">{t('action.warning.disk_over_target.link')} ↗</a>{/if}</p>
        {/if}
      {/each}
      {#if notes}{@render notes()}{/if}

      {#if refused && body?.group && (shown.kind === 'offsets.reset' || shown.kind === 'offsets.skip')}
        <GroupActiveGuide {cluster} group={body.group} busy={busy !== null} oncheck={preview} />
      {/if}

      <ActionPlanView {cluster} kind={shown.kind} target={shown.target} before={shown.before} after={shown.after} changes={shown.changes} total={shown.changes_total} blockers={shown.blockers} validated={shown.validated} />
      {#if shown.schema_readers}<SchemaReaders readers={shown.schema_readers} {cluster} subject={shown.target} />{/if}

      {#if backward}
        <label class="force"><input type="checkbox" checked={force} disabled={busy !== null} onchange={toggleForce} data-testid="action-force" /> {t('action.force')}</label>
      {/if}

      {#if shown.destructive && !blocked}
        <div class="retype" data-testid="action-retype">
          <p>
            <Icon name="losses" size={16} />
            <span>{t('action.retype.on')} <strong data-testid="action-cluster">{name}</strong> <span class="mono muted">{cluster}</span></span>
          </p>
          <label>
            <span>{t('action.retype.ask')} <code>{shown.confirm}</code></span>
            <input type="text" autocomplete="off" spellcheck="false" bind:value={act.typed} data-testid="action-typed" />
          </label>
          {#if ofAGroup}
            <p class="copyname">
              <button type="button" class="link" onclick={copyName} data-testid="action-copy-name">{copiedName ? t('action.retype.copied') : t('action.retype.copy')}</button>
              <span class="muted">{t('action.retype.orPaste')}</span>
            </p>
          {/if}
          {#if gap}
            <p class="gap" role="status" data-testid="action-retype-gap" data-kind={gap.kind}>{gapText}</p>
          {/if}
        </div>
      {/if}

      {#if aside}<p class="muted said" data-testid="action-said">{aside}</p>{/if}
      {#if submits}
        {#if submitsHere}<p class="banner info approval" data-testid="approval-note">{approvalSentence(name, families)}</p>{/if}
        {#if submitsThere}<p class="banner info approval" data-testid="approval-note-target">{approvalSentence(clusters.byId(target)?.name ?? target, targetFamilies)}</p>{/if}
        {#if shown.kind.startsWith('offsets.') || shown.kind.startsWith('group.')}
          <ol class="chain" data-testid="approval-chain" aria-label={t('approval.chain.label')}>
            <li><b>{t('approval.chain.prepared')}</b><small>{t('approval.chain.prepared.say')}</small></li>
            <li class="here" aria-current="step"><b>{t('approval.chain.submitted')}</b><small>{t('approval.chain.submitted.say')}</small></li>
            <li><b>{t('approval.chain.second')}</b><small>{t('approval.chain.second.say')}</small></li>
            <li><b>{t('approval.chain.run')}</b><small>{t('approval.chain.run.say')}</small></li>
            <li><b>{t('approval.chain.journal')}</b><small>{t('approval.chain.journal.say')}</small></li>
          </ol>
        {/if}
        <label class="why">
          <span>{t('approval.reason')}</span>
          <input type="text" maxlength="200" autocomplete="off" bind:value={act.reason} data-testid="approval-reason" />
        </label>
      {/if}
      {#if changed}{@render refusal(changed)}{/if}
      {#if unknown}
        {@render lost(unknown)}
      {:else if finished}
        <div class="banner warn unknown" role="alert" data-testid="action-finished">
          <p><b>{t('action.finished.title')}</b> {t('action.finished.text')}</p>
          <p class="muted small" data-testid="action-finished-which">{finished.replayed ? t('action.finished.replayed') : t('action.finished.first')}</p>
          <p class="tools"><button type="button" onclick={preview} disabled={busy !== null} data-testid="action-finished-again">{t('action.finished.again')}</button></p>
        </div>
      {:else}
      <div class="go">
        <button class="confirm" class:danger={shown.destructive} disabled={!ready || !!changed} onclick={run} data-testid="action-confirm">{busy === 'run' ? (submits ? t('approval.submitting') : t('action.running')) : submits ? t('approval.submit') : typeof label === 'function' ? label(shown) : label}</button>
        <span class="muted hint" data-testid="action-hint">{changed ? t('action.clusterChanged.hint') : hint}</span>
      </div>
      {/if}
    </div>

    {#if call}
      {@const kafka = shown.kafka}
      <details class="api" data-testid="action-api">
        <summary data-testid="action-api-toggle">{kafka ? t('kafka.title') : t('action.api.title')}</summary>
        {#if kafka}
          <div class="ways">
            <button type="button" aria-pressed={way === 'api'} onclick={() => (way = 'api')} data-testid="action-way-api">{t('kafka.way.api')}</button>
            <button type="button" aria-pressed={way === 'kafka'} onclick={() => (way = 'kafka')} data-testid="action-way-kafka">{t('kafka.way.kafka')}</button>
          </div>
        {/if}
        {#if kafka && way === 'kafka'}
          <KafkaCommand {kafka} kind={shown.kind} {submits} />
        {:else}
          <p class="req mono" data-testid="action-api-request"><b>POST</b> {call.path}</p>
          <pre class="mono" data-testid="action-api-body">{call.text}</pre>
          <div class="tools">
            <button type="button" onclick={copyCall} data-testid="action-api-copy">{copiedCall === call.text ? t('secret.copied') : t('secret.copy')}</button>
            <span class="muted" data-testid="action-api-note">{t('action.api.note')}{call.replaced ? ` ${t('action.api.note.replace', { text: t('action.api.atRun') })}` : call.atRun ? ` ${t('action.api.note.atRun')}` : ''}</span>
          </div>
        {/if}
      </details>
    {/if}
  {/if}
{/snippet}

<style>
  .chain {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .chain li {
    display: grid;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--panel);
  }
  .chain li.here {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .chain small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .action {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
    border-color: var(--accent);
    box-shadow: var(--shadow), inset 3px 0 0 var(--accent);
    scroll-margin-top: var(--sticky-top);
  }
  .action.danger {
    border-color: var(--bad);
    box-shadow: var(--shadow), inset 3px 0 0 var(--bad);
  }
  header {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s1);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
    /* A name of 249 characters breaks inside the title instead of pushing the close button out of the page. */
    min-width: 0;
    overflow-wrap: anywhere;
  }
  h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    font-weight: 600;
  }
  .on {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .close {
    padding: 0 var(--s2);
    border: none;
    background: none;
    box-shadow: none;
    font-size: var(--t3);
    line-height: 1.3;
    color: var(--muted);
  }
  .close:hover {
    color: var(--text);
  }
  .help {
    margin: 0 0 var(--s2);
    font-size: var(--t1);
  }
  .ask {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s2);
  }
  .ask :global(label) {
    display: grid;
    gap: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .ask :global(label.grow) {
    flex: 1 1 14rem;
  }
  .ask :global(label.wide) {
    flex: 1 1 100%;
  }
  .ask :global(label input),
  .ask :global(label select),
  .ask :global(label textarea) {
    font-size: var(--t1);
    padding-block: var(--s1);
    color: var(--text);
  }
  .ask :global(label.check) {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--text);
  }
  .ask :global(fieldset) {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    margin: 0;
    padding: 0;
    border: none;
  }
  .ask :global(legend) {
    padding: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  /* A long form keeps its button in the window, above the frieze, on a strip that hides what scrolls under it. */
  .send {
    flex: 1 1 100%;
    position: sticky;
    bottom: var(--foot-h, 0px);
    z-index: 1;
    padding: var(--s1) 0;
    background: var(--panel);
  }
  .see {
    font-weight: 500;
    padding-block: var(--s1);
    border-color: var(--accent);
    color: var(--accent);
  }
  .preview.stale {
    opacity: 0.55;
    transition: opacity var(--fast, 0.15s) var(--ease);
  }
  .preview {
    padding-top: var(--s2);
    border-top: 1px solid var(--tile-border);
    animation: rise var(--slow) var(--ease) backwards;
  }
  .banner.bad {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 10%, var(--surface));
  }
  .note {
    display: flex;
    align-items: flex-start;
    gap: var(--s1);
    margin: 0 0 var(--s1);
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    font-size: var(--t1);
    white-space: pre-line;
  }
  .note :global(svg) {
    flex: none;
    margin-top: var(--s1);
  }
  .blocker {
    color: var(--bad-ink);
    background: color-mix(in srgb, var(--bad) 10%, transparent);
    font-weight: 500;
  }
  .warning {
    color: var(--warn-ink);
    background: color-mix(in srgb, var(--warn) 10%, transparent);
  }
  .force {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    margin-top: var(--s1);
    font-size: var(--t1);
    font-weight: 500;
  }
  .retype {
    display: grid;
    gap: var(--s1);
    margin-top: var(--s2);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--bad);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--bad) 6%, transparent);
  }
  .retype p {
    display: flex;
    align-items: center;
    gap: var(--s1);
    margin: 0;
    color: var(--bad-ink);
    font-size: var(--t2);
  }
  .retype strong {
    font-size: var(--t3);
  }
  .retype label {
    display: grid;
    gap: 0;
    font-size: var(--t1);
  }
  .retype code {
    font-family: var(--mono);
    font-size: var(--t1);
    font-weight: 600;
    user-select: all;
  }
  .retype input {
    max-width: 26rem;
    font-family: var(--mono);
  }
  .retype .copyname {
    font-size: var(--t1);
  }
  .retype .link {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit;
    font-size: inherit;
    text-decoration: underline;
  }
  .retype .gap {
    font-size: var(--t1);
  }
  .unknown p {
    margin: 0 0 var(--s1);
  }
  .unknown .tools {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: var(--s1) 0 0;
  }
  .go {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-top: var(--s2);
  }
  /* A phone: the button that writes stays on screen, above the frieze. */
  @media (max-width: 700px) {
    .go {
      position: sticky;
      bottom: var(--foot-h, 0px);
      z-index: 2;
      padding: var(--s1) 0;
      background: var(--panel);
    }
  }
  .retype p .mono {
    font-size: var(--t1);
  }
  .confirm {
    font-weight: 600;
    border-color: var(--go-border);
    background: var(--go-bg);
    color: var(--go-ink);
    box-shadow: var(--go-shadow);
  }
  .confirm.danger {
    border-color: color-mix(in srgb, var(--bad) 80%, #000);
    background: linear-gradient(180deg, color-mix(in srgb, var(--bad) 78%, #fff), var(--bad));
    color: var(--on-bad);
  }
  .confirm:disabled {
    opacity: 0.42;
  }
  .said {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  .said + .go {
    margin-top: var(--s1);
  }
  .hint {
    font-size: var(--t1);
  }
  .approval {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t1);
  }
  .why {
    display: grid;
    gap: 0;
    max-width: 40rem;
    font-size: var(--t1);
    color: var(--muted);
  }
  .why input {
    font-size: var(--t1);
    color: var(--text);
  }
  .api {
    margin-top: var(--s2);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
  }
  .api summary {
    cursor: pointer;
    font-size: var(--t1);
    font-weight: 600;
  }
  .api .req {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  .api pre {
    margin: var(--s1) 0 var(--s1);
    padding: var(--s1) var(--s2);
    max-height: 18rem;
    overflow: auto;
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--well);
    font-size: var(--t1);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: all;
  }
  .ways {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin-top: var(--s1);
  }
  .ways button[aria-pressed='true'] {
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
    box-shadow: var(--pick-shadow);
    font-weight: 600;
  }
  .api .tools {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  .sent {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  .submitted p {
    margin: 0 0 var(--s2);
  }
  .submitted .made,
  .unknown .made {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
  }
  .submitted code,
  .unknown .made code {
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    background: var(--well);
    font-size: var(--t3);
    letter-spacing: 0.04em;
    user-select: all;
  }
</style>
