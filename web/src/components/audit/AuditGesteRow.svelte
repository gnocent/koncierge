<script lang="ts">
  // One gesture of the journal, a line of the table: who, what, on what, what it changed, and "Restaurer" for the positions.
  import ActionPanel from '../ActionPanel.svelte';
  import ActionPlanView from '../ActionPlanView.svelte';
  import Icon from '../Icon.svelte';
  import { journalLine, leadersAway, pauseReason, replayReason, throttle } from '../../lib/actions';
  import { inline, refusalGroupsOf, refusalPhrase, refusedGesture, sentNothingWords } from '../../lib/refusals';
  import RefusedGroups from '../RefusedGroups.svelte';
  import { askedBy, deniedRouteKey, kafkaDeniedCode, objectOf, wayOf, type DeniedDetails } from '../../lib/audit';
  import AuditObject from './AuditObject.svelte';
  import type { AuditEntry, MoveJob } from '../../lib/api';
  import { bytes, dateTime, num, timeOfDay } from '../../lib/format';
  import { t, tk, tn } from '../../lib/i18n';
  import { enc } from '../../lib/router.svelte';

  let {
    e,
    cluster,
    wanted = false,
    restoring = false,
    previewFirst = false,
    canRestore = false,
    onrestore,
    testid = 'journal',
    seen,
    pending = false,
    showCluster = false,
    onobject,
    sheet = false,
  }: {
    e: AuditEntry;
    /** The cluster whose journal this is: the line says its target without it. */
    cluster: string;
    wanted?: boolean;
    restoring?: boolean;
    /** The restoration was prepared by the assistant: its preview opens at once. */
    previewFirst?: boolean;
    canRestore?: boolean;
    onrestore?: () => void;
    testid?: string;
    /** The change that the collection saw of this gesture, folded under it. */
    seen?: AuditEntry;
    /** The gesture is recent and its change is not seen yet. */
    pending?: boolean;
    /** The cluster is told beside the object (the page is not the journal of one cluster). */
    showCluster?: boolean;
    /** A click on the object keeps its lines only. */
    onobject?: (object: string) => void;
    /** The entry is told in the sheet of the frieze (a column of 260 px): no line, no tools, no restoration, and the object is the sheet's own. */
    sheet?: boolean;
  } = $props();

  const l = $derived(journalLine(cluster, e));
  // A cancel or a removal of throttles that Kafka refused wholly: the groups of its result, in words, the text of the broker folded.
  const gesture = $derived(refusedGesture(e.action));
  const groups = $derived(gesture && l.failed ? refusalGroupsOf(l.details.result) : null);
  // An entry that was started and never completed is restored only once the person has read that nobody knows whether it happened.
  let understood = $state(false);
  // An entry that is not an action of a cluster has its words in audit.entry.<action>; the others in journal.action.<kind>.
  // A kind of action whose words are not in the table of the journal has them in audit.entry.action.<kind>.
  const what = $derived(l.kind ? tk(`audit.entry.action.${l.kind}`, {}, l.what) : tk(`audit.entry.${e.action}`, {}, l.what));
  // A long name is cut in the middle: the beginning and the end say the most; the whole name is in the bubble and in the export.
  const shorten = (s: string) => (s.length > 60 ? `${s.slice(0, 30)}…${s.slice(-26)}` : s);
  const object = $derived(cluster ? objectOf(e, l.target, `/c/${enc(cluster)}`) : undefined);
  const way = $derived(wayOf(e));
  const asked = $derived(askedBy(e));
  const failedForRights = $derived(e.nature === 'denied');
  // A refusal of Koncierge says which route it refused, which role that route asks and which role the person has.
  const denied = $derived(e.action === 'auth.denied' ? (l.details as DeniedDetails) : undefined);
  const deniedSay = $derived.by(() => {
    if (!denied) return '';
    if (denied.reason) return tk(`audit.denied.reason.${denied.reason}`, {}, denied.reason) + (denied.unwritten ? ` ${tn('audit.denied.unwritten', denied.unwritten)}` : '');
    const route = denied.route ? tk(`audit.route.${deniedRouteKey(denied.route)}`, {}, '') || t('audit.denied.route.other', { route: denied.route }) : t('audit.denied.route.unknown');
    const need = denied.need ? tk(`role.${denied.need}`, {}, denied.need) : '';
    const have = denied.have ? tk(`role.${denied.have}`, {}, denied.have) : '';
    const scope = e.target ? 'cluster' : 'any';
    if (!need) return t('audit.denied.say.bare', { route });
    return t(have ? `audit.denied.say.have.${scope}` : `audit.denied.say.need.${scope}`, { route, need, have, who: e.actor });
  });
  const kafkaCode = $derived(failedForRights && l.failed ? kafkaDeniedCode(l.details.error) : undefined);
  const toolResult = $derived(l.details.error ? t('audit.tool.failed') : t('audit.tool.done'));

  // A reading says where and how much; its filters are what was typed.
  function reading(d: Record<string, unknown>): string {
    const filters = [d.key, d.value].filter(Boolean).join(' · ');
    return [t('journal.read', { n: num(d.read as number), from: num(d.from as number), to: num(d.next as number) }), filters].filter(Boolean).join(' · ');
  }

  // What the catalogue says of a topic after an edit: its tags, then the start of its description.
  function catalogLine(d: Record<string, unknown>): string {
    const after = (d.after ?? {}) as { description?: string; tags?: string[] };
    const text = after.description && after.description.length > 120 ? `${after.description.slice(0, 120)}…` : (after.description ?? '');
    return [(after.tags ?? []).join(' '), text].filter(Boolean).join(' · ') || t('catalog.cleared');
  }

  // What the mark "critical" says of an edit: set or removed, on a topic or on a group.
  function criticalLine(d: Record<string, unknown>): string {
    return t(`journal.critical.${d.critical ? 'set' : 'unset'}.${d.kind === 'group' ? 'group' : 'topic'}`);
  }

  // What the entries that are not actions of a cluster say besides their label: an access, an approval, a token. Words, not the keys of the details.
  function sayDetails(action: string, d: Record<string, unknown>): string {
    const n = (k: string) => num((d[k] as number) ?? 0);
    switch (action) {
      case 'platform.create':
        return t('audit.d.platformCreate', { groups: n('groups'), ips: n('allowed_ips') });
      case 'platform.refused_address':
        return t('audit.d.address', { address: String(d.address ?? '') });
      case 'platform.refused_person':
        return t('audit.d.person', { person: String(d.person ?? '') });
      case 'platform.enumeration':
        return t('audit.d.enumeration', { n: n('people_refused') });
      case 'token.create':
      case 'token.revoke':
        return d.name ? t('audit.d.token', { name: String(d.name) }) : '';
    }
    if (action.startsWith('approval.')) {
      const what = d.kind ? (leadersAway(String(d.kind), d) ? t('journal.action.placement.leadersAway') : tk(`journal.action.${d.kind}`, {}, String(d.kind))) : '';
      const reason = d.reason ? t('audit.d.reason', { reason: String(d.reason) }) : '';
      return [what, reason].filter(Boolean).join(' · ');
    }
    return '';
  }

  // What a replay says of itself when it stops or ends: why, or how much it produced.
  function replayLine(action: string, d: Record<string, unknown>): string {
    if (action === 'replay.paused') return replayReason(d.reason as string);
    if (action === 'replay.done' || action === 'replay.cancelled') {
      const line = t('journal.replayDone', { messages: tn('unit.messages', d.messages as number), bytes: bytes(d.bytes as number) });
      return d.lost ? `${line} · ${t('journal.replayLost', { n: num(d.lost as number) })}` : line;
    }
    return '';
  }

  // A lot sent: its partitions, and what Kafka refused in it, one sentence per code (the text of the broker folded under the line).
  function lotLine(d: Record<string, unknown>): string {
    const sent = tn('unit.partitions', (d.sent as string[]).length);
    const refusals = (d.refusals as { code: string; n: number }[] | null | undefined) ?? [];
    const said = refusals.map((r) => tn('refusal.lot', r.n, { phrase: inline(refusalPhrase(r.code)) }));
    return said.length ? `${sent} · ${said.join(' · ')}` : sent;
  }

  // What a job says of itself: its size, why it stopped, how it ended.
  function jobLine(action: string, d: Record<string, unknown>): string {
    if (action === 'move.started') return `${tn('unit.partitions', d.partitions as number)} · ${t('move.throttle', { rate: throttle(d.rate as number) })}`;
    if (action === 'move.paused') return pauseReason(d.reason as string);
    if (action === 'move.lot') return lotLine(d);
    if (action === 'move.rate') return `${throttle(d.from as number)} → ${throttle(d.to as number)}`;
    if (action === 'move.concurrency') return `${d.from} → ${d.to}`;
    if (action === 'move.reordered') return tn('unit.partitions', d.partitions as number);
    if (action === 'move.elected') return tn('unit.partitions', d.elected as number);
    const counts = d.partitions as MoveJob['counts'] | undefined;
    return counts ? t('journal.moved', { done: num(counts.done ?? 0), failed: num(counts.failed ?? 0), cancelled: num(counts.cancelled ?? 0) }) : '';
  }
</script>

{#snippet whatCell()}
    {#if l.failed}<span class="flag" data-testid={`${testid}-failed`}>{t('journal.failed')}</span>{/if}
    {#if l.started}<span class="flag unsure" data-testid="journal-started">{t('journal.started')}</span>{/if}
    {what}
    {#if denied}
      {#if denied.more}<span class="times muted" data-testid="audit-denied-more">{tn('audit.denied.more', denied.more)}</span>{/if}
      <span class="way muted" data-testid="audit-denied-say">{deniedSay}</span>
    {:else if kafkaCode}
      <span class="way muted" data-testid="audit-denied-kafka">{t('audit.denied.kafka', { code: kafkaCode })}</span>
    {/if}
    {#if way.via === 'platform'}
      <span class="way muted" data-testid="audit-delegation">{t('audit.way.platform', { who: e.actor, name: way.platform ?? '' })}</span>
    {:else if way.via === 'assistant'}
      <span class="way muted" data-testid="audit-way">{way.token ? t('audit.way.token', { token: way.token }) : way.door === 'mcp' ? t('audit.way.mcp') : way.door === 'panel' ? t('audit.way.panel') : t('audit.way.assistant')}</span>
    {/if}
    {#if asked.requestedBy && asked.approvedBy}
      <span class="way muted" data-testid="audit-asked">{t('audit.asked', { who: asked.requestedBy, approver: asked.approvedBy })}</span>
    {/if}
    {#if seen}
      <span class="way muted" data-testid="audit-seen">{t('audit.change.seenAt', { time: timeOfDay(seen.ts, true) })}</span>
    {:else if pending}
      <span class="way muted" data-testid="audit-pending">{t('audit.change.notYet')}</span>
    {/if}
{/snippet}

{#snippet targetCell()}
    {#if e.action.startsWith('move.')}<a href={`/c/${enc(cluster)}/moves?job=${l.target}`}>{t('journal.job', { id: l.target })}</a>{:else if e.action.startsWith('replay.')}<a href={`/c/${enc(cluster)}/replays?job=${l.target}`} data-testid="journal-replay-link">{t('journal.replay', { id: l.target })}</a>{:else if object}<AuditObject {cluster} name={object.name} filter={object.filter} path={object.path} extra={object.extra} onfilter={onobject} />{:else}<span title={l.target}>{shorten(l.target)}</span>{/if}
    {#if showCluster && cluster}<span class="muted cluster" data-testid="audit-cluster-of">{cluster}</span>{/if}
{/snippet}

{#snippet changeCell()}
    {#if l.started}
      <!-- What was meant, in a line: the plan is not shown as a result (its words say what happened). -->
      <p class="muted started-say" data-testid="journal-started-say">{t('journal.started.say')}</p>
      {#if l.details.changes?.length}
        <p class="small" data-testid="journal-started-meant">{tn(l.kind === 'group.delete' ? 'journal.started.meant.delete' : 'journal.started.meant.write', l.details.changes.length)}</p>
      {/if}
    {:else if l.kind}
      <ActionPlanView {cluster} kind={l.kind} before={l.details.before} after={l.details.after} changes={l.details.changes} result={l.details.result} past />
    {:else if e.action === 'assistant.tool'}
      <span class="muted">{t('audit.tool', { tool: l.target.split('/').pop() ?? '', result: toolResult })}</span>
    {:else if sayDetails(e.action, l.details)}
      <span class="muted" data-testid="audit-details">{sayDetails(e.action, l.details)}</span>
    {:else if e.action === 'messages.read'}
      <span class="muted">{reading(l.details)}</span>
    {:else if e.action === 'catalog.update'}
      <span class="muted" data-testid="journal-catalog">{catalogLine(l.details)}</span>
    {:else if e.action === 'critical.update'}
      <span class="muted" data-testid="journal-critical">{criticalLine(l.details)}</span>
    {:else if e.action.startsWith('move.')}
      <span class="muted">{jobLine(e.action, l.details)}</span>
    {:else if e.action.startsWith('replay.')}
      <span class="muted">{replayLine(e.action, l.details)}</span>
    {/if}
    {#if gesture && groups}
      <RefusedGroups {gesture} {groups} testid={`${testid}-refusal`} />
    {:else if gesture && l.details.error}
      {#if sentNothingWords(l.details.error)}<p class="error" data-testid={`${testid}-sentnothing`}>{sentNothingWords(l.details.error)}</p>{/if}
      <details class="orig" data-testid={`${testid}-error`}><summary>{t('refusal.originalOwn')}</summary><pre>{l.details.error}</pre></details>
    {:else if l.details.error}<p class="error" data-testid={`${testid}-error`}>{l.details.error}</p>{/if}
{/snippet}

{#if sheet}
  <div class="entry" data-testid="audit-sheet-entry">
    <div class="what">{@render whatCell()}</div>
    <div class="change">{@render changeCell()}</div>
  </div>
{:else}
<tr class:failed={l.failed || failedForRights} class:started={l.started} class:quiet={!l.kind} class:wanted data-testid={`${testid}-entry`} data-id={e.id} data-action={e.action} data-target={l.target} data-nature={e.nature} data-state={l.started ? 'started' : l.failed ? 'failed' : undefined}>
  <td class="when">{dateTime(e.ts, true)}</td>
  <td class="nature">{#if e.nature}<span class={`pill ${e.nature}`}>{t(`audit.nature.${e.nature}` as 'audit.nature.gesture')}</span>{/if}</td>
  <td>{#if e.actor === 'anonymous'}{t('audit.denied.anonymous')}{denied?.ip ? ` (${denied.ip})` : ''}{:else}{e.actor}{/if}</td>
  <td class="what">
    {@render whatCell()}
  </td>
  <td class="target mono">
    {@render targetCell()}
  </td>
  <td class="change">
    {@render changeCell()}
  </td>
  <td class="tools">
    {#if l.restorable && canRestore}
      <button class="act" onclick={() => onrestore?.()} data-testid={`journal-restore-${e.id}`}><Icon name="undo" size={14} /> {t('journal.restore')}</button>
    {/if}
  </td>
</tr>
{#if restoring}
  <tr class="open">
    <td colspan="7">
      {#if l.started && !understood}
        <div class="banner warn" data-testid="journal-started-confirm">
          <p>{t(l.kind === 'group.delete' ? 'journal.started.ack.delete' : 'journal.started.ack.write')}</p>
          <button class="act" onclick={() => (understood = true)} data-testid="journal-started-ack">{t('journal.started.ack')}</button>
        </div>
      {:else}
        <ActionPanel
          {cluster}
          title={t('action.title.restore', { what: l.what, when: dateTime(e.ts, true) })}
          request={{ kind: 'offsets.restore', audit_id: e.id }}
          label={t(l.kind === 'group.delete' ? 'action.confirm.restore.group' : 'action.confirm.restore')}
          help={l.kind === 'group.delete' ? t('action.restore.group.help') : undefined}
          {previewFirst}
          onclose={() => onrestore?.()}
        />
      {/if}
    </td>
  </tr>
{/if}
{/if}

<style>
  .entry {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
    overflow-x: auto;
  }
  .entry .what {
    font-weight: 500;
  }
  .orig {
    margin-top: var(--s1);
    font-size: var(--t1);
  }
  .orig pre {
    margin: var(--s1) 0 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  td {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    vertical-align: top;
  }
  .when {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .what {
    font-weight: 500;
  }
  .way,
  .cluster {
    display: block;
    font-weight: 400;
    font-size: var(--t1);
  }
  .pill {
    display: inline-block;
    padding: 0 var(--s2);
    border-radius: 999px;
    font-size: var(--t1);
    border: 1px solid var(--border-strong);
    white-space: nowrap;
  }
  .pill.gesture {
    color: var(--accent);
  }
  .pill.denied {
    color: var(--bad-ink);
  }
  .target {
    max-width: 18rem;
    overflow-wrap: anywhere;
  }
  .change {
    min-width: 18rem;
  }
  .quiet td {
    color: var(--muted);
    font-weight: 400;
  }
  /* A failure stands out by a word and a rule, not by colour alone. */
  .failed td {
    background: color-mix(in srgb, var(--bad) 7%, transparent);
  }
  .failed td:first-child {
    box-shadow: inset 3px 0 0 var(--bad);
  }
  /* The entry that a link of the events points at (?entry=). */
  .wanted td {
    background: color-mix(in srgb, var(--accent) 10%, transparent);
  }
  .wanted td:first-child {
    box-shadow: inset 3px 0 0 var(--accent);
  }
  /* An entry begun and never completed: neither done nor failed, said by a word and a dashed rule. */
  .started td:first-child {
    box-shadow: inset 3px 0 0 var(--muted);
  }
  .flag.unsure {
    background: transparent;
    color: var(--text);
    border: 1px dashed var(--muted);
  }
  .started-say {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .flag {
    display: inline-block;
    padding: 0 var(--s1);
    margin-right: var(--s1);
    border-radius: 999px;
    font-size: var(--t1);
    font-weight: 600;
    background: var(--bad);
    color: var(--on-bad);
  }
  .error {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--bad-ink);
    overflow-wrap: anywhere;
  }
  .tools {
    text-align: right;
    white-space: nowrap;
  }
  .open td {
    padding: var(--s1) 0 var(--s1);
    background: none;
  }
</style>
