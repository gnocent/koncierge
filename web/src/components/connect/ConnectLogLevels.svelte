<script lang="ts">
  // The log levels of a Connect cluster (figure 7b): a class or a package goes to a level for a while, on every worker, and Koncierge puts
  // the level of origin back at the end. The lines not rendered are read from the panel (never from Connect); "put back now" is the same
  // gesture towards the level of origin. Operators of a cluster open to actions only: a reader sees the lines, no form.
  import type { ActionBody, ConnectLogLevel } from '../../lib/api';
  import { timeOfDay } from '../../lib/format';
  import { t, tk, type Key } from '../../lib/i18n';
  import ActionPanel from '../ActionPanel.svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';

  let { cluster, connect, levels, read = true, canAct, reachable = true, onchanged }: { cluster: string; connect: string; levels: ConnectLogLevel[]; read?: boolean; canAct: boolean; reachable?: boolean; onchanged: () => void } = $props();

  const LEVELS = ['ERROR', 'WARN', 'INFO', 'DEBUG', 'TRACE'];
  const MINUTES = [5, 15, 30, 60];
  // Proposed: the classes of Connect that one looks at most; any other class or package is typed.
  const PROPOSED = ['org.apache.kafka.connect.runtime', 'org.apache.kafka.connect.runtime.distributed', 'org.apache.kafka.connect.runtime.WorkerSinkTask', 'org.apache.kafka.connect.runtime.WorkerSourceTask'];

  let opened = $state(false);
  let logger = $state('');
  let level = $state<string | null>(null);
  let minutes = $state<number | null>(null);
  /** The line that "put back now" is on, when it is. */
  let reverting = $state<ConnectLogLevel | null>(null);

  const loggerChoices = $derived<Choice<string>[]>(PROPOSED.map((v) => ({ value: v, text: v.replace('org.apache.kafka.connect.', '…'), tag: undefined })));
  const levelChoices = $derived<Choice<string>[]>(LEVELS.map((v) => ({ value: v, text: v })));
  const minuteChoices = $derived<Choice<number>[]>(MINUTES.map((v) => ({ value: v, text: v === 60 ? t('connect.log.hour') : t('connect.log.min', { n: v }) })));

  const request = $derived.by((): ActionBody | null => {
    if (reverting) return { kind: 'connector.log', connect, logger: reverting.logger, log_level: reverting.before };
    const l = logger.trim();
    return opened && l && level && minutes ? { kind: 'connector.log', connect, logger: l, log_level: level, minutes } : null;
  });
  const said = $derived(minutes ? t('connect.log.back', { time: timeOfDay(Date.now() + minutes * 60_000) }) : undefined);

  // The failure said in the language of the screen from its code; the English text of the server only when the code is unknown or absent.
  const why = (l: ConnectLogLevel) => (l.failure_code ? tk(`connect.log.failure.${l.failure_code}`, {}, l.error ?? l.failure_code) : (l.error ?? ''));

  // A return made in part says how far it went, and what follows depends on the state: the loop goes on for a line that is preparing or
  // running (at its date, or at once when it is due), a line that changed or failed waits for a person.
  const progress = (l: ConnectLogLevel): string | null => {
    if (!(l.rendered > 0 && l.rendered < l.total) || l.state === 'abandoned') return null;
    const a = { n: l.rendered, total: l.total, level: l.before };
    if (l.state === 'changed' || l.state === 'failed') return t('connect.log.partManual', a);
    // A line that waits (closed, moved, mute, journal, partial) is not promised the next turn of the loop.
    if (l.wait) return t('connect.log.partOnly', a);
    return l.due_ms > Date.now() ? t('connect.log.partUntil', { ...a, time: timeOfDay(l.due_ms) }) : t('connect.log.partLoop', a);
  };

  function close() {
    opened = false;
    reverting = null;
  }
  function done() {
    close();
    logger = '';
    level = null;
    minutes = null;
    onchanged();
  }
</script>

<div class="levels" data-testid="connect-log">
  <h5>{t('connect.log.title')}</h5>
  {#each levels as l (l.id)}
    <div class="line" data-testid="connect-log-line" data-logger={l.logger} data-state={l.state} data-wait={l.wait ?? ''}>
      <p>
        <span class="mono">{l.logger}</span>
        {l.level} · {t('connect.log.origin', { level: l.before })}
        {#if l.state === 'running' || l.state === 'preparing'}
          · {t(l.due_ms > Date.now() ? 'connect.log.until' : 'connect.log.over', { time: timeOfDay(l.due_ms) })}{#if l.author}{t('connect.log.by', { author: l.author })}{/if}
        {/if}
      </p>
      {#if progress(l)}<p class="small" data-testid="connect-log-progress">{progress(l)}</p>{/if}
      {#if l.wait}<p class="muted small" data-testid="connect-log-wait">{t(`connect.log.wait.${l.wait}` as Key)}</p>{/if}
      {#if l.state === 'changed'}<p class="banner warn" data-testid="connect-log-changed">{t('connect.log.changed')}</p>{/if}
      {#if l.state === 'failed'}<p class="banner warn" data-testid="connect-log-failed">{why(l) ? t('connect.log.failed', { why: why(l) }) : t('connect.log.failedNoWhy')}</p>{/if}
      {#if l.state === 'abandoned'}<p class="banner warn" data-testid="connect-log-abandoned">{l.failure_code && l.failure_code !== 'cluster_gone' ? t('connect.log.abandonedWhy', { why: why(l), level: l.level, before: l.before }) : t('connect.log.abandoned', { level: l.level, before: l.before })}</p>{/if}
      {#if canAct}
        <button type="button" class="act" data-testid="connect-log-revert" disabled={!reachable} onclick={() => { opened = false; reverting = l; }}>{t('connect.log.revert', { level: l.before })}</button>
      {/if}
    </div>
  {:else}
    {#if read}
      <p class="muted small" data-testid="connect-log-none">{t('connect.log.none')}</p>
    {/if}
  {/each}
  {#if !read}<p class="banner warn small" data-testid="connect-log-unread">{t('connect.log.unread')}</p>{/if}

  {#if canAct && !opened && !reverting}
    <button type="button" class="act" data-testid="connect-log-open" disabled={!reachable} onclick={() => (opened = true)}>{t('connect.log.open')}</button>
  {/if}

  {#if canAct && (opened || reverting)}
    {#key reverting?.id ?? 'new'}
      <ActionPanel
        {cluster}
        title={reverting ? t('connect.log.revertTitle', { logger: reverting.logger }) : t('connect.log.formTitle', { name: connect })}
        help={t('connect.log.help')}
        {request}
        label={reverting ? t('connect.log.revert', { level: reverting.before }) : t('connect.log.confirm')}
        onclose={close}
        ondone={done}
      >
        {#if !reverting}
          <Blocks label={t('connect.log.logger')} choices={loggerChoices} value={PROPOSED.includes(logger) ? logger : null} onchange={(v: string) => (logger = v)} name="connect-log-logger" />
          <label class="typed">
            <span class="lb">{t('connect.log.typed')}</span>
            <input type="text" class="mono" bind:value={logger} data-testid="connect-log-logger-input" spellcheck="false" autocomplete="off" />
          </label>
          <Blocks label={t('connect.log.level')} choices={levelChoices} value={level} onchange={(v: string) => (level = v)} name="connect-log-level" />
          <Blocks label={t('connect.log.for')} choices={minuteChoices} value={minutes} onchange={(v: number) => (minutes = v)} name="connect-log-minutes" {said} />
        {/if}
      </ActionPanel>
    {/key}
  {/if}
</div>

<style>
  .levels {
    margin: var(--s1) 0 var(--s2);
  }
  h5 {
    margin: var(--s2) 0 var(--s1);
  }
  .line {
    padding: var(--s1) 0;
  }
  p {
    margin: var(--s1) 0;
  }
  .line p > .mono {
    display: block;
  }
  .small {
    font-size: var(--t1);
  }
  .typed {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    flex: 1 1 100%;
  }
  .typed input {
    flex: 1 1 18rem;
  }
</style>
