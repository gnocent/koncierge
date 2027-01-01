<script lang="ts">
  import { operationFailure } from '../../lib/operationError';
  // Declares an operation: its kind, its scope and the unit that restarts, how many at once, when and for how long. Nothing is
  // an order: Koncierge follows what happens. Nothing is written to the cluster, so there is no approval.
  import { untrack } from 'svelte';
  import { api, type ClusterMap, type MapBroker, type OperationBody, type OperationKind, type OperationUnitKind } from '../../lib/api';
  import { dateTime } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { carry, local, localMoment } from '../../lib/localDate';
  import { onZoneChange } from '../../lib/zoneCarry.svelte';
  import { KINDS, kindLabel } from '../../lib/operations';
  import { tip } from '../../lib/tip';
  import BrokerPicker from '../BrokerPicker.svelte';
  import Blocks from '../Blocks.svelte';
  import Icon from '../Icon.svelte';
  import OperationPreview from './OperationPreview.svelte';

  let {
    cluster,
    initial,
    onclose,
    ondeclared,
    topics,
  }: {
    cluster: string;
    /** What the form starts with: the link of the assistant, or the report of an operation to declare again. */
    initial?: Partial<OperationBody>;
    onclose: () => void;
    ondeclared: (id: number) => void;
    /** The address of the topics of the cluster, for the preview. */
    topics: string;
  } = $props();

  const HOURS = [1, 2, 4, 8, 12];
  const seed = untrack(() => initial);

  let map = $state.raw<ClusterMap | null>(null);
  let mapFailure = $state('');
  let kind = $state<OperationKind>(seed?.kind ?? 'rolling_restart');
  let unit = $state<OperationUnitKind>(seed?.unit ?? 'machine');
  let parallel = $state<1 | 2>(seed?.parallel ?? 1);
  let hours = $state(seed?.hours ?? 4);
  let later = $state(!!seed?.start);
  let when = $state((seed?.start ? local(seed.start) : local(Date.now() + 3600_000)).slice(0, 16));
  let note = $state(seed?.note ?? '');
  // The brokers picked; null: the whole cluster.
  let picked = $state<number[] | null>(seed?.brokers?.length ? [...seed.brokers] : null);
  let choosing = $state(false);
  let busy = $state(false);
  let failure = $state('');

  // The person chose UTC while the form is open: the hour typed keeps its instant.
  onZoneChange((was) => (when = carry(when, was).slice(0, 16)));

  $effect(() => {
    const c = cluster;
    untrack(() =>
      api
        .map(c)
        .then((m) => (map = m))
        .catch((e) => (mapFailure = (e as Error).message)),
    );
  });

  const all = $derived(map?.racks.flatMap((r) => r.machines).flatMap((m) => m.brokers) ?? []);
  const brokers = $derived(picked ?? all.map((b) => b.id));
  const moment = $derived(localMoment(when));
  const start = $derived(later ? moment.ms : 0);
  const from = $derived(later && Number.isFinite(start) ? start : Date.now());
  const rack = $derived(namedBy('rack'));
  const machine = $derived(namedBy('machine'));

  /** The rack or the machine that the brokers picked make up entirely, for the record. */
  function namedBy(what: 'rack' | 'machine'): string | undefined {
    if (!map || !picked) return undefined;
    const groups = what === 'rack' ? map.racks.map((r) => ({ name: r.name, brokers: r.machines.flatMap((m) => m.brokers) })) : map.racks.flatMap((r) => r.machines);
    const g = groups.find((x) => x.name && x.brokers.length === picked!.length && x.brokers.every((b) => picked!.includes(b.id)));
    return g?.name;
  }

  const body = $derived<OperationBody | null>(
    brokers.length && Number.isFinite(from) && !(later && !Number.isFinite(start))
      ? { kind, brokers, unit, parallel: unit === 'rack' ? 1 : parallel, hours, ...(later ? { start } : {}), ...(rack ? { rack } : {}), ...(machine ? { machine } : {}), ...(note.trim() ? { note: note.trim() } : {}) }
      : null,
  );

  const flip = (id: number) => (picked = (picked ?? all.map((b) => b.id)).includes(id) ? (picked ?? all.map((b) => b.id)).filter((x) => x !== id) : [...(picked ?? all.map((b) => b.id)), id]);
  const put = (ids: number[], on: boolean) => {
    const cur = new Set(picked ?? all.map((b) => b.id));
    for (const id of ids) (on ? cur.add(id) : cur.delete(id));
    picked = [...cur].sort((a, b) => a - b);
  };

  async function declare() {
    if (!body || busy) return;
    busy = true;
    failure = '';
    try {
      const r = await api.operationDeclare(cluster, body);
      ondeclared(r.id);
    } catch (e) {
      failure = operationFailure(e);
    } finally {
      busy = false;
    }
  }

    const unitChoices = $derived<{ value: OperationUnitKind; text: string }[]>((['broker', 'machine', 'rack'] as const).map((u) => ({ value: u, text: t(`operation.unit.${u}` as Key) })));
  const hourChoices = HOURS.map((h) => ({ value: h, text: t('operation.form.hours.n', { n: h }) }));
  const scopeText = $derived(picked ? t('operation.form.scope.picked', { n: picked.length }) : t('operation.form.scope.all'));
</script>

<section class="declare" aria-label={t('operation.form.title')} data-testid="operation-form">
  <header>
    <Icon name="plus" size={16} />
    <h3>{t('operation.form.title')}</h3>
    <span class="muted small">{t('operation.form.cluster', { cluster, n: all.length })}</span>
    <span class="spacer"></span>
    <button type="button" class="x" onclick={onclose} aria-label={t('operation.form.close')} data-testid="operation-form-close">×</button>
  </header>

  <div class="cols">
  <div class="form">
  <div class="step">
    <h4><span class="n">1</span>{t('operation.form.step.kind')}</h4>
    <div class="kinds" role="group" aria-label={t('operation.form.step.kind')}>
      {#each KINDS as k (k)}
        <button type="button" class="blk" aria-pressed={kind === k} onclick={() => (kind = k)} data-testid={`operation-kind-${k}`}>
          <span class="t">{kindLabel(k)}</span><span class="s">{t(`operation.kind.${k}.s` as Key)}</span>
        </button>
      {/each}
    </div>
  </div>

  <div class="step">
    <h4><span class="n">2</span>{t('operation.form.step.scope')}</h4>
    <p class="row small">
      <span>{t('operation.form.scope')}&nbsp;: <b data-testid="operation-scope">{scopeText}</b></span>
      {#if map}<button type="button" class="link" onclick={() => (choosing = !choosing)} data-testid="operation-scope-pick">{choosing ? t('operation.form.scope.done') : t('operation.form.scope.pick')}</button>{/if}
      {#if picked}<button type="button" class="link" onclick={() => (picked = null)} data-testid="operation-scope-all">{t('operation.form.scope.every')}</button>{/if}
    </p>
    {#if mapFailure}<p class="banner warn">{t('operation.form.noMap', { msg: mapFailure })}</p>{/if}
    {#if choosing && map}
      <BrokerPicker
        {map}
        picked={brokers}
        ontoggle={flip}
        onset={put}
        title={t('operation.form.scope.title')}
        name="pick"
        off={(_b: MapBroker) => false}
        all={() => (picked = null)}
        none={() => (picked = [])}
      />
    {/if}
    <div class="row">
      <Blocks label={t('operation.form.unit')} choices={unitChoices} value={unit} onchange={(v) => ((unit = v), v === 'rack' && (parallel = 1))} name="operation-unit" />
      <Blocks
        label={t('operation.form.parallel')}
        choices={[
          { value: 1, text: t('operation.form.parallel.1') },
          { value: 2, text: t('operation.form.parallel.2'), off: unit === 'rack' },
        ]}
        value={parallel}
        onchange={(v) => (parallel = v as 1 | 2)}
        name="operation-parallel"
      />
      <button type="button" class="ib" use:tip={t('operation.form.parallel.tip')} aria-label={t('operation.form.parallel.tip')}><Icon name="info" size={14} /></button>
    </div>
  </div>

  <div class="step">
    <h4><span class="n">3</span>{t('operation.form.step.window')}</h4>
    <div class="row">
      <Blocks
        label={t('operation.form.start')}
        choices={[
          { value: 'now', text: t('operation.form.start.now') },
          { value: 'later', text: t('operation.form.start.later') },
        ]}
        value={later ? 'later' : 'now'}
        onchange={(v) => (later = v === 'later')}
        name="operation-start"
      />
      {#if later}
        <label class="small muted">{t('operation.form.when')} <input type="datetime-local" bind:value={when} aria-invalid={moment.gap} title={moment.gap ? t('action.reset.gap') : undefined} data-testid="operation-when" /></label>
        {#if moment.gap}<span class="small warn" role="alert" data-testid="operation-gap">{t('action.reset.gap')}</span>{:else if moment.offset}<span class="small muted" data-testid="operation-offset">{moment.offset}</span>{/if}
      {/if}
      <Blocks label={t('operation.form.hours')} choices={hourChoices} value={hours} onchange={(v) => (hours = v)} name="operation-hours" />
      {#if !(later && moment.gap)}<span class="small" data-testid="operation-window">{t('operation.form.window', { from: dateTime(from), to: dateTime(from + hours * 3600_000) })}</span>{/if}
    </div>
    <label class="small muted note">{t('operation.form.note')} <input type="text" maxlength="500" bind:value={note} placeholder={t('operation.form.note.hint')} data-testid="operation-note" /></label>
  </div>

  {#if failure}<p class="banner warn" role="alert" data-testid="operation-failure">{failure}</p>{/if}
  <footer>
    <button type="button" class="go" disabled={!body || busy} onclick={declare} data-testid="operation-submit">{t('operation.form.submit')}</button>
    <span class="muted small">{t('operation.form.nothing')}</span>
  </footer>
  </div>
  <aside class="step aside">
    <h4><span class="n">4</span>{t('operation.form.step.preview')}</h4>
    {#if body}
      <OperationPreview {cluster} {body} {topics} />
    {:else}
      <p class="muted small" data-testid="operation-noscope">{t('operation.form.noscope')}</p>
    {/if}
  </aside>
  </div>
</section>

<style>
  .declare {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(22rem, 1fr));
    gap: var(--s3);
    align-items: start;
  }
  .form {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .aside {
    min-width: 0;
  }
  .small.warn {
    color: var(--warn-ink);
  }
  header,
  footer,
  .row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  h3,
  h4 {
    margin: 0;
    font-size: var(--t2);
  }
  h4 {
    display: flex;
    align-items: center;
    gap: var(--s1);
    margin-bottom: var(--s1);
    font-size: var(--t1);
  }
  .n {
    display: inline-grid;
    place-items: center;
    width: 1.3rem;
    height: 1.3rem;
    border-radius: 50%;
    background: var(--accent);
    color: var(--surface);
    font-size: var(--t1);
  }
  .x {
    border: 0;
    background: none;
    font-size: var(--t4);
    color: var(--muted);
  }
  .kinds {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr));
    gap: var(--s2);
  }
  .blk {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--panel);
    color: var(--text);
    text-align: left;
  }
  .blk[aria-pressed='true'] {
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent) 10%, var(--panel));
  }
  .t {
    font-weight: 600;
    font-size: var(--t1);
  }
  .s {
    font-size: var(--t1);
    color: var(--muted);
  }
  .ib {
    border: 0;
    background: none;
    color: var(--muted);
  }
  .link {
    border: 0;
    background: none;
    color: var(--accent);
    text-decoration: underline;
    font-size: inherit;
  }
  .note input {
    width: min(28rem, 100%);
  }
  .go {
    padding: var(--s1) var(--s3);
    border: 1px solid var(--accent);
    border-radius: 999px;
    background: var(--accent);
    color: var(--surface);
  }
  .go:disabled {
    opacity: 0.5;
  }
  p.row {
    margin: 0;
  }
</style>
