<script lang="ts">
  // What the configuration file holds, in force: read only. The server reads it before it can reach the database, so it is changed in the
  // file, then the server restarts. The values are those of `GET /settings/bootstrap`; a secret is never shown, only "set" or "absent".
  // The rows follow what the server sends: the label of a key is the one of the catalogue when it has one, the key itself otherwise.
  import { onMount } from 'svelte';
  import { ApiError } from '../lib/api';
  import { dateTime } from '../lib/format';
  import { t, tk } from '../lib/i18n';
  import { settingsApi } from '../lib/settings';

  let { onlost }: { onlost: () => void } = $props();

  interface Row {
    path: string;
    /** A secret: only whether it is set. */
    set?: boolean;
    list?: string[];
    text?: string;
  }

  let rows = $state.raw<Row[] | null>(null);
  let file = $state('');
  let readAt = $state(0);
  let failure = $state('');

  const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);

  function flatten(v: unknown, path: string, out: Row[]) {
    if (isObject(v) && typeof v.set === 'boolean' && Object.keys(v).length === 1) out.push({ path, set: v.set });
    else if (isObject(v)) for (const [k, x] of Object.entries(v)) flatten(x, path ? `${path}.${k}` : k, out);
    else if (Array.isArray(v)) out.push({ path, list: v.map((x) => (isObject(x) ? JSON.stringify(x) : String(x))) });
    else if (typeof v === 'boolean') out.push({ path, text: v ? t('settings.form.boot.yes') : t('settings.form.boot.no') });
    else out.push({ path, text: v === null || v === undefined || v === '' ? '—' : String(v) });
  }

  onMount(async () => {
    try {
      const raw = await settingsApi.bootstrap();
      const out: Row[] = [];
      for (const [k, v] of Object.entries(raw)) {
        if (k === 'path' && typeof v === 'string') file = v;
        else if (k === 'read_at' && typeof v === 'number') readAt = v;
        else if (k !== 'auth' || !isObject(v)) flatten(v, k, out);
        // The directory is kept in the database: its own section says what it holds.
        else for (const [a, x] of Object.entries(v)) if (a !== 'ldap') flatten(x, `auth.${a}`, out);
      }
      rows = out;
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) onlost();
      else failure = (e as Error).message;
    }
  });
</script>

<div class="stack" data-testid="settings-bootstrap">
  <div class="bar warn" role="status">
    <span><b>{t('settings.form.boot.change')}</b> {t('settings.form.boot.why')}</span>
  </div>
  {#if failure}
    <p class="bad" role="alert">{t('common.error', { msg: failure })}</p>
  {:else if !rows}
    <p class="muted loading">{t('common.loading')}</p>
  {:else}
    <dl class="kvt">
      {#if file}
        <dt>{t('settings.form.boot.file')} <span class="key mono">-config</span></dt>
        <dd><span class="mono" data-testid="settings-boot-file">{file}</span>{#if readAt} · {t('settings.form.boot.readAt', { when: dateTime(readAt) })}{/if}</dd>
      {/if}
      {#each rows as r (r.path)}
        <dt>{tk(`settings.form.boot.${r.path}`, {}, r.path)} <span class="key mono">{r.path}</span></dt>
        <dd data-boot={r.path}>
          {#if r.set !== undefined}
            <span class="tg" class:hot={r.set} data-secret={r.set ? 'set' : 'absent'}>{r.set ? t('settings.form.boot.set') : t('settings.form.boot.absent')}</span>
          {:else if r.list}
            <span class="chips">{#each r.list as x}<span class="chip mono">{x}</span>{:else}—{/each}</span>
          {:else}
            <span class="mono">{r.text}</span>
          {/if}
        </dd>
      {/each}
      <dt>{t('settings.form.boot.ldap')} <span class="key mono">auth.ldap</span></dt>
      <dd>{t('settings.form.boot.ldapBase')}</dd>
    </dl>
    <p class="muted small">{t('settings.form.boot.check', { cmd: file ? `koncierge check -config ${file}` : 'koncierge check -config <file>' })}</p>
  {/if}
</div>

<style>
  .stack {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .bar {
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--note-border);
    background: var(--note);
    color: var(--note-ink);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .kvt {
    display: grid;
    grid-template-columns: minmax(10rem, 17rem) minmax(0, 1fr);
    gap: var(--s2) var(--s4);
    margin: 0;
    font-size: var(--t1);
  }
  @media (max-width: 620px) {
    .kvt {
      grid-template-columns: minmax(0, 1fr);
      gap: var(--s1);
    }
    dd {
      margin-bottom: var(--s1);
    }
  }
  dt {
    font-weight: 600;
  }
  dd {
    margin: 0;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .key {
    display: block;
    font-weight: 400;
    font-size: var(--t1);
    color: var(--muted);
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .chip {
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent);
  }
  .tg {
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
  }
  .tg.hot {
    background: color-mix(in srgb, var(--ok) 14%, var(--surface));
    border-color: color-mix(in srgb, var(--ok) 40%, var(--border));
    color: var(--ok-ink);
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
</style>
