<script lang="ts">
  // The column of the selection of the cleanup screen (0.50): what is checked, what it would give back, and the preparation of its deletion.
  // Preparing deletes nothing: for each object the screen asks the action of the deletion with `require_approval`, which the server
  // answers by a request for approval, or refuses when the cluster would run it at once (409 approval_not_required). The confirmation
  // that the action waits for (the name) is filled in here, since nothing is run before a second operator approves.
  import { onDestroy } from 'svelte';
  import { api } from '../../lib/api';
  import { closed, closedWhy, errorText } from '../../lib/actions';
  import { bytes, fullDate, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { doneKeys, pickedItems, pickedTotal, submitEach, type Menage, type Outcome, type Picked } from '../../lib/menage';
  import { enc, href } from '../../lib/router.svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';

  let { cluster, m, selected, onuncheck, ondone, onbusy }: { cluster: string; m: Menage; selected: ReadonlySet<string>; onuncheck: (key: string) => void; ondone: (keys: string[]) => void; /** True while the requests are sent: the page then freezes what is checked. */ onbusy?: (busy: boolean) => void } = $props();

  const items = $derived(pickedItems(m, selected));
  const total = $derived(pickedTotal(items));
  const shut = $derived(closed(cluster, undefined));
  const parts = (n: number) => tn('menage.partitions', n, { n: num(n) });
  const reasonText = (i: Picked) => t(`menage.reason.${i.reason}` as 'menage.reason.idle');
  // The reason of the request: 200 characters at most.
  const askReason = (i: Picked) => t('menage.sel.reason', { reason: reasonText(i) }).slice(0, 200);

  let busy = $state(false);
  let results = $state.raw<Outcome[]>([]);

  // The cluster is the one of the click, never the one the screen shows by the time an object is sent.
  async function send(where: string, i: Picked): Promise<number> {
    const body = i.kind === 'topic' ? { kind: 'topic.delete', topic: i.name } : { kind: 'group.delete', group: i.name };
    const plan = await api.actionPlan(where, body);
    const r = await api.actionRun(where, body, plan.fingerprint, plan.destructive ? (plan.confirm ?? i.name) : undefined, { require_approval: true }, askReason(i), plan.execution_token);
    if (!r.approval) throw new Error('no request was created');
    return r.approval.id;
  }

  async function prepare() {
    if (busy || !items.length) return;
    const where = cluster;
    busy = true;
    onbusy?.(true);
    results = [];
    try {
      // The loop stops as soon as the column is gone or shows another cluster: what is left is not sent.
      const sent = await submitEach(items, (i) => send(where, i), (e) => errorText(e), () => alive && cluster === where);
      if (!alive || cluster !== where) return;
      results = sent;
      ondone(doneKeys(results));
    } finally {
      busy = false;
      onbusy?.(false);
    }
  }
  let alive = true;
  onDestroy(() => (alive = false));
  const outcomeOf = (key: string) => results.find((o) => o.item.key === key);
</script>

<aside class="sel" data-testid="menage-selection" aria-label={t('menage.sel.title')}>
  <div class="head"><b>{t('menage.sel.title')}</b><span data-testid="menage-selection-count">{tn('menage.sel.count', items.length, { n: num(items.length) })}</span></div>

  {#if !items.length && !results.length}
    <p class="muted empty" data-testid="menage-selection-empty">{t('menage.sel.empty')}</p>
  {/if}

  {#each items as i (i.key)}
    {@const color = i.kind === 'group' ? 'nomembers' : ({ never_written: 'never', empty: 'empty', idle: 'idle', no_reader: 'noreader', no_members: 'nomembers' } as const)[i.reason]}
    <div class="it" style="--c: var(--mg-{color})" data-testid="menage-selection-item" data-name={i.name}>
      <div class="l1">
        <button type="button" class="un" aria-label={t('menage.sel.uncheck', { name: i.name })} title={t('menage.sel.uncheck', { name: i.name })} disabled={busy} data-testid="menage-selection-uncheck" onclick={() => onuncheck(i.key)}>
          <svg viewBox="0 0 14 14" aria-hidden="true"><use href="#mg-i-coche" /></svg>
        </button>
        <span class="nom" data-testid="menage-selection-name">{i.name}</span>
        <a class="vers" href={href(`/c/${enc(cluster)}/${i.kind === 'topic' ? 't' : 'g'}/${enc(i.name)}`)} data-testid="menage-selection-link-{i.kind}">
          {#if i.kind === 'topic'}<CurveIcon name="cylinder" size={12} />{:else}<Icon name="group" size={12} />{/if}{t(i.kind === 'topic' ? 'menage.sel.topic' : 'menage.sel.group')} ↗
        </a>
      </div>
      <div class="ph">
        {reasonText(i)}{#if i.kind === 'topic'} · {i.bytes === undefined ? t('menage.sel.unreadSize', { partitions: parts(i.partitions ?? 0) }) : t('menage.sel.size', { size: bytes(i.bytes), partitions: parts(i.partitions ?? 0) })}{/if}
        {#if i.kind === 'group' && i.offsetsErasedAt !== undefined} · {t('menage.sel.erased', { date: fullDate(i.offsetsErasedAt) })}{/if}
      </div>
      {#if i.reason === 'no_reader' || i.reason === 'idle' || i.reason === 'empty' || i.reason === 'never_written'}
        <div class="av"><CurveIcon name="caution" size={13} /><span>{t('menage.sel.hint')}</span></div>
      {/if}
      {#if outcomeOf(i.key)}
        {@const o = outcomeOf(i.key)!}
        <div class="res {o.state}" data-testid="menage-selection-result" data-state={o.state}>
          {#if o.state === 'created'}
            <span>{t('menage.sel.result.created', { id: o.id })}</span>
            <a href={href(`/c/${enc(cluster)}/approvals`, { approval: o.id })} data-testid="menage-selection-request">{t('menage.sel.result.link')}</a>
          {:else if o.state === 'notRequired'}
            <span>{t('menage.sel.result.notRequired')}</span>
          {:else}
            <span>{t('menage.sel.result.refused', { why: o.message })}</span>
          {/if}
        </div>
      {/if}
    </div>
  {/each}

  <!-- The objects sent and unchecked keep their line of result: the only trace of what was asked. -->
  {#each results.filter((o) => o.state === 'created') as o (o.item.key)}
    {#if !selected.has(o.item.key)}
      <div class="it done" data-testid="menage-selection-sent" data-name={o.item.name}>
        <div class="l1"><span class="nom">{o.item.name}</span></div>
        <div class="res created" data-state="created">
          <span>{t('menage.sel.result.created', { id: o.id })}</span>
          <a href={href(`/c/${enc(cluster)}/approvals`, { approval: o.id })} data-testid="menage-selection-request">{t('menage.sel.result.link')}</a>
        </div>
      </div>
    {/if}
  {/each}

  {#if items.length}
    <div class="tot" data-testid="menage-selection-total">
      <span>{t('menage.sel.total')}</span>
      <b data-testid="menage-selection-bytes">{bytes(total.bytes)}</b>{#if total.unread > 0} <small>{t('menage.sel.totalUnread', { n: num(total.unread) })}</small>{/if}<br />
      {t('menage.sel.totalDetail', { partitions: parts(total.partitions), topics: tn('menage.sel.topics', total.topics, { n: num(total.topics) }), groups: tn('menage.sel.groups', total.groups, { n: num(total.groups) }) })}
    </div>
    {#if shut}
      <p class="muted" data-testid="menage-selection-closed">{closedWhy(shut)}</p>
    {:else}
      <button type="button" class="go" disabled={busy} data-testid="menage-prepare" onclick={prepare}>{busy ? t('menage.sel.sending') : t('menage.action')}</button>
      <div class="fin">{t('menage.action.note')}</div>
    {/if}
  {/if}
</aside>

<style>
  .sel {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    font-size: var(--t2);
    color: var(--text);
  }
  .head span {
    font-size: var(--t1);
    color: var(--muted);
  }
  .empty {
    margin: 0;
    font-size: var(--t1);
    line-height: 1.35;
  }
  .it {
    --c: var(--mute);
    min-width: 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-left: 3px solid var(--c);
    border-radius: var(--r1);
    background: linear-gradient(90deg, color-mix(in srgb, var(--c) 13%, transparent), transparent 70%);
  }
  .l1 {
    display: flex;
    align-items: flex-start;
    gap: var(--s1);
    min-width: 0;
  }
  .un {
    flex: none;
    width: 20px;
    height: 20px;
    padding: 0;
    border: 0;
    background: none;
    cursor: pointer;
  }
  .un svg {
    width: 14px;
    height: 14px;
  }
  .nom {
    flex: 1;
    min-width: 0;
    font-size: var(--t1);
    font-weight: 600;
    line-height: 1.3;
    overflow-wrap: anywhere;
  }
  .vers {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    flex: none;
    font-size: var(--t1);
  }
  .ph {
    font-size: var(--t1);
    line-height: 1.3;
    color: var(--muted);
  }
  .av {
    display: flex;
    align-items: flex-start;
    gap: var(--s1);
    margin-top: var(--s1);
    padding: var(--s1);
    font-size: var(--t1);
    line-height: 1.3;
    color: var(--warn-ink);
    border: 1px dashed var(--warn);
    border-radius: var(--r1);
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 16%, transparent) 0 4px, transparent 4px 8px);
  }
  .res {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin-top: var(--s1);
    font-size: var(--t1);
    line-height: 1.3;
  }
  .res.refused,
  .res.notRequired {
    color: var(--warn-ink);
  }
  .tot {
    margin-top: var(--s1);
    padding-top: var(--s1);
    border-top: 1px solid var(--border);
    font-size: var(--t1);
    line-height: 1.3;
    color: var(--muted);
  }
  .tot b {
    font-size: var(--t3);
    color: var(--text);
  }
  .go {
    padding: var(--s1) var(--s2);
    font-weight: 600;
    color: var(--surface);
    border: 1px solid var(--accent);
    border-radius: var(--r1);
    background: linear-gradient(180deg, color-mix(in srgb, var(--accent) 80%, var(--surface)), var(--accent));
    cursor: pointer;
  }
  .go:disabled {
    opacity: 0.55;
    cursor: default;
  }
  .fin {
    font-size: var(--t1);
    line-height: 1.3;
    color: var(--muted);
  }
</style>
