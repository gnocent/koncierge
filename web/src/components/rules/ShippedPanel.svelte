<script lang="ts">
  // The settings of a problem that Koncierge recognises (figure 3b): where it is followed, by environment. Nothing else is set: Koncierge calculates
  // the problem itself. The choice is written in `alerts.shipped` (only what differs from the default); « Rétablir le défaut » takes the entry out.
  import { untrack } from 'svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import RuleSaved from './RuleSaved.svelte';
  import { isShippedThreshold, type RuleReplay, type ShippedRule, type ShippedThreshold } from '../../lib/api';
  import { duration } from '../../lib/format';
  import { t, tn, tk } from '../../lib/i18n';
  import { durationText, FOR_BLOCKS, parseDuration } from '../../lib/ruleEdit';
  import { windowDays } from '../../lib/ruleReplay';
  import { failureWords, isCountUnit, isMsUnit, readAlerts, shippedWith, thresholdWith, thrFig, thrNum, thrParse, thrText, thrWrong, withKey, writeAlerts, type Outcome } from '../../lib/ruleSave';

  let {
    rule,
    environments,
    canWrite,
    onclose,
    onsaved,
  }: {
    rule: ShippedRule | ShippedThreshold;
    environments: string[];
    canWrite: boolean;
    onclose: () => void;
    /** A version was written: the view is read again. */
    onsaved: () => void;
  } = $props();

  const envName = (e: string) => t(`home.environment.${e === 'undeclared' ? 'none' : e}` as never);
  // A shipped threshold has a value and a duration to set besides its environments (figure 3a); a problem has only its environments (figure 3b).
  const thr = $derived(isShippedThreshold(rule) ? rule : null);
  const key = $derived(isShippedThreshold(rule) ? rule.name : rule.kind);
  const days = $derived(isShippedThreshold(rule) ? [] : rule.days);
  const when = (ms: number) => (ms > 0 ? t('rules.thr.when', { d: duration(ms) }) : '');
  const title = $derived(thr ? t(`rules.thr.${thr.name}.title` as never, { n: thrNum(thr.unit, thr.value) }) : tk(`alerts.kind.${key}`, {}, key));
  const sentence = $derived(thr ? t(`rules.thr.${thr.name}.cond` as never, { n: thrNum(thr.unit, thr.value), when: when(thr.for) }) : tk(`issue.${key}.help`, {}, ''));
  const help = $derived(thr ? t(`rules.thr.${thr.name}.help` as never) : '');
  const sameSet = (a: string[], b: string[]) => a.length === b.length && a.every((x) => b.includes(x));

  // What is followed, as the person sets it: starts from what is in force.
  let followed = $state<string[]>([]);
  // Starts again only when what is in force changes (the view is read again every few seconds: that must not undo what is being chosen).
  const inForce = $derived(`${key}|${rule.off_in.join(',')}|${thr?.value}|${thr?.for}`);
  // The threshold and the duration as they are typed (the threshold in %, the duration as the file writes it).
  let valueText = $state('');
  let forText = $state('');
  $effect(() => {
    void inForce;
    untrack(() => {
      followed = environments.filter((e) => !rule.off_in.includes(e));
      if (thr) {
        valueText = thrText(thr.unit, thr.value);
        forText = durationText(thr.for) ?? '';
      }
    });
  });
  const valueRatio = $derived(thr ? thrParse(thr.unit, valueText) : undefined);
  const forMs = $derived(forText === '' ? 0 : parseDuration(forText));
  const forChoices = $derived(
    [...new Set([...FOR_BLOCKS, ...(forText && !(FOR_BLOCKS as readonly string[]).includes(forText) ? [forText] : [])])].map((f): Choice<string> => ({ value: f, text: f ? f.replace('m', ' min').replace('h', ' h') : t('rules.ed.for.at') })),
  );
  const valueWrong = $derived(!!thr && thrWrong(thr.unit, valueRatio));
  const offIn = $derived(environments.filter((e) => !followed.includes(e)));
  const isDefault = $derived(sameSet(offIn, rule.default_off_in));
  const changed = $derived(!sameSet(offIn, rule.off_in) || (!!thr && valueRatio !== undefined && forMs !== undefined && (valueRatio !== thr.value || forMs !== thr.for)));
  const opened = $derived(days.reduce((a, b) => a + b, 0));
  // A threshold at its definition, as the screen can reset it: the value, the duration and the environments are all the default.
  const atDefault = $derived(thr ? sameSet(thr.off_in, thr.default_off_in) && thr.value === thr.default_value && thr.for === thr.default_for : sameSet(rule.off_in, rule.default_off_in));
  const choices = $derived(environments.map((e): Choice<string> => ({ value: e, text: envName(e) })));

  let busy = $state(false);
  let outcome = $state<Outcome | null>(null);

  async function write(next: string[] | null) {
    busy = true;
    outcome = null;
    try {
      const doc = await readAlerts();
      const envs = next === null ? t('rules.panel.everywhere') : followed.length === environments.length ? t('rules.panel.everywhere') : followed.length ? followed.map(envName).join(', ') : t('rules.panel.nowhere');
      if (thr) {
        // Only what differs from the definition is written; the threshold at its default writes nothing for it.
        const value = next === null ? undefined : valueRatio !== undefined && valueRatio !== thr.default_value ? valueRatio : undefined;
        const dur = next === null ? undefined : forMs !== undefined && forMs !== thr.default_for ? (forMs === 0 ? '0s' : forText) : undefined;
        const set = next === null ? {} : { value, for: dur, off_in: sameSet(next, thr.default_off_in) ? undefined : next };
        const what = t('rules.thr.commentWhat', { n: thrFig(thr.unit, valueRatio ?? thr.value), when: when(forMs ?? thr.for), envs });
        const comment = next === null ? t('rules.thr.commentReset', { name: key }) : t('rules.thr.comment', { name: key, what });
        outcome = await writeAlerts(doc, withKey(doc, 'shipped', thresholdWith(doc, key, set)), comment);
      } else {
        const comment = next === null ? t('rules.panel.commentReset', { name: key }) : t('rules.panel.comment', { name: key, envs });
        outcome = await writeAlerts(doc, withKey(doc, 'shipped', shippedWith(doc, key, next)), comment);
      }
      if (outcome.kind === 'saved' || outcome.kind === 'not_applied') onsaved();
    } catch (e) {
      outcome = { kind: 'error', why: failureWords(e) };
    } finally {
      busy = false;
    }
  }
  // "Restore the default": the entry is taken out, and what is shown goes back to the default at once.
  const reset = async () => {
    await write(null);
  };
  const atValueDefault = (th: ShippedThreshold) => th.value === th.default_value && th.for === th.default_for;
  // What a replay of the threshold says, in a line: how often it would have rung at the setting in force, and at the default when that is another.
  const times = (r: RuleReplay | undefined) => (r?.state === 'ok' ? (r.count ? tn('rules.rang', r.count) : t('rules.thr.replayNone')) : '');
  const replayWords = (th: ShippedThreshold): string => {
    const r = th.replay;
    if (!r || r.state === 'pending') return t('rules.thr.replayPending');
    if (r.state === 'unreplayable' && r.reason === 'journal') return t('rules.rp.unreplayable.journal');
    if (r.state !== 'ok') return t('rules.thr.replayNo');
    const def = th.replay_default && th.replay_default.state === 'ok' ? t('rules.thr.replayDef', { def: times(th.replay_default), d: thrFig(th.unit, th.default_value) }) : '';
    return t('rules.thr.replay', { window: tn('rules.days', windowDays(r) ?? 15), now: times(r), n: thrFig(th.unit, th.value), reg: def });
  };
  // An entry is written only when it differs from the default.
  const save = () => write(isDefault && (!thr || (valueRatio === thr.default_value && forMs === thr.default_for)) ? null : offIn);
</script>

<div class="edp" data-testid="shipped-panel" data-kind={key}>
  <div class="edh">
    <h3>{title}</h3>
    <span class="kind">{t(thr ? 'rules.thr.panelKind' : 'rules.panel.shipped')}</span>
    <span class="spacer"></span>
    {#if rule.state === 'crossed' && rule.active}<span class="ringing">{t('rules.shipped.ringingNoDate')}{rule.objects ? ` · ${tn('rules.shipped.objects', rule.objects)}` : ''}</span>{/if}
    <button type="button" class="act sm" onclick={onclose} data-testid="shipped-close">{t('rules.panel.close')}</button>
  </div>
  {#if sentence}<p class="sentence" data-testid="shipped-sentence">{sentence}{#if thr && !atValueDefault(thr)} <span class="muted" data-testid="shipped-default">({t('rules.thr.default', { n: thrFig(thr.unit, thr.default_value), when: when(thr.default_for) })})</span>{/if}</p>{/if}
  {#if thr}
    <div class="fld">
      <span class="lab">{t('rules.thr.f.threshold')}</span>
      <div class="ctl">
        <div class="inline">
          <span class="unit">{t('rules.thr.exceeds')}</span>
          {#if canWrite}
            <input class="inp" class:bad={valueWrong} bind:value={valueText} size="5" inputmode="decimal" aria-label={t('rules.thr.f.threshold')} data-testid="shipped-value" />
          {:else}
            <b data-testid="shipped-value-static">{thrNum(thr.unit, thr.value).replace(/ (%|ms)$/, '')}</b>
          {/if}
          {#if isMsUnit(thr.unit)}<span class="unit">ms</span>{:else if !isCountUnit(thr.unit)}<span class="unit">%</span>{/if}
          {#if canWrite && thr.value !== thr.default_value}<button type="button" class="act sm" onclick={() => (valueText = thrText(thr.unit, thr.default_value))} data-testid="shipped-value-reset">{t('rules.thr.reset', { n: thrFig(thr.unit, thr.default_value) })}</button>{/if}
        </div>
        {#if valueWrong}<span class="err" data-testid="shipped-value-err">{t(thr && isCountUnit(thr.unit) ? 'rules.thr.badCount' : thr && isMsUnit(thr.unit) ? 'rules.thr.badMs' : 'rules.thr.badValue')}</span>{/if}
        <span class="help" data-testid="shipped-help">{help}</span>
      </div>
    </div>
    <div class="fld">
      <span class="lab">{t('rules.thr.f.for')}</span>
      <div class="ctl">
        {#if canWrite}
          <Blocks label={t('rules.thr.f.for')} bare name="shipped-for" choices={forChoices} value={forText} onchange={(f) => (forText = f)} />
        {:else}
          <b data-testid="shipped-for-static">{thr.for > 0 ? duration(thr.for) : t('rules.ed.for.at')}</b>
        {/if}
      </div>
    </div>
  {/if}
  {#if !rule.cuttable}
    <p class="muted" data-testid="shipped-fixed">{t('rules.panel.fixed')}</p>
  {:else}
    <div class="fld">
      <span class="lab">{t('rules.panel.envs')}</span>
      <div class="ctl">
        {#if canWrite}
          <Blocks
            label={t('rules.panel.envs')}
            bare
            name="shipped-env-pick"
            {choices}
            values={followed}
            ontoggle={(e) => (followed = followed.includes(e) ? followed.filter((x) => x !== e) : [...followed, e])}
          />
        {:else}
          <span class="envs" data-testid="shipped-env-static">
            {#each environments as e (e)}<span class:no={rule.off_in.includes(e)}>{envName(e)}</span>{/each}
          </span>
        {/if}
        <span class="help">{t('rules.panel.envsHelp')}</span>
      </div>
    </div>
    {#if thr}
      <p class="rpnote" data-testid="shipped-replay">{replayWords(thr)}</p>
    {:else}
      <p class="rpnote" data-testid="shipped-opened">{opened ? t('rules.panel.opened', { n: opened }) : t('rules.panel.openedNone')}</p>
    {/if}
    {#if canWrite}
      <div class="edfoot">
        <button type="button" class="act pri" disabled={busy || !changed || valueWrong || forMs === undefined} onclick={save} data-testid="shipped-save">{busy ? t('rules.panel.saving') : t('rules.panel.save')}</button>
        <button type="button" class="act" disabled={busy || atDefault} onclick={reset} data-testid="shipped-reset" title={atDefault ? t('rules.panel.default') : ''}>{t('rules.panel.reset')}</button>
      </div>
    {:else}
      <p class="muted small" data-testid="shipped-readonly">{t('rules.panel.readOnly')}</p>
    {/if}
  {/if}
  {#if outcome}<RuleSaved {outcome} />{/if}
</div>

<style>
  .edp {
    margin: var(--s1) 0 var(--s2);
    padding: var(--s3) var(--s3);
    border: 1px solid var(--pick-border);
    border-radius: var(--r2);
    background: var(--panel);
    box-shadow: var(--shadow);
  }
  .edh {
    display: flex;
    align-items: center;
    gap: var(--s2);
    flex-wrap: wrap;
    margin: 0 0 var(--s2);
  }
  h3 {
    margin: 0;
    font-size: var(--t3);
  }
  .spacer {
    flex: 1;
  }
  .kind {
    font-size: var(--t1);
    padding: 0 var(--s1);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    color: var(--muted);
    background: var(--layer);
  }
  .ringing {
    color: var(--bad-ink);
    font-weight: 600;
    font-size: var(--t1);
  }
  .sentence {
    padding: var(--s2) var(--s3);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--accent) 9%, transparent);
    border: 1px solid var(--pick-border);
    margin: 0 0 var(--s2);
  }
  .fld {
    display: grid;
    grid-template-columns: 8.5rem minmax(0, 1fr);
    gap: var(--s1) var(--s2);
    padding: var(--s1) 0;
    border-top: 1px solid var(--border);
  }
  .lab {
    font-size: var(--t1);
    font-weight: 600;
    padding-top: var(--s1);
  }
  .ctl {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .help,
  .small {
    font-size: var(--t1);
    color: var(--muted);
  }
  .inline {
    display: flex;
    align-items: center;
    gap: var(--s1);
    flex-wrap: wrap;
  }
  .unit {
    font-size: var(--t1);
    color: var(--muted);
  }
  .err {
    font-size: var(--t1);
    color: var(--bad-ink);
  }
  .rpnote {
    margin: var(--s1) 0;
    font-size: var(--t1);
  }
  .edfoot {
    display: flex;
    gap: var(--s2);
    flex-wrap: wrap;
    align-items: center;
  }
  .envs {
    display: inline-flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .envs span {
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--ok);
    color: var(--ok-ink);
  }
  .envs span.no {
    border-color: var(--border);
    color: var(--muted);
    text-decoration: line-through;
  }
  button.pri {
    background: var(--go-bg, var(--accent));
    color: #fff;
    border-color: transparent;
    font-weight: 600;
  }
  button[disabled] {
    opacity: 0.5;
    cursor: not-allowed;
  }
  @media (max-width: 40rem) {
    .fld {
      grid-template-columns: 1fr;
    }
  }
</style>
