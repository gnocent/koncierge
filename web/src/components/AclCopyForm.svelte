<script lang="ts">
  // The rights of an account given to another: who from, who to, then the preview draws each ACL of the source going across. A click on
  // an ACL of the drawing takes it out of the copy (or puts it back) and the preview follows at once; typing in a field brings the
  // button of the preview back. Nothing is written before the confirmation, and then it is asked of a second operator where the cluster
  // says so. What does not travel with the ACLs, the quotas and the password, is said under the drawing.
  import { setContext, untrack } from 'svelte';
  import type { ACL, ActionBody, ActionResult, Quota, SecurityRights } from '../lib/api';
  import { COPY_CONTEXT, notCopied, toggleWithout } from '../lib/aclCopy';
  import { t, tk, tn } from '../lib/i18n';
  import { limitText, principalOf } from '../lib/security';
  import ActionPanel from './ActionPanel.svelte';

  let {
    cluster,
    start,
    quotas,
    rights,
    onclose,
    ondone,
  }: {
    cluster: string;
    /** The account it starts from, the one it goes to, or the plan of the assistant that fills the form. */
    start: { from?: string; to?: string; plan?: ActionBody };
    /** Every quota of the cluster, null when they were not read. */
    quotas: Quota[] | null;
    /** The accounts that the page holds, with their SCRAM credentials; null when they were not read. */
    rights: SecurityRights | null;
    onclose: () => void;
    ondone?: (result?: ActionResult) => void;
  } = $props();

  const plan = untrack(() => start.plan?.copy);
  let from = $state(untrack(() => plan?.from ?? start.from ?? ''));
  let to = $state(untrack(() => plan?.to ?? start.to ?? ''));
  /** The ACLs of the source that a click took out of the copy. */
  let without = $state.raw<ACL[]>(untrack(() => plan?.without ?? []));
  /** Set by a click on the drawing: the preview follows each one. A field typed in puts it off. */
  let live = $state(false);

  const request = $derived.by((): ActionBody | null => {
    const source = principalOf(from);
    const target = principalOf(to);
    if (!source || !target) return null;
    return { kind: 'acl.create', copy: { from: source, to: target, ...(without.length ? { without } : {}) } };
  });

  function pick(acl: ACL) {
    without = toggleWithout(without, acl);
    live = true;
  }

  const quotaWords = (list: { key: string; value: number }[]) => list.map((q) => `${limitText(q.key, q.value)} ${tk(`security.users.quotaKey.${q.key}`, {}, q.key)}`).join(', ');
  function said(): string {
    const n = notCopied(principalOf(from), quotas, rights?.accounts, rights?.accounts_more ?? 0);
    if (!n.read) return t('aclCopy.notCopied.unread');
    const limits = [quotaWords(n.quotas), n.clients ? tn('aclCopy.notCopied.clients', n.clients) : ''].filter(Boolean).join(', ');
    if (limits) return t(n.password ? 'aclCopy.notCopied.both' : 'aclCopy.notCopied.quotas', { quotas: limits });
    return n.password ? t('aclCopy.notCopied.password') : '';
  }
  setContext(COPY_CONTEXT, { pick, said });
</script>

<ActionPanel {cluster} title={t('aclCopy.title')} help={t('aclCopy.help')} {request} label={t('aclCopy.confirm')} {live} steady={live} previewFirst={!!start.plan} {onclose} {ondone}>
  <label class="grow">
    {t('aclCopy.from')}
    <input
      type="text"
      autocomplete="off"
      spellcheck="false"
      placeholder="User:alice"
      bind:value={from}
      oninput={() => {
        live = false;
        without = [];
      }}
      data-testid="acl-copy-from"
    />
  </label>
  <label class="grow">
    {t('aclCopy.to')}
    <input type="text" autocomplete="off" spellcheck="false" placeholder="User:bob" bind:value={to} oninput={() => (live = false)} data-testid="acl-copy-to" />
  </label>
</ActionPanel>
