<script lang="ts">
  // The gesture chosen on the drawing, told on the right: the line of the drawing says who did what, the journal adds its result and
  // what it changed and what followed. The entry itself is told by the pieces of the journal of audit (way in, approval, refusal), and
  // restores positions from here. A change only seen has no entry to read.
  import ActionPanel from '../../components/ActionPanel.svelte';
  import AuditChangeRow from '../../components/audit/AuditChangeRow.svelte';
  import AuditGesteRow from '../../components/audit/AuditGesteRow.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import Around from '../../components/frame/Around.svelte';
  import { targetOfGesture } from '../../lib/around';
  import { platformApi, type AuditEntry, type AuditGestureDetail } from '../../lib/api/platform';
  import { closed, journalLine } from '../../lib/actions';
  import { dateTime } from '../../lib/format';
  import { gestureWords } from '../../lib/gestureWords';
  import { t, tk } from '../../lib/i18n';
  import { enc, href, router } from '../../lib/router.svelte';
  import type { Gesture } from './data';

  let { cluster, base, entry, gesture, followed, seenAt, planned = false, keep }: {
    cluster: string;
    base: string;
    entry: string;
    gesture?: Gesture;
    /** What followed, in words. */
    followed?: string;
    /** When the collection first saw what it changed. */
    seenAt?: number;
    /** The assistant prepared the restoration of this entry: its preview opens at once. */
    planned?: boolean;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
  } = $props();

  let detail = $state.raw<AuditGestureDetail | null>(null);
  let failed = $state(false);
  $effect(() => {
    const id = Number(entry);
    if (!id) return;
    const stop = new AbortController();
    platformApi.auditGesture(id, stop.signal).then((d) => (detail = d), () => (failed = !stop.signal.aborted));
    return () => stop.abort();
  });

  let full = $state.raw<AuditEntry | null>(null);
  $effect(() => {
    const id = Number(entry);
    const c = cluster;
    if (!id) return;
    const stop = new AbortController();
    // The page that ends at this entry, one line long.
    platformApi.auditList({ cluster: [c], before: id + 1, limit: 1 }, stop.signal).then((r) => (full = r.find((e) => e.id === id && !e.change_id) ?? null), () => (failed = !stop.signal.aborted));
    return () => stop.abort();
  });
  const line = $derived(full && journalLine(cluster, full));
  // A change only seen has no entry: the journal says who made it (Kafka, nobody known).
  let change = $state.raw<AuditEntry | null>(null);
  const changeTs = $derived(Number(entry) ? undefined : gesture?.ts);
  $effect(() => {
    const [c, id, at] = [cluster, entry, changeTs];
    if (at === undefined) return;
    const stop = new AbortController();
    platformApi.auditList({ cluster: [c], changes: true, from: at, to: at + 1 }, stop.signal).then((r) => (change = r.find((e) => e.change_id === id) ?? null), () => {});
    return () => stop.abort();
  });
  const restorable = $derived(!!line?.restorable && closed(cluster, undefined) === null);
  // Nothing is armed by opening an entry: only the plan of the assistant asks for the preview.
  let asked = $state(false);
  // An entry started and never completed is restored only once the person has read that nobody knows whether it happened.
  let understood = $state(false);
  const restoring = $derived(restorable && (asked || planned));
  const approval = $derived(full?.action.startsWith('approval.') ? Number((full.details as { id?: unknown } | undefined)?.id) || 0 : 0);

  const action = $derived(detail?.entry.action ?? gesture?.action);
  const actor = $derived(detail?.entry.actor ?? gesture?.actor);
  const target = $derived(detail?.entry.target ?? gesture?.target);
  const ts = $derived(detail?.entry.ts ?? gesture?.ts);
  const boxed = $derived(action ? targetOfGesture(action, target, cluster, full?.details) : undefined);
  // What the entry writes of the before and the after is told below by its plan: the rows do not say it a second time.
  const planSaid = $derived(!!line?.kind && !line.started && !!(line.details.before || line.details.changes));
  let copied = $state(false);
  async function copy() {
    try {
      await navigator.clipboard.writeText(new URL(keep(`${base}/journal`, { entry }), location.href).href);
      copied = true;
    } catch {
      copied = false;
    }
  }
  const rows = $derived.by(() => {
    const role = (v: string | null) => (v === null ? '–' : tk(`role.${v}`, {}, v));
    const rights = detail?.change?.of === 'rights';
    return [
      { label: t('aub.sheet.who'), value: actor && actor !== 'anonymous' ? actor : t('aub.nobody') },
      ...(target ? [{ label: t('aub.sheet.on'), value: target }] : []),
      ...(detail ? [{ label: t('aub.sheet.result'), value: t(`aub.result.${detail.result}`), tone: detail.result === 'denied' || detail.result === 'failed' ? ('bad' as const) : undefined }] : []),
      ...(followed ? [{ label: t('jrb.sheet.effect'), value: followed }] : []),
      ...((!planSaid && detail?.change?.columns) || []).map((c) => ({
        label: rights && c.name === 'role' ? t('aub.opened.role') : c.name,
        before: c.hit ? (rights ? role(c.before) : (c.before ?? '–')) : undefined,
        value: rights ? role(c.after) : (c.after ?? '–'),
      })),
    ];
  });
  const links = $derived([
    ...(approval ? [{ href: href(`/c/${enc(cluster)}/approvals`, { approval }), testid: 'audit-sheet-approvals' }] : []),
    { href: keep(`${base}/journal`, { as: 'table', entry }), more: t('xway.thisLine'), testid: 'journal-picked-line' },
    ...(target ? [{ href: keep(`${base}/journal`, { as: 'table', object: target.startsWith(`${cluster}/`) ? target.slice(cluster.length + 1) : target }), more: t('xway.sameObject'), testid: 'journal-picked-object' }] : []),
    ...(actor ? [{ href: keep(`${base}/journal`, { as: 'table', actor }), more: t('xway.sameActor') }] : []),
    ...(ts ? [{ href: keep(`${base}/events`, { at: String(ts) }), more: t('xway.moment') }] : []),
  ]);
</script>

{#snippet box()}<Around {cluster} target={boxed!} {keep} at={router.num('at')} />{/snippet}

{#if action}
  <ObjectDetail around={boxed ? box : undefined} icon="gesture" title={gestureWords(action, tk, full?.details ?? detail?.entry ?? gesture)} sub={ts ? dateTime(ts) : ''} {rows} {links} titleTestid="journal-picked" />
{/if}
{#if full}<AuditGesteRow sheet e={full} {cluster} seen={seenAt === undefined ? undefined : [{ ts: seenAt } as AuditEntry]} />{/if}
{#if change}<AuditChangeRow sheet e={change} showCluster={false} />{/if}
{#if action && Number(entry)}
  <button type="button" onclick={copy} data-testid="journal-picked-copy">{t('audit.sheet.link')}</button>
  {#if copied}<span class="muted small" role="status">{t('audit.sheet.copied')}</span>{/if}
{/if}
{#if restorable && !restoring}
  <button type="button" onclick={() => (asked = true)} data-testid={`journal-restore-${entry}`}>{t('journal.restore')}</button>
{/if}
{#if restoring && full && line}
  {#if line.started && !understood}
    <div class="banner warn" data-testid="journal-started-confirm">
      <p>{t(line.kind === 'group.delete' ? 'journal.started.ack.delete' : 'journal.started.ack.write')}</p>
      <button class="act" onclick={() => (understood = true)} data-testid="journal-started-ack">{t('journal.started.ack')}</button>
    </div>
  {:else}
    <ActionPanel
      {cluster}
      title={t('action.title.restore', { what: line.what, when: dateTime(full.ts, true) })}
      request={{ kind: 'offsets.restore', audit_id: full.id }}
      label={t(line.kind === 'group.delete' ? 'action.confirm.restore.group' : 'action.confirm.restore')}
      help={line.kind === 'group.delete' ? t('action.restore.group.help') : undefined}
      previewFirst={planned}
      onclose={() => (asked = false)}
    />
  {/if}
{/if}
{#if failed}<p class="muted" data-testid="journal-picked-unread">{t('jrb.sheet.unread')}</p>{/if}
