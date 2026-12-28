<script lang="ts">
  // The right column of Settings: the alert, the rule or the account chosen.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { api, type ClusterRulesView } from '../../../lib/api';
  import { clusters } from '../../../lib/clusters.svelte';
  import { duration } from '../../../lib/format';
  import type { GroupModel } from '../../../lib/groupModel';
  import { hour, span, when } from '../../../lib/groupSay';
  import { t, tk, tn } from '../../../lib/i18n';
  import { enc, href } from '../../../lib/router.svelte';
  import { failureWords } from '../../../lib/ruleSave';
  import { ruleSentence, ruleUnitValue } from '../../../lib/rules';
  import type { AccessFacts, Account } from './access';
  import { condition, longName, ruleName } from './say';
  import type { Created, Rule, WatchFacts } from './watch';

  let {
    cluster,
    name,
    base,
    model,
    facts,
    view,
    who,
    axis,
    rule,
    account,
    onsilenced,
  }: {
    cluster: string;
    name: string;
    base: string;
    model: GroupModel | null;
    facts: WatchFacts | null;
    view: ClusterRulesView | null;
    who: AccessFacts;
    axis: 'alerts' | 'access';
    rule: Rule | null;
    account: Account | null;
    /** A silence was set or lifted: the rules are read again. */
    onsilenced: () => void;
  } = $props();

  type Row = { label: string; value: string | number; tone?: 'ok' | 'warn' | 'bad'; whole?: boolean };
  const row = (label: string, value: string | number, more: Partial<Row> = {}): Row => ({ label, value, whole: true, ...more });
  const rulesHref = (extra: Record<string, string> = {}) => href(`/c/${enc(cluster)}/alerts`, { view: 'rules', ...extra });

  const created = $derived(rule?.name ? (rule as Created) : null);
  const ringing = $derived(rule?.state === 'ringing');
  const shipped = $derived(rule && !rule.name ? view?.shipped.find((s) => s.kind === rule.kind) : undefined);
  const holdS = $derived(facts?.over.find((o) => o.rule.kind === rule?.kind)?.hold ?? null);

  const alertRows = $derived.by<Row[]>(() => {
    if (!rule || !facts || !model) return [];
    const also = shipped?.objects ?? created?.item?.state_now?.objects;
    const began =
      facts.began !== null
        ? row(t('gsettings.d.began'), when(facts.began, model.now))
        : facts.lastRead !== null
          ? row(t('gsettings.d.lastRead'), when(facts.lastRead, model.now))
          : null;
    return [
      ...(began ? [began] : []),
      row(t('gsettings.d.scope'), created ? t('gsettings.d.group') : t('gsettings.d.cluster')),
      ...(also === undefined || created ? [] : [row(t('gsettings.d.also'), also > 1 ? tn('gsettings.d.alsoCount', also - 1, { count: also - 1 }) : t('gsettings.d.alsoNone'))]),
    ];
  });

  const ruleRows = $derived.by<Row[]>(() => {
    if (!rule) return [];
    if (created) {
      const r = created.rule;
      return [
        row(t('gsettings.d.threshold'), ruleUnitValue(r.unit, r.value)),
        row(t('gsettings.d.hold'), r.for ? duration(r.for) : '–'),
        row(t('gsettings.d.rule'), t('gsettings.d.created')),
        row(t('gsettings.d.severity'), tk(`events.severity.${r.severity}`, {}, r.severity)),
        row(t('gsettings.d.here'), t('gsettings.d.yes')),
      ];
    }
    const off = rule.state === 'off';
    return [
      row(t('gsettings.d.rule'), t('gsettings.d.shipped')),
      ...(holdS !== null ? [row(t('gsettings.d.hold'), span(holdS))] : []),
      row(t('gsettings.d.here'), off ? t('gsettings.d.no') : t('gsettings.d.yes'), off && rule.true ? { tone: 'warn' } : {}),
    ];
  });

  // The whole sentence of a rule, long name first.
  const sentence = $derived.by(() => {
    if (!rule) return undefined;
    if (!created) return [longName(rule).replace(/\.$/, ''), condition(rule)].filter(Boolean).join(', ');
    const r = created.rule;
    return ruleSentence({ metric: tk(`rules.metric.${r.metric}`, {}, r.metric), op: r.op as never, value: r.value, unit: r.unit, for: r.for });
  });

  // A rule on the unread messages, already filled in for this consumer group: for who may write the rules.
  const alertHere = $derived(view?.can_write ? [{ href: rulesHref({ new: '1', metric: 'group.lag_messages', scope: 'group', object: name }) }] : []);

  const links = $derived.by(() => {
    if (!rule) return [];
    return [
      ...(ringing && rule.episode !== undefined ? [{ href: href(`/c/${enc(cluster)}/alerts`, { a: String(rule.episode) }) }] : []),
      { href: rulesHref(created ? { edit: rule.name! } : {}) },
      ...alertHere,
    ];
  });

  // ── the silence: the gesture of the page Alerts, for the operators
  const operates = $derived(clusters.operates(cluster));
  const silence = $derived(rule?.silence ?? null);
  let asking = $state(false);
  let busy = $state(false);
  let failure = $state('');
  $effect(() => {
    void [name, rule?.kind];
    asking = false;
    failure = '';
  });
  async function act(gesture: () => Promise<unknown>) {
    if (busy) return;
    busy = true;
    failure = '';
    asking = false;
    try {
      await gesture();
      onsilenced();
    } catch (e) {
      failure = failureWords(e);
    } finally {
      busy = false;
    }
  }

  // ── the account
  const accountRows = $derived.by<Row[]>(() => {
    if (!account) return [];
    const hosts = [...new Set(account.lines.map((l) => l.host ?? t('gsettings.d.anyHost')))];
    return [
      row(t('gsettings.d.acl'), account.lines.map((l) => `${l.acl.operation} ${t(l.acl.pattern === 'literal' ? 'gsettings.d.literal' : 'gsettings.d.prefixed')}${l.acl.permission === 'deny' ? `, ${t('gsettings.access.refused')}` : ''}`).join(' · ') || t('gsettings.d.noAcl')),
      row(t('gsettings.d.from'), hosts.join(', ')),
    ];
  });
  const readAt = $derived(who.at === null ? '–' : hour(who.at / 1000));
  const accountLinks = $derived(
    account
      ? [
          { href: href(`${base}/security`, { tab: 'principal', principal: account.principal }), more: t('gsettings.d.rights') },
          { href: href(`${base}/security`, { tab: 'acls', type: 'group', name, match: 'resource' }), more: t('gsettings.d.thisAcl') },
        ]
      : [],
  );
</script>

{#snippet read()}
  <p class="read" data-testid="access-read">{t('gsettings.d.readAt')} <b>{readAt}</b></p>
{/snippet}

{#snippet gestures()}
  {#if ringing && silence === null && operates}
    {#if asking}
      <p class="ask">{t('gsettings.d.muteAsk')}
        <button type="button" class="act" disabled={busy} onclick={() => act(() => api.silence({ cluster, object: name, minutes: 60, reason: '' }))} data-testid="group-mute-yes">{t('gsettings.d.muteYes')}</button>
        <button type="button" class="act" onclick={() => (asking = false)}>{t('gsettings.d.muteNo')}</button></p>
    {:else}
      <button type="button" class="act" disabled={busy} onclick={() => (asking = true)} data-testid="group-mute">{t('gsettings.d.mute')}</button>
    {/if}
  {/if}
  {#if silence && model}
    <div class="silence">
      <h4>{t('gsettings.d.silenced', { time: when(silence.until / 1000, model.now) })}</h4>
      {#if silence.reason}<p>{silence.reason}</p>{/if}
      {#if operates}<button type="button" class="act" disabled={busy} onclick={() => act(() => api.silenceEnd(silence!.id))} data-testid="group-unmute">{t('gsettings.d.lift')}</button>{/if}
    </div>
  {/if}
  {#if failure}<p class="failed" role="alert">{t('gsettings.d.failed', { why: failure })}</p>{/if}
{/snippet}

<div data-testid="group-settings-detail">
  {#if axis === 'access'}
    {#if account}
      <ObjectDetail icon="lock" title={account.principal} rows={accountRows} links={accountLinks}>
        {#snippet after()}{@render read()}{/snippet}
      </ObjectDetail>
    {:else}
      <ObjectDetail icon="lock" title={t('gsettings.d.accessTitle')} rows={[]} links={[]}>
        {#snippet after()}{@render read()}{/snippet}
      </ObjectDetail>
    {/if}
  {:else if rule}
    <ObjectDetail icon="bell" title={ruleName(rule)} sub={undefined} rows={ringing ? alertRows : ruleRows} {links}>
      {#if !ringing || created}<p class="sentence">{sentence}</p>{/if}
      {#snippet below()}{@render gestures()}{/snippet}
    </ObjectDetail>
  {:else if facts}
    <ObjectDetail
      icon="bell"
      title={t('gsettings.head.watching')}
      rows={[row(t('gsettings.head.watching'), facts.watching.length), row(tn('gsettings.head.off', facts.off.length), facts.off.length)]}
      links={[{ href: rulesHref() }, ...alertHere]}
    />
  {/if}
</div>

<style>
  .sentence,
  .read,
  .ask,
  .silence p {
    margin: 0 0 var(--s2);
    color: var(--muted);
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .read b {
    color: var(--text);
  }
  .silence {
    margin-top: var(--s2);
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
  }
  h4 {
    margin: 0 0 var(--s1);
    font-size: var(--t3);
  }
  .failed {
    color: var(--bad-ink);
  }
</style>
