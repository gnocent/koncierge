<script lang="ts">
  // The secret of a platform access that was just created, shown this once with what to give the agent. It lives in this component only: it
  // is not in the address, not in the storage of the browser, and it goes when the section is closed.
  import { copyText } from '../lib/clipboard';
  import { t, tn } from '../lib/i18n';
  import type { PlatformAccess } from '../lib/api';

  let { created, onclose }: { created: PlatformAccess & { secret: string }; onclose: () => void } = $props();

  const address = `${location.origin}/mcp`;
  let copied = $state(false);
  const short = (dn: string) => `${dn.split(',')[0]},…`;
  const curl = $derived(
    `curl ${address} \\\n  -H 'Authorization: Bearer ${created.secret}' \\\n  -H 'X-Koncierge-On-Behalf-Of: ${t('settings.platform.secret.exampleUser')}' \\\n  -H 'Content-Type: application/json' \\\n  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'`,
  );

  async function copy() {
    copied = await copyText(created.secret);
  }
</script>

<section class="solo" aria-label={t('settings.platform.secret.title')} data-testid="platform-secret-panel">
  <div class="phd"><h3>{t('settings.platform.secret.title')}</h3></div>
  <div class="toast" role="status">{t('settings.platform.secret.done', { name: created.name })}</div>
  <div class="warnbox">
    <div>
      <b>{t('settings.platform.secret.once')}</b> {t('settings.platform.secret.onceBody')}
      <p>{tn('settings.platform.secret.valid', created.groups.length, { groups: created.groups.map(short).join(', ') })}</p>
    </div>
  </div>
  <div class="secretbox" role="group" aria-label={t('settings.platform.secret.label')}>
    <span class="v" data-testid="platform-secret">{created.secret}</span>
    <button type="button" onclick={copy} data-testid="platform-copy">{copied ? t('settings.platform.secret.copied') : t('settings.platform.secret.copy')}</button>
  </div>
  <h4>{t('settings.platform.secret.give')}</h4>
  <p class="nt">{t('settings.platform.secret.giveNote')}</p>
  <pre><span class="c">{t('settings.platform.secret.addressNote')}</span>
{address}
<span class="c">{t('settings.platform.secret.headersNote')}</span>
Authorization: Bearer {created.secret}
X-Koncierge-On-Behalf-Of: <span class="c">{t('settings.platform.secret.person')}</span></pre>
  <p class="after">{t('settings.platform.secret.try')}</p>
  <pre>{curl}</pre>
  <div class="bar"><span>{t('settings.platform.secret.refused', { ips: created.allowed_ips.join(', ') })}</span></div>
  <div class="row actions">
    <button type="button" class="go" onclick={onclose} data-testid="platform-close">{t('settings.platform.secret.close')}</button>
    <span class="muted small">{t('settings.platform.secret.closeNote')}</span>
  </div>
</section>

<style>
  .solo {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .phd h3,
  h4 {
    margin: 0;
    font-size: var(--t3);
  }
  h4 {
    font-size: var(--t2);
  }
  .toast,
  .bar {
    padding: var(--s2) var(--s2);
    border-radius: var(--r1);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .toast {
    background: color-mix(in srgb, var(--ok) 9%, var(--panel));
    border: 1px solid color-mix(in srgb, var(--ok) 40%, var(--border));
  }
  .bar {
    border: 1px solid var(--border);
    font-size: var(--t1);
  }
  .warnbox {
    padding: var(--s2) var(--s2);
    background: var(--note);
    border: 1px solid var(--note-border);
    border-left: 4px solid var(--warn);
    border-radius: var(--r1);
    color: var(--note-ink);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .warnbox p {
    margin: var(--s1) 0 0;
  }
  .secretbox {
    display: flex;
    gap: var(--s2);
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    padding: var(--s2) var(--s2);
    background: var(--well);
    border: 2px dashed var(--warn);
    border-radius: var(--r1);
    font-family: var(--mono);
    font-size: var(--t2);
    line-height: 1.4;
  }
  .secretbox .v {
    overflow-wrap: anywhere;
    word-break: break-all;
    min-width: 0;
    flex: 1 1 14rem;
  }
  .nt {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
    max-width: 46rem;
  }
  .after {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  pre {
    background: var(--well);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    padding: var(--s2) var(--s2);
    font-family: var(--mono);
    font-size: var(--t1);
    line-height: 1.55;
    margin: 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  pre .c {
    color: var(--muted);
  }
  .actions {
    gap: var(--s2) var(--s2);
  }
  .small {
    font-size: var(--t1);
  }
  .go {
    background: var(--go-bg);
    color: var(--go-ink);
    border-color: var(--go-border);
    font-weight: 600;
    box-shadow: var(--go-shadow);
  }
</style>
