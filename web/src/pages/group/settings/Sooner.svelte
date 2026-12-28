<script lang="ts">
  // The box at the right of the top row: the rules created for this consumer group (the list scrolls), or the rule that would have told sooner,
  // with its two hours. It creates it, live and for who may write the rules.
  import type { ClusterRulesView } from '../../../lib/api/alerts';
  import type { GroupModel } from '../../../lib/groupModel';
  import { about, date, hour } from '../../../lib/groupSay';
  import { t, tk } from '../../../lib/i18n';
  import { enc, href } from '../../../lib/router.svelte';
  import { duration } from '../../../lib/format';
  import { ruleSentence, ruleUnitValue } from '../../../lib/rules';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import { measureSay } from './say';
  import Sign from './Sign.svelte';
  import type { Created, WatchFacts } from './watch';

  let { cluster, name, model, facts, view, at, picked, onpick }: { cluster: string; name: string; model: GroupModel; facts: WatchFacts; view: ClusterRulesView; at: number | undefined; picked: string | null; onpick: (kind: string) => void } = $props();

  const rules = (extra: Record<string, string | number>) => href(`/c/${enc(cluster)}/alerts`, { view: 'rules', ...extra });
  const offer = $derived(facts.proposed);
  const first = $derived(facts.ringing[0]?.since ?? null);
  // In the box, a rule on the lag says what it asks in few words; its whole sentence is in the right column.
  const asks = (r: Created) => {
    const lag = r.rule.metric === 'group.lag_seconds' ? 'gsettings.own.asksDelay' : r.rule.metric === 'group.lag_messages' ? 'gsettings.own.asksUnread' : null;
    if (!lag || !r.rule.op.startsWith('>')) return said(r);
    const v = ruleUnitValue(r.rule.unit, r.rule.value);
    return r.rule.for > 0 ? t(`${lag}For`, { v, d: duration(r.rule.for) }) : t(lag, { v });
  };
  const said = (r: Created) => ruleSentence({ metric: tk(`rules.metric.${r.rule.metric}`, {}, r.rule.metric), op: r.rule.op as never, value: r.rule.value, unit: r.rule.unit, for: r.rule.for });
  // The bubble of a rule says what it asks and what it reads.
  const reads = (r: Created) => t('curve.rule', { name: r.name!, cond: said(r), lit: t(r.rule.metric === 'group.lag_seconds' ? 'rules.curve.litGroup' : 'rules.curve.lit') });
  const replay = (r: Created) => {
    const p = r.item?.replay;
    return p?.count && p.to !== undefined && p.from !== undefined ? t('gsettings.own.replay', { n: p.count, d: Math.round((p.to - p.from) / 86_400_000) }) : '';
  };
</script>

{#if facts.created.length}
  <div class="box own">
    {#each facts.created as r (r.name)}
      <div class="rule" class:picked={picked === r.kind} title={reads(r)} data-testid="group-rule" data-name={r.name} data-crossed={r.rule.crossed}>
        <button type="button" class="name" aria-pressed={picked === r.kind} onclick={() => onpick(r.kind)}>{r.name}</button>
        <span class="line" class:bad={r.state === 'ringing'}>{#if r.state === 'ringing'}<svg class="bell" width="18" height="18" aria-hidden="true"><Pic name="bell" x={0} y={0} size={18} /></svg>{:else}<Sign kind={r.state === 'unmeasured' ? 'dash' : r.state === 'past' ? 'past' : 'tick'} />{/if}
          <b>{r.state === 'ringing' ? t('gsettings.ringing') : r.unjudged ? t('gsettings.notJudgedHere') : r.state === 'unmeasured' ? t('gsettings.unmeasured') : r.state === 'past' ? t('gsettings.notYet') : t('gsettings.calm')}</b></span>
        <span>{asks(r)}</span>
        {#if r.measure && (r.state === 'calm' || r.state === 'past')}<span class="muted">{measureSay(r, model)}</span>{/if}
        {#if replay(r)}<span class="muted">{replay(r)}</span>{/if}
        {#if view.can_write && at === undefined}
          <a data-go class="press" href={rules({ edit: r.name! })} data-testid="group-rule-link">{t('gsettings.own.tune')}</a>
        {:else}
          <a data-go href={rules({ edit: r.name! })} data-testid="group-rule-link">{t('gsettings.open')} ↗</a>
        {/if}
      </div>
    {/each}
  </div>
{:else if offer}
  <div class="box offer" data-testid="group-no-rule">
    <div>
    <b class="line name"><svg width="26" height="10" aria-hidden="true"><path d="M0 5h26" /><circle cx="13" cy="5" r="4" /></svg>{t('gsettings.offer.title')}</b>
    <span class="muted">{t('gsettings.offer.text', { m: offer.seconds / 60, h: offer.holdS / 60 })}</span>
    </div>
    <dl>
      <dt class="when">{offer.drawn ? hour(offer.at) : date(offer.at)}</dt>
      <dd>{t('gsettings.offer.would')}</dd>
      <dt class:bad={first !== null}>{first === null ? t('gsettings.offer.none') : offer.drawn ? hour(first) : date(first)}</dt>
      <dd>{first === null ? t('gsettings.offer.noneIn', { d: about(model.now - model.since) }) : t('gsettings.offer.first')}</dd>
    </dl>
    {#if view.can_write && at === undefined}
      <a data-go class="press" data-testid="group-rule-create" href={rules({ new: 1, metric: 'group.lag_seconds', scope: 'group', object: name, value: offer.seconds })}>{t('gsettings.offer.create')}</a>
    {/if}
  </div>
{/if}

<style>
  .box {
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    gap: var(--s2);
    height: 100%;
    min-height: 0;
    overflow: auto;
    padding: var(--s3);
    border: 1.5px solid var(--accent);
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--accent) 4%, var(--surface));
    font-size: var(--t1);
  }
  .offer {
    border-style: dashed;
  }
  button {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font-family: inherit;
    font-size: inherit;
    font-weight: 600;
    text-align: left;
    box-shadow: none;
    cursor: pointer;
  }
  .own:has(.picked) {
    border-width: 2px;
  }
  .rule {
    display: flex;
    flex: 1 0 auto;
    flex-direction: column;
    justify-content: space-between;
    gap: var(--s2);
  }
  .name {
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .offer path {
    stroke: var(--accent);
    stroke-width: 2;
    stroke-dasharray: 4 4;
  }
  .offer circle {
    fill: var(--surface);
    stroke: var(--accent);
    stroke-width: 2;
  }
  .muted {
    color: var(--muted);
  }
  .bad {
    color: var(--bad-ink);
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    align-items: baseline;
    gap: var(--s2) var(--s3);
    margin: 0;
  }
  dt {
    font-size: var(--t3);
    font-weight: 600;
  }
  dt.when {
    color: var(--accent);
  }
  dd {
    margin: 0;
  }
  .press {
    display: block;
    padding: var(--s2);
    border-radius: var(--r2);
    background: var(--accent);
    color: var(--surface);
    font-weight: 600;
    text-align: center;
    text-decoration: none;
  }
</style>
