# Alertes et seuils

Cette page répond à : comment les problèmes sont-ils notifiés, et comment écrire un seuil de mon cru ?

## Canaux

Sans canal, les problèmes s'affichent dans l'onglet Alertes. Avec `alerts:` dans les réglages, ils partent par webhook ou par un relais SMTP, à leur début et à leur fin.

```yaml
alerts:
  min_duration: 2m
  webhook: {url: https://chat.example/hook, header_files: {Authorization: /run/secrets/chat-token}}
  mail: {addr: smtp.example:25, from: koncierge@example, to: [oncall@example], password_file: smtp.pw}
  notify:
    channels:
      - {channel: webhook, min_severity: severe, reminder: 15m}
      - {channel: "team:payments:webhook", type: mattermost, max_per_hour: 20}
```

- Il y a une alerte par problème, jamais une par partition : perdre une machine fait une seule notification.
- Une alerte attend `min_duration` (2 min par défaut), et sa fin aussi, pour qu'un problème qui va et vient ne sonne pas à chaque capture.
- Une alerte qui grossit sonne de nouveau quand un objet de plus, ou une gravité plus haute, a duré aussi longtemps. Au-delà de 50 objets, seul leur nombre est dit.
- Certains types ne notifient pas par défaut (`alerts.exclude`) : `no_reader`, `disk_imbalance`, `collection_partial`, `leaders_not_preferred`, `members_unbalanced`, `leadership_away`, `eager_rebalances`, `group_late`, `group_member_lagging` (un membre d'un groupe du protocole consumer en retard sur son époque, ou qui tient ce qui n'est plus dans sa cible, depuis une minute).
- L'état est en base : un redémarrage ne répète rien, et une cible en panne est réessayée pendant environ un jour.
- `type` d'un canal webhook : `generic` (défaut), `teams`, `mattermost` ou `template` (votre propre corps JSON, 16 Kio au plus). `max_per_hour` regroupe le surplus dans un seul résumé ; les alertes sévères et les demandes d'approbation passent toujours. `reminder` (5m à 24h) répète les alertes que personne n'a prises.
- Un rappel ou un résumé dit quand une alerte n'est plus mesurée. Dans le JSON d'un webhook générique : `unmeasured` (objets sans mesure, absent s'il n'y en a pas), le nombre d'objets de l'alerte (`total` dans un rappel, `of` dans un résumé) et `unmeasured_since` (ms, dernière mesure, seulement si aucun n'est plus mesuré et que la date est connue). Dans le texte : `, plus mesuré depuis le …`, `, plus mesuré` ou `, 1 sur 3 plus mesuré`, dans la langue de l'assistant ; les webhooks `generic` et `template` le disent en anglais (`, not measured since …`).
- Deux textes. Le courrier, `teams` et `mattermost` disent les noms de l'écran (« Seuil franchi », « Consumer group »), dans la langue de l'assistant, avec des dates « le 30/12 à 19:41 UTC » et des nombres « 6 088 528 » ; le titre est `[À surveiller] cluster : Seuil franchi, retard-commandes (4 consumer groups)`, et `[Terminé]` remplace la gravité à la fin. Les webhooks `generic` et `template`, l'export et le journal gardent les codes (`[warn] c: rule_crossed retard-commandes`). Un filtre de messagerie posé sur « [warn] », sur un code (`disk_saturation`), sur « is over » ou sur le nom d'un objet ne marche plus : l'objet du courrier donne le nom du problème à l'écran et, au-delà d'un objet, seulement leur nombre. Filtrez sur « [Pour info] », « [À surveiller] », « [À traiter] », « [Terminé] » (« [For info] », « [To watch] », « [To handle] », « [Over] » en anglais), ou sur l'expéditeur ; les événements et les demandes d'approbation n'y portent aucune gravité.
- `min_duration`, `notify` et les règles s'appliquent à l'enregistrement ; les connexions `webhook` et `mail`, `exclude` et `certificates` au prochain redémarrage.
- Le webhook s'authentifie par des en-têtes secrets : `header_files` associe un nom d'en-tête à un fichier qui en contient la valeur (`Authorization: /run/secrets/chat-token` ci-dessus), donc aucun secret n'est écrit dans le YAML ; le mot de passe SMTP se lit lui aussi dans un fichier. Utilisez une URL `https` : le TLS protège le contenu. Le corps n'est pas signé.
- Une notification qui échoue est réessayée pendant environ un jour, puis abandonnée après 30 essais ; l'abandon est écrit dans le journal (`alert.failed`, avec le nombre d'essais). Un courrier accepté par le serveur dont seule la fin de session (QUIT) échoue compte comme envoyé et n'est jamais renvoyé ; une réponse 4xx d'un webhook autre que 408 et 429 n'est pas retentée. Un canal en panne ou lent ne retient pas les autres : chaque canal a sa page et son tour, 60 s au plus. Un arrêt du serveur ne compte jamais un essai en échec. Retirer un canal, ou renommer son équipe, abandonne ce qui l'attendait : le journal dit combien et lesquelles (`alert.dropped`). Rien n'est abandonné quand les canaux en vigueur ne sont pas ceux des réglages : au démarrage en mode de réparation, avec `-settings-from-yaml`, ou quand le démarrage s'est lui-même replié sur une version antérieure parce que la version en vigueur n'est plus valide. Revenir à une version depuis l'écran est un changement comme un autre : ce qui attendait les canaux qu'elle n'a pas est abandonné. Ce qui attendait un canal absent est gardé jusqu'au prochain démarrage normal.
- Un webhook à en-têtes ne suit aucune redirection. Il refuse les adresses link-local et de métadonnées de nuage (169.254.0.0/16, fe80::/10, fd00:ec2::254), même atteintes par un nom DNS ; derrière un proxy de l'environnement, seule une adresse IP écrite dans l'URL est contrôlée. Les réseaux privés et la boucle locale restent permis.
- Le courrier se chiffre par STARTTLS quand le relais l'offre. `require_tls: true` refuse un relais qui ne l'offre pas : rien ne part, et l'échec est définitif. Par défaut (`false`), un relais interne sans STARTTLS reçoit le courrier en clair : le démarrage prévient que cela peut arriver, et `koncierge check` dit si le relais offre STARTTLS ; avec un `username`, il est toujours refusé, sauf sur la machine de Koncierge. `ca_file` ajoute l'autorité d'un relais privé à celles du système.

## Les écritures

Trois règles livrées, sur les brokers : `slow_writes` (une écriture de plus de 20 ms **et** de trois fois l'habitude du broker,
pendant 5 minutes ; l'habitude demande 7 jours de mesures), `writes_throttled` (attente imposée par un quota de plus de 100 ms
pendant 5 minutes) et `network_threads_saturated` (threads réseau au repos sous 20 %). Elles désignent une corrélation, pas une
cause. Le parcours est dans [Écritures lentes](../4-use/physical/slow-writes.md).

## Alertes liées

Quand un rack, une machine ou un broker tombe, les alertes qui suivent (lag, silence, rééquilibrage) sont rangées sous la première, si tous leurs objets ont un réplica sur le broker perdu et s'ouvrent dans les 30 minutes. Le lien est une coïncidence de temps et de lieu, jamais une cause : le texte dit « coïncide avec ». Un canal qui a reçu le début de l'alerte racine ne reçoit pas le début des liées. Dans le doute, une alerte est envoyée.

## Diagnostic et commentaire

Toute alerte confirmée porte un diagnostic fait sans aucun modèle : la cause probable en une phrase, les chiffres qui la fondent et les liens des écrans qui les montrent. Il est dans l'onglet Alertes, dans le webhook (`diagnosis`), dans le courrier et dans l'export. Si l'assistant optionnel a un modèle, un court commentaire suit en seconde notification (`phase: comment`) ; `assistant.alert_comments` en limite le nombre par heure (20 par défaut, 0 pour aucun). Seuls la topologie, les noms et les chiffres vont au modèle, jamais le contenu des messages.

## Délai

Aux réglages par défaut, un broker perdu est notifié environ `min_duration` + 50 s après son arrêt (30 s de capture de topologie, 30 s de passe d'alertes au pire). Un topic silencieux est notifié `silence` + `min_duration` + 30 s après sa dernière écriture.

## Vos propres seuils

`alerts.rules` liste des seuils sur les métriques que lit Koncierge. Elle se trouve dans l'onglet YAML de la section `alerts` et s'applique à l'enregistrement, sans redémarrage. Une règle qui tient pendant sa durée est un problème `rule_crossed`, un par règle, avec ses objets ; il suit le chemin habituel (webhook, courrier, équipes, export).

```yaml
alerts:
  rules:
    - name: network-threads-busy   # unique : minuscules, chiffres, tirets
      metric: broker.network_idle  # <portée>.<métrique>
      op: "<"                      # <, <=, > ou >= (entre guillemets)
      value: 0.3                   # dans l'unité de la métrique
      for: 5m                      # durée à tenir, et à ne plus tenir pour finir
      severity: warn               # info, warn (défaut) ou severe
      brokers: [1, 2]              # facultatif : ces brokers seulement
```

- Clés facultatives : `clusters`, `brokers` (métriques de brokers et de machines seulement), `match` (hôtes, groupes, topics).
- La durée compte dans les deux sens. C'est la seule attente : `min_duration` ne s'applique pas.
- Ce qui n'est pas mesuré n'est pas un franchissement : une valeur de plus de 5 minutes est absente, et une valeur absente ne fait jamais entrer un objet.
- Une règle fausse empêche le démarrage ; `koncierge check` la nomme (`alerts.rules "<nom>"`). Mettre en silence le nom de la règle la met en silence.

Les métriques utilisables, ainsi que les options `and`, `vs` et le rejeu, sont dans [thresholds-catalogue](thresholds-catalogue.md).

## Voir aussi

- [Catalogue des seuils](thresholds-catalogue.md)
- [Alertes sur le journal](journal-alerts.md)
- [Certificats](certificates.md)
