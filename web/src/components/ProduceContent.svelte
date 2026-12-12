<script lang="ts">
  // What the messages of a request to produce say, for who reads the request: the key, the value and the headers as the masking of
  // their own rights shows them (the approver), or as typed (the author). A field that the masking hid is said so, with its rule; a
  // value hidden whole, because it cannot be decoded and a rule aims at a field in it, is said so too.
  import type { ProducedPreviewMessage, ShownValue } from '../lib/api';
  import { t } from '../lib/i18n';

  let { messages }: { messages: ProducedPreviewMessage[] } = $props();

  const OPEN = 3;
  const shown = $derived(messages.filter((m) => m.content));
  const text = (v: ShownValue) => (v.format ? v.text : '');
</script>

<section class="content" aria-label={t('produce.content.title')} data-testid="produce-content">
  <h4>{t('produce.content.title')}</h4>
  <p class="muted small">{t('produce.content.note')}</p>
  {#each shown as m (m.index)}
    {@const c = m.content!}
    {@const whole = c.value.reason === 'undecodable'}
    <details open={m.index < OPEN} data-testid={`produce-content-${m.index}`}>
      <summary><b>{t('produce.message.n', { n: m.index + 1 })}</b> <span class="mono muted key">{text(c.key)}</span></summary>
      <dl>
        <dt>{t('messages.key')}</dt>
        <dd>{#if c.key.format}<pre class="mono" data-testid={`produce-content-key-${m.index}`}>{c.key.text}</pre>{:else}<span class="muted">{t('action.produce.noKey')}</span>{/if}</dd>
        <dt>{t('messages.value')}</dt>
        <dd>
          {#if whole}
            <p class="whole" data-testid={`produce-content-whole-${m.index}`}>{t('produce.content.whole')}</p>
          {:else}
            <pre class="mono" data-testid={`produce-content-value-${m.index}`}>{c.value.text}</pre>
          {/if}
        </dd>
        {#if c.headers && Object.keys(c.headers).length}
          <dt>{t('produce.content.headers')}</dt>
          <dd>
            <ul class="headers" data-testid={`produce-content-headers-${m.index}`}>
              {#each Object.entries(c.headers) as [name, value] (name)}<li class="mono">{name}={value}</li>{/each}
            </ul>
          </dd>
        {/if}
      </dl>
      {#if c.masked?.length}
        <ul class="masked" data-testid={`produce-content-masked-${m.index}`}>
          {#each c.masked as f (f.path + f.rule)}
            <li>
              <code>{f.path}</code>
              {#if f.targets?.length}{t('masking.undecoded', { paths: f.targets.map((x) => x.path).join(', ') })}{:else}{t('masking.tip', { method: f.method, rule: f.rule, category: f.category })}{/if}
            </li>
          {/each}
        </ul>
      {/if}
    </details>
  {/each}
</section>

<style>
  .content {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  h4 {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  p {
    margin: 0;
  }
  .small {
    font-size: var(--t1);
  }
  details {
    border: 1px solid var(--border);
    border-radius: var(--r1);
    padding: var(--s1) var(--s2);
    background: var(--surface);
    min-width: 0;
  }
  summary {
    cursor: pointer;
    font-size: var(--t1);
    min-width: 0;
  }
  .key {
    display: inline-block;
    max-width: min(100%, 24rem);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: bottom;
  }
  dl {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    min-width: 0;
  }
  pre {
    margin: 0;
    max-height: 14rem;
    overflow: auto;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--well);
    font-size: var(--t1);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .whole {
    padding: var(--s1) var(--s2);
    border: 1px dashed var(--border-strong);
    border-radius: var(--r1);
    background: var(--layer);
    color: var(--warn-ink);
  }
  .headers,
  .masked {
    margin: 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  .headers li,
  .masked li {
    overflow-wrap: anywhere;
  }
  .masked {
    margin-top: var(--s1);
    color: var(--warn-ink);
  }
</style>
