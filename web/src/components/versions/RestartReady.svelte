<script lang="ts">
  // « Prêt à redémarrer ? » (figures 3a to 3e): the answer for a broker, a machine or a rack, read from the last collection, drawn on
  // the cluster. One verdict, in words and in colour, the numbers that justify it as blocks, the brokers studied lit on the drawing.
  import { untrack } from 'svelte';
  import { api, type ClusterMap, type ReadyVerdict, type RestartReady } from '../../lib/api';
  import { closed } from '../../lib/actions';
  import { timeOfDay } from '../../lib/format';
  import { t, tk, tn, tnk, type Key, type PluralKey } from '../../lib/i18n';
  import { quorumSubKey } from '../../lib/versionsPure';
  import { Poll } from '../../lib/poll.svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import PlacementAction from '../PlacementAction.svelte';

  type Unit = { broker: number } | { machine: string } | { rack: string };
  type Scope = 'broker' | 'machine' | 'rack';
  let { cluster, unit, past = false, focus = true, onaway, onclose }: { cluster: string; unit: Unit; /** The page is read at a date: the answer is not given, nothing is read, nothing is offered. */ past?: boolean; /** Takes the focus when true, at the mount and at each new true value (a counter counts); the callers of the map and of the operations pass nothing. */ focus?: boolean | number; onaway?: (brokers: number[] | null) => void; onclose?: () => void } = $props();
  // The answer is for everyone; the removal of the leaders only for who may act, today.
  const canAway = $derived(!past && closed(cluster, undefined) === null);

  // Opened by a click, the answer takes the focus (and the screen): on a big cluster it is far from the button.
  let root = $state<HTMLElement>();
  $effect(() => {
    if (focus) untrack(() => root?.focus());
  });

  // Without a handler of its own (the map, the unit of an operation), the removal of the leaders opens under the answer.
  let awayOpen = $state<number[] | null>(null);
  const start = untrack(() => unit);
  let scope = $state<Scope>('broker' in start ? 'broker' : 'machine' in start ? 'machine' : 'rack');
  let map = $state.raw<ClusterMap | null>(null);
  $effect(() => {
    if (past) return;
    const ctrl = new AbortController();
    api
      .map(cluster, undefined, ctrl.signal)
      .then((m) => (map = m))
      .catch(() => {});
    return () => ctrl.abort();
  });
  const flat = $derived((map?.racks ?? []).flatMap((r) => r.machines.map((m) => ({ rack: r.name, m }))));
  // The machine and the rack of the start, once the map says them.
  const origin = $derived.by((): { broker?: number; machine?: string; rack?: string } => {
    if ('broker' in start) {
      const f = flat.find((x) => x.m.brokers.some((b) => b.id === start.broker));
      return { broker: start.broker, machine: f?.m.name, rack: f?.rack };
    }
    if ('machine' in start) return { machine: start.machine, rack: flat.find((x) => x.m.name === start.machine)?.rack };
    return { rack: start.rack };
  });
  const query = $derived(scope === 'broker' ? { broker: String(origin.broker ?? '') } : scope === 'machine' ? { machine: origin.machine ?? '' } : { rack: origin.rack ?? '' });
  const key = $derived(`${cluster}|${JSON.stringify(query)}`);
  const choices = $derived<Choice<Scope>[]>([
    { value: 'broker', text: t('ready.scope.broker'), off: origin.broker === undefined, why: t('ready.scope.why') },
    { value: 'machine', text: t('ready.scope.machine'), off: !origin.machine, why: t('ready.scope.waits') },
    { value: 'rack', text: t('ready.scope.rack'), off: !origin.rack, why: origin.machine || origin.rack === undefined ? t('ready.scope.norack') : t('ready.scope.waits') },
  ]);

  const poll = new Poll();
  let read = $state.raw<{ key: string; r: RestartReady } | null>(null);
  let failed = $state('');
  // The last reading of the drawing failed: what is drawn is the one of before, said by dashes under the new verdict.
  let mapFailed = $state(false);
  $effect(() => {
    if (past) {
      // The page is read at a date: the last reading of the present is not kept, so that the return to the present shows no verdict (and no button) before a fresh one.
      untrack(() => [read, failed] = [null, '']);
      return;
    }
    const k = key;
    const q = untrack(() => query);
    if (!Object.values(q)[0]) return;
    untrack(() =>
      poll.start(async (signal) => {
        try {
          const r = await api.restartReady(cluster, q as { broker: string }, signal);
          // The drawing is read with the answer: a broker fallen since is not drawn whole.
          const m = await api.map(cluster, undefined, signal).catch(() => null);
          if (!signal.aborted) [read, failed] = [{ key: k, r }, ''];
          if (!signal.aborted) [map, mapFailed] = [m ?? map, !m];
        } catch (e) {
          if (!signal.aborted) failed = e instanceof Error ? e.message : '';
          throw e;
        }
      }, true, 30_000),
    );
    return () => poll.stop();
  });
  const now = $derived(read && read.key === key ? read.r : null);

  const studied = $derived(new Set(now?.brokers ?? []));
  const unitName = $derived.by(() => {
    if (!now) return '';
    if (scope === 'broker') return t('ready.unit.broker', { id: now.brokers[0] ?? '' });
    const ids = [...now.brokers].sort((a, b) => a - b);
    // « 1 to 4 » only for brokers that follow one another; otherwise they are all said (1, 5, 9).
    const run = ids.length > 2 && ids[ids.length - 1]! - ids[0]! + 1 === ids.length;
    const span = run ? t('ready.unit.span', { first: ids[0]!, last: ids[ids.length - 1]! }) : ids.join(', ');
    return scope === 'machine' ? t('ready.unit.machine', { name: origin.machine ?? '', ids: span }) : t('ready.unit.rack', { name: origin.rack ?? '', ids: span });
  });
  const c = $derived(now?.ready.counts ?? {});
  // A reading that fails after a first one says nothing more: the last answer is not kept.
  const verdict = $derived<ReadyVerdict | null>(failed ? 'unknown' : (now?.ready.verdict ?? null));
  const unknownNow = $derived(verdict === 'unknown');
  const COUNTED = ['hopeless', 'offline', 'under_min', 'out_of_isr', 'reassigning', 'already', 'acks_all_refused', 'at_mercy'] as const;
  /** What justifies the verdict: a number with its label, or a fact without a number. */
  const facts = $derived(
    (now?.ready.reasons ?? []).map((code) => {
      const n = (COUNTED as readonly string[]).includes(code) ? ((c as Record<string, number | undefined>)[code] ?? 0) : null;
      const said = n !== null ? tnk(`ready.r.${code}`, n) : tk(`ready.r.${code}`, {}, '');
      return { code, n, text: said || t('ready.r.unknown'), technical: said ? '' : code };
    }),
  );
  // One copy left in sync is said before the refused writes: it is neither ready nor safe.
  const mercy = $derived(verdict === 'yes_but' ? ((c as Record<string, number | undefined>).at_mercy ?? 0) : 0);
  // The partitions hold, controllers run nobody knows where: a yes on one condition, which is said.
  const blind = $derived(verdict === 'yes_but' && !mercy && !(c.acks_all_refused ?? 0) && !!now?.ready.reasons?.includes('quorum_unplaced'));
  const leading = $derived((c.leaders ?? 0) > 0 && verdict !== 'no' && verdict !== 'unknown');
  // The removal of the leaders is offered for this answer only: another scope, another verdict or a page at a date close the form.
  const offeredAway = $derived(leading && verdict !== 'wait' && canAway);
  $effect(() => {
    // The answer of another scope is not read yet: `now` is null, so the removal is not offered and the form closes.
    offeredAway;
    untrack(() => {
      awayOpen = null;
      onaway?.(null);
    });
  });
  const sub = $derived(verdict === 'yes' ? t(quorumSubKey(now?.ready.quorum) as Key) : mercy ? t('ready.sub.mercy') : blind ? t('ready.sub.blind') : verdict === 'yes_but' ? t('ready.sub.yes_but') : verdict === 'wait' ? t('ready.sub.wait') : verdict === 'no' ? ((c.hopeless ?? 0) > 0 ? t('ready.sub.no') : t('ready.sub.no_quorum')) : t('ready.sub.unknown'));
</script>

<section class="ready" bind:this={root} tabindex="-1" aria-label={t('ready.title')} data-testid="restart-ready" data-verdict={verdict ?? ''} data-scope={scope}>
  <header>
    <h3>{t('ready.title')}</h3>
    {#if !past}<Blocks label={t('ready.scope')} choices={choices} value={scope} onchange={(v) => (scope = v)} name="ready-scope" />{/if}
    {#if onclose}<button type="button" class="x" onclick={onclose} aria-label={t('common.close')} data-testid="restart-ready-close">×</button>{/if}
  </header>

  {#if past}
    <p class="muted" data-testid="restart-ready-past">{t('ready.past')}</p>
  {:else if failed && now}
    <div class="verdict unknown" role="status" data-testid="restart-ready-failed">
      <span class="word" data-testid="restart-ready-verdict">{t('ready.word.unknown')}</span>
      <div><p class="line"><b>{t('ready.failed')}</b></p></div>
    </div>
  {:else if now && verdict}
    <div class="verdict {verdict}" role="status">
      <span class="word" data-testid="restart-ready-verdict">{mercy ? t('ready.word.mercy') : blind ? t('ready.word.blind') : t(`ready.word.${verdict}` as Key)}</span>
      <div>
        <p class="line"><b>{mercy ? tn('ready.line.mercy' as PluralKey, mercy) : blind ? t('ready.line.blind', { unit: unitName }) : verdict === 'yes_but' ? tn('ready.line.yes_but' as PluralKey, c.acks_all_refused ?? 0, { topics: tn('ready.n.topics' as PluralKey, c.acks_all_topics ?? 0) }) : t(`ready.line.${verdict}` as Key, { unit: unitName })}</b></p>
        <p class="sub">{sub}</p>
        {#if leading}
          <p class="sub" data-testid="restart-ready-leaders">{tn('ready.leaders' as PluralKey, now.brokers.length, { parts: tn('ready.n.partitions' as PluralKey, c.leaders ?? 0), groups: tn('ready.n.groups' as PluralKey, c.group_coordinators ?? 0), txn: tn('ready.n.txn' as PluralKey, c.txn_coordinators ?? 0) })}</p>
          {#if offeredAway}<button type="button" class="act" onclick={() => (onaway ? onaway(now.brokers) : (awayOpen = now.brokers))} data-testid="restart-ready-away">{t('ready.away')}</button>{/if}
        {/if}
      </div>
    </div>
    {#if facts.length}
      <div class="facts" data-testid="restart-ready-facts">
        {#each facts as f (f.code)}
          <div class="fact" data-fact={f.code}>
            {#if f.n !== null}<b>{f.n}</b>{/if}
            <span>{f.text}</span>{#if f.technical}<code class="tech" data-testid="restart-ready-fact-code">{f.technical}</code>{/if}
          </div>
        {/each}
      </div>
    {/if}
    {#if (c.partitions ?? 0) > 0}<p class="small muted" data-testid="restart-ready-scope">{tn('ready.scope.count' as PluralKey, c.partitions ?? 0)}</p>{/if}
  {:else if failed}
    <p class="muted" data-testid="restart-ready-failed">{t('ready.failed')}</p>
  {:else}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}
  {#if now}
    <div class="hosts" data-testid="restart-ready-map" data-stale={mapFailed}>
      {#each map?.racks ?? [] as rack (rack.name)}
        {#each rack.machines as m (m.name)}
          <div class="host">
            <header class="hh"><b>{m.name}</b>{#if rack.name}<span class="muted small">{rack.name}</span>{/if}</header>
            <div class="cells">
              {#each m.brokers as b (b.id)}
                <span class="cell" class:study={studied.has(b.id)} class:lost={b.lost} class:late={!b.lost && b.out_of_isr > 0} class:unk={(unknownNow && !b.lost) || mapFailed} data-broker={b.id} data-study={studied.has(b.id)}>
                  <span class="id">{b.id}</span>
                  <span class="v">{b.lost ? t('versions.stopped') : b.out_of_isr > 0 ? t('ready.late', { n: b.out_of_isr }) : ''}</span>
                </span>
              {/each}
            </div>
          </div>
        {/each}
      {/each}
    </div>
    <p class="legend small muted">
      <span><i class="sw ok"></i>{t('ready.legend.ok')}</span>
      <span><i class="sw late"></i>{t('ready.legend.late')}</span>
      <span><i class="sw lost"></i>{t('ready.legend.lost')}</span>
      <span><i class="sw study"></i>{t('ready.legend.study')}</span>
      <span class="at">{t('ready.at', { at: timeOfDay(now.at) })}</span>
    </p>
  {/if}
  {#if awayOpen}
    {#key awayOpen.join()}<PlacementAction {cluster} kind="leaders" away={awayOpen} onclose={() => (awayOpen = null)} />{/key}
  {/if}
</section>

<style>
  .tech {
    margin-left: var(--s1);
    font-size: var(--t1);
    color: var(--muted, inherit);
  }
  .ready {
    outline: none;
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    margin: var(--s2) 0;
    padding: var(--s3) var(--s4);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--panel);
  }
  header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s4);
  }
  h3 {
    margin: 0;
    font-size: var(--t3);
  }
  .x {
    margin-left: auto;
    border: none;
    background: none;
    box-shadow: none;
    font-size: var(--t4);
    line-height: 1;
  }
  .verdict {
    display: flex;
    gap: var(--s4);
    align-items: center;
    padding: var(--s3) var(--s4);
    border-radius: var(--r1);
    border: 1px solid var(--border);
  }
  .verdict.yes {
    border-color: var(--ok);
    background: color-mix(in srgb, var(--ok) 10%, var(--panel));
  }
  .verdict.yes_but,
  .verdict.wait,
  .verdict.unknown {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 10%, var(--panel));
  }
  .verdict.no {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 10%, var(--panel));
  }
  .verdict.unknown {
    border-style: dashed;
  }
  .word {
    font-size: var(--t5);
    font-weight: 700;
    min-width: 7rem;
  }
  .yes .word {
    color: var(--ok-ink);
  }
  .yes_but .word,
  .wait .word,
  .unknown .word {
    color: var(--warn-ink);
  }
  .no .word {
    color: var(--bad-ink);
  }
  .line,
  .sub {
    margin: 0 0 var(--s1);
  }
  .sub {
    font-size: var(--t1);
    color: var(--muted);
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .fact {
    display: flex;
    align-items: baseline;
    gap: var(--s2);
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    font-size: var(--t1);
  }
  .fact b {
    font-size: var(--t3);
  }
  .hosts {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(14rem, 1fr));
    gap: var(--s2);
  }
  .host {
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  .hh {
    margin-bottom: var(--s1);
    gap: var(--s2);
  }
  .cells {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: var(--s1);
  }
  .cell {
    display: flex;
    flex-direction: column;
    align-items: center;
    min-height: 2.5rem;
    padding: var(--s1) var(--s1);
    border: 1px solid var(--ok);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--ok) 14%, var(--panel));
    font-size: var(--t1);
  }
  .cell .id {
    font-weight: 600;
    font-size: var(--t1);
  }
  .cell.late {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 22%, var(--panel));
  }
  .cell.unk {
    border-style: dashed;
    border-color: var(--warn);
    background: var(--panel);
  }
  .cell.lost {
    border-color: var(--role-out);
    background: var(--role-out-pattern);
    color: var(--surface);
  }
  .cell.study {
    outline: 3px solid var(--accent);
    outline-offset: 1px;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: 0;
  }
  .legend .at {
    margin-left: auto;
  }
  .sw {
    display: inline-block;
    width: 0.8rem;
    height: 0.8rem;
    margin-right: var(--s1);
    border-radius: var(--r1);
    border: 1px solid var(--ok);
    background: color-mix(in srgb, var(--ok) 14%, var(--panel));
    vertical-align: -0.1rem;
  }
  .sw.late {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 22%, var(--panel));
  }
  .sw.lost {
    border-color: var(--role-out);
    background: var(--role-out-pattern);
  }
  .sw.study {
    border: 2px solid var(--accent);
    background: none;
  }
  p {
    margin: 0;
  }
</style>
