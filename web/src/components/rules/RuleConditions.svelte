<script lang="ts">
  // The conditions added to the main one of a rule ("and"): one line each, with its measure (of the same objects as the main one), its comparison and
  // its value alone, and the command to add or take one away. The form is changed in place; the checks are those of `checkRule`, said by the host.
  import Blocks from '../Blocks.svelte';
  import type { RuleCatalog } from '../../lib/api';
  import { MAX_AND, OPERATORS, spaceOf, type RuleForm } from '../../lib/ruleEdit';
  import { unitWords } from '../../lib/metrics';
  import { t, tk } from '../../lib/i18n';

  let {
    form = $bindable(),
    catalog,
    errors = [],
    readOnly = false,
  }: {
    form: RuleForm;
    catalog: RuleCatalog;
    /** What is wrong with the conditions, in words. */
    errors?: string[];
    readOnly?: boolean;
  } = $props();

  const label = (name: string) => tk(`rules.metric.${name}`, {}, name);
  // The measures a condition may take: those of the same objects as the main one.
  const offered = $derived(catalog.metrics.filter((m) => spaceOf(m.name, catalog) === spaceOf(form.metric, catalog)));
  const unitOf = (name: string) => catalog.metrics.find((m) => m.name === name)?.unit ?? '';
  const full = $derived(form.and.length >= MAX_AND);

  function add() {
    if (full) return;
    // The first measure not yet taken in the same direction, else the first one: the check says if it is still twice the same.
    const taken = new Set([form.metric, ...form.and.map((c) => c.metric)]);
    const metric = (offered.find((m) => !taken.has(m.name)) ?? offered[0])?.name ?? '';
    form.and = [...form.and, { metric, op: '>', value: '' }];
  }
  const remove = (i: number) => (form.and = form.and.filter((_, j) => j !== i));
  const set = (i: number, key: 'metric' | 'op' | 'value', v: string) => (form.and = form.and.map((c, j) => (j === i ? { ...c, [key]: v } : c)));
</script>

<div class="conds" data-testid="rule-conditions" data-bad={errors.length > 0}>
  {#each form.and as c, i (i)}
    <div class="row" data-testid="rule-and" data-index={i}>
      <span class="lab">{t('rules.ed.and')}</span>
      <fieldset class="ctl" disabled={readOnly}>
        <Blocks
          label={t('rules.ed.f.metric')}
          bare
          name="rule-and-metric-{i}"
          choices={offered.map((m) => ({ value: m.name, text: label(m.name), tag: unitWords(m.unit) }))}
          value={c.metric}
          onchange={(v) => set(i, 'metric', v)}
        />
        <div class="inline">
          <Blocks label={t('rules.ed.f.threshold')} bare name="rule-and-op-{i}" choices={OPERATORS.map((o) => ({ value: o, text: t(`rules.ed.op.${o}` as never) }))} value={c.op} onchange={(o) => set(i, 'op', o)} />
          <input class="inp" value={c.value} oninput={(e) => set(i, 'value', e.currentTarget.value)} size="8" inputmode="decimal" aria-label={t('rules.ed.value')} data-testid="rule-and-value-{i}" />
          {#if unitOf(c.metric)}<span class="unit">{t('rules.ed.unit', { unit: unitWords(unitOf(c.metric)) })}</span>{/if}
          {#if !readOnly}<button type="button" class="act sm" onclick={() => remove(i)} data-testid="rule-and-remove-{i}">{t('rules.ed.andRemove')}</button>{/if}
        </div>
      </fieldset>
    </div>
  {/each}
  {#if !readOnly}
    <div class="row">
      <span class="lab"></span>
      <div class="ctl">
        <div class="inline">
          <button type="button" class="act sm" disabled={full} onclick={add} data-testid="rule-and-add">{t('rules.ed.andAdd')}</button>
        </div>
        <span class="help" data-testid="rule-and-help">{t(full ? 'rules.ed.andFull' : 'rules.ed.andHelp')}</span>
      </div>
    </div>
  {/if}
  {#each errors as e}<span class="err" data-testid="rule-field-error" data-field="and">{e}</span>{/each}
</div>

<style>
  .conds {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .row {
    display: grid;
    grid-template-columns: 8.5rem minmax(0, 1fr);
    gap: var(--s1) var(--s2);
    align-items: start;
    padding: var(--s1) 0;
    border-top: 1px solid var(--border);
  }
  .lab {
    font-size: var(--t1);
    font-weight: 600;
    padding-top: var(--s1);
  }
  .ctl {
    border: 0;
    padding: 0;
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .inline {
    display: flex;
    align-items: center;
    gap: var(--s2);
    flex-wrap: wrap;
  }
  .help,
  .unit {
    font-size: var(--t1);
    color: var(--muted);
  }
  .err {
    font-size: var(--t1);
    color: var(--bad-ink);
  }
  .inp {
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    font-family: inherit;
  }
  .conds[data-bad='true'] .inp {
    border-color: var(--bad);
  }
  @media (max-width: 40rem) {
    .row {
      grid-template-columns: 1fr;
    }
  }
</style>
