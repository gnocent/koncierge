<script lang="ts">
  // What the configuration file holds, in force: read only. The server reads it before it can reach the database, so it is changed in the
  // file, then the server restarts. The values are those of `GET /settings/bootstrap`; a secret is never shown, only "set" or "absent".
  // The known keys stand in four boxes; any other one the route sends is folded under them.
  import { onMount } from 'svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import { ApiError } from '../../lib/api';
  import { copyText } from '../../lib/clipboard';
  import { dateTime, timeOfDay } from '../../lib/format';
  import { t, tk, tn } from '../../lib/i18n';
  import { settingsApi } from '../../lib/settings';
  import { bootRows, span, tail, type BootRow } from './defaults';
  import { panel } from './panel.svelte';

  let { onlost }: { onlost: () => void } = $props();

  let raw = $state.raw<Record<string, unknown> | null>(null);
  let failure = $state('');
  let copied = $state(false);

  onMount(async () => {
    try {
      raw = await settingsApi.bootstrap();
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) onlost();
      else failure = (e as Error).message;
    }
  });

  const rows = $derived(raw ? bootRows(raw) : null);
  const file = $derived(typeof raw?.path === 'string' ? raw.path : '');
  const readAt = $derived(typeof raw?.read_at === 'number' ? raw.read_at : 0);
  const command = $derived(`koncierge check -config ${file || '<file>'}`);
  const tls = $derived(!!rows?.boxes[0].rows.find((r) => r.path === 'server.tls.enabled')?.value);

  /** The word of a value of a box; the value as it is when it has none. */
  function word(r: BootRow): string {
    const v = r.value;
    if (r.path === 'server.tls.enabled') return t(v ? 'settingsDefaults.file.tls.on' : 'settingsDefaults.file.tls.off');
    if (r.path === 'auth.allow_unauthenticated_network') return t(v ? 'settingsDefaults.file.open.on' : 'settingsDefaults.file.open.off');
    if (r.path === 'auth.mode') return tk(`settingsDefaults.auth.ldap.fact.accounts.${v}`, {}, String(v));
    if (r.path.endsWith('_seconds') && typeof v === 'number') {
      const [n, unit] = span(v);
      return t(`settingsDefaults.file.span.${unit}`, { n });
    }
    if (typeof v === 'boolean') return t(v ? 'settings.form.boot.yes' : 'settings.form.boot.no');
    return v === null || v === undefined || v === '' ? '—' : String(v);
  }

  const read = $derived(Date.now() - readAt < 86_400_000 ? t('settingsFrame.verdict.at', { time: timeOfDay(readAt) }) : dateTime(readAt));
  async function copy() {
    copied = await copyText(command);
  }

  $effect(() => {
    if (!raw) return;
    panel.side = side;
    panel.said = { kind: 'file', tls };
    return () => {
      panel.side = undefined;
      panel.said = null;
    };
  });
</script>

{#snippet value(r: BootRow)}
  {#if r.set !== undefined}
    <span class="secret" data-secret={r.set ? 'set' : 'absent'}>{t(!r.set ? 'settings.form.boot.absent' : r.path === 'auth.bootstrap_password' ? 'settingsDefaults.file.password' : 'settings.form.boot.set')}</span>
  {:else if r.list}
    {r.list.join(', ') || '—'}
  {:else if r.path.endsWith('_dir')}
    <span title={String(r.value)}>{tail(String(r.value))}</span>
  {:else}
    {word(r)}
  {/if}
{/snippet}

<div class="file" data-testid="settings-bootstrap">
  <p class="sub">{t('settingsDefaults.file.sub')}</p>
  {#if failure}
    <p class="bad" role="alert">{t('common.error', { msg: failure })}</p>
  {:else if !rows}
    <p class="muted loading">{t('common.loading')}</p>
  {:else}
    <div class="boxes">
      {#each rows.boxes as box (box.id)}
        <section>
          <h4><CurveIcon name={box.picto} size={24} testid="settings-boot-picto" />{tk(`settingsDefaults.file.${box.id}`)}</h4>
          <dl>
            {#each box.rows as r (r.path)}
              <dt title={r.path}>{tk(`settingsDefaults.file.row.${r.path}`)}</dt>
              <dd data-boot={r.path}>{@render value(r)}</dd>
            {/each}
          </dl>
        </section>
      {/each}
    </div>
    <details>
      <summary>{tn('settingsDefaults.file.more', rows.rest.length + 1)}</summary>
      <dl class="rest">
        {#each rows.rest as r (r.path)}
          <dt>{tk(`settings.form.boot.${r.path}`, {}, r.path)} <span class="key mono">{r.path}</span></dt>
          <dd data-boot={r.path}>{@render value(r)}</dd>
        {/each}
        <dt>{t('settings.form.boot.ldap')} <span class="key mono">auth.ldap</span></dt>
        <dd>{t('settings.form.boot.ldapBase')}</dd>
      </dl>
    </details>
    <span class="muted">{t('settingsDefaults.file.change')}</span>
    <ol class="steps">
      <li><span class="head"><span class="n">1</span><b>{t('settingsDefaults.file.step1')}</b></span><span class="muted">{t('settingsDefaults.file.step1.sub')}</span></li>
      <li><span class="head"><span class="n">2</span><b>{t('settingsDefaults.file.step2')}</b></span><code class="mono" data-testid="settings-boot-command" title={command}>koncierge check -config …</code></li>
      <li><span class="head"><span class="n">3</span><b>{t('settingsDefaults.file.step3')}</b></span><span class="muted">{t('settingsDefaults.file.step3.sub')}</span></li>
    </ol>
  {/if}
</div>

{#snippet side()}
  <div class="about">
    <h4><CurveIcon name="note" size={18} testid="settings-boot-picto" /><span>{file.split('/').at(-1)}</span></h4>
    <p class="at mono" data-testid="settings-boot-file" title={file}>{tail(file)}</p>
    <dl class="facts">
      {#if readAt}<dt>{t('settingsDefaults.file.read')}</dt><dd>{read}</dd>{/if}
      <dt>{t('settingsDefaults.file.applies')}</dt><dd>{t('settingsDefaults.file.applies.value')}</dd>
      <dt>{t('settingsDefaults.file.secrets')}</dt><dd>{t('settingsDefaults.file.secrets.value')}</dd>
    </dl>
    <p>{t('settingsDefaults.file.since')}</p>
    <button type="button" onclick={copy}>{t(copied ? 'settingsDefaults.file.copied' : 'settingsDefaults.file.copy')}</button>
  </div>
{/snippet}

<style>
  .file {
    display: grid;
    grid-template-rows: auto 1fr auto auto auto;
    gap: var(--s2);
    min-width: 0;
    container-type: inline-size;
    font-size: var(--t1);
  }
  .sub {
    margin: 0;
    color: var(--muted);
  }
  .boxes {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--s2);
  }
  section {
    padding: var(--s2) var(--s3) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: linear-gradient(var(--well), var(--surface) 40%, var(--surface) 80%, var(--well));
    min-width: 0;
  }
  h4 {
    display: flex;
    gap: var(--s2);
    align-items: center;
    margin: 0 0 var(--s3);
    font-size: var(--t2);
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s2) var(--s3);
    margin: 0;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  summary {
    cursor: pointer;
    color: var(--accent);
  }
  .rest {
    margin-top: var(--s2);
  }
  .key {
    display: block;
    font-size: var(--t1);
  }
  .steps {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: var(--s4);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: grid;
    align-content: center;
    gap: var(--s2);
    min-height: 7rem;
    padding: var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    position: relative;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  li:not(:last-child)::after {
    content: '→';
    position: absolute;
    right: calc(-1 * var(--s4) + 0.3rem);
    top: 40%;
    color: var(--muted);
  }
  code {
    font-size: var(--t1);
  }
  .head {
    display: flex;
    gap: var(--s2);
    align-items: center;
    font-size: var(--t2);
  }
  .n {
    display: inline-grid;
    flex: none;
    place-items: center;
    width: 1.6rem;
    height: 1.6rem;
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    background: var(--well);
    font-size: var(--t1);
    font-weight: 700;
  }
  @container (max-width: 640px) {
    .boxes,
    .steps {
      grid-template-columns: minmax(0, 1fr);
    }
    li {
      min-height: 0;
    }
    li:not(:last-child)::after {
      content: none;
    }
  }
  .about {
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .about h4 {
    margin-bottom: var(--s1);
  }
  .at {
    margin: 0 0 var(--s2);
    color: var(--muted);
  }
  .facts {
    margin-bottom: var(--s2);
  }
</style>
