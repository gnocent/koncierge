<script lang="ts">
  // Consumer group › Settings: who can read, and what will warn me? The axis « Alertes » puts what rings on the beginning of the lag, then what
  // watches with the measure that keeps it calm, then what is cut here. Each source is read by itself: one that fails leaves the others.
  import { untrack, type Snippet } from 'svelte';
  import AclForm from '../../../components/AclForm.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Pending from '../Pending.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import SecurityState from '../../../components/SecurityState.svelte';
  import { api, type ClusterRulesView } from '../../../lib/api';
  import type { CurvePoint } from '../../../lib/api/flow';
  import type { SecurityAccess } from '../../../lib/api/security';
  import { clusters } from '../../../lib/clusters.svelte';
  import { ruleLines } from '../../../lib/clusterRules.svelte';
  import { dateTime } from '../../../lib/format';
  import { story } from '../../../lib/groupDay';
  import { readPeriod } from '../../../lib/groupRead';
  import { about, hour } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { Poll } from '../../../lib/poll.svelte';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { failureWords } from '../../../lib/ruleSave';
  import { risesOf } from '../activity/frame';
  import type { TabProps } from '../tabs';
  import { access } from './access';
  import Curve from './Curve.svelte';
  import Detail from './Detail.svelte';
  import RuleSign from './Sign.svelte';
  import Ring from './Ring.svelte';
  import Rights from './Rights.svelte';
  import Sooner from './Sooner.svelte';
  import { toplineAccess, toplineAlerts } from './top';
  import { watch, type WatchFacts } from './watch';
  import Watch from './Watch.svelte';

  let { cluster, name, base, keep, at, win, group, data, critique, droite = $bindable() }: TabProps = $props();

  const axis = $derived(router.query.get('axe') === 'access' || router.query.get('shape') === 'table' ? 'access' : 'alerts');
  const model = $derived(data.model);

  let view = $state.raw<ClusterRulesView | null>(null);
  let failure = $state('');
  let commits = $state.raw<CurvePoint[] | null>(null);
  let startedAt = $state<number | undefined>();
  let holdMs = $state<number | undefined>();
  let rights = $state.raw<SecurityAccess | null>(null);
  const rulesPoll = new Poll();
  const commitsPoll = new Poll();
  const healthPoll = new Poll();
  const alertsPoll = new Poll();
  const accessPoll = new Poll();

  /** Reads with `poll` while the tab is shown; what was read before is forgotten. */
  function read<T>(poll: Poll, ask: (s: AbortSignal) => Promise<T>, keepIt: (v: T | null) => void, every?: number) {
    untrack(() => {
      keepIt(null);
      poll.reset();
      poll.start(async (signal) => {
        const got = await ask(signal);
        if (!signal.aborted) keepIt(got);
      }, true, every);
    });
    return () => poll.stop();
  }

  $effect(() => {
    const [c, g, past] = [cluster, name, at !== undefined];
    if (past) return;
    return read(rulesPoll, (s) => api.rulesView(c, g, s).catch((e) => {
      failure = failureWords(e);
      throw e;
    }), (v) => {
      view = v;
      failure = '';
    });
  });
  $effect(() => {
    const [c, g, w, d] = [cluster, name, win, at];
    if (d !== undefined) return;
    return read(commitsPoll, (s) => {
      const p = readPeriod(w, Date.now());
      return api.curve(c, 'group_commits', g, p.from, p.to, undefined, s);
    }, (v) => (commits = v));
  });
  $effect(() => read(healthPoll, (s) => api.konciergeHealth(s), (v) => (startedAt = v?.started_at)));
  $effect(() => {
    const c = cluster;
    return read(alertsPoll, (s) => api.alerts(c, s), (v) => (holdMs = v?.min_duration_ms));
  });
  // The security has no history: live, even at a past date.
  $effect(() => {
    const [c, resource] = [cluster, `group:${name}`];
    return read(accessPoll, (s) => api.securityAccess(c, { resource }, s), (v) => (rights = v), 30_000);
  });

  const day = $derived(model ? story(model, data.events) : null);
  const facts = $derived(model && day && view?.coverage && at === undefined ? watch({ view, model, story: day, group, events: data.events, noEvents: data.noEvents, eventsSince: data.eventsSince, commits, startedAt, holdMs, now: model.now }) : null);
  /** A past date: the rules of that moment are not kept, what was not read is. */
  const past = $derived<WatchFacts | null>(
    at !== undefined && model && day
      ? { ringing: [], over: [], watching: [], covered: [], idle: [], unmeasured: [], off: [], created: [], silences: [], wait: null, lastRead: null, proposed: null, began: day.spell && day.spell.until === undefined ? (day.spell.since ?? null) : null }
      : null,
  );
  const who = $derived(access({ access: rights, group: name }));
  const top = $derived(axis === 'access' ? toplineAccess({ facts: who, words: { t, tn } }) : facts ? toplineAlerts({ facts, words: { t, tn } }) : null);
  const rising = $derived(group.summary.catchup?.trend === 'rising' && group.summary.catchup.since !== undefined ? group.summary.catchup.since / 1000 : null);
  const rises = $derived(model && day ? risesOf(model, day, rising) : null);

  // The figures of the alerts lead to the rules, those of the access to the security of the cluster.
  const items = $derived((top?.items ?? []).map((i) => ({ ...i, href: axis === 'access' ? `${base}/security` : rules() })));

  const axes = $derived.by(() => {
    const n = facts?.ringing.length ?? 0, over = facts?.over.length ?? 0;
    const tag = !facts ? undefined : n ? tn('gsettings.tag.ringing', n, { count: n }) : over ? tn('gsettings.tag.over', over, { count: over }) : t('gsettings.tag.quiet');
    const readers = who.accounts.filter((a) => a.ops.Read.state === 'allow' || a.ops.Read.state === 'implied').length;
    return [
      { value: 'alerts', text: t('gsettings.axis.alerts'), tag, testid: 'group-settings-axis-alerts' },
      { value: 'access', text: t('gsettings.axis.access'), tag: who.unread || who.noAcl || (who.truncated && !readers) ? undefined : tn('gsettings.tag.read', readers, { count: who.truncated ? t('gsettings.top.atLeast', { count: readers }) : readers }), testid: 'group-settings-axis-access' },
    ];
  });

  const rules = (extra: Record<string, string | number> = {}) => href(`/c/${enc(cluster)}/alerts`, { view: 'rules', ...extra });
  const third = $derived(!!facts && (facts.created.length > 0 || facts.proposed !== null));
  const loop = $derived(facts && !facts.ringing.length && facts.over[0]?.loop?.often && facts.over[0].loop.hourly.length ? facts.over[0].loop : null);
  const heading = $derived.by(() => {
    if (!model) return '';
    const d = about(model.now - model.since), time = hour(model.since);
    if (loop) return model.cut ? t('gsettings.head.loopFrom', { time }) : t('gsettings.head.loop', { d });
    return model.cut ? t('gsettings.head.lagFrom', { time }) : t('gsettings.head.lag', { d });
  });
  const signs = $derived.by(() => {
    const f = facts ?? past;
    if (!f || !model || loop) return [];
    const all: [boolean, Snippet, string][] = [
      [true, scale, t('gsettings.sign.scale')],
      [(model.total.lost ?? 0) > 0, stuck, t('gsettings.sign.stuck')],
      [!!f.proposed?.drawn, offer, t('gsettings.sign.offer')],
    ];
    return all.filter(([on]) => on).map(([, signe, texte]) => ({ signe, texte }));
  });
  const accessSigns = $derived([
    { signe: allowedSign, texte: t('gsettings.access.allowed') },
    { signe: refusedSign, texte: t('gsettings.access.notAllowed') },
  ]);
  const drawn = $derived(at === undefined && !!model && !!facts && !!view);

  // ── what is chosen: a rule or an account; without a choice, what rings, what is past, what is true though cut; the first account that can read
  let picked = $state<string | null>(null);
  let acting = $state(false);
  let board = $state<HTMLElement>();
  $effect(() => {
    void [cluster, name, axis];
    untrack(() => ((picked = null), (acting = false)));
  });
  const rulesShown = $derived(facts ? [...facts.ringing, ...facts.over.map((o) => o.rule), ...facts.watching, ...facts.covered, ...facts.idle, ...facts.unmeasured, ...facts.off, ...facts.created] : []);
  const chosenRule = $derived(facts ? (rulesShown.find((r) => `r:${r.kind}` === picked) ?? facts.ringing[0] ?? facts.over[0]?.rule ?? facts.off.find((r) => r.true) ?? null) : null);
  const chosenKind = $derived(chosenRule?.kind ?? null);
  const chosenAccount = $derived(who.accounts.find((a) => `a:${a.principal}` === picked) ?? who.accounts.find((a) => a.ops.Read.state === 'allow' || a.ops.Read.state === 'implied') ?? who.accounts[0] ?? null);
  // A second click lets go of the choice.
  const pickRule = (kind: string) => (picked = `r:${kind}`);
  // The filter of another tab narrows this one too: it is said, and taken off here.
  const q = $derived(router.query.get('q')?.trim() ?? '');
  const filters = $derived(q ? [{ id: 'q', texte: `${q} ×`, compte: '', on: true, testid: 'group-settings-zoom-out', bulle: t('crumbs.up', { name: q }) }] : undefined);
  const widen = () => router.set({ q: null }, false);
  function escape(e: KeyboardEvent) {
    if (e.key === 'Escape' && !e.defaultPrevented) picked = null;
  }
  const detailed = $derived(axis === 'access' ? !who.unread : !!facts);
  $effect(() => {
    if (!detailed) return;
    droite = detail;
    return () => {
      droite = undefined;
    };
  });

  // The access of the topics read: that of the one topic read or asked for, else the ACLs on topics of the cluster.
  const topics = $derived([...new Set((model?.rows ?? []).map((r) => r.topic))]);
  // The page filtered on one topic it reads is asked about that topic.
  const oneTopic = $derived(topics.length === 1 ? topics[0] : topics.find((x) => x === router.query.get('q')));
  const topicsAccess = $derived(oneTopic !== undefined ? keep(`${base}/t/${enc(oneTopic)}`, { tab: 'config', view: 'access' }) : href(`${base}/security`, { tab: 'acls', type: 'topic' }));
</script>

{#snippet scale()}<Sign kind="scale" />{/snippet}
{#snippet stuck()}<Sign kind="stuck" />{/snippet}
{#snippet offer()}<svg width="26" height="10" aria-hidden="true"><path class="offer" d="M0 5h26" /><circle class="dot" cx="13" cy="5" r="3.5" /></svg>{/snippet}
{#snippet allowedSign()}<RuleSign kind="tick" size={14} />{/snippet}
{#snippet refusedSign()}<svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true"><path class="cross" d="M3 3l8 8M11 3l-8 8" /></svg>{/snippet}

{#snippet alertsFoot()}
  <span class="links">
    {#if facts && view && !facts.proposed}
      {#if !facts.created.length}<span class="muted" data-testid="group-no-rule">{t('gsettings.foot.none')}</span>{/if}
      {#if view.can_write}<a data-go href={rules({ new: 1, group: name })} data-testid="group-rule-create">{t('gsettings.foot.rule')} ↗</a>{/if}
    {/if}
    <a data-go href={keep(`${base}/g/${enc(name)}`, { view: 'topics', form: 'table' })} data-testid="group-settings-positions">{t('gsettings.foot.positions')} ↗</a>
  </span>
{/snippet}

{#snippet accessFoot()}
  <span class="links">
    {#if at === undefined && clusters.changesSecurity(cluster)}
      <button type="button" class="give" aria-pressed={acting} onclick={() => (acting = true)} data-testid="access-consumer">{t('gsettings.access.give')}</button>
    {/if}
    <a data-go href={topicsAccess} data-testid="group-settings-topic-access">{t('gsettings.access.topics')} ↗</a>
    <a data-go href={href(`${base}/security`, { tab: 'acls', type: 'group', name, match: 'resource' })} data-testid="access-acls">{t('security.access.seeACLs')} ↗</a>
  </span>
{/snippet}

{#snippet detail()}
  <Detail {cluster} {name} {base} {model} {facts} {view} {who} rule={axis === 'alerts' ? chosenRule : null} account={axis === 'access' ? chosenAccount : null} {axis} onsilenced={() => rulesPoll.reload()} />
{/snippet}

<svelte:window onkeydown={escape} />

{#if top}<Indicators testid="group-settings-top" verdict={top.verdict} {items} />{/if}
{#if data.message}
  <p class="failed" role="alert">
    {data.message}{data.readAt ? ` (${t('gsettings.lastRead', { time: dateTime(data.readAt) })})` : ''}
    <button type="button" onclick={() => data.retry()}>{t('gsettings.retry')}</button>
  </p>
{/if}
<div class="choose">
  <ChoiceLine name="group-settings" question={t('gsettings.question')} {axes} axe={axis} onaxe={(v) => router.set({ axe: v === 'access' ? v : null, shape: null }, false)} />
  {#if critique}<span class="critique">{@render critique()}<span class="muted">{t('gsettings.critical.note')}</span></span>{/if}
</div>

{#if axis === 'access'}
  <Card testid="access" legende={who.unread ? undefined : accessSigns} apres={accessFoot} filtres={filters} onfiltre={widen}>
    {#if acting}
      <AclForm {cluster} start={{ mode: 'consumer', group: name }} onclose={() => (acting = false)} />
    {/if}
    {#if accessPoll.status === 'failed' && !rights}
      <p class="failed" data-testid="access-failed">{t('common.error', { msg: accessPoll.message })}</p>
    {:else if !rights}
      <Empty testid="group-settings-access-reading" phrase={t('gsettings.reading')} />
    {:else}
      <SecurityState state={rights.state} message={rights.message} />
      {#if !who.unread}
        <Rights facts={who} picked={chosenAccount?.principal ?? null} onpick={(p) => (picked = `a:${p}`)} />
        {#if rights.truncated}<p class="muted">{t('security.truncated', { n: who.accounts.length, total: rights.total })}</p>{/if}
      {/if}
    {/if}
  </Card>
{:else}
  <Card testid="group-alerts" plein legende={drawn || past ? signs : undefined} apres={drawn || past ? alertsFoot : undefined} filtres={filters} onfiltre={widen}>
    {#if at !== undefined}
      <div class="then">
        {#if model && past}
          <DrawDefs />
          <span class="head">{heading}</span>
          <div class="curve">
            <Curve {model} facts={past} {rises} {at} />
            {#if data.grid !== 'there'}<Pending failed={data.grid === 'failed'} onretry={() => data.retry()} />{/if}
          </div>
        {/if}
        <p data-testid="group-settings-past">{t('gsettings.past')} <a data-go href={keep(`${base}/g/${enc(name)}`, { view: 'activity' })}>{t('gsettings.pastDay')} ↗</a></p>
      </div>
    {:else}
      {#if failure}<p class="failed" role="alert">{t('gsettings.failed', { why: failure })} <button type="button" onclick={() => rulesPoll.reload()}>{t('gsettings.retry')}</button></p>{/if}
      {#if !model || !facts || !view}
        {#if !failure}<Empty testid="group-settings-reading" phrase={t('gsettings.reading')} />{/if}
      {:else}
        <DrawDefs />
        <div class="board" class:share={group.summary.type === 'share' || group.summary.coordination === 'manual'} role="group" aria-label={t('gsettings.label')} bind:this={board}>
          <div class="top" class:two={!third}>
            <section>
              <span class="head">{t(loop || (!facts.ringing.length && facts.over.length) ? 'gsettings.head.over' : 'gsettings.head.ringing')}</span>
              <Ring {model} {facts} picked={chosenKind} onpick={pickRule} />
            </section>
            <section>
              <span class="head">{heading}</span>
              <div class="curve">
                <Curve {model} {facts} {rises} {at} rules={ruleLines(cluster, { kind: 'group_total', object: name })} />
                {#if data.grid !== 'there'}<Pending failed={data.grid === 'failed'} onretry={() => data.retry()} />{/if}
              </div>
            </section>
            {#if third}
              <section>
                <span class="head">{facts.created.length ? tn('gsettings.head.created', facts.created.length) : t('gsettings.head.sooner')}</span>
                <Sooner {cluster} {name} {model} {facts} {view} {at} picked={chosenKind} onpick={pickRule} />
              </section>
            {/if}
          </div>
          <Watch {cluster} {model} {facts} picked={chosenKind} onpick={pickRule} />
        </div>
      {/if}
    {/if}
  </Card>
{/if}

<style>
  .curve { position: relative; }
  .board {
    display: grid;
    grid-template-rows: minmax(264px, 1fr) auto;
    gap: var(--s3);
    min-height: 100%;
    padding: var(--s2) var(--s3);
  }
  /* A third row of rules (a share or a manual group has more without object): the top drawing gives it the height. */
  .board.share,
  .board:has(:global(:is(.three > :nth-child(7), .two > :nth-child(5)))) {
    grid-template-rows: minmax(196px, 1fr) auto;
    gap: var(--s2);
  }
  .board.share :global(.cell),
  .board:has(:global(:is(.three > :nth-child(7), .two > :nth-child(5)))) :global(.cell) {
    gap: 0;
    padding-block: var(--s1);
  }
  /* Then the top row takes what the rules leave, whatever its boxes would like. */
  @media (min-width: 1001px) {
    .board.share .top,
    .board:has(:global(:is(.three > :nth-child(7), .two > :nth-child(5)))) .top {
      contain: size;
    }
  }
  .top {
    display: grid;
    grid-template-columns: 248px minmax(0, 1fr) 255px;
    grid-template-rows: minmax(0, 1fr);
    gap: var(--s4);
    min-height: 0;
  }
  .top.two {
    grid-template-columns: 248px minmax(0, 1fr);
  }
  section {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    min-height: 0;
  }
  .head {
    color: var(--muted);
    font-size: var(--t2);
  }
  section > :global(:last-child) {
    flex: 1;
    min-height: 0;
  }
  .curve {
    display: flex;
    flex-direction: column;
  }
  .then {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-height: 0;
    height: 100%;
    padding: var(--s2) var(--s3) var(--s3);
  }
  .then .curve {
    flex: 1;
    min-height: 220px;
  }
  .then p {
    margin: 0;
    color: var(--muted);
  }
  .choose {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s4);
  }
  .choose > :global(.choiceline) {
    flex: 1 1 auto;
  }
  .critique {
    display: inline-flex;
    align-items: center;
    min-height: 30px;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .links {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: var(--s1) var(--s4);
    max-width: calc(100vw - 4rem);
    white-space: normal;
  }
  .links a {
    font-weight: 600;
    text-decoration: none;
  }
  .give {
    padding: var(--s1) var(--s4);
    border: 0;
    border-radius: var(--r2);
    background: var(--accent);
    color: var(--surface);
    font-family: inherit;
    font-size: inherit;
    font-weight: 600;
    cursor: pointer;
  }
  .cross {
    stroke: color-mix(in srgb, var(--muted) 55%, var(--surface));
    stroke-width: 2;
    stroke-linecap: round;
  }
  .offer {
    stroke: var(--accent);
    stroke-width: 2;
    stroke-dasharray: 4 4;
  }
  .dot {
    fill: var(--surface);
    stroke: var(--accent);
    stroke-width: 2;
  }
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
  @media (max-width: 1000px) {
    .board.board {
      grid-template-rows: auto;
    }
    .top,
    .top.two {
      grid-template-columns: minmax(0, 1fr);
      grid-template-rows: none;
    }
    .curve {
      height: 260px;
    }
  }
</style>
