# Contrôles de configuration

Cette page répond à : quelle configuration s'écarte du reste du cluster, avant qu'elle ne cause un incident ?

Ils se lisent sur l'écran Contrôles (voir plus bas), par l'API REST (`GET /api/v1/clusters/{id}/checks`) et par les outils MCP `config_checks` et `morning_check` (voir [outils MCP](../../reference/mcp-tools.md)). Ils lisent ce que la collecte détient déjà : rien n'est demandé au cluster, rien n'est écrit, aucune alerte n'est levée.

## L'écran

![L'écran Contrôles : une ligne par contrôle, les brokers rangés par rack, trois brokers à part avec le réglage qui les distingue](../../../assets/config-checks-fr.png)

**Exploitation › Contrôles** montre une ligne par contrôle : à gauche son nom et ce qu'il évite, au milieu ce qui a été regardé, à droite le constaté.

- Réglages des brokers, Listeners, Création automatique, Élection non propre : les brokers, une colonne par rack. Sous un broker à part, ce qui le distingue ; un topic qui autorise lui-même l'élection non propre est nommé à part.
- Une seule copie exigée : les topics, un nom ou un carré chacun ; le premier à risque est sorti au-dessus, avec ses copies.
- Écart dans une famille : les familles ; pour celles qui sont à part, le topic, sa valeur et sa taille.

**Coché** : contrôlé et passé (en gris, à un relevé ancien). **Croix** : s'écarte, à traiter ou à surveiller ; un carré plein signale une information. **Hachuré** : non lu ou sans majorité, donc non jugé, jamais compté sain. **Rien à comparer** : par exemple une famille de moins de 5 topics ; ce n'est ni bon ni mauvais.

À droite, **Que faire ?** dit par quoi commencer. Choisir un broker montre ses réglages en cause, la valeur attendue et les liens vers ses réglages et vers Écarts ; un topic, ses copies exigées, ses réplicas, sa famille, sa taille, ses consumer groups et sa configuration ; une famille, les réglages comparés, leur majorité et les topics à part. Un clic sur le nom d'un contrôle donne sa liste entière. Au clavier, Entrée ou Espace choisit et Échap lâche. L'écran est en lecture seule et ne propose pas encore de correction.

Rien n'est dit « passé » tant qu'un contrôle a trouvé quelque chose ou n'a pas pu tout regarder : le verdict compte les contrôles incomplets. Ce qu'un contrôle laisse de côté est écrit sous son constat : topics de moins de 3 réplicas, réaffectations en cours, brokers sans adresse à comparer. Au-delà de 200 familles, le nombre de familles listées est dit.

**Que faire ?** ne conseille jamais d'aligner un broker ou un topic sur la valeur risquée (création automatique, élection non propre, moins de copies) : il dit alors de corriger les autres. Quand l'alignement raccourcirait une rétention ou changerait `cleanup.policy`, il prévient de ce qui serait effacé. Un constat à traiter ou à surveiller passe avant un relevé ancien.

Les contrôles lisent le dernier relevé ; la date choisie dans la barre du temps ne s'y applique pas.

Dans [Vue physique › Écarts](../physical/gaps.md), la section « Configurations qui diffèrent » est un raccourci vers Contrôles, comme la tuile de la bande. Sur l'[accueil](../home.md), un signe sur la carte d'un cluster dit que sa configuration est en défaut. Le cluster choisi, la colonne donne les comptes du contrôle du matin par niveau et un lien vers ses contrôles ; « la configuration n'est pas lue » s'affiche quand ce contrôle échoue.

## Les contrôles

Chaque constat nomme le contrôle, sa gravité, les objets concernés (50 noms au plus, avec leur total), ce qui était attendu et ce qui a été trouvé.

| Contrôle | Règle | Gravité | Exemple |
|---|---|---|---|
| `broker_config_differs` | Un réglage d'un broker diffère de la valeur que détiennent la plupart des brokers (les débits de limitation et `process.roles` sont écartés). | warn | Le broker 3 a `log.retention.hours=24` quand les autres ont 168. |
| `listeners_differ` | L'ensemble des noms de listeners de certains brokers n'est pas celui de la majorité. | warn | Le broker 2 n'a pas le listener `EXTERNAL`. |
| `unclean_election` | `unclean.leader.election.enable=true` en vigueur sur les brokers, ou posé sur un topic. | severe | Un topic le pose à true : une réplique hors synchronisation peut devenir leader et perdre des messages acquittés. |
| `min_isr_one` | `min.insync.replicas=1` en vigueur sur un topic répliqué 3 fois ou plus. | warn | `orders` a 3 répliques et un minimum de 1 : `acks=all` ne protège rien. |
| `auto_create` | `auto.create.topics.enable=true` sur les brokers. | info | Une faute de frappe dans le nom d'un topic côté client crée un topic sans bruit. |
| `family_outlier` | Dans une famille de 5 topics jugés sur un réglage, un topic dont la valeur diffère de celle que partagent au moins 80 % d'entre eux. | warn ou info | Dans la famille `billing.invoices`, 9 topics gardent 7 jours et un seul garde 1 jour. |

Pour `min_isr_one`, un topic qui hérite du défaut du cluster compte dans un constat de portée cluster, et un topic qui pose lui-même la valeur dans un constat de portée topic.

## Ce qui n'est pas jugé

Une configuration non lue ne produit jamais de constat. Le contrôle va dans `skipped` avec sa raison, et un contrôle écarté est inconnu, pas sain. Les cas sont :

- la configuration des brokers ou d'un topic n'a pas été lue (`config_unread`, ou `no_broker_read` quand aucun broker n'a été lu), ou le facteur de réplication n'a pas pu être lu (`replication_unread`) ;
- un topic n'a pas été décrit : son minimum de réplicas synchrones n'est pas le défaut, il est inconnu ;
- un topic est en cours de réaffectation : son facteur de réplication n'est pas jugé, car les répliques ajoutées n'en font pas encore partie ;
- une clé absente d'un broker est inconnue, pas `false` : seuls les brokers qui portent la clé sont comptés ;
- les brokers sont partagés sans majorité (`no_majority`) : il n'y a pas de valeur de référence, donc aucune n'est déclarée anormale.

## Les familles

`family_outlier` compare les topics d'une même famille. Une famille est donnée par une règle déclarée dans la configuration ; sans règle, ce sont les deux premiers segments du nom du topic. Il compare la rétention, la politique de nettoyage, le facteur de réplication et le minimum de réplicas synchrones ; la rétention d'un topic compacté n'est pas jugée.

La gravité suit l'origine de la famille : `warn` pour une famille déclarée, car c'est une décision, et `info` pour une famille par défaut, qui peut n'être qu'une coïncidence de nommage. Les topics de dead letter et de retry sont écartés, car ils gardent leur propre rétention, de même que les topics internes et ceux de Kafka Streams. Quand aucune valeur n'est tenue par 80 % de la famille, rien n'est déclaré anormal et la famille va dans `skipped` avec `no_majority`.

## Le contrôle du matin

`GET /api/v1/checks/morning` (avec `?cluster=` au choix) dit en une lecture ce qui ne va pas : pour chaque cluster que la personne peut voir, son état, ses alertes en cours et le nombre de constats de configuration par gravité. Chaque compte porte `config.at`, l'heure du relevé jugé. Un cluster injoignable garde son dernier relevé : `config.at` donne donc l'âge de ses comptes.

## Les limites

- Les contrôles jugent toujours le dernier relevé. L'historique ne garde pas les configurations non lues : aucun état passé n'est jugé et le paramètre `at` est refusé.
- Le champ `remedy` d'un constat n'est pas encore rempli.
- Cette version lit et ne corrige rien : un constat dit quoi regarder, et le changement se fait ailleurs.

## Voir aussi

- [Alertes](alerts.md)
- [Outils MCP](../../reference/mcp-tools.md)
- [API REST](../../reference/rest-api.md)
