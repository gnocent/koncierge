<script lang="ts">
  // The access to a resource (D3 c19, TO-17), as dots: a row per principal, a dot per operation, filled when allowed, crossed when
  // denied, hollow when no ACL says anything. Presentation only, for any resource (a topic here, a group in lot C): it takes the
  // lines as the API gives them (`principals` of a ResourceAccess) and calls nothing. The ACLs that decide a dot are in its bubble.
  import type { Effect, Right } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import { aclText } from '../../lib/security';
  import { tip } from '../../lib/tip';

  let { principals, principalHref }: { principals: { principal: string; rights: Right[] }[]; principalHref: (principal: string) => string } = $props();

  // The operations in the usual order of Kafka, then any other one as the API names it.
  const ORDER = ['Read', 'Write', 'Describe', 'Create', 'Delete', 'Alter', 'DescribeConfigs', 'AlterConfigs', 'All'];
  const ops = $derived(
    [...new Set(principals.flatMap((p) => p.rights.map((r) => r.operation)))].sort((a, b) => {
      const [i, j] = [ORDER.indexOf(a), ORDER.indexOf(b)];
      return (i < 0 ? ORDER.length : i) - (j < 0 ? ORDER.length : j) || a.localeCompare(b);
    }),
  );
  const word = (e: Effect) => t(`donnees.access.${e}` as 'donnees.access.allow');
  const mark = (e: Effect) => (e === 'deny' ? '✕' : e === 'allow' ? '●' : '○');
  const why = (principal: string, op: string, r: Right | undefined) => {
    const e: Effect = r?.effect ?? 'none';
    const hosts = (r?.hosts ?? []).map((h) => `${h.host} ${word(h.effect)}`).join(', ');
    return [`${principal} · ${op} : ${word(e)}`, hosts ? t('donnees.access.hosts', { hosts }) : '', ...(r?.acls ?? []).map(aclText)].filter(Boolean).join('\n');
  };
</script>

{#if principals.length === 0}
  <p class="muted empty" data-testid="access-dots-empty">{t('donnees.access.empty')}</p>
{:else}
  <div class="dots" data-testid="access-dots">
    {#each principals as p (p.principal)}
      <div class="line" data-principal={p.principal}>
        <a class="who mono" href={principalHref(p.principal)} title={p.principal} data-testid="access-principal">{p.principal}</a>
        {#each ops as op (op)}
          {@const r = p.rights.find((x) => x.operation === op)}
          {@const e = r?.effect ?? 'none'}
          <span class="op {e}" data-op={op} data-effect={e} use:tip={why(p.principal, op, r)}>
            <b aria-hidden="true">{mark(e)}</b>{op}<span class="sr">{word(e)}</span>
          </span>
        {/each}
      </div>
    {/each}
  </div>
{/if}

<style>
  .dots {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
  }
  .who {
    flex: 1 1 8rem;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .empty {
    margin: 0;
    font-size: var(--t1);
  }
  /* Not `.dot`: app.css gives that class a 0.7rem round, which squashed the pills into one another. */
  .op {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    border-radius: var(--r2);
    border: 1px solid var(--border-strong);
    background: var(--surface);
    font-size: var(--t1);
  }
  .op b {
    font-size: var(--t1);
  }
  .op.none {
    color: var(--muted);
    border-style: dashed;
  }
  .op.allow {
    color: var(--ok-ink);
    border-color: color-mix(in srgb, var(--ok) 45%, transparent);
    background: color-mix(in srgb, var(--ok) 10%, transparent);
  }
  .op.deny {
    color: var(--bad-ink);
    border-color: color-mix(in srgb, var(--bad) 55%, transparent);
    background: color-mix(in srgb, var(--bad) 10%, transparent);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
</style>
