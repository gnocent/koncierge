# Mail

This page answers: how do I write one mail to a team from what the screen shows?

The Mail page writes one mail by hand to a team or to the alert addresses. It is built from photos of what the interface shows.

## Photos

The **Photo** button on a problem, an alert, a group, a topic, a broker or a curve puts what is on screen in a draft that follows you from screen to screen (the tray in the header). The data of a message is never included.

The page has two tabs:

- **Draft**: the sheet — subject, recipients, the photos in order, each with your comment. It can be copied or exported.
- **Sent**: the mails already sent.

"Copy the finding" on a problem or an alert gives a short text instead: the facts, what stood close in time in the journal (never a cause) and "Where to look next". A reading that fails is said in the text.

## Recipients and relay

Only addresses already set can receive a mail: `alerts.mail.to` and `teams[].mail.to`, 20 at most. The relay is the one of the alert mails. With none set, the sheet says so and nothing can be sent. No setting exists for this page. The encryption of the relay (`require_tls`, `ca_file`) is set with the alerts.

```yaml
alerts:
  mail: {addr: smtp.example:25, from: koncierge@example, to: [oncall@example]}
teams:
  - {name: payments, topics: ["^payments\\."], mail: {to: [payments-oncall@example]}}
```

## Who can send

The operator of every cluster the photos name. Before the network is touched, the send is written to the audit journal. The addresses are read again just before sending, and the send stops if they changed.

## Sent

One line per team, an envelope per send laid on the time. A click shows how it went: who, when, to whom, and the result: handed to the relay, refused with the address, or "perhaps sent" when the link was cut after the content. A "perhaps sent" mail is never sent again by itself.

## MCP

Three tools exist, without any free text: nothing a person wrote is read or written through them.

## See also

- [Alerts and thresholds](alerts-and-thresholds.md)
- [Teams and catalogue](teams-and-catalogue.md)
- [Reference: MCP tools](../reference/mcp-tools.md)
