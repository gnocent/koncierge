<script lang="ts">
  // The settings of a connector: four families to read, the faulty one in red, or the whole as Connect takes it, copied with its secrets
  // masked.
  import Card from '../../components/frame/Card.svelte';
  import type { Connector } from '../../lib/api/ecosystem';
  import { copyText } from '../../lib/clipboard';
  import { t } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import { isReference, MASK, rawSettings, settings } from './config';

  let { connector, raw = false, base }: { connector: Connector; raw?: boolean; base: string } = $props();

  const groups = $derived(settings({ config: connector.config, type: connector.type, causes: connector.causes, words: { t } }));
  const text = $derived(rawSettings(connector.config));
  let copied = $state<boolean | null>(null);
  async function copy() {
    copied = await copyText(JSON.stringify({ name: connector.name, config: JSON.parse(text) }, null, 2));
  }
</script>

<Card testid="connector-config">
  {#if !groups.length}
    <p class="muted">{t('csheet.cfg.none')}</p>
  {:else if raw}
    <div class="raw" data-testid="connector-config-raw">
      <button type="button" class="btn" data-testid="connector-config-copy" onclick={copy}>{copied === null ? t('csheet.cfg.copy') : t(copied ? 'csheet.cfg.copied' : 'csheet.cfg.copyFailed')}</button>
      <pre>{text}</pre>
    </div>
  {:else}
    <div class="families" data-testid="connector-config-families">
      {#each groups as g (g.family)}
        <section data-family={g.family}>
          <h3>{t(`csheet.cfg.${g.family}`)}</h3>
          <dl>
            {#each g.entries as e (e.key)}
              <div class:hot={e.hot} class:inherited={e.inherited} data-testid="connector-config-entry" data-key={e.key}>
                <dt>{e.key}</dt>
                <dd class:masked={e.shown === MASK} class:reference={isReference(e.shown)}>{e.shown}</dd>
              </div>
            {/each}
          </dl>
          {#if g.family === 'form' && connector.sink}
            <p class="expected" data-testid="sink-converter">{t('connect.sink.converter')} <span class="mono">{connector.sink.converter ?? t('connect.sink.converterWorker')}</span></p>
            {#each connector.sink.subjects as s (s.subject)}
              <p class="expected" data-testid="sink-subject" data-topic={s.topic}>
                {t('connect.sink.subject')} <a class="mono" href={href(`${base}/schemas`, { subject: s.subject })}>{s.subject} ↗</a>
                {#if s.version}{t('connect.sink.version', { v: s.version, type: s.type ?? '' })}{/if}
              </p>
            {/each}
          {/if}
        </section>
      {/each}
    </div>
  {/if}
</Card>

<style>
  .families {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(420px, 100%), 1fr));
    align-content: start;
    gap: var(--s2) var(--s5);
  }
  .expected {
    margin: var(--s1) 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .expected .mono {
    font-size: inherit;
  }
  h3 {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t3);
  }
  dl {
    margin: 0;
  }
  dl div {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0 var(--s4);
    padding: var(--s2) 0;
    border-bottom: 1px solid color-mix(in srgb, var(--border) 60%, transparent);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    font-weight: 600;
    overflow-wrap: anywhere;
    text-align: right;
  }
  /* What is not the value itself: hidden, or a reference to it. */
  dd.masked,
  dd.reference {
    font-family: var(--mono);
    font-weight: 400;
    color: var(--muted);
  }
  .hot dd {
    color: var(--bad-ink);
  }
  .inherited dd {
    font-weight: 400;
    color: var(--muted);
  }
  .raw {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--s2);
  }
  pre {
    margin: 0;
    max-width: 100%;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: var(--t2);
    line-height: 21px;
  }
</style>
