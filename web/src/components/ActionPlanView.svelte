<script lang="ts">
  // Before and after of an action, for its preview and for the journal, which
  // keeps the same pieces. The journal shows offsets as a list: the strip of the
  // log is the log of now, not the one of that day.
  import PurgeBands from './PurgeBands.svelte';
  import PurgeTable from './PurgeTable.svelte';
  import { movesWords, NONE, replayEta, replayTarget } from '../lib/actions';
  import type { ActionNote, CancelView, UnthrottleView, PlanValidatedView, BulkView, CompatView, ConnectOffsetEntry, ConnectView, CopyView, DeletionView, GroupDeleteView, MemberRemoveView, OffsetChange, OffsetsView, PlacementView, ProducedPreview, PurgeView, Readable, RegisterView, ReplayView, TransferView } from '../lib/api';
  import { middleCut, shapeText, shortClass, taskIds } from '../lib/connect';
  import { bytes, num, timeOfDay } from '../lib/format';
  import { readableText } from '../lib/configReadable';
  import { t, tk, tn, type Key } from '../lib/i18n';
  import type { ConfigView } from '../lib/api';
  import GroupDeletePreview from './GroupDeletePreview.svelte';
  import MemberRemovePreview from './MemberRemovePreview.svelte';
  import MovePreview from './MovePreview.svelte';
  import ProducePreview from './ProducePreview.svelte';
  import PlacementPreview from './PlacementPreview.svelte';
  // The journal keeps the view of a cancel or of a removal of throttles beside the names it sent ({ view, partitions }): the plan carries the view alone.
  const viewOf = (a: unknown) => ((a as { view?: unknown } | null)?.view ?? a);
  import CancelPreview from './moves/CancelPreview.svelte';
  import UnthrottlePreview from './moves/UnthrottlePreview.svelte';
  import PlanRefusals from './PlanRefusals.svelte';
  import PlanValidated from './PlanValidated.svelte';
  import ViewSwitch from './frame/ViewSwitch.svelte';
  import PlanBars, { type PlanRow } from './PlanBars.svelte';
  import { numeric, same, shared } from '../lib/planBars';
  import SecurityPreview from './SecurityPreview.svelte';

  let {
    cluster,
    kind,
    target,
    before,
    after,
    changes,
    total,
    result,
    blockers,
    validated,
    past = false,
    settled = false,
  }: {
    cluster: string;
    kind: string;
    /** What the plan acts on: `broker:7` for the drain of a broker. */
    target?: string;
    before?: unknown;
    after?: unknown;
    changes?: OffsetChange[] | null;
    /** All the changes of the plan, when `changes` holds the first ones only. */
    total?: number;
    result?: Record<string, number> | null;
    /** The blockers of the plan: a gesture of messages says by them why one of its messages is refused. */
    blockers?: ActionNote[];
    /** What the cluster accepted of the plan without writing it. */
    validated?: PlanValidatedView;
    /** Read from the journal. */
    past?: boolean;
    /** The plan is of a request that is no longer waiting (executed, refused, withdrawn, expired): what it says of the run is past. */
    settled?: boolean;
  } = $props();

  // The kinds that have a drawing and a table: the drawing first, the table last (v34, lot G). The choice is local to the plan.
  const DRAWN = new Set<string>(['topic.partitions', 'topic.config', 'offsets.transfer', 'topic.replay', 'schema.compat', 'schema.register', 'schema.delete', 'connector.delete', 'connector.pause', 'connector.resume', 'connector.restart', 'connector.stop', 'task.restart', 'connector.create', 'connector.config', 'connector.log', 'connector.bulk', 'connector.offsets', 'topic.purge']);
  let view = $state('drawing');
  const views = $derived([
    { id: 'drawing', titre: t('action.view.drawing'), picto: 'drawing' as const, testid: 'plan-view-drawing' },
    { id: 'table', titre: t('action.view.table'), picto: 'table' as const, testid: 'plan-view-table' },
  ]);


  // A move of offsets, as the journal keeps it: a few lines, the rest on demand.
  const SHORT = 6;
  const ROWS = 200;
  // The groups a cleaning takes positions from, named up to a dozen.
  const NAMED = 12;

  interface Move {
    key: string;
    before: string;
    after: string | null;
    source: string;
    /** What the key is once the change is made, and where it comes from, with its readable form (from the name it is read under). */
    becomes?: { value: string; key: string; source: string; readable?: Readable };
    /** An override removed whose value that applies was not known: it is the broker's, and it was not read. */
    becomes_unread?: boolean;
    /** The two values in a form to read, computed once by the server. */
    before_readable?: Readable;
    after_readable?: Readable;
  }

  const was = $derived((before ?? {}) as { partitions?: number; bytes?: number; readers?: string[] | null });
  const will = $derived((after ?? {}) as { partitions?: number; replication?: number; config?: Record<string, string | null> | null; key?: string; size?: number; sha256?: string; content_withheld?: string; bytes?: number; sizes_rounded?: boolean; partition?: number; value_schema?: Encoded; key_schema?: Encoded });
  // What the registry gave for a side of a message that a schema encodes.
  interface Encoded {
    id: number;
    subject: string;
    version: number;
    type: string;
    message?: string;
    size?: number;
  }
  const encoded = $derived(
    (['key', 'value'] as const).flatMap((side) => {
      const e = side === 'key' ? will.key_schema : will.value_schema;
      return e ? [{ side, ...e }] : [];
    }),
  );
  const HEADER = 5;
  const moves = $derived((Array.isArray(before) ? before : []) as Move[]);
  const list = $derived(changes ?? []);
  // The positions of a group (offsets and groups gestures that fall through to the list of changes): drawn by `MovePreview`, the table last.
  const ofMoves = $derived(
    !past && list.length > 0 && (kind.startsWith('offsets.') || kind.startsWith('group.')) && !(kind === 'offsets.transfer' && after) && !((kind === 'group.delete' || kind === 'group.remove_member') && after),
  );
  // A placement but its cancellation and the lifting of the throttle (they have their own lists): the map first, the table last.
  const ofPlacement = $derived(kind.startsWith('placement.') && !!after && kind !== 'placement.cancel' && kind !== 'placement.unthrottle');
  // A branch that draws nothing (no key changes, no connector to say) has nothing to switch between either.
  const hollow = $derived(
    (kind === 'topic.config' && !moves.length) || (kind === 'connector.config' && !(after as ConfigView | null)?.changes?.length) || (kind === 'connector.delete' && !before),
  );
  const switchable = $derived((DRAWN.has(kind) && !hollow) || ofMoves || ofPlacement);
  const asTable = $derived(!switchable || view === 'table');
  const partitionRows = $derived<PlanRow[]>([{ key: 'partitions', label: t('col.partitions'), testid: 'plan-partitions-row', bars: { before: was.partitions ?? 0, after: will.partitions ?? 0 } }]);
  // A key of a configuration: bars when both sides are numbers (its own unit gives its own scale), two pills otherwise.
  interface MoveRow extends PlanRow {
    m: Move;
  }
  const configRows = $derived<MoveRow[]>(
    moves.map((m) => {
      const next = m.after ?? m.becomes?.value ?? null;
      const a = numeric(m.before);
      const b = numeric(next);
      return {
        key: m.key,
        label: m.key,
        note: source(m.source),
        testid: `plan-config-${m.key}`,
        afterTestid: `plan-config-after-${m.key}`,
        same: next !== null && same(m.before, next),
        ...(a !== null && b !== null ? { bars: { before: a, after: b } } : {}),
        m,
      };
    }),
  );
  const at = (o: number | null) => (o === null ? t('action.noOffset') : num(o));
  interface TransferRow extends PlanRow {
    r: TransferView['partitions'][number];
  }
  interface ReplayRow extends PlanRow {
    r: ReplayView['partitions'][number];
  }
  // The levels of compatibility: a pill before, a pill after (a subject that follows the global level says so, faded).
  interface CompatRow extends PlanRow {
    side: { before: string; after: string };
  }
  const follows = (level: string | undefined) => level || t('compat.view.follows');
  const compatRows = (from: CompatView, to: CompatView): CompatRow[] => [
    ...(to.subject ? [{ key: 'own', label: t('compat.view.own'), testid: 'plan-compat-own', data: { 'data-before': from.own ?? '', 'data-after': to.own ?? '' }, side: { before: follows(from.own), after: follows(to.own) }, tones: { before: from.own ? undefined : ('mute' as const), after: to.own ? undefined : ('mute' as const) }, same: (from.own ?? '') === (to.own ?? '') }] : []),
    { key: 'global', label: t('compat.view.global'), testid: 'plan-compat-global', data: { 'data-before': from.global, 'data-after': to.global }, side: { before: from.global, after: to.global }, same: from.global === to.global },
    ...(to.subject ? [{ key: 'effective', label: t('compat.view.effective'), testid: 'plan-compat-effective', data: { 'data-before': from.effective, 'data-after': to.effective }, side: { before: from.effective, after: to.effective }, same: from.effective === to.effective }] : []),
  ];
  interface RegisterRow extends PlanRow {
    side: { before: string; after: string };
  }
  // A row of two pills whose texts are already words.
  type SideRow = RegisterRow;
  const registerRows = (from: RegisterView, to: RegisterView): RegisterRow[] => [
    { key: 'version', label: t('schemas.plan.last'), testid: 'plan-register-version', side: { before: from.version ? `v${from.version}` : t('schemas.plan.none'), after: to.version ? `v${to.version}` : t('schemas.plan.none') }, tones: { before: 'mute' }, same: to.version === from.version },
  ];
  const losers = $derived([...new Set(list.map((c) => c.group))].sort());
  const end =(o: number) => (o === NONE ? t('action.noOffset') : num(o));
  /** Where a value that comes back to the default comes from: the default of Kafka itself, or the file of the broker, a dynamic default of the cluster. */
  const becomesWord = (s: string) => (s === 'DEFAULT_CONFIG' ? t('action.config.kafkaDefault') : `${t('action.config.default')} · ${source(s)}`);
  const source = (s: string) => (s ? tk(`config.source.${s}`, {}, s) : t('action.config.unset'));
</script>

<!-- What the cluster accepted without writing, for the gestures that try (placements have their own place, among their previews). -->
{#if !past && !kind.startsWith('placement.')}<PlanValidated {kind} {validated} {blockers} />{/if}
{#if switchable}<div class="switch"><ViewSwitch items={views} valeur={view} onchange={(id) => (view = id)} /></div>{/if}
{#if kind === 'group.delete' && after}
  <GroupDeletePreview view={after as GroupDeleteView} {changes} {total} {past} />
{:else if kind === 'group.remove_member' && after}
  <MemberRemovePreview view={after as MemberRemoveView} {past} />
{:else if kind === 'placement.cancel' && after}
  {#if !past}<PlanValidated {kind} {validated} {blockers} />{/if}
  <CancelPreview view={viewOf(after) as CancelView} />
{:else if kind === 'placement.unthrottle' && after}
  {#if !past}<PlanValidated {kind} {validated} {blockers} />{/if}
  <UnthrottlePreview view={viewOf(after) as UnthrottleView} />
{:else if kind.startsWith('placement.') && after}
  {#if !past}<PlanValidated {kind} {validated} {blockers} />{/if}
  {#if (after as PlacementView).refused?.length}<PlanRefusals {cluster} groups={(after as PlacementView).refused ?? []} at={Date.now()} />{/if}
  <PlacementPreview {cluster} {kind} {target} view={after as PlacementView} {result} {past} {asTable} />
{:else if kind.startsWith('acl.') || kind.startsWith('scram.') || kind.startsWith('quota.')}
  <SecurityPreview {kind} {before} {after} />
{:else if kind === 'schema.compat' && after}
  {@const from = (before ?? {}) as CompatView}
  {@const to = after as CompatView}
  {#if asTable}
    <table class="data dense" data-testid="plan-compat">
      <thead>
        <tr><th></th><th>{t('action.before')}</th><th>{t('action.after')}</th></tr>
      </thead>
      <tbody>
        <!-- A subject has its own level or follows the global one; the registry has one level. -->
        {#if to.subject}
          <tr data-testid="plan-compat-own" data-before={from.own ?? ''} data-after={to.own ?? ''}>
            <td>{t('compat.view.own')}</td>
            <td class="mono" class:muted={!from.own}>{from.own || t('compat.view.follows')}</td>
            <td class="mono strong" class:muted={!to.own}>{to.own || t('compat.view.follows')}</td>
          </tr>
        {/if}
        <tr data-testid="plan-compat-global" data-before={from.global} data-after={to.global}>
          <td>{t('compat.view.global')}</td>
          <td class="mono">{from.global}</td>
          <td class="mono" class:strong={!to.subject}>{to.global}</td>
        </tr>
        {#if to.subject}
          <tr data-testid="plan-compat-effective" data-before={from.effective} data-after={to.effective}>
            <td>{t('compat.view.effective')}</td>
            <td class="mono">{from.effective}</td>
            <td class="mono strong">{to.effective}</td>
          </tr>
        {/if}
      </tbody>
    </table>
  {:else}
    <PlanBars rows={compatRows(from, to)} before={compatBefore} after={compatAfter} testid="plan-compat" />
  {/if}
{:else if kind === 'connector.create'}
  <!-- The settings of the new connector as the plugin takes them, the secrets masked. -->
  {#if after}
    {@const v = after as ConfigView}
    <p class="said" data-testid="plan-connector-plugin">
      {t('connect.view.plugin')} <span class="mono">{v.plugin}</span>{#if v.type} · {t(`connect.type.${v.type}` as Key)}{/if} · {t('connect.in.cluster')} <span class="mono">{v.connect}</span>
    </p>
    {#if asTable}
    <table class="data dense" data-testid="plan-connector-create">
      <thead>
        <tr><th>{t('action.config.key')}</th><th>{t('connect.view.value')}</th></tr>
      </thead>
      <tbody>
        {#each Object.entries(v.settings).sort(([a], [b]) => (a < b ? -1 : 1)) as [k, val] (k)}
          <tr data-testid="plan-connector-setting" data-key={k}>
            <td class="mono">{k}</td>
            <td class="mono" class:muted={val.includes('********')}>{val}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    {:else}
      {@const rows: SideRow[] = Object.entries(v.settings).sort(([a], [b]) => (a < b ? -1 : 1)).map(([k, val]) => ({ key: k, label: k, testid: 'plan-connector-setting', data: { 'data-key': k }, side: { before: '—', after: val }, tones: { after: val.includes('********') ? ('mute' as const) : undefined } }))}
      <PlanBars {rows} before={sideBefore} after={sideAfter} testid="plan-connector-create" />
    {/if}
  {/if}
{:else if kind === 'connector.config'}
  <!-- What the new configuration changes, by key; a secret shows its mask on both sides and never says its value. -->
  {#if after}
    {@const v = after as ConfigView}
    {@const rows = v.changes ?? []}
    {#if rows.length}
      {#if asTable}
      <table class="data dense" data-testid="plan-connector-config">
        <thead>
          <tr><th>{t('action.config.key')}</th><th>{t('action.before')}</th><th>{t('action.after')}</th><th></th></tr>
        </thead>
        <tbody>
          {#each rows as c (c.key)}
            <tr data-testid="plan-connector-change" data-key={c.key} data-kind={c.kind}>
              <td class="mono">{c.key}</td>
              <td class="mono" class:muted={c.kind === 'added' || !!c.secret}>{c.kind === 'added' ? '—' : c.before}</td>
              <td class="mono strong" class:muted={c.kind === 'removed' || !!c.secret}>{c.kind === 'removed' ? '—' : c.after}</td>
              <td><span class="kind {c.kind}">{t(`connect.view.kind.${c.kind}` as Key)}</span>{#if c.secret && c.kind !== 'removed'} <span class="muted">{t('connect.view.secretHidden')}</span>{/if}</td>
            </tr>
          {/each}
        </tbody>
      </table>
      {:else}
        {@const drawn: SideRow[] = rows.map((c) => {
          const a = c.kind === 'changed' && !c.secret ? numeric(c.before) : null;
          const b = c.kind === 'changed' && !c.secret ? numeric(c.after) : null;
          return {
            key: c.key,
            label: c.key,
            note: `${t(`connect.view.kind.${c.kind}` as Key)}${c.secret && c.kind !== 'removed' ? ` · ${t('connect.view.secretHidden')}` : ''}`,
            testid: 'plan-connector-change',
            data: { 'data-key': c.key, 'data-kind': c.kind },
            side: { before: c.kind === 'added' ? '—' : (c.before ?? ''), after: c.kind === 'removed' ? '—' : (c.after ?? '') },
            tones: { before: c.kind === 'added' || c.secret ? ('mute' as const) : undefined, after: c.kind === 'removed' || c.secret ? ('mute' as const) : undefined },
            ...(a !== null && b !== null ? { bars: { before: a, after: b } } : {}),
          };
        })}
        <PlanBars rows={drawn} before={sideBefore} after={sideAfter} testid="plan-connector-config" />
      {/if}
      {@const total = Object.keys(v.settings).length + rows.filter((c) => c.kind === 'removed').length}
      <p class="said muted" data-testid="plan-connector-config-count">{tn('connect.view.touched', rows.length, { total: num(total), kept: num(total - rows.length) })}</p>
    {/if}
  {/if}
{:else if kind === 'connector.delete'}
  {#if before}
    {@const from = before as ConnectView}
    {#if asTable}
    <table class="data dense" data-testid="plan-connect-delete">
      <thead>
        <tr><th></th><th>{t('action.before')}</th><th>{t('action.after')}</th></tr>
      </thead>
      <tbody>
        <tr data-testid="plan-connect-connector" data-before={from.state} data-after="DELETED">
          <td>{t('connect.view.connector')}</td>
          <td>{tk(`connect.state.${from.state}`, {}, from.state)} · {tn('connect.view.tasks', from.tasks?.length ?? 0, { connect: from.connect })}</td>
          <td class="strong">{t('connect.view.deleted')}</td>
        </tr>
      </tbody>
    </table>
    {:else}
      {@const rows: SideRow[] = [{ key: 'connector', label: t('connect.view.connector'), testid: 'plan-connect-connector', data: { 'data-before': from.state, 'data-after': 'DELETED' }, side: { before: `${tk(`connect.state.${from.state}`, {}, from.state)} · ${tn('connect.view.tasks', from.tasks?.length ?? 0, { connect: from.connect })}`, after: t('connect.view.deleted') }, tones: { after: 'bad' }, }]}
      <PlanBars {rows} before={sideBefore} after={sideAfter} testid="plan-connect-delete" />
    {/if}
  {/if}
{:else if kind === 'schema.register' && after}
  {@const from = (before ?? {}) as RegisterView}
  {@const to = after as RegisterView}
  {#if asTable}
    <table class="data dense" data-testid="plan-register" data-before={from.version} data-after={to.version}>
      <thead>
        <tr><th></th><th>{t('action.before')}</th><th>{t('action.after')}</th></tr>
      </thead>
      <tbody>
        <tr data-testid="plan-register-version">
          <td>{t('schemas.plan.last')}</td>
          <td class="mono" class:muted={!from.version}>{from.version ? `v${from.version}` : t('schemas.plan.none')}</td>
          <td class="mono strong" class:same={to.version === from.version}>{to.version ? `v${to.version}` : t('schemas.plan.none')}</td>
        </tr>
        {#if to.level}
          <tr data-testid="plan-register-level"><td>{t('schemas.plan.level')}</td><td colspan="2" class="mono">{to.level}</td></tr>
        {/if}
        <tr data-testid="plan-register-id">
          <td>{t('schemas.plan.id')}</td>
          <td colspan="2" class:mono={!!to.id} class:muted={!to.id}>{to.id ?? t('schemas.plan.idLater')}</td>
        </tr>
      </tbody>
    </table>
  {:else}
    <div data-testid="plan-register" data-before={from.version} data-after={to.version}>
      <PlanBars rows={registerRows(from, to)} before={registerBefore} after={registerAfter} />
      {#if to.level}
        <p class="said" data-testid="plan-register-level">{t('schemas.plan.level')} <span class="mono">{to.level}</span></p>
      {/if}
      <p class="said" data-testid="plan-register-id">{t('schemas.plan.id')} <span class:mono={!!to.id} class:muted={!to.id}>{to.id ?? t('schemas.plan.idLater')}</span></p>
    </div>
  {/if}
{:else if kind === 'schema.delete' && after}
  {@const from = ((before ?? {}) as DeletionView).versions ?? []}
  {@const to = ((after ?? {}) as DeletionView).versions ?? []}
  {@const state = (v: { deleted?: boolean } | undefined) => (!v ? t('schemas.plan.removed') : v.deleted ? t('schemas.plan.soft') : t('schemas.plan.readable'))}
  {@const changed = from.filter((v) => to.find((x) => x.version === v.version)?.deleted !== v.deleted || !to.some((x) => x.version === v.version))}
  {@const last = (list: { version: number; deleted?: boolean }[]) => Math.max(0, ...list.filter((v) => !v.deleted).map((v) => v.version))}
  {#if asTable}
  <table class="data dense" data-testid="plan-schema-delete">
    <thead>
      <tr><th></th><th>{t('action.before')}</th><th>{t('action.after')}</th></tr>
    </thead>
    <tbody>
      {#each changed.slice(0, ROWS) as v (v.version)}
        {@const next = to.find((x) => x.version === v.version)}
        <tr data-testid="plan-schema-delete-version" data-version={v.version} data-before={v.deleted ? 'soft' : 'live'} data-after={!next ? 'removed' : next.deleted ? 'soft' : 'live'}>
          <td>{t('schemas.plan.version', { v: v.version })}</td>
          <td>{state(v)}</td>
          <td class="strong">{state(next)}</td>
        </tr>
      {/each}
      <tr data-testid="plan-schema-delete-last">
        <td>{t('schemas.plan.last')}</td>
        <td class="mono" class:muted={!last(from)}>{last(from) ? `v${last(from)}` : t('schemas.plan.none')}</td>
        <td class="mono strong" class:same={last(to) === last(from)} class:muted={!last(to)}>{last(to) ? `v${last(to)}` : t('schemas.plan.none')}</td>
      </tr>
    </tbody>
  </table>
  {:else}
    {@const rows: SideRow[] = [
      ...changed.slice(0, ROWS).map((v) => {
        const next = to.find((x) => x.version === v.version);
        return {
          key: `v${v.version}`,
          label: t('schemas.plan.version', { v: v.version }),
          testid: 'plan-schema-delete-version',
          data: { 'data-version': String(v.version), 'data-before': v.deleted ? 'soft' : 'live', 'data-after': !next ? 'removed' : next.deleted ? 'soft' : 'live' },
          side: { before: state(v), after: state(next) },
          tones: { after: !next ? ('bad' as const) : next.deleted ? ('warn' as const) : undefined },
        };
      }),
      { key: 'last', label: t('schemas.plan.last'), testid: 'plan-schema-delete-last', side: { before: last(from) ? `v${last(from)}` : t('schemas.plan.none'), after: last(to) ? `v${last(to)}` : t('schemas.plan.none') }, tones: { before: 'mute' as const }, same: last(to) === last(from) },
    ]}
    <PlanBars {rows} before={sideBefore} after={sideAfter} testid="plan-schema-delete" />
  {/if}
  {#if changed.length > ROWS}<p class="muted more">{t('action.moves.others', { n: num(changed.length - ROWS) })}</p>{/if}
{:else if kind === 'connector.bulk' && after}
  <!-- A gesture on many connectors: what each would become, the ones it does not concern and why. -->
  {@const from = (before ?? {}) as BulkView}
  {@const to = after as BulkView}
  {@const failed = to.items.reduce((n, i) => n + (to.op === 'restart_failed' ? i.view.tasks.length : 0), 0)}
  {@const classes = Object.entries(to.items.reduce<Record<string, number>>((m, i) => ({ ...m, [shortClass(i.class ?? '')]: (m[shortClass(i.class ?? '')] ?? 0) + 1 }), {}))}
  {@const word = (s: string) => tk(`connect.state.${s}`, {}, s)}
  <p class="said" data-testid="plan-bulk-head" data-items={to.items.length} data-skipped={to.skipped.length}>
    <b>{tn('connect.bulk.plan.items', to.items.length, { connect: to.connect, tasks: to.op === 'restart_failed' ? tn('connect.bulk.plan.tasks', failed) : t('connect.bulk.plan.none') })}</b>
    {#if to.skipped.length}· {tn('connect.bulk.plan.skipped', to.skipped.length)}{/if}
  </p>
  {#if classes.length}
    {@const top = Math.max(1, ...classes.map(([, n]) => n))}
    <div class="cls" data-testid="plan-bulk-classes">
      {#each classes as [c, n], k (c)}
        <span class="mono" title={c}>{middleCut(c, 32)}</span>
        <span class="sb"><i style="width:{(100 * n) / top}%;background:var(--series-{(k % 4) + 1})"></i></span>
        <span class="num">{num(n)}</span>
      {/each}
    </div>
  {/if}
  {#if asTable}
  <table class="data dense" data-testid="plan-bulk">
    <tbody>
      {#each to.items.slice(0, 8) as it, i (it.connector)}
        {@const was = from.items[i]?.view}
        <tr data-testid="plan-bulk-item" data-connector={it.connector}>
          <td class="mono" title={it.connector}>{middleCut(it.connector, 40)}</td>
          <td>
            {#if to.op === 'restart_failed'}
              {tn('connect.bulk.plan.tasksOf', it.view.tasks.length, { ids: taskIds(it.view.tasks.map((x) => x.id)) })}
            {:else}
              {t('connect.bulk.plan.stateMove', { from: word(was?.state ?? ''), to: word(it.view.state) })}
            {/if}
          </td>
        </tr>
      {/each}
      {#if to.items.length > 8}
        <tr><td colspan="2" class="muted" data-testid="plan-bulk-more">{tn('connect.bulk.plan.more', to.items.length - 8)}</td></tr>
      {/if}
      {#each to.skipped as s (s.connector)}
        <tr class="muted" data-testid="plan-bulk-skipped" data-connector={s.connector} data-reason={s.reason}>
          <td class="mono" title={s.connector}>{middleCut(s.connector, 40)}</td>
          <td>{tk(`connect.skip.${s.reason}`, {}, s.reason)}</td>
        </tr>
      {/each}
    </tbody>
  </table>
  {:else}
    <div class="bulk" data-testid="plan-bulk">
      {#each to.items.slice(0, 8) as it, i (it.connector)}
        {@const was = from.items[i]?.view}
        <div class="mv" data-testid="plan-bulk-item" data-connector={it.connector}>
          <span class="mono" title={it.connector}>{middleCut(it.connector, 40)}</span>
          {#if to.op === 'restart_failed'}
            <span class="pill">{tn('connect.bulk.plan.tasksOf', it.view.tasks.length, { ids: taskIds(it.view.tasks.map((x) => x.id)) })}</span>
          {:else}
            <span class="pill mute">{word(was?.state ?? '')}</span> <span class="arrow" aria-hidden="true">→</span> <span class="pill">{word(it.view.state)}</span>
          {/if}
        </div>
      {/each}
      {#if to.items.length > 8}
        <p class="muted" data-testid="plan-bulk-more">{tn('connect.bulk.plan.more', to.items.length - 8)}</p>
      {/if}
      {#each to.skipped as s (s.connector)}
        <div class="mv skipped" data-testid="plan-bulk-skipped" data-connector={s.connector} data-reason={s.reason}>
          <span class="mono" title={s.connector}>{middleCut(s.connector, 40)}</span>
          <span class="pill mute">{tk(`connect.skip.${s.reason}`, {}, s.reason)}</span>
        </div>
      {/each}
    </div>
  {/if}
{:else if kind === 'connector.offsets' && after}
  <!-- The offsets of a stopped source, partition by partition, before and after: the shape is the plugin's, shown as it comes. -->
  {@const was = ((before ?? {}) as OffsetsView).offsets ?? []}
  {@const will = ((after ?? {}) as OffsetsView).offsets ?? []}
  {@const key = (e: ConnectOffsetEntry) => JSON.stringify(e.partition)}
  {@const keys = [...new Set([...was.map(key), ...will.map(key)])]}
  {#if asTable}
  <table class="data dense" data-testid="plan-offsets">
    <thead><tr><th>{t('connect.view.offsets.part')}</th><th>{t('action.before')}</th><th>{t('action.after')}</th></tr></thead>
    <tbody>
      {#each keys as k (k)}
        {@const a = was.find((e) => key(e) === k)}
        {@const b = will.find((e) => key(e) === k)}
        {@const same = JSON.stringify(a?.offset) === JSON.stringify(b?.offset)}
        <tr data-testid="plan-offsets-row" data-same={same}>
          <td class="mono">{shapeText((a ?? b)?.partition)}</td>
          <td class="mono">{a ? shapeText(a.offset) : t('connect.view.offsets.none')}</td>
          <td class="mono" class:strong={!same} class:same class:muted={!b}>{b ? shapeText(b.offset) : t('connect.view.offsets.none')}{#if same}{' · '}<span class="muted">{t('connect.view.offsets.same')}</span>{/if}</td>
        </tr>
      {/each}
    </tbody>
  </table>
  {:else}
    {@const rows: SideRow[] = keys.map((k) => {
      const a = was.find((e) => key(e) === k);
      const b = will.find((e) => key(e) === k);
      const unchanged = JSON.stringify(a?.offset) === JSON.stringify(b?.offset);
      return {
        key: k,
        label: shapeText((a ?? b)?.partition),
        testid: 'plan-offsets-row',
        data: { 'data-same': String(unchanged) },
        side: { before: a ? shapeText(a.offset) : t('connect.view.offsets.none'), after: `${b ? shapeText(b.offset) : t('connect.view.offsets.none')}${unchanged ? ` · ${t('connect.view.offsets.same')}` : ''}` },
        tones: { before: a ? undefined : ('mute' as const), after: b ? undefined : ('mute' as const) },
        same: unchanged,
      };
    })}
    <PlanBars {rows} before={sideBefore} after={sideAfter} testid="plan-offsets" />
  {/if}
{:else if kind === 'connector.log' && after}
  <!-- The level of a logger, before and after, for how long, and what the gesture does with the descendants that have a level of their own. -->
  {@const from = (before ?? {}) as { level?: string; own?: unknown[] }}
  {@const to = after as { logger: string; level: string; minutes?: number; closes?: number }}
  {#if asTable}
  <table class="data dense" data-testid="plan-log">
    <thead><tr><th>{t('connect.log.plan.logger')}</th><th>{t('action.before')}</th><th>{t('action.after')}</th></tr></thead>
    <tbody>
      <tr data-testid="plan-log-level" data-before={from.level ?? ''} data-after={to.level}>
        <td class="mono">{to.logger}</td>
        <td>{from.level ?? '—'}</td>
        <td class="strong">{to.level}</td>
      </tr>
    </tbody>
  </table>
  {:else}
    {@const rows: SideRow[] = [{ key: 'level', label: to.logger, testid: 'plan-log-level', data: { 'data-before': from.level ?? '', 'data-after': to.level }, side: { before: from.level ?? '—', after: to.level }, same: (from.level ?? '') === to.level }]}
    <PlanBars {rows} before={sideBefore} after={sideAfter} testid="plan-log" />
  {/if}
  {@const own = (from.own ?? []) as { name: string }[]}
  {@const names = own.slice(0, 5).map((x) => x.name).join(', ') + (own.length > 5 ? ` +${own.length - 5}` : '')}
  {#if to.closes || to.minutes}
    <p class="said" data-testid="plan-log-said">
      {#if to.closes}
        {t('connect.log.plan.closes', { n: to.closes, before: from.level ?? to.level })}
      {:else}
        {t('connect.log.plan.for', { minutes: to.minutes ?? 0, before: from.level ?? to.level, at: timeOfDay(Date.now() + (to.minutes ?? 0) * 60_000) })}
      {/if}
    </p>
  {/if}
  {#if own.length}
    <p class="said" data-testid="plan-log-own">{t(to.closes ? 'connect.log.plan.ownBack' : 'connect.log.plan.ownSet')}&nbsp;: <span class="mono">{names}</span> ({own.length}).</p>
  {/if}
{:else if (kind.startsWith('connector.') || kind === 'task.restart') && after}
  {@const from = (before ?? {}) as ConnectView}
  {@const to = after as ConnectView}
  {@const word = (s: string) => tk(`connect.state.${s}`, {}, s)}
  {#if asTable}
  <table class="data dense" data-testid="plan-connect">
    <thead>
      <tr><th></th><th>{t('action.before')}</th><th>{t('action.after')}</th></tr>
    </thead>
    <tbody>
      <tr data-testid="plan-connect-connector" data-before={from.state} data-after={to.state}>
        <td>{t('connect.view.connector')}</td>
        <td>{word(from.state)}</td>
        <td class:strong={to.state !== from.state} class:same={to.state === from.state}>{word(to.state)}</td>
      </tr>
      {#if kind === 'connector.stop' && from.tasks?.length}
        <!-- A stop frees the tasks, those that failed too: one row says it, by state. -->
        {@const ids = from.tasks.map((x) => x.id).sort((a, b) => a - b)}
        {@const counts = Object.entries(from.tasks.reduce<Record<string, number>>((m, x) => ({ ...m, [x.state]: (m[x.state] ?? 0) + 1 }), {}))}
        <tr data-testid="plan-connect-released" data-n={ids.length}>
          <td>{t('connect.view.tasksOf', { ids: taskIds(ids) })}</td>
          <td>{counts.map(([s, n]) => `${word(s).toLowerCase()} ×${n}`).join(', ')}</td>
          <td class="strong">{t('connect.view.released')}</td>
        </tr>
      {/if}
      {#each to.tasks as task (task.id)}
        {@const was = from.tasks?.find((x) => x.id === task.id)?.state ?? task.state}
        <tr data-testid="plan-connect-task" data-task={task.id} data-before={was} data-after={task.state}>
          <td>{t('connect.view.task', { id: task.id })}</td>
          <td>{word(was)}</td>
          <td class:strong={task.state !== was} class:same={task.state === was}>{word(task.state)}</td>
        </tr>
      {/each}
    </tbody>
  </table>
  {:else}
    {@const stopped = kind === 'connector.stop' && from.tasks?.length ? from.tasks : []}
    {@const ids = stopped.map((x) => x.id).sort((a, b) => a - b)}
    {@const counts = Object.entries(stopped.reduce<Record<string, number>>((m, x) => ({ ...m, [x.state]: (m[x.state] ?? 0) + 1 }), {}))}
    {@const rows: SideRow[] = [
      { key: 'connector', label: t('connect.view.connector'), testid: 'plan-connect-connector', data: { 'data-before': from.state, 'data-after': to.state }, side: { before: word(from.state), after: word(to.state) }, same: to.state === from.state },
      ...(stopped.length ? [{ key: 'released', label: t('connect.view.tasksOf', { ids: taskIds(ids) }), testid: 'plan-connect-released', data: { 'data-n': String(ids.length) }, side: { before: counts.map(([s, n]) => `${word(s).toLowerCase()} ×${n}`).join(', '), after: t('connect.view.released') } }] : []),
      ...to.tasks.map((task) => {
        const was = from.tasks?.find((x) => x.id === task.id)?.state ?? task.state;
        return { key: `task-${task.id}`, label: t('connect.view.task', { id: task.id }), testid: 'plan-connect-task', data: { 'data-task': String(task.id), 'data-before': was, 'data-after': task.state }, side: { before: word(was), after: word(task.state) }, same: task.state === was };
      }),
    ]}
    <PlanBars {rows} before={sideBefore} after={sideAfter} testid="plan-connect" />
  {/if}
{:else if kind === 'topic.config' && moves.length}
  {#if asTable}
    <table class="data dense" data-testid="plan-config">
      <thead>
        <tr><th>{t('action.config.key')}</th><th>{t('action.before')}</th><th>{t('action.after')}</th><th>{t('action.config.source')}</th></tr>
      </thead>
      <tbody>
        {#each moves as m (m.key)}
          <tr data-testid={`plan-config-${m.key}`}>
            <td>{m.key}</td>
            <td class="mono">{@render configBefore({ key: m.key, label: m.key, m })}</td>
            <td class="mono strong" data-testid={`plan-config-after-${m.key}`}>{@render configAfter({ key: m.key, label: m.key, m })}</td>
            <td class="muted">{source(m.source)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else}
    <PlanBars rows={configRows} before={configBefore} after={configAfter} testid="plan-config" />
  {/if}
{:else if kind === 'topic.partitions'}
  <p class="big" data-testid="plan-partitions"><b>{num(was.partitions)}</b> <span aria-hidden="true">→</span> <b>{tn('unit.partitions', will.partitions ?? 0)}</b></p>
  {#if asTable}
    <table class="data dense" data-testid="plan-partitions-table">
      <thead>
        <tr><th>{t('action.before')}</th><th>{t('action.after')}</th></tr>
      </thead>
      <tbody>
        <tr><td class="mono">{@render partitionsBefore(partitionRows[0])}</td><td class="mono strong">{@render partitionsAfter(partitionRows[0])}</td></tr>
      </tbody>
    </table>
  {:else}
    <PlanBars rows={partitionRows} before={partitionsBefore} after={partitionsAfter} testid="plan-partitions-bars" />
  {/if}
{:else if kind === 'topic.create'}
  <dl data-testid="plan-create">
    <dt>{t('col.partitions')}</dt><dd>{num(will.partitions)}</dd>
    <dt>{t('topic.replication')}</dt><dd>{num(will.replication)}</dd>
    {#each Object.entries(will.config ?? {}) as [k, v] (k)}<dt>{k}</dt><dd class="mono">{v ?? t('action.config.default')}</dd>{/each}
  </dl>
{:else if kind === 'topic.copy' && after}
  {@const v = after as CopyView}
  <dl data-testid="plan-copy">
    <dt>{t('copy.view.source')}</dt><dd>{v.source}</dd>
    <dt>{t('col.partitions')}</dt><dd>{num(v.partitions)}</dd>
    <dt>{t('topic.replication')}</dt><dd>{num(v.replication)}</dd>
    <dt>{t('copy.view.config')}</dt>
    <dd>
      {#each Object.entries(v.config ?? {}) as [k, val] (k)}<span class="setting"><span class="muted">{k}</span> <span class="mono">{val}</span></span>{:else}<span class="muted">{t('copy.view.noConfig')}</span>{/each}
    </dd>
  </dl>
  <p class="said" data-testid="plan-copy-not">{t('copy.view.notCopied')}</p>
{:else if kind === 'topic.purge' && after}
  {@const v = after as PurgeView}
  <p class="big" data-testid="plan-purge-total"><b>{tn('purge.total', v.removed, { messages: num(v.messages) })}</b></p>
  <!-- The plan does not say whether the purge keeps the last N or stops past the end: any purge to come may move. -->
  {#if !past && !settled}<p class="muted" data-testid="plan-purge-recomputed">{t('purge.recomputed')}</p>{/if}
  {#if asTable}<PurgeTable view={v} rows={ROWS} />{:else}<PurgeBands view={v} rows={ROWS} />{/if}
{:else if kind === 'topic.replay' && after}
  {@const v = after as ReplayView}
  <p class="big" data-testid="plan-replay-total"><b>{tn('replay.total', v.messages, { bytes: bytes(v.bytes) })}</b></p>
  <p class="said" data-testid="plan-replay-route">
    <span class="mono">{v.source}</span> → <span class="mono" data-testid="plan-replay-target">{replayTarget(v.target, v.target_cluster)}</span> · {v.keep_partitions ? t('replay.keep') : t('replay.hash', { from: v.source_partitions, to: v.target_partitions })}
  </p>
  {#if v.key || v.value}
    <p class="said" data-testid="plan-replay-filters">
      {t('replay.filtered', { filters: [v.key ? `${t('messages.key')} ~ ${v.key}` : '', v.value ? `${t('messages.value')} ~ ${v.value}` : ''].filter(Boolean).join(' · ') })}
    </p>
  {/if}
  {#if v.rate}
    {#if v.messages > 0}
      <p class="said" data-testid="plan-replay-rate" data-rate={v.rate}><b>{t('replay.rate.limited', { rate: num(v.rate), time: replayEta(v.messages, v.rate) })}</b> <span class="muted">{t('replay.rate.more')}</span></p>
    {/if}
  {:else}
    <p class="said muted" data-testid="plan-replay-rate" data-rate="0">{t('replay.rate.free')}</p>
  {/if}
  <p class="said" data-testid="plan-replay-groups">{v.groups?.length ? t('replay.groups', { groups: v.groups.join(', ') }) : t('replay.noGroup')}</p>
  <p class="said muted">{t('replay.stamp')}</p>
  {#if asTable}
    <table class="data dense" data-testid="plan-replay">
      <thead>
        <tr>
          <th class="num">{t('messages.partition')}</th>
          <th class="num">{t('replay.col.from')}</th>
          <th class="num">{t('replay.col.until')}</th>
          <th class="num">{t('replay.col.messages')}</th>
          <th class="num">{t('replay.col.bytes')}</th>
        </tr>
      </thead>
      <tbody>
        {#each v.partitions.slice(0, ROWS) as r (r.partition)}
          <tr data-testid="plan-replay-row" data-partition={r.partition} data-from={r.from} data-until={r.until} data-messages={r.messages}>
            <td class="num">{r.partition}</td>
            <td class="num mono">{num(r.from)}</td>
            <td class="num mono">{num(r.until)}</td>
            <td class="num mono strong" class:same={r.messages === 0}>{num(r.messages)}</td>
            <td class="num mono" class:same={r.messages === 0}>{bytes(r.bytes)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else}
    <PlanBars
      rows={v.partitions.slice(0, ROWS).map((r): ReplayRow => ({
        key: String(r.partition),
        label: `${t('messages.partition')} ${r.partition}`,
        note: `${t('replay.col.messages')} : ${num(r.messages)} · ${bytes(r.bytes)}`,
        testid: 'plan-replay-row',
        data: { 'data-partition': String(r.partition), 'data-from': String(r.from), 'data-until': String(r.until), 'data-messages': String(r.messages) },
        same: r.messages === 0,
        bars: { before: r.from, after: r.until, scale: shared(v.partitions.map((x) => x.until)), range: true },
        r,
      }))}
      before={replayFrom}
      after={replayUntil}
      sides={[t('replay.col.from'), t('replay.col.until')]}
      testid="plan-replay"
    />
  {/if}
  {#if v.partitions.length > ROWS}<p class="muted more">{t('action.moves.others', { n: num(v.partitions.length - ROWS) })}</p>{/if}
{:else if kind === 'topic.delete'}
  <dl data-testid="plan-delete">
    <dt>{t('col.partitions')}</dt><dd>{num(was.partitions)}</dd>
    <dt>{t('action.delete.size')}</dt><dd>{bytes(was.bytes)}</dd>
    <dt>{t('action.delete.readers')}</dt><dd>{was.readers?.length ? was.readers.join(', ') : t('action.delete.noReader')}</dd>
  </dl>
{:else if kind === 'message.produce' && Array.isArray((after as ProducedPreview | undefined)?.messages)}
  <ProducePreview {cluster} after={after as ProducedPreview} {blockers} />
{:else if kind === 'message.produce'}
  {#if encoded.length}
    <table class="data dense" data-testid="plan-produce-schemas">
      <thead>
        <tr><th></th>{#each encoded as e (e.side)}<th>{tk(`messages.${e.side}`)}</th>{/each}</tr>
      </thead>
      <tbody>
        <tr><td>{t('action.produce.schema.subject')}</td>{#each encoded as e (e.side)}<td class="mono" data-testid={`plan-schema-subject-${e.side}`}>{e.subject} · v{e.version}</td>{/each}</tr>
        <tr><td>{t('action.produce.schema.id')}</td>{#each encoded as e (e.side)}<td class="mono" data-testid={`plan-schema-id-${e.side}`}>{e.id}</td>{/each}</tr>
        <tr><td>{t('action.produce.schema.format')}</td>{#each encoded as e (e.side)}<td data-testid={`plan-schema-format-${e.side}`}>{tk(`schemas.type.${e.type}`, {}, e.type)}{e.message ? ` · ${e.message}` : ''}</td>{/each}</tr>
        <tr><td>{t('action.produce.schema.size')}</td>{#each encoded as e (e.side)}<td class="mono" data-testid={`plan-schema-size-${e.side}`}>{e.size === undefined ? '' : bytes(e.size)} <span class="muted">({t('action.produce.schema.header', { n: HEADER })})</span></td>{/each}</tr>
      </tbody>
    </table>
  {/if}
  <dl data-testid="plan-produce">
    <dt>{t('messages.key')}</dt><dd class="mono">{will.key || t('action.produce.noKey')}</dd>
    {#if !will.value_schema}<dt>{t('action.produce.size')}</dt><dd data-testid="plan-produce-size">{will.sizes_rounded ? `≤ ${bytes(will.bytes ?? 0)}` : bytes(will.size ?? 0)}</dd>{/if}
    {#if will.content_withheld}<dt></dt><dd class="muted" data-testid="plan-produce-withheld">{t('action.produce.withheld')}</dd>{/if}
    {#if will.sha256}<dt>{t('action.produce.sha')}</dt><dd class="mono sha" data-testid="plan-produce-sha">{will.sha256}</dd>{/if}
    <dt>{t('messages.partition')}</dt><dd>{result ? `${result.partition} · offset ${num(result.offset)}` : will.partition === undefined || will.partition < 0 ? t('action.produce.auto') : will.partition}</dd>
  </dl>
{:else if kind === 'offsets.transfer' && after}
  {@const v = after as TransferView}
  <p class="said" data-testid="plan-transfer-said">
    {t('transfer.said', { target: v.target, topic: v.topic, source: v.source })}
    {t(v.erase ? 'transfer.erases' : 'transfer.keeps', { source: v.source })}
  </p>
  {#if asTable}
    <table class="data dense" data-testid="plan-transfer">
      <thead>
        <tr>
          <th class="num">{t('messages.partition')}</th>
          <th class="num">{t('transfer.source', { group: v.source })}</th>
          <th class="num">{t('transfer.now', { group: v.target })}</th>
          <th class="num">{t('transfer.after', { group: v.target })}</th>
        </tr>
      </thead>
      <tbody>
        {#each v.partitions.slice(0, ROWS) as r (r.partition)}
          <tr data-testid="plan-transfer-row" data-partition={r.partition} data-source={r.source ?? ''} data-target={r.target ?? ''} data-after={r.after ?? ''}>
            <td class="num">{r.partition}</td>
            <td class="num mono">{at(r.source)}</td>
            <td class="num mono">{at(r.target)}</td>
            <td class="num mono strong" class:same={r.after === r.target}>{@render transferAfter({ key: String(r.partition), label: '', r })}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else}
    <PlanBars
      rows={v.partitions.slice(0, ROWS).map((r): TransferRow => ({
        key: String(r.partition),
        label: `${t('messages.partition')} ${r.partition}`,
        note: `${t('transfer.source', { group: v.source })} : ${at(r.source)}`,
        testid: 'plan-transfer-row',
        data: { 'data-partition': String(r.partition), 'data-source': String(r.source ?? ''), 'data-target': String(r.target ?? ''), 'data-after': String(r.after ?? '') },
        same: r.after === r.target,
        bars: { before: r.target, after: r.after, scale: shared([r.source, r.target, r.after]), marker: r.source },
        r,
      }))}
      before={transferNow}
      after={transferAfter}
      markerLegend={t('transfer.source', { group: v.source })}
      testid="plan-transfer"
    />
  {/if}
  {#if v.partitions.length > ROWS}<p class="muted more">{t('action.moves.others', { n: num(v.partitions.length - ROWS) })}</p>{/if}
{:else if past && list.length}
  {@render rows(0, SHORT)}
  {#if list.length > SHORT}
    <details>
      <summary data-testid="plan-changes-more">{t('action.moves.others', { n: num(list.length - SHORT) })}</summary>
      {@render rows(SHORT, ROWS)}
      {#if list.length > ROWS}<p class="muted more">{t('action.moves.others', { n: num(list.length - ROWS) })}</p>{/if}
    </details>
  {/if}
{:else if list.length}
  {#if kind === 'offsets.clean'}
    <p class="losers" data-testid="plan-clean-groups">
      {t('action.clean.losers')} <strong>{losers.slice(0, NAMED).join(', ')}</strong>{losers.length > NAMED ? ` ${tn('issue.others', losers.length - NAMED)}` : ''}
    </p>
  {/if}
  {#if asTable}
    <p class="sum" data-testid="move-summary"><strong>{tn('unit.partitions', list.length)}</strong> <span>· {movesWords(list)}</span></p>
    {@render rows(0, ROWS)}
    {#if list.length > ROWS}<p class="muted more" data-testid="plan-changes-others">{t('action.moves.others', { n: num(list.length - ROWS) })}</p>{/if}
  {:else}<MovePreview {cluster} changes={list} />{/if}
  {#if total && total > list.length}<p class="muted more" data-testid="plan-changes-total">{t('action.moves.others', { n: num(total - list.length) })}</p>{/if}
{/if}

{#snippet rows(from: number, to: number)}
  <table class="data dense" data-testid="plan-changes">
    <tbody>
      {#each list.slice(from, to) as c (`${c.group}/${c.topic}/${c.partition}`)}
        <tr><td class="who">{c.group}</td><td class="who">{c.topic}</td><td class="num">{c.partition}</td><td class="num mono">{end(c.old)} → {end(c.new)}</td></tr>
      {/each}
    </tbody>
  </table>
{/snippet}
{#snippet configBefore(r: MoveRow)}{r.m.before || t('config.empty')}{#if r.m.before && readableText(r.m.before_readable, r.m.key)}{' · '}{readableText(r.m.before_readable, r.m.key)}{/if}{/snippet}
{#snippet configAfter(r: MoveRow)}
  {@const m = r.m}
  {#if m.after !== null}
    {m.after}{#if readableText(m.after_readable, m.key)}{' · '}{readableText(m.after_readable, m.key)}{/if}
  {:else if m.becomes}
    {m.becomes.value}{#if readableText(m.becomes.readable, m.becomes.key)}{' · '}{readableText(m.becomes.readable, m.becomes.key)}{/if}<span class="becomes" data-testid={`plan-config-becomes-${m.key}`}>{becomesWord(m.becomes.source)}</span>
  {:else if m.becomes_unread}
    <span class="becomes" data-testid={`plan-config-unread-${m.key}`}>{t('action.config.becomesUnread')}</span>
  {:else}
    {t('action.config.default')}
  {/if}
{/snippet}
{#snippet transferNow(row: TransferRow)}{at(row.r.target)}{/snippet}
{#snippet transferAfter(row: TransferRow)}{row.r.after === row.r.target ? `${at(row.r.after)} · ${t('transfer.same')}` : at(row.r.after)}{/snippet}
{#snippet replayFrom(row: ReplayRow)}{num(row.r.from)}{/snippet}
{#snippet replayUntil(row: ReplayRow)}{num(row.r.until)}{/snippet}
{#snippet compatBefore(row: CompatRow)}{row.side.before}{/snippet}
{#snippet compatAfter(row: CompatRow)}{row.side.after}{/snippet}
{#snippet sideBefore(row: SideRow)}{row.side.before}{/snippet}
{#snippet sideAfter(row: SideRow)}{row.side.after}{/snippet}
{#snippet registerBefore(row: RegisterRow)}{row.side.before}{/snippet}
{#snippet registerAfter(row: RegisterRow)}{row.side.after}{/snippet}
{#snippet partitionsBefore(_: PlanRow)}{num(was.partitions)}{/snippet}
{#snippet partitionsAfter(_: PlanRow)}{num(will.partitions)}{/snippet}

<style>
  .bulk {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .mv {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    padding: var(--s1) 0;
    border-bottom: 1px solid var(--border);
    font-size: var(--t1);
  }
  .mv.skipped {
    opacity: 0.6;
  }
  /* The monospace face is set smaller by default: under 12 px in a line of this size. */
  .mv .mono,
  .cls .mono {
    font-size: var(--t1);
  }
  .mv .pill {
    padding: 0 var(--s2);
    border: 1px solid var(--accent);
    border-radius: 999px;
    font-family: var(--mono);
    overflow-wrap: anywhere;
  }
  .mv .pill.mute {
    border-color: var(--border-strong);
    color: var(--muted);
  }
  .mv .arrow {
    color: var(--muted);
  }
  .switch {
    display: flex;
    justify-content: flex-end;
    margin: 0 0 var(--s2);
  }
  .cls {
    display: grid;
    grid-template-columns: max-content minmax(6rem, 16rem) max-content;
    align-items: center;
    gap: var(--s1) var(--s2);
    margin: var(--s1) 0 var(--s1);
    font-size: var(--t1);
  }
  .cls .sb {
    display: block;
    height: 0.55rem;
  }
  .cls .sb i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
  }
  .dense :global(th),
  .dense :global(td) {
    padding: 0 var(--s2);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .becomes {
    margin-left: var(--s1);
    padding: 0 var(--s1);
    border-radius: var(--r1);
    background: var(--layer);
    color: var(--muted);
    font-family: var(--font);
    font-size: var(--t1);
    font-weight: 400;
  }
  .strong {
    font-weight: 600;
  }
  .who {
    max-width: 16rem;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  summary {
    cursor: pointer;
    font-size: var(--t1);
    color: var(--muted);
  }
  .big {
    margin: 0 0;
    font-size: var(--t3);
    font-variant-numeric: tabular-nums;
  }
  dl {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: 0 var(--s3);
    margin: 0;
    font-size: var(--t1);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    font-weight: 500;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .sha {
    font-size: var(--t1);
    font-weight: 400;
  }
  .sum {
    margin: 0 0 var(--s1);
    font-variant-numeric: tabular-nums;
  }
  .more {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  .setting {
    display: inline-block;
    margin-right: var(--s3);
  }
  .losers,
  .said {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .same {
    font-weight: 400;
    color: var(--muted);
  }
  .kind {
    padding: 0 var(--s2);
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: var(--t1);
  }
  .kind.added {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  .kind.changed {
    color: var(--warn-ink);
    border-color: var(--warn);
  }
  .kind.removed {
    color: var(--bad-ink);
    border-color: var(--bad);
  }
</style>
