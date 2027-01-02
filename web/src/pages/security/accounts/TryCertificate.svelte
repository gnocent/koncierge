<script lang="ts">
  // The panel that tries a certificate, or the name of one: the reader pastes it, the server says the name each listener that asks for a
  // certificate gives it and what that name may do. Open to a reader: nothing is written anywhere. What is sent is decided in the browser
  // (`outgoing`): never the text as pasted, and nothing at all when a private key is in it, the field emptied.
  import { untrack } from 'svelte';
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawFlow from '../../../components/group/draw/DrawFlow.svelte';
  import Icon from '../../../components/Icon.svelte';
  import { api, ApiError } from '../../../lib/api';
  import type { CertificateAccess, CertificateListener, CertificateTry, TriedCertificate } from '../../../lib/api/security';
  import { midCut } from '../../../lib/aclCopy';
  import { clusters } from '../../../lib/clusters.svelte';
  import { hasPrivateKey, outgoing, type Outgoing } from '../../../lib/certificate';
  import { dateTime, duration, fullDate, num, shortDate, shortTime } from '../../../lib/format';
  import type { Tint } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import { pageMark } from '../../../lib/pageMark';
  import { tip } from '../../../lib/tip';
  import Mark from '../Mark.svelte';
  import { listenerWhy } from './say';

  let { cluster, start = '', onclose }: { cluster: string; /** A name already written in the field: the account the panel was opened from. */ start?: string; onclose: () => void } = $props();

  let text = $state(untrack(() => start));
  let busy = $state(false);
  let answer = $state.raw<CertificateTry | null>(null);
  // What stands in place of the answer: a private key (emptied), nothing that can be sent, or a failure.
  let refusal = $state<'key' | 'missing' | 'trusted' | null>(null);
  let failure = $state('');
  let seq = 0;

  function forget() {
    // An answer on its way is for a text that is gone.
    seq++;
    busy = false;
    text = '';
    answer = null;
    failure = '';
    refusal = 'key';
  }
  /** A text that changes is no longer the one that was tried: the rights of a certificate never stand beside another one. */
  $effect(() => {
    void text;
    untrack(() => {
      seq++;
      busy = false;
      answer = null;
      failure = '';
    });
  });
  /** The private key is looked for at each change, so that it never waits for a click. */
  $effect(() => {
    // The message goes at the next try or paste (`check`), not when the emptied field is read again.
    if (hasPrivateKey(text)) untrack(forget);
  });
  /** At the paste and at the click: a key empties the field, a text with nothing to send is refused on the spot. */
  function check(): Extract<Outgoing, { kind: 'certificate' | 'name' }> | null {
    const o = outgoing(text);
    if (o.kind === 'key') forget();
    else if (o.kind === 'missing' || o.kind === 'trusted') {
      if (text.trim()) {
        refusal = o.kind;
        answer = null;
        failure = '';
      }
    } else {
      refusal = null;
      return o;
    }
    return null;
  }
  function pasted() {
    // The text is in the field once the paste is done.
    setTimeout(check, 0);
  }
  async function run() {
    const o = check();
    if (!o) return;
    const mine = ++seq;
    busy = true;
    failure = '';
    try {
      const got = await api.securityCertificate(cluster, o.kind === 'certificate' ? { certificate: o.certificate } : { name: o.name });
      if (mine === seq) answer = got;
    } catch (e) {
      if (mine !== seq) return;
      if (e instanceof ApiError && e.code === 'private_key') forget();
      else {
        answer = null;
        failure = t('securityCertificate.failed', { why: e instanceof Error ? e.message : String(e) });
      }
    } finally {
      if (mine === seq) busy = false;
    }
  }

  // --- the drawing ------------------------------------------------------------------------------
  const listeners = $derived(answer?.listeners ?? []);
  // A row holds a listener and what it gives, 14 pixels apart, at the least 78 high. The boxes are measured: a sentence may take two lines.
  let boxes = $state<number[]>([]);
  const ROW = $derived(Math.max(78, ...boxes.slice(0, listeners.length).map((h) => (h ?? 0) + 14)));
  const CARD = 170;
  const rows = $derived(Math.max(listeners.length, 1));
  const tall = $derived(rows * ROW);
  // What the card says of a certificate that is no ordinary one takes more lines: the drawing is as high as it.
  let cardH = $state(0);
  const height = $derived(Math.max(tall, CARD, cardH));
  const pad = $derived((height - tall) / 2);
  const middle = (i: number) => pad + i * ROW + ROW / 2;

  const cert = $derived<TriedCertificate | undefined>(answer?.certificate);
  // One that signs itself is taken by the broker that keeps it, and only by it: neither its dates nor its usage are then looked at.
  const bad = $derived(cert !== undefined && cert.state !== 'valid' && !cert.self_signed);
  const at = $derived(answer?.at ?? 0);
  const span = $derived(cert ? Date.parse(cert.not_after) - Date.parse(cert.not_before) : 0);
  const done = $derived(cert && span > 0 ? Math.min(1, Math.max(0, (at - Date.parse(cert.not_before)) / span)) : 0);
  // A certificate of some days ends at an hour that counts; one of a year needs its year.
  const SHORT = 60 * 24 * 3_600_000;
  const short = $derived(cert !== undefined && span < SHORT && Math.abs(Date.parse(cert.not_after) - at) < SHORT);
  const when = (iso: string) => (short ? `${shortDate(Date.parse(iso))} ${shortTime(Date.parse(iso))}` : fullDate(Date.parse(iso)));
  const validity = $derived.by(() => {
    if (!cert) return '';
    const from = Date.parse(cert.not_before);
    const to = Date.parse(cert.not_after);
    if (cert.state === 'expired') return t('securityCertificate.expired', { d: duration(at - to) });
    if (cert.state === 'not_yet') return t('securityCertificate.notYet', { d: duration(from - at) });
    if (cert.state === 'not_client') return t('securityCertificate.notClient');
    return t('securityCertificate.left', { d: duration(to - at) });
  });
  const refusedBy = $derived(cert?.state === 'expired' ? 'securityCertificate.refused.expired' : cert?.state === 'not_yet' ? 'securityCertificate.refused.notYet' : 'securityCertificate.refused.notClient');

  type Said = { tint: Tint; mark: 'allow' | 'deny' | 'partial' | 'none'; lines: string[]; dashed?: boolean; hatched?: boolean; bubble?: string };
  /** The machines of a right, three at the most; `places` of them all goes in the bubble. */
  const MACHINES = 3;
  const places = (l: string[]) => (l.length > MACHINES ? `${l.slice(0, MACHINES).join(', ')} ${t('securityAcl.plus', { n: num(l.length - MACHINES) })}` : l.join(', '));
  function rights(a: CertificateAccess | undefined): Omit<Said, 'dashed'> {
    if (!a) return { tint: 'plain', mark: 'none', hatched: true, lines: [t('securityCertificate.rights.unread')] };
    const acls = tn('securityCertificate.rights.acls', a.acl_count);
    if (!a.computed) return { tint: 'plain', mark: 'none', hatched: true, lines: [t('securityCertificate.rights.uncomputed', { acls })] };
    const extra = a.unknown ? [tn('securityCertificate.rights.hidden', a.unknown)] : [];
    if (a.super_user) return { tint: 'ok', mark: 'allow', lines: [t('securityCertificate.rights.super')] };
    // What holds from some machines only, then what some machines are refused among what is said above.
    const of = (key: 'readsFrom' | 'writesFrom' | 'readsExcept' | 'writesExcept', n: number, hosts: string[]) => (n ? [tn(`securityCertificate.rights.${key}`, n, { hosts: places(hosts) })] : []);
    const hosted = [...of('readsFrom', a.reads_hosts, a.read_hosts), ...of('writesFrom', a.writes_hosts, a.write_hosts)];
    const except = [...of('readsExcept', a.reads_except, a.read_except), ...of('writesExcept', a.writes_except, a.write_except)];
    const many = [a.read_hosts, a.write_hosts, a.read_except, a.write_except].filter((l) => l.length > MACHINES);
    const hostsBubble = many.length ? [...new Set(many.flat())].join(', ') : '';
    if (a.acl_count === 0) {
      // Without an ACL, what it may do comes from every account (`User:*`, the default of the brokers) or from some machines. « No right » is said
      // only when nothing is left and the brokers say that it is no super user, and the topics whose default is hidden may be open to it.
      const [r, w] = [a.reads_everyone, a.writes_everyone];
      const open = r && w ? [tn('securityCertificate.rights.bareBoth', r, { writes: num(w) })] : r ? [tn('securityCertificate.rights.bareReads', r)] : w ? [tn('securityCertificate.rights.bareWrites', w)] : [];
      const shown = [...open, ...hosted, ...except];
      const maybe = a.super_user === undefined ? t('securityAccounts.tag.maybe_super') : '';
      const bubble = [maybe, hostsBubble].filter(Boolean).join('\n');
      const lines = shown.length ? (open.length ? shown : [t('securityCertificate.rights.bare'), ...shown]) : [t(a.super_user === false && !a.unknown ? 'securityCertificate.rights.none' : 'securityCertificate.rights.bare')];
      return { tint: 'warn', mark: 'partial', lines: [...lines, ...extra], ...(bubble && { bubble }) };
    }
    const own = [a.reads ? tn('securityCertificate.rights.reads', a.reads) : '', a.writes ? tn('securityCertificate.rights.writes', a.writes) : ''].filter(Boolean);
    // What comes from every account, counted for reading and for writing: the larger of the two says nothing of the other.
    const [er, ew] = [a.reads_everyone, a.writes_everyone];
    const everyone = er && ew ? [t('securityCertificate.rights.everyoneBoth', { reads: num(er), writes: num(ew) })] : er ? [tn('securityCertificate.rights.everyoneReads', er)] : ew ? [tn('securityCertificate.rights.everyoneWrites', ew)] : [];
    const none = !own.length && !hosted.length;
    const first = [acls, none ? t('securityCertificate.rights.nothing') : own.join(', ')].filter(Boolean).join(t('al.colon'));
    return { tint: none ? 'plain' : 'ok', mark: none ? 'none' : 'allow', lines: [first, ...hosted, ...except, ...everyone, ...extra], ...(hostsBubble && { bubble: hostsBubble }) };
  }
  function said(l: CertificateListener): Said {
    if (l.state === 'not_given') return { tint: 'plain', mark: 'none', dashed: true, lines: [t('securityCertificate.notGiven', { listener: l.name })] };
    if (l.state === 'refused') return { tint: 'bad', mark: 'deny', lines: [t('securityCertificate.refused.rule')] };
    if (l.state === 'unknown') return { tint: 'plain', mark: 'none', hatched: true, lines: [t(l.why_code === 'disagree' ? 'securityCertificate.differs' : 'securityCertificate.unknown')], bubble: listenerWhy(l) };
    if (bad) return { tint: 'bad', mark: 'deny', lines: [t(refusedBy)] };
    return rights(l.access);
  }
  /** How a listener gave the name: the whole one by `DEFAULT` (or by no rule), the rule that took it otherwise; nothing when it gave none. */
  function ruleSaid(l: CertificateListener): string {
    if (l.state !== 'named') return '';
    if (!l.rule || l.rule_text === 'DEFAULT') return t('securityCertificate.listener.whole');
    return t(cert?.cn && l.principal === cert.cn ? 'securityCertificate.listener.ruleCn' : 'securityCertificate.listener.rule', { n: l.rule });
  }
  const drawn = $derived(listeners.map((l) => ({ l, s: said(l) })));

  const settings = $derived.by(() => {
    const s = answer?.settings;
    // Refused everywhere, by its dates or by the rules of each listener: what the brokers open is of no use to it.
    if (!s || bad || (answer?.listeners_read && listeners.length && listeners.every((l) => l.state === 'refused' || l.state === 'not_given'))) return '';
    const told = (value: string, declared?: boolean) => (declared ? t('securityAcl.sheet.declared', { value }) : value);
    const n = s.super_users?.length ?? 0;
    const supers = s.super_users_known ? tn('securityAccounts.fig.supers', n, { n: num(n) }) : t('securityAccounts.fig.supersUnknown');
    const open = t(s.allow_everyone_if_no_acl === undefined ? 'securityCertificate.settings.unknown' : s.allow_everyone_if_no_acl ? 'securityCertificate.settings.open' : 'securityCertificate.settings.closed');
    return `${told(supers, s.declared?.super_users)} · ${told(open, s.declared?.allow_everyone)}`;
  });
  const clusterName = $derived(clusters.byId(cluster)?.name ?? cluster);
</script>

<section class="panel try rise" aria-label={t('securityCertificate.title')} use:pageMark={'gesture'} data-testid="certificate-panel">
  <header>
    <h2>{t('securityCertificate.title')}</h2>
    <span class="on"><Icon name="cluster" size={13} /> {clusterName}</span>
    <span class="spacer"></span>
    <button class="close" aria-label={t('securityCertificate.close')} onclick={onclose} data-testid="certificate-close">×</button>
  </header>
  <p class="help">{t('securityCertificate.help')}</p>

  <div class="body">
    <div class="ask">
      <label for="certificate-input">{t('securityCertificate.field')}</label>
      <textarea id="certificate-input" class="mono" rows="7" spellcheck="false" autocomplete="off" bind:value={text} onpaste={pasted} data-testid="certificate-input"></textarea>
      <div><button type="button" class="see" disabled={busy || !text.trim()} onclick={run} data-testid="certificate-try">{busy ? t('securityCertificate.trying') : t('securityCertificate.try')}</button></div>
    </div>

    {#if refusal === 'key'}
      <div class="note bad" role="alert" data-testid="certificate-key">
        <CurveIcon name="lock" size={26} />
        <p><strong>{t('securityCertificate.key.title')}</strong> {t('securityCertificate.key.text')}</p>
      </div>
    {:else if refusal}
      <p class="note bad" role="alert" data-testid="certificate-missing">{t(`securityCertificate.${refusal}`)}</p>
    {:else if failure}
      <p class="note bad" role="alert" data-testid="certificate-failure">{failure}</p>
    {:else if answer}
      <div class="result" data-testid="certificate-result" data-state={cert?.state ?? 'name'}>
        <DrawDefs />
        <div class="draw" style:height={`${height}px`} style:grid-template-rows={`repeat(${rows}, ${ROW}px)`}>
          <div class="card" class:bad bind:offsetHeight={cardH} data-testid="certificate-card" data-state={cert?.state ?? 'name'}>
            <div class="who" use:tip={cert ? cert.subject : answer.name}>
              <CurveIcon name="certificate" size={26} />
              <strong>{midCut(cert ? cert.cn || cert.subject : answer.name, 28)}</strong>
            </div>
            {#if cert}
              <span class="muted sub" use:tip={cert.subject}>{midCut(cert.rest, 40)}</span>
              <dl>
                <dt>{t('securityCertificate.signedBy')}</dt>
                <dd use:tip={cert.issuer}>{midCut(cert.issuer_cn || cert.issuer, 24)}</dd>
                <dt>{t('securityCertificate.valid')}</dt>
                <dd class:badtext={bad} data-testid="certificate-validity">{validity}</dd>
              </dl>
              <div class="bar" class:bad class:past={!bad && cert.state !== 'valid'} style:--done={`${done * 100}%`}>
                <i></i>
                <b use:tip={t('securityCertificate.now')}></b>
              </div>
              <div class="dates muted" data-testid="certificate-dates"><span use:tip={dateTime(Date.parse(cert.not_before))}>{when(cert.not_before)}</span><span use:tip={dateTime(Date.parse(cert.not_after))}>{when(cert.not_after)}</span></div>
              {#if cert.state === 'valid'}<div class="now muted" style:--done={`${done * 100}%`}><span>{t('securityCertificate.now')}</span></div>{/if}
              {#if cert.authority}<p class="small">{t('securityCertificate.authority')}</p>{/if}
              {#if cert.self_signed}<p class="small muted" use:tip={t('securityCertificate.selfSignedHelp')} data-testid="certificate-self-signed">{t('securityCertificate.selfSigned')}</p>{/if}
              {#if cert.others}<p class="small muted">{tn('securityCertificate.others', cert.others)}</p>{/if}
            {:else}
              <span class="muted sub">{t('securityCertificate.typed')}</span>
              <p class="small muted">{t('securityCertificate.typedNote')}</p>
            {/if}
          </div>
          {#if listeners.length}
            <svg class="ribs a" {height} viewBox="0 0 100 {height}" preserveAspectRatio="none" aria-hidden="true">
              {#each drawn as d, i (d.l.name)}
                <DrawFlow points={[{ x: 0, y: height / 2, w: 22 }, { x: 100, y: middle(i), w: 22 }]} tint="plain" strong />
              {/each}
            </svg>
            <svg class="ribs b" {height} viewBox="0 0 100 {height}" preserveAspectRatio="none" aria-hidden="true">
              {#each drawn as d, i (d.l.name)}
                {#if !d.s.dashed}<DrawFlow points={[{ x: 0, y: middle(i), w: 22 }, { x: 100, y: middle(i), w: 22 }]} tint={d.s.hatched ? 'plain' : d.s.tint} strong missing={d.s.hatched} />{/if}
              {/each}
            </svg>
            {#each drawn as { l, s }, i (l.name)}
              <div class="listener" style:grid-row={i + 1} data-testid="certificate-listener" data-listener={l.name} data-state={l.state}>
                <strong use:tip={l.inter ? `${l.name} · ${t('securityCertificate.listener.inter')}` : l.name}>{midCut(l.name, 16)}</strong>
                <span class="muted" use:tip={l.rule_text}>{ruleSaid(l)}</span>
                {#if l.differs && l.why_code !== 'disagree'}<span class="differs">{t('securityCertificate.listener.differs')}</span>{/if}
              </div>
              <div class="out {s.tint}" class:dashed={s.dashed} class:hatched={s.hatched} style:grid-row={i + 1} bind:offsetHeight={boxes[i]} use:tip={s.bubble} data-testid="certificate-out" data-listener={l.name} data-tint={s.tint}>
                {#if l.state === 'named' && l.principal}<span class="principal" use:tip={l.principal}>{midCut(l.principal, 30)}</span>{/if}
                <span class="says">
                  <svg class="tick" width="18" height="18" viewBox="-1 -1 18 18" aria-hidden="true"><Mark x={0} y={0} state={s.mark} /></svg>
                  <span class="lines">{#each s.lines as line, k (k)}<span class:first={k === 0}>{line}</span>{/each}</span>
                </span>
              </div>
            {/each}
          {:else if answer.listeners_read}
            <p class="none" data-testid="certificate-none">{t('securityCertificate.none')}</p>
          {/if}
        </div>
        {#if !answer.listeners_read}<p class="small warn" data-testid="certificate-listeners-unread">{t('securityCertificate.unread')}</p>{/if}
        {#if answer.all_topics === false && listeners.some((l) => l.access?.computed)}<p class="small muted" data-testid="certificate-visible">{t('securityCertificate.rights.visible')}</p>{/if}
        {#if settings}<p class="small muted" data-testid="certificate-settings">{settings}</p>{/if}
      </div>
    {/if}
  </div>
</section>

<style>
  .try {
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
    border-color: var(--accent);
    box-shadow: var(--shadow), inset 3px 0 0 var(--accent);
    scroll-margin-top: var(--sticky-top);
    container-type: inline-size;
  }
  header {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s1);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .on {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .spacer {
    flex: 1;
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
  .help {
    margin: 0 0 var(--s2);
    font-size: var(--t1);
  }
  .body {
    display: grid;
    /* The proportions of the drawing: the field of 300 pixels, the rest for the result (card 270, listeners 150) at 1440; the same ratios narrower. */
    grid-template-columns: minmax(0, 27fr) minmax(0, 73fr);
    gap: var(--s3);
    align-items: start;
  }
  .ask {
    display: grid;
    gap: var(--s1);
  }
  .ask label {
    font-size: var(--t1);
    color: var(--muted);
  }
  textarea {
    width: 100%;
    box-sizing: border-box;
    resize: vertical;
    font-size: var(--t1);
  }
  .note {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--bad);
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--bad) 10%, var(--surface));
  }
  .note p {
    margin: 0;
  }
  .result {
    min-width: 0;
  }
  .draw {
    display: grid;
    grid-template-columns: minmax(0, 33fr) minmax(0, 7fr) minmax(0, 18.5fr) minmax(0, 7fr) minmax(0, 34.5fr);
    align-content: center;
  }
  .card {
    grid-column: 1;
    grid-row: 1 / -1;
    align-self: center;
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    min-width: 0;
  }
  .card.bad {
    border: 2px solid var(--bad);
  }
  .who {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .who strong {
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .sub {
    font-size: var(--t1);
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  dl {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: 0 var(--s2);
    margin: 0;
    font-size: var(--t1);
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
  .badtext {
    color: var(--bad-ink);
  }
  .bar {
    position: relative;
    height: 10px;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    overflow: hidden;
    background: linear-gradient(90deg, var(--well), var(--surface));
  }
  .bar i {
    position: absolute;
    inset: 0 auto 0 0;
    width: var(--done);
    background: linear-gradient(90deg, color-mix(in srgb, var(--ok) 25%, transparent), var(--ok));
  }
  .bar.bad i {
    width: 100%;
    background: linear-gradient(90deg, color-mix(in srgb, var(--bad) 25%, transparent), var(--bad));
  }
  .bar.past i {
    background: linear-gradient(90deg, transparent, var(--border-strong));
  }
  .bar b {
    position: absolute;
    top: -2px;
    bottom: -2px;
    left: var(--done);
    width: 2px;
    background: var(--text);
  }
  .dates {
    display: flex;
    justify-content: space-between;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .now {
    position: relative;
    height: 1.2em;
    font-size: var(--t1);
  }
  /* Under the mark, and never out of the bar: a new certificate has its mark at the start. */
  .now span {
    position: absolute;
    left: clamp(3em, var(--done), calc(100% - 3em));
    transform: translateX(-50%);
    white-space: nowrap;
  }
  .small {
    margin: 0;
    font-size: var(--t1);
  }
  .warn {
    color: var(--warn-ink);
  }
  .ribs {
    display: block;
    width: 100%;
    grid-row: 1 / -1;
  }
  .ribs.a {
    grid-column: 2;
  }
  .ribs.b {
    grid-column: 4;
  }
  .listener {
    grid-column: 3;
    align-self: center;
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    gap: 0;
    padding: var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    min-width: 0;
  }
  .listener span {
    font-size: var(--t1);
  }
  .differs {
    color: var(--warn-ink);
  }
  .out {
    grid-column: 5;
    align-self: center;
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    gap: 0;
    padding: var(--s2) var(--s3);
    min-width: 0;
    border: 1.5px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    color: var(--text);
  }
  .out.ok {
    border-color: var(--ok);
  }
  .out.warn {
    border-color: var(--warn);
  }
  .out.bad {
    border-color: var(--bad);
  }
  .out.dashed {
    border-style: dashed;
    background: transparent;
  }
  .out.hatched {
    background: repeating-linear-gradient(135deg, transparent 0 6px, var(--well) 6px 8px);
  }
  .see {
    font-weight: 500;
    padding-block: var(--s1);
    border-color: var(--accent);
    background: var(--surface);
    color: var(--accent);
  }
  .see:disabled {
    border-color: var(--border);
    color: var(--muted);
  }
  .principal {
    color: var(--text);
    font-weight: 700;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .says {
    display: flex;
    align-items: flex-start;
    gap: var(--s2);
  }
  .tick {
    flex: none;
  }
  .lines {
    display: flex;
    flex-direction: column;
    min-width: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .lines .first {
    font-size: var(--t2);
    font-weight: 600;
    color: var(--text);
  }
  .out.bad .first {
    color: var(--bad-ink);
  }
  .out.warn .first {
    color: var(--warn-ink);
  }
  .lines span {
    overflow-wrap: anywhere;
  }
  .none {
    grid-column: 2 / -1;
    align-self: center;
    margin: 0;
    font-weight: 600;
    color: var(--warn-ink);
  }
  @container (max-width: 820px) {
    .body {
      grid-template-columns: minmax(0, 1fr);
    }
    .draw {
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
      grid-template-rows: none !important;
      height: auto !important;
      gap: var(--s2) !important;
    }
    .card {
      grid-column: 1 / -1;
      grid-row: auto;
    }
    .ribs {
      display: none;
    }
    .listener,
    .out {
      grid-row: auto !important;
    }
    .listener {
      grid-column: 1;
    }
    .out {
      grid-column: 2;
    }
    .none {
      grid-column: 1 / -1;
    }
  }
</style>
