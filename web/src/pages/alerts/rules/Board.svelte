<script lang="ts">
  // Alerts › Rules: what rings, what is near to ring, and what really watches? The figures, the drawing, and beside it what to do.
  import { thrNum } from '../../../lib/ruleSave';
  import { untrack, type Snippet } from 'svelte';
  import Card from '../../../components/frame/Card.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import { duration, num, shortCount, shortDate } from '../../../lib/format';
  import { hour } from '../../../lib/groupSay';
  import { t, tk, tn, type Key } from '../../../lib/i18n';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { ratio } from '../../../lib/metrics';
  import { ruleUnitValue, signedPercent } from '../../../lib/rules';
  import type { Etat } from '../../../lib/frame.svelte';
  import type { rulesData } from './data.svelte';
  import { families } from './families';
  import Families from './Families.svelte';
  import Lanes from './Lanes.svelte';
  import Swarm from './Swarm.svelte';
  import { swarm } from './swarm';
  import { lanes, trimDuration, type LaneWords } from './lanes';
  import { readAddress } from './address';
  import Detail from './Detail.svelte';
  import FamilyDetail from './FamilyDetail.svelte';
  import RuleSaved from '../../../components/rules/RuleSaved.svelte';
  import { clusters } from '../../../lib/clusters.svelte';
  import { failureWords, readAlerts, writeAlerts, type Outcome } from '../../../lib/ruleSave';
  import { reached, stands, switched, targetOf, type Target } from './switching';
  import Toggle from './Toggle.svelte';
  import type { Chosen } from './address';
  import { todo, topline } from './top';

  let {
    cluster,
    data,
    etat = $bindable(),
    column = $bindable<Snippet | undefined>(),
  }: {
    cluster: string;
    data: ReturnType<typeof rulesData>;
    /** The state of the rules and « Que faire ? », given to the screen. */
    etat?: Etat;
    /** What the column on the right shows of the rules; drawn by the page that holds the frame. */
    column?: Snippet;
  } = $props();

  const view = $derived(data.view);

  // A date of today is said by its hour alone.
  const day = (ms: number) => (shortDate(ms) === shortDate(Date.now()) ? hour(ms / 1000) : t('rboard.day', { d: shortDate(ms), h: hour(ms / 1000) }));
  // A rule says its unit; a measure of an object may give a time in seconds, a share or a count.
  const span = (ms: number) => trimDuration(duration(ms));
  const value = (unit: string, v: number) => (unit === 's' || unit === 'seconds' ? span(v * 1000) : unit === 'count' || unit === 'partitions' || unit === 'messages' ? num(v) : ruleUnitValue(unit, v));
  // A shipped threshold has no name of a kind of alert: it is called by its title, which says its limit.
  const name = (kind: string) => {
    const thr = view?.thresholds.find((r) => r.name === kind);
    return thr ? t(`rules.thr.${kind}.title` as Key, { n: thrNum(thr.unit, thr.value) }) : tk(`gsettings.rule.${kind}`, {}, tk(`alerts.kind.${kind}`, {}, kind));
  };

  const words: LaneWords = { t, tn, day, hour: (ms) => hour(ms / 1000), value, duration: span, short: shortCount, signed: signedPercent, name };

  const top = $derived(topline({ view, words }));
  const act = $derived(view ? todo({ view, words, name }) : null);
  const rows = $derived(view ? lanes(view, data.readAt, words) : null);
  const q = $derived(readAddress(router.query).q);
  const crowd = $derived(view && rows ? swarm(rows.mine, view, q) : null);
  // Without a choice, the first line drawn is the one said on the right.
  const chosen = $derived(readAddress(router.query).lu ?? (rows ? ([...rows.mine, ...rows.shipped][0]?.lu ?? null) : null));
  const object = $derived(chosen && chosen.kind !== 'family' ? chosen : null);
  const family = $derived(chosen?.kind === 'family' ? chosen.name : null);
  // A crowd draws only those that ring, as the filter leaves them: the chosen rule may have no lane.
  const onDrawing = $derived(!!rows && !!object && [...(crowd ? crowd.ringing : rows.mine), ...rows.shipped].some((r) => r.lu.kind === object.kind && r.lu.name === object.name));
  $effect(() => {
    column = object || family || asking || outcome ? side : undefined;
    return () => (column = undefined);
  });
  const byFamily = $derived(view ? families(view, ratio) : []);

  // The switch writes for the environment: a cut names the clusters it reaches and asks first.
  const env = $derived(view?.environment || 'undeclared');
  const envName = $derived(tk(`home.environment.${env === 'undeclared' ? 'none' : env}`, {}, env));
  let asking = $state<{ target: Target; said: string; names: string[]; cluster: string; env: string } | null>(null);
  let outcome = $state<Outcome | null>(null);
  let boot = $state(false);
  let busy = $state(false);
  // Another cluster starts from nothing.
  $effect.pre(() => {
    void cluster;
    untrack(() => {
      asking = null;
      outcome = null;
      boot = false;
    });
  });
  const locked = (target: Target) => (!view?.can_write ? t('rboard.sw.reader') : target.cuttable ? undefined : t('rules.panel.fixed'));

  async function write(target: Target, on: boolean, at = { cluster, env }) {
    if (!view || busy || !stands(at, cluster, env)) return;
    // Read before waiting: the screen may be on another cluster by then.
    const excluded = view.shipped.filter((r) => r.excluded).map((r) => r.kind);
    busy = true;
    asking = null;
    outcome = null;
    boot = false;
    try {
      const doc = await readAlerts();
      const next = switched(doc.value, target, on, at.env, excluded);
      const got = await writeAlerts(doc, next, t(on ? 'rboard.sw.commentOn' : 'rboard.sw.commentOff', { name: target.name, env: at.env }));
      if (!stands(at, cluster, env)) return;
      outcome = got;
      boot = on && target.excluded && got.kind === 'saved';
    } catch (e) {
      if (stands(at, cluster, env)) outcome = { kind: 'error', why: failureWords(e) };
    } finally {
      busy = false;
      data.retry();
    }
  }
  function flip(lu: Chosen) {
    const target = view && targetOf(view, lu);
    if (!target || locked(target)) return;
    if (!target.on) return void write(target, true);
    outcome = null;
    const said = lu.kind === 'rule' ? target.name : name(target.name);
    asking = { target, said, cluster, env, names: reached(clusters.list, env, target.clusters).map((c) => c.name || c.id) };
  }
  // Every rule that has a switch, by the id of its line.
  const switches = $derived(
    new Map(
      (view ? [...(view.items ?? []).map((r): Chosen => ({ kind: 'rule', name: r.name })), ...[...view.shipped.map((r) => r.kind), ...view.thresholds.map((r) => r.name)].map((n): Chosen => ({ kind: 'shipped', name: n }))] : []).map((lu) => {
        const target = targetOf(view!, lu)!;
        return [`${lu.kind}:${lu.name}`, { on: target.on, locked: locked(target), flip: () => flip(lu) }];
      }),
    ),
  );

  $effect(() => {
    const { niveau, nom } = top.verdict;
    const channels = act?.channel ? { href: href(`/c/${enc(cluster)}/alerts`, { view: 'channels' }) } : {};
    // A sentence that names an object is written by `suite`, which sets the name apart.
    const advice = act?.name ? { texte: '', suite: advised } : { texte: act?.text ?? '', texteTestid: 'rules-todo', ...channels };
    etat = act ? { niveau: niveau === 'note' ? 'mute' : niveau, texte: nom, conseils: [advice] } : undefined;
    return () => (etat = undefined);
  });
</script>

{#snippet advised()}
  <span data-testid="rules-todo">{#if act?.name}{@const [before, ...after] = act.text.split(act.name)}{before}<b>{act.name}</b>{after.join(act.name)}{/if}</span>
{/snippet}

{#snippet end(kind: string)}
  {@const s = switches.get(`shipped:${kind}`)}
  {#if s}<svg width="30" height="18"><Toggle on={s.on} locked={s.locked} name={name(kind)} onflip={s.flip} /></svg>{/if}
{/snippet}

{#snippet side()}
  {#if asking && stands(asking, cluster, env)}
    <div class="ask" role="alertdialog" data-testid="rules-cut-ask">
      <p><b>{tn('rboard.cut.ask', asking.names.length, { x: asking.said, env: envName })}</b></p>
      <p title={asking.names.join(', ')}>{asking.names.slice(0, 6).join(', ')}{asking.names.length > 6 ? ` ${tn('rboard.cut.more', asking.names.length - 6)}` : ''}</p>
      <p>
        <button type="button" disabled={busy} data-testid="rules-cut-yes" onclick={() => asking && write(asking.target, false, asking)}>{t('rboard.cut.yes')}</button>
        <button type="button" data-testid="rules-cut-no" onclick={() => (asking = null)}>{t('rboard.cut.no')}</button>
      </p>
    </div>
  {/if}
  {#if outcome}<RuleSaved {outcome} />{/if}
  {#if boot}<p data-testid="rules-cut-boot">{t('rboard.cut.boot')}</p>{/if}
  {#if view && object}
    <Detail {cluster} {view} chosen={object} {onDrawing} now={data.readAt} {words} onactivate={() => flip(object)} onsaved={data.retry} />
  {:else if view && family}
    <FamilyDetail {cluster} {view} {family} {words} onpick={(kind) => router.set({ lu: `shipped:${kind}` }, false)} {end} />
  {/if}
{/snippet}

<div class="board" data-testid="rules-board">
  <Indicators testid="rules-top" verdict={top.verdict} items={top.items} />
  {#if data.failure && view}
    <p class="failed" role="alert">{t('rboard.failed', { why: data.failure })} <button type="button" onclick={data.retry}>{t('rboard.retry')}</button></p>
  {/if}
  {#if rows}
    <Lanes {switches} oncreate={view?.can_write ? () => router.set({ new: 1 }) : undefined} env={envName} crowd={!!crowd} hidden={!!crowd?.rings && !crowd.ringing.length} mine={crowd ? crowd.ringing : rows.mine} shipped={rows.shipped} {chosen} onpick={(lu) => router.set({ lu: `${lu.kind}:${lu.name}` }, false)} marks={byFamily.flatMap((f) => f.squares.map((s) => s.tone))}>
      {#snippet below()}
        {#if crowd}
          <p class="filter"><input type="search" value={q} placeholder={t('rboard.swarm.filter')} aria-label={t('rboard.swarm.filter')} data-testid="rules-filter" oninput={(e) => router.set({ q: e.currentTarget.value || null }, true)} /></p>
          <Swarm said={crowd} {chosen} onpick={(lu) => router.set({ lu: `${lu.kind}:${lu.name}` }, false)} />
        {/if}
        <Families families={byFamily} chosen={chosen?.kind === 'family' ? chosen.name : null} {name} onpick={(id) => router.set({ lu: `family:${id}` }, false)} />
      {/snippet}
    </Lanes>
  {:else}
    <Card testid="rules-card">
      {#if data.failure}
        <Empty testid="rules-unread" picto="bell" phrase={t('rboard.failed', { why: data.failure })} action={{ texte: t('rboard.retry'), testid: 'rules-retry', onclick: data.retry }} />
      {:else}
        <Empty testid="rules-reading" phrase={t('rboard.read')} />
      {/if}
    </Card>
  {/if}
</div>

<style>
  .board {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    margin-bottom: var(--s3);
  }
  /* A window that holds the screen: the card takes what is left and scrolls, its legend in sight. */
  @media (min-width: 1101px) and (min-height: 700px) {
    .board {
      min-height: 0;
      margin-bottom: 0;
    }
    .board > :global(.carte) {
      flex: 0 1 auto;
    }
    .board > :global(:not(.carte)) {
      flex: none;
    }
  }
  .ask {
    margin-bottom: var(--s3);
    padding: var(--s2);
    border: 1px solid var(--warn);
    border-radius: var(--r2);
  }
  .filter {
    margin: var(--s2) var(--s3) 0;
    text-align: right;
  }
  .failed {
    color: var(--bad-ink);
  }
</style>
