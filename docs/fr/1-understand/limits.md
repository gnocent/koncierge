# Limites

Cette page répond à : qu'est-ce qui n'a pas été vu sur un vrai parc, et que ne fait pas Koncierge ?

## Pas vu sur un cluster de production

Koncierge a été vérifié sur un banc Docker de 12 brokers (Kafka 4.4, KRaft), sur un mini-banc sécurisé (SASL, SCRAM, TLS, ACL ; Kafka 3.9 et
4.4), sur un faux broker qui parle le vrai protocole et sur un simulateur de 100 000 partitions. Un broker de production répond autrement qu'un
banc : les temps de capture suivront.

- Les vrais brokers ont été mesurés jusqu'à 75 000 partitions, et seulement saturés ; 100 000 repose sur le simulateur. Le rythme d'un gros travail de placement est inconnu.
- Sur ce banc saturé, à partir de 50 000 partitions, un plan de rééquilibrage ou de vidage est refusé (409) : les autres brokers ne confirment pas la lecture à temps, et Koncierge ne calcule aucun plan sur une lecture qu'il ne peut pas confirmer.
- La vitesse d'un rééquilibrage est estimée, pas mesurée.
- Les droits calculés à partir des ACL ont été comparés à un vrai broker pour les topics ; les ACL restreintes à un hôte, les groupes et les identifiants transactionnels reposent sur le simulateur.
- Schema Registry et Connect ont été essayés sur quelques instances réelles (voir plus bas), pas sur tous les connecteurs.
- Les détecteurs (groupes bloqués, rééquilibrages, topic silencieux) n'ont tourné que sur des simulateurs et de petits bancs.

## Ce qu'il ne fait pas

- Seule l'Admin API de Kafka est la source des données. Kafka 3.9 et 4.x exploités par vous-même sont visés. Strimzi, Redpanda et MSK devraient
  être compatibles mais n'ont pas été essayés ; il n'y a aucune garantie ailleurs.
- Kerberos et OAUTHBEARER ne sont pas pris en charge ([connexion](../2-install/connect.md)).
- `super.users` est caché à l'Admin API : un changement de sécurité est donc jugé sans savoir qui peut tout faire.
- Il n'y a pas de droits par topic : un opérateur d'un cluster peut agir sur tous ses topics.
- Un changement plus court qu'une capture peut échapper au journal.
- À une date passée, les tailles de réplicas sont inconnues : les vues donnent des partitions, pas des octets.
- La rétention par taille (`retention.bytes`) n'est pas lue pour le risque de perte.
- Un groupe dont Koncierge ne voit pas les commits (un consommateur qui ne commit jamais) ne se distingue pas d'un groupe en panne.

## Écosystème essayé

Confluent Schema Registry et Karapace, workers Kafka Connect avec FileStream, MirrorSource et un connecteur Debezium, applications Kafka Streams
déduites des groupes. Apicurio et les registres qui demandent un jeton ou un certificat client n'ont pas été essayés.

Voir aussi : [échelle](scale.md), [connexion](../2-install/connect.md), [ce que ça fait](what-it-does.md).
