# Limites

Cette page répond à : qu'est-ce qui n'a pas été vu sur un vrai parc, et que ne fait pas Koncierge ?

## Pas vu sur un cluster de production

Koncierge a été vérifié sur un banc Docker de 12 brokers (Kafka 4.4, KRaft), sur un mini-banc sécurisé (SASL, SCRAM, TLS, ACL ; Kafka 3.9 et
4.4), sur un faux broker qui parle le vrai protocole et sur un simulateur de 100 000 partitions. Un broker de production répond autrement qu'un
banc : les temps de capture suivront.

- De vrais brokers ont été mesurés jusqu'à 100 080 partitions, mais saturés : 12 brokers sur une seule machine, un CPU chacun. Aucune mesure n'existe à cette taille sur des brokers qui ont de la marge ([échelle](scale.md)). Le rythme d'un gros travail de placement est inconnu.
- Sur ce banc saturé, à partir de 50 000 partitions, un plan de rééquilibrage ou de vidage était refusé (409) : les autres brokers ne confirmaient pas la lecture à temps. Le temps qui leur est laissé suit maintenant la durée de la dernière lecture, 20 s par broker au plus ; si cette lecture a pris plus de 35 s, le plan peut encore être refusé. Ce n'est pas encore remesuré sur le banc. Sans confirmation, Koncierge ne calcule toujours aucun plan.
- La vitesse d'un rééquilibrage est estimée, pas mesurée.
- Les droits calculés à partir des ACL ont été comparés à un vrai broker pour les topics ; les ACL restreintes à un hôte, les groupes et les identifiants transactionnels reposent sur le simulateur.
- Le nom qu'un listener donne à un certificat a été comparé à celui que calcule Java, et à de vrais brokers (3.9 et 4.4) pour quelques certificats seulement. Les commandes Kafka à copier ont été lancées sur ces mêmes brokers.
- Schema Registry et Connect ont été essayés sur quelques instances réelles (voir plus bas), pas sur tous les connecteurs.
- Les détecteurs (groupes bloqués, rééquilibrages, topic silencieux) n'ont tourné que sur des simulateurs et de petits bancs.

## Ce qu'il ne fait pas

- Les chiffres viennent de l'Admin API de Kafka et de quelques topics que Koncierge lit ([sécurité et confiance](security-and-trust.md)). Kafka 3.9 et 4.x exploités par vous-même sont visés. Strimzi, Redpanda et MSK devraient
  être compatibles mais n'ont pas été essayés ; il n'y a aucune garantie ailleurs.
- Kerberos et OAUTHBEARER ne sont pas pris en charge ([connexion](../2-install/connect.md)).
- `super.users` est caché à l'Admin API : un changement de sécurité est donc jugé sans savoir qui peut tout faire. Un super administrateur peut déclarer cette liste dans Koncierge ([sécurité](../4-use/organization/security.md)) : les écrans et l'assistant la montrent, en disant qui l'a déclarée et quand, mais aucun garde-fou, aperçu ou nettoyage ne s'appuie sur elle.
- Un compte par certificat n'est jugé « jamais donné » que si Koncierge lit tous les listeners et qu'aucun ne peut le donner. Un listener SASL qui accepte autre chose que SCRAM peut donner n'importe quel nom : rien n'est alors jugé. De même avec un `principal.builder.class` à vous, ou des contrôleurs à part qui écoutent autrement qu'en `PLAINTEXT`. Un broker arrêté qui ne porte plus aucune réplique est invisible : si lui seul donne un nom, ce nom peut être jugé à tort, et mieux vaut copier ses droits que les retirer.
- Il n'y a pas de droits par topic : un opérateur d'un cluster peut agir sur tous ses topics.
- Un changement plus court qu'une capture peut échapper au journal.
- À une date passée, les tailles de réplicas sont inconnues : les vues donnent des partitions, pas des octets.
- Un retard dont l'âge est connu est jugé pour tous les consumer groups, dès 80 % de la rétention. La purge par la taille, et celle d'un retard dont l'âge est inconnu, est projetée pour les 50 groupes les plus proches de la purge, 6 heures à l'avance au plus. Un topic que sa taille purge moins de trois fois par jour n'a pas d'échéance par la taille.
- Un topic que Koncierge n'a plus le droit de voir n'est pas dit supprimé : il reste ouvert dans l'historique.
- Un groupe dont Koncierge ne voit pas les commits (un consommateur qui ne commit jamais) ne se distingue pas d'un groupe en panne.
- Une lecture servie par un broker en retard est relue auprès d'autres brokers quand une époque de leader recule. Un retard qui ne touche que les ISR, sans qu'aucune époque de leader du cluster ait changé, ne se voit pas : Kafka ne répond que l'époque du leader.
- Un consumer group qui lit en `read_uncommitted` (le défaut de Kafka) reçoit, lui, les messages d'une transaction annulée : arrêté devant eux seuls, il n'est plus dit bloqué jusqu'au prochain message validé. Kafka ne dit pas quel réglage un consumer group emploie. Derrière un long passage de messages annulés, le groupe reste dit bloqué tant que Koncierge ne l'a pas lu, 6 Mio par partition à chaque cycle : un producteur qui annule plus vite n'est jamais rattrapé.

## Écosystème essayé

Confluent Schema Registry et Karapace, workers Kafka Connect avec FileStream, MirrorSource et un connecteur Debezium, applications Kafka Streams
déduites des groupes. Apicurio et les registres qui demandent un jeton ou un certificat client n'ont pas été essayés.

Voir aussi : [échelle](scale.md), [connexion](../2-install/connect.md), [ce que ça fait](what-it-does.md).
