<script lang="ts">
  // The line or the gesture chosen, told on the right: in the Audit and, with `cluster`, in its journal.
  import AuditChangeRow from '../../components/audit/AuditChangeRow.svelte';
  import AuditGesteRow from '../../components/audit/AuditGesteRow.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import Around from '../../components/frame/Around.svelte';
  import { targetOfGesture } from '../../lib/around';
  import { closed, journalLine } from '../../lib/actions';
  import type { AuditEntry } from '../../lib/api';
  import { platformApi, type AuditGestureDetail } from '../../lib/api/platform';
  import { objectOf, splitTarget } from '../../lib/audit';
  import { clusters } from '../../lib/clusters.svelte';
  import { dateTime, num } from '../../lib/format';
  import { arrival } from '../../lib/fleet';
  import { gestureWords } from '../../lib/gestureWords';
  import { t, tk } from '../../lib/i18n';
  import { enc, href, router } from '../../lib/router.svelte';
  import type { Row } from './rows';

  let { line, picked, mine = false, cluster, period, onrestore }: {
    line?: Row;
    /** The entry to read. */
    picked?: number;
    mine?: boolean;
    cluster?: string;
    /** That of the lines a link leads to. */
    period?: string;
    onrestore: (e: AuditEntry) => void;
  } = $props();

  let sheet = $state.raw<AuditGestureDetail | null>(null);
  $effect(() => {
    const entry = picked;
    sheet = null;
    if (entry === undefined) return;
    const stop = new AbortController();
    platformApi.auditGesture(entry, stop.signal, mine).then((d) => (sheet = d), () => {});
    return () => stop.abort();
  });
  const clusterName = (id: string) => clusters.byId(id)?.name ?? id;
  const told = $derived(line?.entry ?? sheet?.entry);
  const toldCluster = $derived(cluster ?? (line ? splitTarget(line.entry.target, (id) => !!clusters.byId(id)).cluster : (sheet?.entry.cluster ?? '')));
  // The address of this gesture, with the access of the page (mine, a platform): a change or a series has none.
  const copiable = $derived(line && !line.entry.change_id && !line.fold ? line.entry.id : undefined);
  let copied = $state<number | undefined>();
  async function copy(id: number) {
    try {
      await navigator.clipboard.writeText(new URL(href(router.path, { ...Object.fromEntries(router.query), entry: id }), location.href).href);
      copied = id;
    } catch {
      copied = undefined;
    }
  }
  // The journal of a cluster keeps its reader on itself.
  const lines = (more: Record<string, string>) => href(cluster ? `/c/${enc(cluster)}/journal` : '/audit', { as: 'table', ...more, period });
  // Only the line of the table has the whole entry: what it changed, its job, whether it can be restored.
  const restorable = $derived(!!line && !line.entry.change_id && journalLine(toldCluster, line.entry).restorable && closed(toldCluster, undefined) === null);
  // The box of the links of its object, in the cluster of the line; none without a cluster.
  const boxed = $derived(told && clusters.byId(toldCluster) ? targetOfGesture(told.action, told.target, toldCluster, 'details' in told ? told.details : undefined) : undefined);
  // Where the gesture leads: its job, or the page of its object where no box says it.
  const ways = $derived.by(() => {
    if (!line || !toldCluster) return [];
    const e = line.entry;
    const base = `/c/${enc(toldCluster)}`;
    const target = journalLine(toldCluster, e).target;
    const job = e.job ?? (/^(move|replay)\./.test(e.action) ? target : '');
    if (job) {
      const replay = e.action.startsWith('replay.');
      return [{ name: t(replay ? 'journal.replay' : 'journal.job', { id: job }), href: href(`${base}/${replay ? 'replays' : 'moves'}`, { job }), testid: 'audit-picked-job' }];
    }
    const object = boxed ? undefined : objectOf(e, target, base);
    // The pictogram of the tab the link arrives on, as everywhere a line leads away.
    return object?.path ? [{ name: object.name, href: href(object.path, object.extra), icon: arrival(object.path).picto, testid: 'audit-picked-object' }] : [];
  });
  const sheetRows = $derived.by(() => {
    // The refusals gathered under the line, each with its date and address.
    const series = line && line.times > 1
      ? [{ label: t('aub.col.times'), value: num(line.times) }, ...line.entries.map((x) => {
          const ip = (x.details as { ip?: string } | undefined)?.ip;
          return { label: dateTime(x.ts, true), value: ip ? t('aub.from', { ip }) : (x.actor || t('aub.nobody')) };
        })]
      : [];
    if (!sheet) return series;
    const e = sheet.entry;
    const role = (v: string | null) => (v === null ? '–' : tk(`role.${v}`, {}, v));
    const rights = sheet.change?.of === 'rights';
    return [
      { label: t('aub.sheet.who'), value: e.actor && e.actor !== 'anonymous' ? e.actor : t('aub.nobody') },
      ...(e.target ? [{ label: t('aub.sheet.on'), value: e.target }] : []),
      ...(e.cluster ? [{ label: t('aub.sheet.cluster'), value: clusterName(e.cluster) }] : []),
      { label: t('aub.sheet.result'), value: t(`aub.result.${sheet.result}`), tone: sheet.result === 'denied' || sheet.result === 'failed' ? ('bad' as const) : undefined },
      ...(sheet.change?.columns ?? []).map((c) => ({
        label: rights ? (c.name === 'role' ? t('aub.opened.role') : clusterName(c.name)) : c.name,
        before: c.hit ? (rights ? role(c.before) : (c.before ?? '–')) : undefined,
        value: rights ? role(c.after) : (c.after ?? '–'),
      })),
      ...series,
    ];
  });

</script>

{#snippet box()}<Around cluster={toldCluster} target={boxed!} keep={href} at={undefined} testids={{ selfTestid: 'audit-picked-object' }} />{/snippet}

{#if told}
  {@const e = told}
  <ObjectDetail icon="gesture" title={line?.entry.change_id ? line.what : gestureWords(e.action, tk, line?.entry.details ?? sheet?.entry)} sub={dateTime(e.ts)} rows={sheetRows} titleTestid="audit-picked" around={boxed ? box : undefined}
    actions={restorable ? [{ text: t('journal.restore'), onclick: () => onrestore(line!.entry), testid: 'audit-picked-restore' }] : []}
    links={[
      ...ways,
      ...(cluster || line?.entry.change_id ? [] : [{ href: href('/audit', { entry: String(e.id) }), more: t('xway.thisLine'), testid: 'audit-picked-line' }]),
      ...(!cluster && toldCluster && clusters.operates(toldCluster) ? [{ name: t('aub.sheet.journal', { name: clusterName(toldCluster) }), href: href(`/c/${toldCluster}/journal`, (e.id ? { entry: String(e.id) } : {}) as Record<string, string>), testid: 'audit-picked-journal' }] : []),
      ...(e.target ? [{ href: lines({ object: toldCluster && e.target.startsWith(`${toldCluster}/`) ? e.target.slice(toldCluster.length + 1) : e.target }), more: t('xway.sameObject') }] : []),
      ...(toldCluster ? [{ href: href(`/c/${enc(toldCluster)}/events`, { at: String(e.ts) }), more: t('xway.moment') }] : []),
      ...(e.actor ? [{ href: lines({ actor: e.actor }), more: t('xway.sameActor') }] : []),
    ]}>
    {#snippet children()}
      {#if line}
        {#key line.key}
          {#if line.entry.change_id}<AuditChangeRow sheet e={line.entry} showCluster={false} />{:else}<AuditGesteRow sheet e={line.entry} seen={line.seen} cluster={toldCluster} />{/if}
        {/key}
      {/if}
    {/snippet}
    {#snippet after()}
      {#if copiable}
        <button type="button" onclick={() => copy(copiable)} data-testid="audit-picked-copy">{t('audit.sheet.link')}</button>
        {#if copied === copiable}<span class="muted small" role="status">{t('audit.sheet.copied')}</span>{/if}
      {/if}
    {/snippet}
  </ObjectDetail>
{/if}
