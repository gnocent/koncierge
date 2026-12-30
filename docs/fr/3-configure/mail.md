# Mail

Cette page répond à : comment écrire un courrier à une équipe à partir de ce que montre l'écran ?

La page Mail écrit à la main un courrier à une équipe ou aux adresses d'alerte. Elle se construit à partir de photos de ce que montre l'interface.

## Photos

Le bouton **Photo** sur un problème, une alerte, un groupe, un topic, un broker ou une courbe met ce qui est à l'écran dans un brouillon qui vous suit d'écran en écran (le bac dans l'en-tête). Les données d'un message n'y sont jamais incluses.

La page a deux onglets :

- **Brouillon** : la feuille — sujet, destinataires, les photos dans l'ordre, chacune avec votre commentaire. Elle peut être copiée ou exportée.
- **Envoyés** : les courriers déjà envoyés.

« Copier le constat » sur un problème ou une alerte donne à la place un texte court : les faits, ce qui était proche dans le temps dans le journal (jamais une cause) et « Où regarder ensuite ». Une lecture qui échoue est dite dans le texte.

## Destinataires et relais

Seules les adresses déjà réglées peuvent recevoir un courrier : `alerts.mail.to` et `teams[].mail.to`, 20 au plus. Le relais est celui des courriers d'alerte. Sans relais réglé, la feuille le dit et rien ne peut être envoyé. Cette page n'a aucun réglage propre. Le chiffrement du relais (`require_tls`, `ca_file`) se règle avec les alertes.

```yaml
alerts:
  mail: {addr: smtp.example:25, from: koncierge@example, to: [oncall@example]}
teams:
  - {name: payments, topics: ["^payments\\."], mail: {to: [payments-oncall@example]}}
```

## Qui peut envoyer

L'opérateur de chaque cluster que les photos nomment. Avant de toucher au réseau, l'envoi est écrit dans le journal d'audit. Les adresses sont relues juste avant l'envoi, et l'envoi s'arrête si elles ont changé.

## Envoyés

Une ligne par équipe, une enveloppe par envoi posée sur le temps. Un clic montre comment cela s'est passé : qui, quand, à qui, et le résultat : remis au relais, refusé avec l'adresse, ou « peut-être parti » quand la liaison s'est coupée après le contenu. Un courrier « peut-être parti » n'est jamais renvoyé de lui-même.

## MCP

Trois outils existent, sans aucun texte libre : rien de ce qu'une personne a écrit n'est lu ni écrit par eux.

## Voir aussi

- [Alertes et seuils](alerts-and-thresholds.md)
- [Équipes et catalogue](teams-and-catalogue.md)
- [Référence : outils MCP](../reference/mcp-tools.md)
