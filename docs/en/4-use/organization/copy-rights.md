# Copying the rights of an account

This page answers: how do I give an account the same rights as another?

![Four ACLs, a denial included, from an account to another, before anything is written](../../../assets/security-copy.png)

For an operator, on a cluster open to security actions (`actions.security: true`): in the sheet of an account,
**Copy its rights…** copies every ACL that names it to another account. The drawing puts the two
accounts face to face: each ACL of the source, as the receiver would get it, marked **to create**, **already there** or
**removed**, and the number of ACLs of the receiver before and after ("1 ACL, then 4"). The receiver may not exist yet.

- A click on an ACL leaves it out of the copy; the preview follows each click.
- Leaving a denial out can give the receiver rights that this denial took from the source: the sentence under the drawing says which.
- Denials are written first: if Kafka refuses one of them, no right is given. What it accepted stays; making the copy again writes
  what is missing.
- Not copied: the quotas and the password of the account. The screen says so, and says when it has not read them.
- Blocked: the same account on both sides, no ACL that names the source (a super user needs none), more than 500 ACLs to create.
  A waiting request is blocked if the ACLs of the source changed since: make the copy again.
- The assistant and the MCP tool `plan_acl` (`copy_from`, `principal` receives) prepare the copy and give the link; leaving an ACL
  out is done on the screen.

## See also

- [Security](security.md)
- [Approvals](../operations/approvals.md)
- [Accounts by certificate](accounts-by-certificate.md)
