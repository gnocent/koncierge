<script lang="ts">
  import Around from '../../../components/frame/Around.svelte';
  // The column of In progress: the line chosen (a unit, a broker away, a work), then the operation and what can be done to it. It writes through
  // `run`, which the page gives: the gestures that change an operation are the page's.
  import OperationCheck from '../../../components/operations/OperationCheck.svelte';
  import RestartReady from '../../../components/versions/RestartReady.svelte';
  import See from '../../../components/frame/See.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import LeadershipAway from '../../../components/versions/LeadershipAway.svelte';
  import { pauseReason } from '../../../lib/actions';
  import { api } from '../../../lib/api';
  import { dateTime, timeOfDay } from '../../../lib/format';
  import { count, span, when } from '../../../lib/groupSay';
  import { t, tk, tn, type Key, type PluralKey } from '../../../lib/i18n';
  import { headingOf } from '../../../lib/operations';
  import { router } from '../../../lib/router.svelte';
  import type { LiveData } from './data.svelte';
  import { pick } from './pick';
  import { unitWord } from './rows';
  import { awaySeen, judging, unitName } from './top';
  import type { ComponentProps } from 'svelte';

  let { cluster, base, data, keep, operates, canElect, awayWhy, busy, failure, run }: {
    cluster: string;
    base: string;
    data: LiveData;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    operates: boolean;
    canElect: boolean;
    awayWhy: string | undefined;
    busy: boolean;
    failure: string;
    run: (call: () => Promise<unknown>) => Promise<void>;
  } = $props();

  type Rows = ComponentProps<typeof ObjectDetail>['rows'];
  const words = { t, tn };
  const upper = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
  const live = $derived(data.live);
  const chosen = $derived(live ? pick(live, router.query.get('lu')) : undefined);
  // The operation asked for, else the one in front.
  const wanted = $derived(router.num('op'));
  const detail = $derived(wanted !== undefined && wanted !== live?.operation?.operation.id ? data.other : live?.operation);
  const op = $derived(detail?.operation);
  const front = $derived(!!detail && detail === live?.operation);

  const def = $derived(front && chosen?.kind === 'unit' ? detail?.defs?.find((d) => d.id === chosen.name) : undefined);
  const unit = $derived(detail?.units?.find((u) => u.unit === def?.id));
  const seen = $derived(chosen?.kind === 'broker' && live ? awaySeen(live).find((r) => r.broker === chosen.id) : undefined);
  const phase = $derived(unit?.state ?? 'pending');
  const job = $derived(chosen?.kind === 'job' ? live?.work?.find((w) => w.job === chosen.id) : undefined);
  const leaders = $derived(job?.kind === 'placement.leaders');
  let asking = $state<'end' | 'cancel' | null>(null);
  let ready = $state<string | null>(null);
  $effect(() => {
    void [cluster, op?.id];
    asking = null;
  });

  const time = (ms: number) => when(ms / 1000, data.readAt / 1000);
  const row = (key: string, value: string | number | undefined, more: Partial<Rows[number]> = {}): Rows => (value === undefined || value === '' ? [] : [{ label: t(`opb.d.${key}` as Key), value, ...more }]);

  const unitRows = $derived.by<Rows>(() => {
    if (!def) return [];
    const f = live?.stale ? undefined : live?.forecast?.units?.find((v) => v.unit === def.id);
    const i = live?.impact?.[def.id];
    const no = detail?.advice?.candidates?.find((c) => c.unit === def.id && !c.safe);
    const refused = no?.offline ? tn('opb.d.refused.offline', no.offline, { n: count(no.offline) }) : no?.under_min_isr ? tn('opb.d.refused.min', no.under_min_isr, { n: count(no.under_min_isr) }) : no?.structural ? tn('opb.d.refused.structural', no.structural, { n: count(no.structural) }) : undefined;
    const ahead = (ms: number | undefined) => (ms ? t('opb.d.around', { time: time(ms) }) : undefined);
    return [
      // A deduced unit was seen between two readings: one hour, no length of stop.
      ...row('stopped', unit?.down ? time(unit.down) : ahead(f?.down), { testid: 'operation-unit-times' }),
      ...row('back', unit?.deduced ? undefined : unit?.back ? time(unit.back) : ahead(f?.back)),
      ...row('left', i && phase !== 'checked' && phase !== 'marked' ? t('opb.d.of', { left: count(i.missing.left), of: count(i.missing.of) }) : undefined),
      ...row('isr', unit?.synced ? time(unit.synced) : ahead(f?.synced)),
      ...row('away', i ? count(i.leaders) : undefined),
      ...row('restarts', unit?.restarts && unit.restarts > 1 ? count(unit.restarts) : undefined),
      ...row('refused', refused, { tone: 'bad', whole: true }),
    ];
  });
  const seenRows = $derived.by<Rows>(() =>
    !seen ? [] : [
      ...row('stopped', time(seen.down)),
      ...row('back', seen.back ? time(seen.back) : undefined),
      ...row('isr', seen.synced ? time(seen.synced) : undefined),
      ...row('usual', seen.usual_ms ? span(seen.usual_ms / 1000) : undefined),
      ...row('alerts', count(live?.seen_open?.find((g) => g.restarts.some((r) => r.broker === seen.broker))?.alerts.sent ?? 0)),
    ],
  );
  const jobRows = $derived.by<Rows>(() => {
    if (!job) return [];
    const done = job.ready !== undefined ? t('opb.d.of', { left: count(job.ready), of: count(job.ready + (job.not_ready ?? 0)) })
      : job.done !== undefined && job.of ? t('opb.d.of', { left: count(job.done), of: count(job.of) }) : undefined;
    const since = job.blocked?.since;
    return [
      ...row(job.ready !== undefined ? 'ready' : 'done', done),
      ...row('failed', job.failed ? count(job.failed) : undefined, { tone: 'bad' }),
      ...row('brokers', job.brokers?.join(', ')),
      ...row('start', job.from ? time(job.from) : undefined),
      // Nobody knows when leaders moved away come back, and a blocked job has no end.
      ...row('forecast', !leaders && !job.blocked && !live?.stale && job.end_ms ? time(job.end_ms) : undefined),
      ...row('blocked', job.blocked ? (since ? t('opb.work.blockedSince', { time: time(since) }) : t('opb.work.blocked')) : undefined, { tone: 'bad', whole: true }),
      ...row('why', job.blocked?.reason ? pauseReason(job.blocked.reason) : undefined, { whole: true }),
    ];
  });
  const lacking = $derived(seen?.state === 'no_before' ? 'operation.seen.nobefore' : seen?.state === 'unsettled' ? 'operation.seen.unsettled' : seen?.state === 'journal' ? 'operation.seen.journal' : undefined);

  const held = $derived(front && live?.held ? live.held : detail?.held ?? detail?.expected);
  const opRows = $derived.by<Rows>(() => {
    if (!op) return [];
    return [
      ...row('what', headingOf(op), { whole: true }),
      ...row('pace', t(op.parallel === 2 ? 'opb.fig.every2' : (`opb.fig.every.${op.unit}` as Key))),
      ...row('start', time(op.started || op.start)),
      ...row('end', time(op.end)),
      ...row('before', detail?.course?.before === undefined ? undefined : count(detail.course.before)),
      ...row('note', op.note, { whole: true }),
      ...row('by', op.author, { whole: true }),
    ];
  });
  const actions = $derived<NonNullable<ComponentProps<typeof ObjectDetail>['actions']>>(
    !operates || !op ? []
      : detail?.state === 'active' ? [{ text: t('operation.end'), onclick: () => (asking = asking === 'end' ? null : 'end'), testid: 'operation-end', shut: busy ? t('common.loading') : undefined }]
      : detail?.state === 'programmed' ? [{ text: t('operation.cancel'), onclick: () => (asking = asking === 'cancel' ? null : 'cancel'), testid: 'operation-cancel', danger: true, shut: busy ? t('common.loading') : undefined }]
      : [],
  );
  const canMark = $derived(operates && detail?.state === 'active' && phase !== 'marked' && phase !== 'down');
</script>

{#snippet unitBox()}<Around {cluster} target={{ kind: 'broker', ids: [def!.brokers[0]] }} {keep} at={undefined} />{/snippet}
{#snippet seenBox()}<Around {cluster} target={{ kind: 'broker', ids: [seen!.broker] }} {keep} at={undefined} />{/snippet}

{#if def && op}
  <section data-testid="operation-unit-panel" data-unit={def.id} data-state={phase}>
    <ObjectDetail
      icon={def.kind === 'broker' ? 'broker' : def.kind === 'machine' ? 'host' : 'rack'}
      title={unitName(def, def.id, words)}
      rows={unitRows}
      links={[]}
      around={def.brokers.length === 1 ? unitBox : undefined}
      actions={[
        ...(canMark ? [{ text: t('operation.unit.mark'), onclick: () => run(() => api.operationMark(cluster, op.id, def.id)), testid: 'operation-unit-mark', shut: data.poll.status === 'failed' ? t('opb.mark.unread') : busy ? t('common.loading') : undefined }] : []),
        { text: t('ready.title'), onclick: () => (ready = ready === def.id ? null : def.id), testid: 'operation-unit-ready' },
      ]}
    >
      {#snippet below()}
        <p class="state {phase}" data-testid="operation-unit-state">{judging({ state: phase, synced: unit?.synced }, live?.impact?.[def.id]?.missing.left) ? t('opb.back.judging') : phase === 'pending' ? t('operation.unitState.pending') : upper(unitWord(phase, def.kind, t))}{#if def.kind !== 'broker'} · {t('operation.map.brokers', { ids: def.brokers.join(', ') })}{/if}</p>
        {#if unit?.deduced}<p data-testid="operation-unit-deduced">{t('operation.unit.deduced')}</p>{/if}
        {#if unit?.overlap}<p class="warn" data-testid="operation-unit-overlap">{t('operation.unit.overlap')}</p>{/if}
        {#if unit?.early}<p class="warn" data-testid="operation-unit-early">{t('operation.unit.early')}</p>{/if}
        {#if unit?.restarts && unit.restarts > 1}<p>{tn('operation.unit.restarts' as PluralKey, unit.restarts)}</p>{/if}
        {#if unit?.marked_by}<p>{t('operation.unit.marked', { who: unit.marked_by, when: unit.marked_at ? dateTime(unit.marked_at) : t('operation.unit.markedNoDate') })}</p>{/if}
        {#if unit?.checks}<OperationCheck checks={unit.checks} />{/if}
        {#if ready === def.id}{#key def.id}<RestartReady {cluster} unit={def.kind === 'machine' ? { machine: def.machine ?? def.id } : def.kind === 'rack' ? { rack: def.rack } : { broker: def.brokers[0] ?? 0 }} onclose={() => (ready = null)} />{/key}{/if}
      {/snippet}
    </ObjectDetail>
  </section>
{:else if seen}
  <section data-testid="operations-live-seen" data-broker={seen.broker} data-state={seen.state}>
    <ObjectDetail icon="broker" title={t('opb.broker', { id: seen.broker })} rows={seenRows} links={[]} around={seenBox}>
      {#snippet below()}
        <p class="state {seen.state}">{t(judging(seen) ? 'opb.back.judging' : (`operation.seen.state.${seen.state}` as Key))}</p>
        {#if seen.deduced}<p>{t('operation.unitState.deduced')}</p>{/if}
        {#if seen.checks}<OperationCheck checks={seen.checks} seen />{/if}
        {#if lacking}<p data-testid="operation-seen-lacking">{t(lacking)}</p>{/if}
      {/snippet}
    </ObjectDetail>
  </section>
{:else if job}
  <section data-testid="operations-live-job-panel" data-job={job.job}>
    <ObjectDetail
      icon={leaders ? 'crown' : 'reassign'}
      title={t(leaders ? 'opb.work.leaders' : job.external ? 'opb.work.external' : 'opb.work.reassignment')}
      rows={jobRows}
      links={[
        { href: keep(`${base}/moves`, { job: String(job.job) }) },
        { href: keep(`${base}/operations`, { block: 'history', job: String(job.job), lu: undefined, op: undefined }), more: t('xway.report') },
      ]}
    />
  </section>
{/if}

<!-- Without the work of a removal chosen, only what could not be read of them is said. -->
<LeadershipAway {cluster} operates={canElect} shut={awayWhy} quiet={!leaders} />

{#if op && detail && detail.state !== 'ended'}
  <section class="op" data-testid="operation-current" data-operation={op.id} data-state={detail.state}>
    <ObjectDetail icon="operations" title={t('opb.d.operation')} rows={opRows} links={[]} {actions}>
      {#snippet below()}
        <p data-testid="operation-state">{t(`operation.state.${detail.state}` as Key)}</p>
        {#if detail.state === 'active'}
          <div data-testid="operation-expected">
            <p>{t('opb.d.held')}&nbsp;: {#if !held}{t('opb.d.held.unknown')}{:else if !held.length}{t('opb.d.held.none')}{/if}</p>
            {#if held?.length}
              <See href={keep(`${base}/alerts`)} under={held.map((h) => ({ text: t(h.unit?.length ? 'opb.d.held.line' : 'opb.d.held.line.all', { kind: tk(`alerts.kind.${h.kind}`, {}, h.kind), units: (h.unit ?? []).join(', ') }) }))} />
            {/if}
          </div>
        {/if}
      {/snippet}
      {#snippet after()}
        {#if asking === 'end'}
          <p data-testid="operation-end-ask">{t('operation.end.ask')}</p>
          <p class="ask">
            <button type="button" disabled={busy} onclick={() => run(() => api.operationEnd(cluster, op.id)).then(() => (asking = null))} data-testid="operation-end-yes">{t('operation.end.yes')}</button>
            <button type="button" onclick={() => (asking = null)} data-testid="operation-end-no">{t('operation.end.no')}</button>
          </p>
        {:else if asking === 'cancel'}
          <p data-testid="operation-cancel-ask">{t('operation.cancel.ask')}</p>
          <p class="ask">
            <button type="button" disabled={busy} onclick={() => run(() => api.operationCancel(cluster, op.id)).then(() => (asking = null))} data-testid="operation-cancel-yes">{t('operation.cancel.yes')}</button>
            <button type="button" onclick={() => (asking = null)} data-testid="operation-cancel-no">{t('operation.cancel.no')}</button>
          </p>
        {/if}
        {#if failure}<p class="bad" role="alert" data-testid="operation-failure">{failure}</p>{/if}
      {/snippet}
    </ObjectDetail>
  </section>
{/if}

<style>
  section {
    margin-bottom: var(--s3);
    padding-bottom: var(--s3);
    border-bottom: 1px solid var(--border);
  }
  p {
    margin: var(--s1) 0;
  }
  .warn {
    color: var(--warn-ink);
  }
  .bad,
  .state.down,
  .state.worse {
    color: var(--bad-ink);
  }
  .ask {
    display: flex;
    gap: var(--s2);
  }
</style>
