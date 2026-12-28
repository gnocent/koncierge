<script lang="ts">
  import { session } from '../../lib/session.svelte';
  // Where the dates of a subject come from, said in one place: the topic of the registry (exact dates), or what Koncierge saw between
  // two readings (bounded ones); and, when the topic is not read, why — a refusal with the line that would grant the right, a reading
  // under way, a cluster that does not answer, no topic at all. Records of the topic that match no version of this registry are said too.
  import Icon from '../Icon.svelte';
  import { copyText } from '../../lib/clipboard';
  import type { SchemaHistory } from '../../lib/api';
  import { dateTime, num, timeOfDay } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { topicShare, versionCounts } from '../../lib/schemaHistory';

  let { history, base }: { history: SchemaHistory; base: string } = $props();
  const topic = $derived(history.topic);
  const counts = $derived(versionCounts(history.changes));
  const since = $derived(history.since_ms ? dateTime(history.since_ms).slice(0, 10) : '');
  const elsewhere = $derived(!!topic.host && !!topic.topic);
  let copied = $state(-1);
  async function copy(i: number, line: string) {
    if (await copyText(line)) copied = i;
  }
  const settings = '/settings?section=clusters';
</script>

<div data-testid="schema-source" data-state={topic.state}>
  {#if topic.state === 'denied'}
    <div class="src warn" data-testid="schema-source-denied">
      <Icon name="lock" size={16} />
      <div>
        <b>{t('sreg.src.denied', { topic: topic.topic ?? '' })}</b>{#if topic.denied_since}, {t('sreg.src.deniedAt', { at: timeOfDay(topic.denied_since) })}{/if}.
        {t('sreg.src.deniedWhy', { since })}
        {#each topic.copy ?? [] as line, i (i)}
          <code class="line mono" data-testid="schema-source-acl">{line}</code>
          <span class="row"><button type="button" class="act sm" onclick={() => copy(i, line)} data-testid="schema-source-copy">{copied === i ? t('sreg.src.copied') : t('sreg.src.copy')}</button></span>
        {/each}
        <span class="row">
          {#if session.info?.super}<a data-go class="act sm" href="/koncierge/rights" data-testid="schema-source-rights">{t('sreg.src.rights')}</a>{/if}
          <a data-go class="act sm" href={settings} data-testid="schema-source-clear">{t('sreg.src.clear')}</a>
        </span>
      </div>
    </div>
  {:else if topic.state === 'reading' || topic.state === 'starting'}
    <div class="src" data-testid="schema-source-reading">
      <Icon name="info" size={16} />
      <div>
        <b>{t('sreg.src.reading', { topic: topic.topic ?? '', pct: topicShare(topic) })}</b>
        {#if topic.state === 'reading'}({t('sreg.src.records', { next: num(topic.next - topic.start), end: num(topic.end - topic.start) })}){/if}. {t('sreg.src.readingMore')}
        <div class="prog"><i style:width={`${topicShare(topic)}%`}></i></div>
      </div>
    </div>
  {:else if topic.state === 'failing'}
    <div class="src warn" data-testid="schema-source-failing">
      <Icon name="info" size={16} />
      <div>
        <b>{topic.failing_since
            ? t('sreg.src.failing', { topic: topic.topic ?? '', host: topic.host ?? '', at: timeOfDay(topic.failing_since) })
            : t('sreg.src.failingNow', { topic: topic.topic ?? '', host: topic.host ?? '' })}</b>
        {t('sreg.src.failingMore')}
      </div>
    </div>
  {:else if topic.state === 'absent'}
    <div class="src" data-testid="schema-source-absent">
      <Icon name="info" size={16} />
      <div>
        <b>{t('sreg.src.absent', { topic: topic.topic ?? '', host: topic.host ?? '' })}</b> {t('sreg.src.absentMore', { since })} <a href={settings} data-testid="schema-source-set">{t('sreg.src.set')}</a>
      </div>
    </div>
  {:else if topic.state === 'off'}
    <div class="src" data-testid="schema-source-off">
      <Icon name="info" size={16} />
      <div>
        <b>{t('sreg.src.off')}</b> {t('sreg.src.offMore', { since })} <a href={settings} data-testid="schema-source-set">{t('sreg.src.set')}</a>
      </div>
    </div>
  {:else}
    <div class="src" data-testid="schema-source-live">
      <Icon name="events" size={16} />
      <div>
        <b>{t('sreg.src.live', { topic: topic.topic ?? '' })}</b>{#if elsewhere && topic.host !== ''}{' '}{t('sreg.src.host', { host: topic.host ?? '' })}{/if}, {t('sreg.src.readTo', { at: topic.read_to ? timeOfDay(topic.read_to, true) : '—' })}.
        {t('sreg.src.counts', { versions: counts.versions, exact: counts.exact })}
        {#if since}{t('sreg.src.levels', { since })}{/if}
        <span class="muted">{t('sreg.src.verified')}</span>
      </div>
    </div>
  {/if}
  {#if topic.foreign > 0}
    <div class="src warn" data-testid="schema-source-foreign">
      <Icon name="caution" size={16} />
      <div><b>{t('sreg.src.foreign', { n: num(topic.foreign), topic: topic.topic ?? '' })}</b> {t('sreg.src.foreignMore')} <a href={settings}>{t('sreg.src.set')}</a></div>
    </div>
  {/if}
</div>

<style>
  .src {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    margin: var(--s2) 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
    font-size: var(--t1);
  }
  /* The command to copy is one long word: the text gives way, not the banner. */
  .src > div {
    min-width: 0;
  }
  .src.warn {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 8%, var(--surface));
  }
  .line {
    display: block;
    margin: var(--s1) 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well);
    overflow-wrap: anywhere;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .prog {
    height: 5px;
    margin-top: var(--s1);
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .prog i {
    display: block;
    height: 100%;
    background: var(--series-1);
  }
</style>
