<script lang="ts">
  // One rule in its cell: its sign, the measure of the moment, its small drawing, when it would ring, and the way to the rule. A rule cut here
  // that is true, or one past its threshold, takes the name of the problem: its measure moves under it. The long name stays in the bubble.
  import type { GroupModel } from '../../../lib/groupModel';
  import { t } from '../../../lib/i18n';
  import Mini from './Mini.svelte';
  import { condition, longName, measureSay, ruleName } from './say';
  import Sign from './Sign.svelte';
  import type { Rule } from './watch';

  let { rule, model, href, picked, onpick }: { rule: Rule; model: GroupModel; href: string; picked: boolean; onpick: (kind: string) => void } = $props();

  const hot = $derived(rule.state === 'past' || (rule.state === 'off' && rule.true));
  const sign = $derived(rule.state === 'calm' ? 'tick' : rule.state === 'off' ? 'hush' : rule.state === 'past' ? 'past' : 'dash');
  const state = $derived(rule.name ? '' : t(`gsettings.state.${rule.state === 'off' ? (rule.cut ?? 'environment') : rule.state}`));
</script>

<div
  class="cell"
  class:hot
  class:picked
  title={state ? `${longName(rule)}, ${state}` : longName(rule)}
  data-testid={rule.name ? 'group-rule' : 'group-shipped'}
  data-kind={rule.name ? undefined : rule.kind}
  data-active={rule.name ? undefined : rule.state !== 'off'}
  data-name={rule.name}
  data-crossed={rule.name ? rule.state === 'ringing' : undefined}
>
  <button type="button" class="line" aria-pressed={picked} onclick={() => onpick(rule.kind)}><Sign kind={sign} /><b>{hot ? ruleName(rule) : rule.name ? rule.name : measureSay(rule, model)}</b></button>
  <span class="drawn">
    <Mini {rule} {model} onpick={() => onpick(rule.kind)} />
    <a data-go {href} title={t('gsettings.open')} aria-label="{t('gsettings.open')} : {longName(rule)}" data-testid={rule.name ? 'group-rule-link' : undefined}>↗</a>
  </span>
  {#if hot}
    <b>{measureSay(rule, model)}</b>
    <span class="muted">{t(rule.state === 'off' ? 'gsettings.notHere' : 'gsettings.notRung')}</span>
  {:else}
    <span class="muted">{rule.name ? measureSay(rule, model) : condition(rule)}</span>
  {/if}
</div>

<style>
  .cell.picked {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
    border-radius: var(--r1);
  }
  /* The whole cell chooses; the link stays above. */
  button {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font-family: inherit;
    font-size: inherit;
    text-align: left;
    box-shadow: none;
    cursor: pointer;
  }
  button::after {
    content: '';
    position: absolute;
    inset: 0;
  }
  a {
    position: relative;
    z-index: 1;
  }
  .cell {
    position: relative;
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: var(--s1);
    min-width: 0;
    padding: var(--s2) var(--s3);
    font-size: var(--t1);
  }
  .cell.hot {
    border: 1.5px solid var(--warn);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--warn) 9%, var(--surface));
  }
  .line,
  .drawn {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  b {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .drawn :global(.mini) {
    flex: 1;
  }
  a {
    flex: none;
    font-weight: 600;
    text-decoration: none;
  }
  .muted {
    color: var(--muted);
  }
</style>
