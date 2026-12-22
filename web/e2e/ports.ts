// The listening ports of the Playwright suite, all deduced from one base so that several worktrees can run it at the
// same time: KONCIERGE_E2E_PORT_BASE (default 18094) moves them together. serve.sh and fake-llm.mjs hold the same
// offsets: change them in the three places.
//   server           base        (serve.sh: listen)
//   scripted model   base + 102  (serve.sh: llm_port, fake-llm.mjs: FAKE_LLM_PORT)
//   directory server base + 51   (directory-server.ts: a second server, in directory mode, that settings-directory.spec.ts starts)
//   live directory  base + 53   (live-directory-server.ts: a second server, in directory mode, over a directory that answers (e2e/ldapd))
//   fallback server  base + 52   (fallback-server.ts: a second server, restarted over its own database, that settings-fallback.spec.ts starts)
//   compose server   base + 54   (compose-server.ts: a second server, whose relay of mail is the receiver that compose-smtp.ts starts, for the composed message)
//   mail receiver    base + 55   (compose-smtp.ts: a real SMTP receiver on 127.0.0.1 only, nothing leaves the machine)
//   oidc server      base + 56   (oidc-server.ts: a second server, in oidc mode, that login-oidc-real.spec.ts starts)
//   fake provider    base + 57   (oidc-server.ts: the fake identity provider of the recette, recette/oidc-faux, that the same spec starts)
//   empty server     base + 58   (empty-server.ts: a second server with no cluster, that assistant-doors.spec.ts starts and that restarts itself after an add)
// Not ports of the suite, left as they are: 127.0.0.1:1 (the cluster `closed`, an address that must stay unreachable),
// and the ports inside the strings of the tests (jdbc:postgresql://…:5432, kafka-dc3-12…:9093), which nothing listens on.
const raw = process.env.KONCIERGE_E2E_PORT_BASE ?? '18094';
export const portBase = Number(raw);
if (!Number.isInteger(portBase) || portBase < 1024 || portBase + 102 > 65535) {
  throw new Error(`KONCIERGE_E2E_PORT_BASE must be an integer between 1024 and 65433, got "${raw}"`);
}
export const serverPort = portBase;
export const llmPort = portBase + 102;
export const directoryPort = portBase + 51;
export const fallbackPort = portBase + 52;
export const liveDirectoryPort = portBase + 53;
export const composePort = portBase + 54;
export const smtpPort = portBase + 55;
export const oidcPort = portBase + 56;
export const idpPort = portBase + 57;
export const emptyPort = portBase + 58;
export const baseURL = `http://127.0.0.1:${serverPort}`;
