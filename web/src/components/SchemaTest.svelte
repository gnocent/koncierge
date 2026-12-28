<script lang="ts">
  // A schema pasted to be tested against a subject, as the next version of it:
  // the registry says whether it would take it, at the level that applies, and why
  // not when it would not. A read, open to every role: nothing is registered,
  // whatever the answer. The type is the one of the subject, to be changed by hand.
  import { ApiError, api, type SchemaCompat, type SchemaType } from '../lib/api';
  import { t, type Key } from '../lib/i18n';
  import Blocks, { type Choice } from './Blocks.svelte';
  import Icon from './Icon.svelte';

  let { cluster, subject, type, level, onclose, onresult }: {
    cluster: string;
    subject: string;
    type: SchemaType;
    level: string;
    onclose: () => void;
    /** The answer about the text on screen, for the page to draw; null once there is none. */
    onresult: (r: SchemaCompat | null) => void;
  } = $props();

  const TYPES: SchemaType[] = ['AVRO', 'PROTOBUF', 'JSON'];

  // The type of the subject until another is picked.
  let picked = $state<SchemaType | null>(null);
  const kind = $derived(picked ?? type);
  let text = $state('');
  let busy = $state(false);
  let failure = $state('');
  let result = $state.raw<SchemaCompat | null>(null);
  // What the answer was asked for: another schema or another type takes the answer away.
  let tested = $state('');
  let asked = 0;

  const key = $derived(`${kind}\n${text}`);
  const shown = $derived(result && tested === key ? result : null);
  const choices = $derived(TYPES.map((v): Choice<SchemaType> => ({ value: v, text: t(`schemas.type.${v}` as Key) })));

  $effect(() => {
    onresult(shown);
    return () => onresult(null);
  });
  let area = $state<HTMLTextAreaElement>();
  function another() {
    text = '';
    area?.focus();
  }

  async function run(e: SubmitEvent) {
    e.preventDefault();
    if (!text.trim() || busy) return;
    const [wanted, id] = [key, ++asked];
    busy = true;
    failure = '';
    try {
      const r = await api.schemaCompat(cluster, subject, { schema: text, type: kind });
      if (id !== asked) return;
      result = r;
      tested = wanted;
    } catch (err) {
      if (id !== asked) return;
      result = null;
      failure = err instanceof ApiError && err.code === 'invalid_schema' ? t('schemas.test.invalid', { msg: err.message }) : t('common.error', { msg: (err as Error).message });
    }
    busy = false;
  }
</script>

<section class="panel test rise" aria-label={t('schemas.test.title', { subject })} data-tall data-testid="schema-test">
  <header>
    <h3>{t('schemas.test.title', { subject })}</h3>
    <span class="spacer"></span>
    <button type="button" class="close" aria-label={t('common.close')} onclick={onclose} data-testid="schema-test-close">×</button>
  </header>
  <p class="help" data-testid="schema-test-help">{t('schemas.test.help', { level })}</p>

  <form onsubmit={run} novalidate>
    <Blocks label={t('schemas.test.type')} {choices} value={kind} onchange={(v: SchemaType) => (picked = v)} name="schema-test-type" />
    <label class="schema">
      <span>{t('schemas.test.schema')}</span>
      <textarea class="mono" rows="8" spellcheck="false" autocomplete="off" placeholder={t('schemas.test.placeholder')} bind:value={text} bind:this={area} data-testid="schema-test-text"></textarea>
    </label>
    <div class="go">
      <button type="submit" class="run" disabled={!text.trim() || busy} data-testid="schema-test-run">{busy ? t('schemas.test.running') : t('schemas.test.run')}</button>
    </div>
  </form>

  {#if failure}<p class="banner warn" role="alert" data-testid="schema-test-error">{failure}</p>{/if}

  {#if shown}
    <div class="result" role="status" data-testid="schema-test-result" data-compatible={shown.compatible} data-note={shown.note ?? ''}>
      {#if shown.note === 'new_subject'}
        <p class="verdict ok" data-testid="schema-test-verdict"><Icon name="check" size={16} /> <span>{t('schemas.test.new')}</span></p>
      {:else if shown.compatible}
        <p class="verdict ok" data-testid="schema-test-verdict"><Icon name="check" size={16} /> <span>{t('schemas.test.ok')}</span></p>
      {:else}
        <p class="verdict bad" data-testid="schema-test-verdict"><Icon name="cross" size={16} /> <span>{t('schemas.test.bad')}</span></p>
        <h4>{t('schemas.test.reasons')}</h4>
        {#if shown.messages.length}
          <ul data-testid="schema-test-reasons">
            {#each shown.messages as m (m)}<li class="mono" data-testid="schema-test-reason">{m}</li>{/each}
          </ul>
        {:else}
          <p class="muted small" data-testid="schema-test-noreason">{t('schemas.test.noReason')}</p>
        {/if}
      {/if}
      {#if shown.compatible && shown.level === 'NONE' && !shown.note}<p class="muted small" data-testid="schema-test-none">{t('schemas.test.none')}</p>{/if}
      <p class="muted small" data-testid="schema-test-level" data-level={shown.level}>{t('schemas.test.level', { level: shown.level })}</p>
      {#if shown.diff?.fields}
        <p class="again">
          <button type="button" class="act sm" onclick={() => area?.focus()} data-testid="schema-test-fix">{t('sch.test.fix')}</button>
          <button type="button" class="act sm" onclick={another} data-testid="schema-test-another">{t('sch.test.another')}</button>
        </p>
      {/if}
    </div>
  {/if}
</section>

<style>
  .test {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
    border-color: var(--accent);
    box-shadow: var(--shadow), inset 3px 0 0 var(--accent);
    scroll-margin-top: var(--sticky-top);
  }
  header {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s1);
  }
  h3 {
    margin: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  h4 {
    margin: var(--s1) 0 var(--s1);
    font-size: var(--t1);
  }
  .close {
    padding: 0 var(--s2);
    border: none;
    background: none;
    box-shadow: none;
    font-size: var(--t3);
    line-height: 1.3;
    color: var(--muted);
  }
  .close:hover {
    color: var(--text);
  }
  .help {
    margin: 0 0 var(--s2);
    font-size: var(--t1);
  }
  .small {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  form {
    display: grid;
    gap: var(--s2);
  }
  .schema {
    display: grid;
    gap: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  textarea {
    width: 100%;
    box-sizing: border-box;
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    line-height: 1.4;
    color: var(--text);
    white-space: pre;
    resize: vertical;
  }
  .go {
    display: flex;
    align-items: center;
    gap: var(--s3);
  }
  .run {
    font-weight: 500;
    padding-block: var(--s1);
    border-color: var(--accent);
    color: var(--accent);
  }
  .result {
    margin-top: var(--s2);
    padding-top: var(--s2);
    border-top: 1px solid var(--tile-border);
  }
  .verdict {
    display: flex;
    align-items: flex-start;
    gap: var(--s1);
    margin: 0;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    font-size: var(--t1);
    font-weight: 500;
  }
  .verdict :global(svg) {
    flex: none;
    margin-top: var(--s1);
  }
  .verdict.ok {
    color: var(--ok-ink);
    background: color-mix(in srgb, var(--ok) 10%, transparent);
  }
  .verdict.bad {
    color: var(--bad-ink);
    background: color-mix(in srgb, var(--bad) 10%, transparent);
  }
  .again {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: var(--s2) 0 0;
  }
  ul {
    margin: 0;
    padding-left: var(--s4);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  li {
    margin-bottom: var(--s1);
  }
</style>
