# Security

Who and when: the person who reviews rights, before an audit or after an incident.

1. Open [Security](../4-use/organization/security.md) (Organisation menu): **ACLs**, **Accounts** and **Quotas** tabs, as Kafka reports them now.
2. In the ACLs, switch to **By account** and choose one: the resources it reaches and its rights.
3. Switch to **By team**: the teams whose accounts read or write the topics of another, the accounts without a team, and what any account may read.
4. In **Accounts**, spot those no ACL names and, in the **Certificates** block, the names no listener gives: their ACLs serve nothing. [**Try a certificate…**](../4-use/organization/accounts-by-certificate.md) says the name Kafka gives the one you hold.
5. Open [Events](../4-use/operations/events.md): ACL changes made outside Koncierge show there.
6. Open the [Journal](../4-use/operations/journal.md): who changed what through Koncierge.

## See also

- [Approvals](../4-use/operations/approvals.md)
- [Security and approvals](../3-configure/security-and-approvals.md)
- [Masking](../3-configure/masking.md)
