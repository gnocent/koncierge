<script lang="ts">
  // One gesture on many connectors of one Connect cluster: restart the tasks that failed, pause, resume or stop. The filter of the list
  // makes the selection (the screen resolves it into names by the route of the list, 200 at most, and sends the names: the server never
  // resolves a filter when it acts), and the boxes of the rows take some out. The preview reads the last reading of the background and
  // says what each connector would become and which ones the gesture does not concern; each connector is read again at Connect just
  // before its turn. The balance says, line by line, what became of each; the refused ones can be prepared again in one gesture, never
  // alone. One approval covers the whole.
  import { untrack } from 'svelte';
  import { api, type ActionBody, type ActionPlan, type ActionResult, type BulkOp, type BulkResult, type BulkView } from '../../lib/api';
  import { dateTime, num } from '../../lib/format';
  import { t, tk, tn, type Key } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import ActionPanel from '../ActionPanel.svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import ConnectBulkBalance from './ConnectBulkBalance.svelte';
  import ManagedLine from './ManagedLine.svelte';
  import { BULK_MAX, shortClass } from '../../lib/connect';

  const MAX = BULK_MAX;

  let {
    cluster,
    scope,
    filters,
    removed = $bindable([]),
    removedKey = $bindable(''),
    names = $bindable([]),
    managed,
    stoppable = true,
    version,
  }: {
    cluster: string;
    /** The Connect cluster whose connectors are selected. */
    scope: string;
    /** The filters of the list, as the route of the list takes them. */
    filters: { q: string; state: string; type: string; class: string; sort: string };
    /** The connectors that boxes took out of the selection. */
    removed?: string[];
    /** The key of the selection (Connect, filters) that `removed` was made for: the page keeps it with the boxes. */
    removedKey?: string;
    /** The connectors of the filter (the first 200), resolved by the list. */
    names?: string[];
    managed?: string;
    /** Whether this Connect has the stop (Connect 3.5 and later). */
    stoppable?: boolean;
    /** Its version, when known. */
    version?: string;
  } = $props();

  const OPS: BulkOp[] = ['restart_failed', 'pause', 'resume', 'stop'];
  let op = $state<BulkOp | null>(null);
  /** Whether more connectors than a gesture takes match the filter, and how many. */
  let total = $state(0);
  let reading = $state(true);

  // The selection is resolved again when a filter changes, and every 30 s like the list: the boxes that took some out are forgotten
  // with the filter, not with the clock.
  const poll = new Poll();
  const key = $derived(JSON.stringify([cluster, scope, filters]));
  // Mounted again (the view of the list changed and came back): the boxes taken out stay when the selection is the one they were made for,
  // and are forgotten when the filter, the Connect cluster or the Kafka cluster changed meanwhile.
  let lastKey = untrack(() => removedKey);
  $effect(() => {
    const [where, f, k] = [scope, filters, key];
    untrack(() => {
      if (k !== lastKey) {
        lastKey = k;
        op = null;
        removed = [];
        names = [];
        total = 0;
        reading = true;
        frozen = null;
        result = null;
      }
      removedKey = k;
      poll.start(async (signal) => {
        const l = await api.connect(cluster, { q: f.q, state: f.state, connect: where, type: f.type, class: f.class, sort: (f.sort || undefined) as never, limit: MAX, offset: 0 }, signal);
        if (signal.aborted) return;
        names = l.items.map((i) => i.name);
        total = l.total;
        reading = false;
      }, true, 30_000);
    });
    return () => poll.stop();
  });

  const selected = $derived(names.filter((n) => !removed.includes(n)));
  const tooMany = $derived(total > MAX);
  /** The filter of the list in words: « En échec », « Sink », the class, the text searched; none when the list is not filtered. */
  const filterText = $derived(
    [filters.state ? tk(`connect.state.${filters.state}`, {}, filters.state) : '', filters.type ? tk(`connect.type.${filters.type}`, {}, filters.type) : '', filters.class ? shortClass(filters.class) : '', filters.q ? `« ${filters.q} »` : '']
      .filter(Boolean)
      .join(' · ') || t('connect.bulk.noFilter'),
  );

  const choices = $derived<Choice<BulkOp>[]>(OPS.map((o) => ({ value: o, text: t(`connect.bulk.op.${o}` as Key), off: o === 'stop' && !stoppable, why: o === 'stop' && !stoppable ? t('connect.act.tooOld', { v: version ?? '' }) : undefined })));

  /** The names the preview that is open is for: what the selection was when it opened, or the refused ones to prepare again. */
  let frozen = $state<{ op: BulkOp; names: string[] } | null>(null);
  let result = $state<{ at: number; op: BulkOp; res: BulkResult } | null>(null);
  const request = $derived<ActionBody | null>(frozen ? { kind: 'connector.bulk', op: frozen.op, connect: scope, connectors: frozen.names } : null);

  function open() {
    if (op && selected.length) {
      result = null;
      frozen = { op, names: selected };
    }
  }
  function again(refused: string[]) {
    if (!result) return;
    const o = result.op;
    result = null;
    op = o;
    frozen = { op: o, names: refused };
  }
  function done(r?: ActionResult) {
    const res = r as unknown as BulkResult | undefined;
    const used = frozen?.op;
    frozen = null;
    if (res && used) result = { at: Date.now(), op: used, res };
  }

  const count = (plan: ActionPlan) => ((plan.after as BulkView | undefined)?.items ?? []).length;
</script>

<div class="bar" data-testid="bulk-bar" data-n={selected.length}>
  {#if reading}
    <p class="muted loading small">{t('common.loading')}</p>
  {:else if tooMany}
    <p class="banner warn" role="status" data-testid="bulk-too-many">{t('connect.bulk.tooMany', { n: num(total), max: MAX })}</p>
  {:else if !names.length}
    <p class="muted small" data-testid="bulk-none">{t('connect.bulk.none')}</p>
  {:else}
    <p data-testid="bulk-count">
      <b>{tn('connect.bulk.count', selected.length)}</b>
      {t('connect.bulk.of', { filter: filterText, connect: scope })}
      {#if removed.length}
        · {tn('connect.bulk.removed', removed.length)}
        <button type="button" class="link" onclick={() => (removed = [])} data-testid="bulk-restore">{t('connect.bulk.restore')}</button>
      {/if}
    </p>
    <div class="ops">
      <Blocks label={t('connect.bulk.do')} {choices} value={op} onchange={(v: BulkOp) => (op = v)} name="bulk-op" />
      <button type="button" class="act" disabled={!op || !selected.length} onclick={open} data-testid="bulk-preview">{t('connect.bulk.preview')}</button>
    </div>
  {/if}
</div>

{#if frozen && request}
  {#key frozen}
    <ActionPanel
      {cluster}
      title={tn(`connect.bulk.title.${frozen.op}`, frozen.names.length, { connect: scope })}
      help={t(`connect.bulk.help.${frozen.op}` as Key)}
      {request}
      label={(plan) => tn(`connect.bulk.confirm.${frozen!.op}`, count(plan))}
      notify={false}
      {notes}
      onclose={() => (frozen = null)}
      ondone={(r) => done(r)}
    />
  {/key}
{/if}

{#snippet notes()}<ManagedLine {managed} />{/snippet}

{#if result}
  <ConnectBulkBalance at={result.at} res={result.res} onretry={again} onclose={() => (result = null)} />
{/if}

<style>
  .bar {
    margin: 0 0 var(--s2);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    font-size: var(--t1);
  }
  .bar p {
    margin: 0 0 var(--s1);
  }
  .ops {
    display: flex;
    flex-wrap: wrap;
    align-items: end;
    gap: var(--s1) var(--s3);
  }
  .small {
    font-size: var(--t1);
  }
  .link {
    background: none;
    border: 0;
    color: var(--accent);
    cursor: pointer;
    padding: 0;
    font-family: inherit;
    font-size: inherit;
    font-weight: inherit;
    font-style: inherit;
    line-height: inherit;
  }
</style>
