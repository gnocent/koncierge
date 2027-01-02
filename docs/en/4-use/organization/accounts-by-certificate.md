# Accounts by certificate

This page answers: which name does Kafka give a certificate, and what may that name do?

In [Security](security.md), tab **Accounts**, block **Certificates**.

## What the block shows

![Nineteen accounts by certificate, the listener that can give each name, and one name that none gives](../../../assets/security-accounts.png)

Kafka keeps no list of the certificates. Koncierge gathers the names that the ACLs and the quotas give, then looks, listener by
listener, for the one that can give them. An account that no ACL and no quota names is therefore not there.

- A column for each listener that asks for a certificate: a tick when it can give this name, an empty box when it does not, a cross
  when none does.
- Each listener has its rules (`ssl.principal.mapping.rules`): the same certificate may be called
  `CN=billing,OU=Payment,O=Example` on one and `billing` on the other. The sheet of the account says the name each one gives.
- **Name never given**: no listener can give this name, its ACLs serve nothing. A space after a comma, a capital letter or a rule is
  enough; **What to do?** says which, and most often offers to copy its rights to the name that Kafka gives. When the rules refuse
  this certificate, there is no name to copy to: **Remove its ACLs…**, or add a rule. Before it says "never given", Koncierge
  reads again the settings of the brokers that it knows (those of its last collection) and the list of the SCRAM accounts; when it
  cannot, it says that it does not know.
- No name is called so when a listener may give any name (SASL other than SCRAM, a `principal.builder.class` of your own), nor when
  controllers of their own listen on anything but `PLAINTEXT`: the brokers do not tell the rules of that listener.
- **Unknown origin**: the reason is under each account (SCRAM accounts not read, a SASL listener that can give any name, a rule that
  cannot be worked out).
- The MCP tool `accounts` gives the same answers (`origin`: `password`, `certificate` or `unknown`).

## Trying a certificate

![A certificate tried: one listener gives a name without an ACL, the other a name that reads two topics](../../../assets/security-certificate.png)

**Try a certificate…**, at the head of the **Certificates** block, takes a certificate (PEM text) or a name (`CN=…,OU=…,O=…`) and
says, for each listener that asks for a certificate, the name Kafka will give it and what that name can read and write. Nothing is
sent to Kafka or kept, and a reader can use it. The block appears once an ACL or a quota names such an account; before that, an
operator makes the trial with the MCP tool `accounts` (`certificate`).

- Paste only the certificate (`BEGIN CERTIFICATE`). A private key is refused in the browser, without leaving it, and the field is emptied.
- A certificate that is expired, not valid yet or not made for a client is said to be refused. One that signs itself is taken only by a
  broker that keeps it in its own store; its dates then do not count. A certificate that is refused is told no right.
- Kafka does not say which authorities a listener trusts: the answer holds if it accepts the one that signed the certificate.

## See also

- [Security](security.md)
- [Copying the rights of an account](copy-rights.md)
- [Connect](../../2-install/connect.md)
