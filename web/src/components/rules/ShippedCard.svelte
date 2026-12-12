<script lang="ts">
  // One problem that Koncierge recognises, as a card: what it says, where it is followed (the environment of this cluster ringed),
  // what it opened over 15 days, whether it rings.
  import { isShippedThreshold, type ShippedRule, type ShippedThreshold } from '../../lib/api';
  import { duration, timeOfDay, shortDate } from '../../lib/format';
  import { thrNum } from '../../lib/ruleSave';
  import { t, tn, tk } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import { unmeasuredKey } from '../../lib/shippedWords';

  let {
    rule,
    environments,
    here,
    onopen,
    now = Date.now(),
  }: {
    rule: ShippedRule | ShippedThreshold;
    /** All the environments, `undeclared` last. */
    environments: string[];
    /** The environment of the cluster, `undeclared` when it declares none. */
    here: string;
    onopen?: (kind: string) => void;
    now?: number;
  } = $props();

  // A shipped threshold is a rule with a value and a duration; its key is its name, and it keeps no history of alerts by day.
  const thr = $derived(isShippedThreshold(rule) ? rule : null);
  const key = $derived(isShippedThreshold(rule) ? rule.name : rule.kind);
  const excluded = $derived(isShippedThreshold(rule) ? false : rule.excluded);
  const days = $derived(isShippedThreshold(rule) ? [] : rule.days);
  const title = $derived(thr ? t(`rules.thr.${thr.name}.title` as never, { n: thrNum(thr.unit, thr.value) }) : tk(`alerts.kind.${key}`, {}, key));
  const sentence = $derived(thr ? t(`rules.thr.${thr.name}.cond` as never, { n: thrNum(thr.unit, thr.value), when: thr.for > 0 ? t('rules.thr.when', { d: duration(thr.for) }) : '' }) : tk(`issue.${key}.help`, {}, ''));
  // Measured on how many brokers: what the threshold is worked out from is not given by every agent.
  const unmeasured = $derived(thr && thr.measured < thr.brokers ? thr : null);
  const source = $derived(thr ? t(`rules.thr.${thr.name}.source` as never) : '');
  const envName = (e: string) => t(`home.environment.${e === 'undeclared' ? 'none' : e}` as never);
  const crossed = $derived(rule.state === 'crossed');
  const top = $derived(Math.max(1, ...days));
  const total = $derived(days.reduce((a, b) => a + b, 0));
  // Cut in every environment: it asks to be switched on, environment by environment.
  const offEverywhere = $derived(environments.every((e) => rule.off_in.includes(e)));
  const dayAt = (k: number) => now - (days.length - k) * 86_400_000;
  const settings = $derived(href('/settings', { section: 'alerts' }));
  const off = $derived(excluded || !rule.active);
  const healthLink = $derived(href('/koncierge/health'));
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div
  class="rc"
  class:off
  class:ring={crossed && rule.active}
  data-testid="shipped-rule"
  data-kind={key}
  data-threshold={thr ? 'true' : undefined}
  data-active={rule.active}
  data-excluded={excluded}
  data-state={rule.state}
  onclick={(e) => {
    if (!excluded && !(e.target as HTMLElement).closest('a')) onopen?.(key);
  }}
>
  <div class="rt">
    <b title={title}>{title}</b>
    <span class="kind">{t(thr ? 'rules.thr.kind' : 'rules.shipped.kind')}</span>
    {#if excluded}<span class="muted small" data-testid="shipped-note">{t('rules.shipped.excluded')}</span>
    {:else if !rule.cuttable}<span class="muted small" data-testid="shipped-note">{t('rules.shipped.fixed')}</span>
    {:else if offEverywhere && rule.default_off_in.length}<span class="muted small" data-testid="shipped-note">{t('rules.shipped.offDefault')}</span>
    {:else if !rule.active}<span class="muted small" data-testid="shipped-note">{t('rules.shipped.cutHere')}</span>{/if}
    {#if crossed && rule.active}<span class="ringing" data-testid="shipped-ringing">{rule.since ? t('rules.shipped.ringing', { when: timeOfDay(rule.since) }) : t('rules.shipped.ringingNoDate')}</span>{/if}
  </div>
  {#if sentence}<div class="rcond">{sentence}</div>{/if}
  {#if excluded}
    <div class="rfoot"><span>{t('rules.shipped.excluded.detail')} <a href={settings} data-testid="shipped-settings">{t('rules.shipped.settings')} ↗</a></span></div>
  {:else}
    {#if unmeasured}
      <div class="rfoot unmeasured" data-testid="shipped-unmeasured">
        <span>{t(unmeasuredKey(unmeasured.name, unmeasured.measured), { n: unmeasured.measured, m: unmeasured.brokers, source })}{#if unmeasured.name !== 'broker_restarts'} <a href={healthLink} data-testid="shipped-health">{t('rules.thr.health')} ↗</a>{/if}</span>
      </div>
    {/if}
    <div class="rfoot">
      <span class="envs">
        {#each environments as e (e)}
          {@const on = !rule.off_in.includes(e)}
          <span class:no={!on} class:here={e === here} data-testid="shipped-env" data-env={e} data-on={on} title={e === here ? t('rules.shipped.envHere', { env: envName(e) }) : t(on ? 'rules.shipped.envOn' : 'rules.shipped.envOff', { env: envName(e) })}>{envName(e)}</span>
        {/each}
      </span>
      <span class="spacer"></span>
      {#if offEverywhere && rule.default_off_in.length && !rule.active}
        <span>{t('rules.shipped.offAll')}</span>
      {:else if rule.active}
        <span data-testid="shipped-state">{thr && thr.measured === 0 ? t('rules.thr.noMeasure') : crossed ? tn('rules.shipped.objects', rule.objects ?? 0) : t('rules.shipped.calm')}</span>
        {#if days.length}
          <span class="mini" data-testid="shipped-days" title={t('rules.shipped.bars')} data-total={total}>
            {#each days as n, k}<i class:z={n === 0} style="--h:{n === 0 ? 0 : Math.max(10, Math.round((100 * n) / top))}" title="{shortDate(dayAt(k))} · {tn('rules.shipped.opened', n)}"></i>{/each}
          </span>
        {/if}
      {/if}
    </div>
  {/if}
</div>

<style>
  .rc {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s3) var(--s4);
    border: 1px solid var(--border);
    border-left: 4px solid var(--series-4);
    border-radius: var(--r2);
    background: var(--surface);
    min-width: 0;
    cursor: pointer;
  }
  .rc:hover {
    border-color: var(--accent);
  }
  .rc.off {
    background: var(--well);
    border-left-color: var(--border-strong);
  }
  .rc.off b {
    color: var(--muted);
  }
  .rc.ring {
    border-left-color: var(--bad);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--bad) 45%, transparent), var(--shadow);
  }
  .rt {
    display: flex;
    align-items: center;
    gap: var(--s2);
    flex-wrap: wrap;
  }
  .rt b {
    font-size: var(--t3);
    font-weight: 600;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .kind {
    font-size: var(--t1);
    padding: 0 var(--s1);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    color: var(--muted);
    background: var(--layer);
  }
  .rcond {
    font-size: var(--t1);
  }
  .rfoot {
    display: flex;
    align-items: center;
    gap: var(--s2);
    flex-wrap: wrap;
    font-size: var(--t1);
    color: var(--muted);
  }
  .spacer {
    flex: 1;
  }
  .small {
    font-size: var(--t1);
  }
  .envs {
    display: inline-flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .envs span {
    font-size: var(--t1);
    padding: 0 var(--s1);
    border-radius: var(--r1);
    border: 1px solid var(--ok);
    color: var(--ok-ink);
    background: color-mix(in srgb, var(--ok) 8%, var(--surface));
    line-height: 1.45;
  }
  .envs span.no {
    border-color: var(--border);
    color: var(--muted);
    background: none;
    text-decoration: line-through;
  }
  .envs span.here {
    outline: 2px solid var(--accent-ring);
  }
  .ringing {
    color: var(--bad-ink);
    font-weight: 600;
    font-size: var(--t1);
  }
  .mini {
    display: inline-flex;
    align-items: flex-end;
    gap: var(--s1);
    height: 20px;
    border-bottom: 1px solid var(--border-strong);
  }
  .mini i {
    display: block;
    width: 6px;
    height: max(calc(var(--h) * 1%), 2px);
    background: var(--warn);
    border-radius: 0;
  }
  .mini i.z {
    background: var(--border-strong);
  }
</style>
