<script lang="ts">
  // The platform accesses, a section of the settings that the file does not hold: secrets kept in the database, created and revoked at once.
  // The list, the form of a new access (PlatformForm), the secret shown once (PlatformSecret) and the confirmation of a revocation, which
  // is on the line itself. Outside the directory mode, or with the MCP server off, the routes are not there and the section says why.
  import { onMount } from 'svelte';
  import PlatformForm from './PlatformForm.svelte';
  import PlatformSecret from './PlatformSecret.svelte';
  import { ApiError, platformApi, type PlatformAccess } from '../lib/api';
  import { dateTime, duration } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { platformState } from '../lib/platformState.svelte';
  import { enc } from '../lib/router.svelte';

  let { unavailable = null }: { unavailable?: 'local' | 'mcp' | null } = $props();

  type Mode = 'list' | 'form' | 'secret';
  let mode = $state<Mode>('list');
  let created = $state.raw<(PlatformAccess & { secret: string }) | null>(null);
  let confirming = $state<number | null>(null);
  let revoked = $state('');
  let busy = $state(false);
  let failure = $state('');

  const list = $derived(platformState.list);
  const ago = (ms: number) => t('group.ago', { d: duration(Date.now() - ms) });

  onMount(() => {
    if (!unavailable) void platformState.refresh();
    // The secret goes with the section.
    return () => (created = null);
  });

  const closeSecret = () => {
    created = null;
    mode = 'list';
    void platformState.refresh();
  };

  async function revoke(a: PlatformAccess) {
    if (busy) return;
    busy = true;
    failure = '';
    try {
      await platformApi.revoke(a.id);
      revoked = a.name;
      confirming = null;
    } catch (e) {
      // Already gone: the list says so.
      if (e instanceof ApiError && e.status === 404) confirming = null;
      else failure = (e as Error).message;
    } finally {
      busy = false;
    }
    await platformState.refresh();
  }
</script>

<section class="pane" aria-label={t('settings.platform.name')} data-testid="platform-pane">
  {#if unavailable}
    <div class="phd"><h3>{t('settings.platform.name')}</h3></div>
    <div class="bar warn" role="status" data-testid="platform-unavailable" data-why={unavailable}>
      <span><b>{t(unavailable === 'local' ? 'settings.platform.local.title' : 'settings.platform.mcp.title')}</b> {t(unavailable === 'local' ? 'settings.platform.local.body' : 'settings.platform.mcp.body')}</span>
    </div>
    <p class="nt">{t(unavailable === 'local' ? 'settings.platform.local.how' : 'settings.platform.mcp.how')}</p>
  {:else if mode === 'form'}
    <PlatformForm
      oncancel={() => (mode = 'list')}
      oncreated={(a) => {
        created = a;
        revoked = '';
        mode = 'secret';
      }}
    />
  {:else if mode === 'secret' && created}
    <PlatformSecret {created} onclose={closeSecret} />
  {:else}
    <div class="phd">
      <h3>{t('settings.platform.name')}</h3>
      <span class="tg hot">{t('settings.applies.tag.hot')}</span>
      <span class="muted">{t('settings.platform.group')} {t('settings.platform.groupNote')}</span>
      <span class="spacer"></span>
      {#if list?.length}<button type="button" class="go" onclick={() => (mode = 'form')} data-testid="platform-new">{t('settings.platform.new')}</button>{/if}
    </div>
    {#if platformState.failure}
      <p class="fail" role="alert" data-testid="platform-error">{t('common.error', { msg: platformState.failure })}</p>
    {:else if !list}
      <p class="muted loading">{t('common.loading')}</p>
    {:else}
      {#if revoked}<div class="toast cold" role="status" data-testid="platform-revoked">{t('settings.platform.revoked', { name: revoked })}</div>{/if}
      {#if failure}<p class="fail" role="alert">{t('common.error', { msg: failure })}</p>{/if}
      <p class="nt">{t('settings.platform.lead')}</p>
      {#if list.length === 0}
        <div class="nf" data-testid="platform-empty">
          <h3>{t('settings.platform.empty.title')}</h3>
          <p class="muted">{t('settings.platform.empty.body')}</p>
          <button type="button" class="go" onclick={() => (mode = 'form')} data-testid="platform-first">{t('settings.platform.empty.first')}</button>
        </div>
      {:else}
        <ul class="accs" data-testid="platform-list">
          {#each list as a (a.id)}
            <li class="acc" class:dim={confirming !== null && confirming !== a.id} data-testid="platform-row" data-name={a.name}>
              <div>
                <div class="nm">{a.name}</div>
                <div class="meta">{t('settings.platform.created', { by: a.created_by, when: dateTime(a.created_ms) })}</div>
              </div>
              <div>
                <div class="kv">
                  <span class="k">{t('settings.platform.groups', { n: a.groups.length })}</span>
                  {#if a.groups.length === 1}
                    <span class="dn" title={a.groups[0]}>{a.groups[0]}</span>
                  {:else}
                    <details class="more">
                      <summary><span class="dn" title={a.groups[0]}>{a.groups[0]}</span><span class="chip">+{a.groups.length - 1}</span></summary>
                      <ul class="dnfull">{#each a.groups as g (g)}<li>{g}</li>{/each}</ul>
                    </details>
                  {/if}
                </div>
                <div class="kv">
                  <span class="k">{t('settings.platform.ips')}</span>
                  <div class="ips">{#each a.allowed_ips as ip (ip)}<span class="ip">{ip}</span>{/each}</div>
                </div>
              </div>
              <div class="kv last">
                <span class="k">{t('settings.platform.lastUse')}</span>
                {#if a.last_used_ms}<span class="tg ok">{ago(a.last_used_ms)}</span>{:else}<span class="tg cold">{t('settings.platform.never')}</span>{/if}
                <a class="small" href="/audit?platform={enc(a.name)}" data-testid="platform-audit-link">{t('settings.platform.audit')}</a>
              </div>
              <div class="revoke">
                <button type="button" class="act danger" aria-label={t('settings.platform.revokeAria', { name: a.name })} disabled={busy} onclick={() => (confirming = confirming === a.id ? null : a.id)} data-testid="platform-revoke">{t('settings.platform.revoke')}</button>
              </div>
              {#if confirming === a.id}
                <div class="box confirm" role="alertdialog" aria-label={t('settings.platform.confirm.aria')} data-testid="platform-confirm">
                  <h5>{t('settings.platform.confirm.title', { name: a.name })}</h5>
                  <p><b>{t('settings.platform.confirm.effect')}</b> {t('settings.platform.confirm.effectBody')}</p>
                  <p class="muted small">{t('settings.platform.confirm.noBack')}</p>
                  <div class="row actions">
                    <button type="button" class="dangerGo" disabled={busy} onclick={() => revoke(a)} data-testid="platform-confirm-go">{t('settings.platform.confirm.go')}</button>
                    <button type="button" onclick={() => (confirming = null)} data-testid="platform-confirm-keep">{t('settings.platform.confirm.keep')}</button>
                  </div>
                </div>
              {/if}
            </li>
          {/each}
        </ul>
        <p class="muted small">{t('settings.platform.fixed')}</p>
      {/if}
    {/if}
  {/if}
</section>

<style>
  .pane {
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    padding: var(--s3) var(--s3);
    min-width: 0;
    display: grid;
    gap: var(--s2);
    align-content: start;
    container-type: inline-size;
  }
  .pane > :global(*) {
    min-width: 0;
  }
  .phd {
    display: flex;
    align-items: center;
    gap: var(--s2);
    flex-wrap: wrap;
  }
  .phd h3 {
    margin: 0;
    font-size: var(--t3);
  }
  .nt {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
    max-width: 46rem;
  }
  .small {
    font-size: var(--t1);
  }
  .fail {
    margin: 0;
    color: var(--bad-ink);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .bar {
    display: flex;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    font-size: var(--t1);
  }
  .bar.warn {
    background: var(--note);
    border-color: var(--note-border);
    color: var(--note-ink);
  }
  .toast {
    padding: var(--s2) var(--s2);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--ok) 9%, var(--panel));
    border: 1px solid color-mix(in srgb, var(--ok) 40%, var(--border));
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .toast.cold {
    background: color-mix(in srgb, var(--warn) 10%, var(--panel));
    border-color: color-mix(in srgb, var(--warn) 45%, var(--border));
  }
  .nf {
    display: grid;
    gap: var(--s1);
    justify-items: start;
    padding: var(--s2) 0;
  }
  .nf h3 {
    margin: 0;
  }
  .accs {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s2);
  }
  .acc {
    display: grid;
    grid-template-columns: minmax(0, 11rem) minmax(0, 1fr) minmax(0, 10rem) auto;
    gap: var(--s2) var(--s4);
    align-items: start;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
  }
  .acc.dim {
    opacity: 0.6;
  }
  .acc > :global(*) {
    min-width: 0;
  }
  .nm {
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .meta {
    font-size: var(--t1);
    color: var(--muted);
    margin-top: var(--s1);
  }
  .kv {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s1);
    min-width: 0;
  }
  .kv + .kv {
    margin-top: var(--s2);
  }
  .k {
    font-size: var(--t1);
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--muted);
  }
  .last {
    justify-items: start;
    gap: var(--s1);
  }
  .dn {
    font-family: var(--mono);
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
    flex: 0 1 auto;
  }
  details.more > summary {
    display: flex;
    gap: var(--s1);
    align-items: center;
    min-width: 0;
    cursor: pointer;
    list-style: none;
  }
  details.more > summary::-webkit-details-marker {
    display: none;
  }
  details.more > summary::before {
    content: '▸';
    color: var(--muted);
    flex: none;
    font-size: var(--t1);
  }
  details.more[open] > summary::before {
    content: '▾';
  }
  .chip {
    flex: none;
    white-space: nowrap;
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 500;
  }
  .dnfull {
    margin: var(--s1) 0 0;
    padding: 0;
    list-style: none;
    display: grid;
    gap: var(--s1);
  }
  .dnfull li {
    font-family: var(--mono);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .ips {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .ip {
    font-family: var(--mono);
    font-size: var(--t1);
    padding: 0 var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well);
    overflow-wrap: anywhere;
  }
  .tg {
    display: inline-flex;
    align-items: center;
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
    white-space: nowrap;
    line-height: 1.5;
    width: max-content;
    max-width: 100%;
  }
  .tg.hot {
    background: color-mix(in srgb, var(--ok) 14%, var(--surface));
    border-color: color-mix(in srgb, var(--ok) 40%, var(--border));
    color: var(--ok-ink);
  }
  .tg.ok {
    color: var(--ok-ink);
  }
  .tg.cold {
    color: var(--muted);
  }
  @container (max-width: 46rem) {
    .acc {
      grid-template-columns: minmax(0, 1fr);
    }
    .revoke {
      justify-self: start;
    }
  }
  .box {
    grid-column: 1 / -1;
    display: grid;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    border: 1px solid color-mix(in srgb, var(--bad) 50%, var(--border));
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
  }
  .box h5 {
    margin: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .box p {
    margin: 0;
    font-size: var(--t1);
  }
  .box p.small {
    font-size: var(--t1);
  }
  .actions {
    gap: var(--s2) var(--s2);
  }
  button.danger {
    color: var(--bad-ink);
    border-color: color-mix(in srgb, var(--bad) 45%, var(--border));
  }
  button.danger:hover {
    border-color: var(--bad);
  }
  .dangerGo {
    background: color-mix(in srgb, var(--bad) 72%, #000);
    color: #fff;
    border: 1px solid var(--bad);
    font-weight: 600;
  }
  .go {
    background: var(--go-bg);
    color: var(--go-ink);
    border-color: var(--go-border);
    font-weight: 600;
    box-shadow: var(--go-shadow);
  }
</style>
