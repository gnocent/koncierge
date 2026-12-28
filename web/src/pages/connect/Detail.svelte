<script lang="ts">
  // The chosen connector, in the right column of the list: its state, what it is, what to do when it failed, the restart and the ways out.
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { closedWhy, type Closed } from '../../lib/actions';
  import type { ConnectorItem } from '../../lib/api/ecosystem';
  import { shortClass } from '../../lib/connect';
  import { advice, ageTone, outsideOf, rejectsTip } from '../../lib/connectSay';
  import { count, DASH } from '../../lib/groupSay';
  import { t, type Key } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { waits } from './frame';
  import { stateWord } from './say';

  let {
    cluster,
    item,
    at,
    win,
    shut,
    onrestart,
    noAdvice,
  }: {
    cluster: string;
    item: ConnectorItem;
    /** The instant and the window of the foot, kept in the links. */
    at?: number;
    win?: string | null;
    /** Why no gesture is made from here; null when they are open. */
    shut: Closed | null;
    /** Opens the form of the restart, in the page: of the task that failed, else of the whole connector. */
    onrestart: (task?: number) => void;
    /** Why nothing is advised: a past date, an old reading. */
    noAdvice?: string;
  } = $props();

  const base = $derived(`/c/${enc(cluster)}`);
  const task = $derived(item.tasks.find((k) => k.state === 'FAILED'));
  const failed = $derived(item.health === 'FAILED');

  const rows = $derived.by(() => {
    const c = item;
    const worker = task?.worker?.replace(/:8083$/, '');
    const rejects = c.dlq && !c.dlq.stale ? c.dlq.in_24h : null;
    return [
      { testid: 'connector-side-state', label: t('connect.col.state'), value: stateWord(c), tone: failed ? ('bad' as const) : waits(c) ? ('warn' as const) : c.health === 'RUNNING' && !noAdvice ? ('ok' as const) : undefined },
      { testid: 'connector-class', label: t('clist.table.class'), value: shortClass(c.class).replace(/Connector$/, '') || DASH, title: c.class },
      { label: t(c.type === 'sink' ? 'clist.detail.writes' : 'clist.detail.reads'), value: outsideOf(c.outside, { t }) ?? DASH },
      { testid: 'connector-side-tasks', label: t('connect.col.tasks'), value: `${count(c.tasks.filter((k) => k.state === 'RUNNING').length)} / ${count(c.tasks.length)}` },
      ...(task ? [{ testid: 'connector-side-failed', label: t('clist.detail.stopped'), value: worker ? t('clist.detail.taskOn', { id: task.id, worker }) : String(task.id), tone: 'bad' as const }] : []),
      ...(c.cause ? [{ testid: 'connector-side-causes', label: t('clist.detail.cause'), value: t(`connect.cause.${c.cause}` as Key), whole: true }] : []),
      ...(c.lag === undefined ? [] : [{ label: t('clist.table.unread'), value: count(c.lag), tone: ageTone(c.behind_ms) ?? undefined }]),
      ...(rejects ? [{ label: t('clist.table.rejects'), value: count(rejects), tone: 'bad' as const, title: rejectsTip(c.dlq, { t }) }] : []),
    ];
  });

  const links = $derived([
    // A failure has its rule already: the lag of a sink is what one may want to watch here.
    ...(item.group && at === undefined && session.info?.super
      ? [{ href: href(`${base}/alerts`, { view: 'rules', new: 1, metric: 'group.lag_seconds', scope: 'group', object: item.group }) }]
      : []),
  ]);

  const actions = $derived(
    failed
      ? [{ testid: 'connector-side-restart', text: t(task ? 'clist.detail.restartTask' : 'clist.detail.restart'), primary: true, shut: closedWhy(shut), onclick: () => shut === null && onrestart(task?.id) }]
      : [],
  );
</script>

<div data-testid="connector-side" data-state={item.state}>
  <ObjectDetail icon="plug" title={item.name} titleTestid="connector-side-name" {rows} {links} {actions}>
    {#snippet below()}
      {#if noAdvice}
        <p class="say" data-testid="connector-side-advice">{noAdvice}</p>
      {:else if failed}
        <p class="say" data-testid="connector-side-advice">{advice(item.cause, item.setting, item.outside, task?.id, { t })}</p>
      {/if}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  .say {
    margin: var(--s2) 0;
    color: var(--muted);
    overflow-wrap: anywhere;
  }
</style>
