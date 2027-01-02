# Les commandes Kafka à copier

Cette page répond à : que me donne l'assistant d'ajout à lancer du côté de Kafka ?

L'assistant ne demande jamais un compte administrateur : ce qui se fait côté Kafka, il en donne la commande, déjà remplie avec vos
adresses, votre compte et vos fichiers.

- **Sécurité**, avec un compte SCRAM : **Créer ce compte avec les outils de Kafka** (`kafka-configs.sh`, 8 192 itérations).
- **Sécurité**, quand la connexion échoue : **Refaire cet essai sans Koncierge**, un fichier `client.properties` et
  `kafka-broker-api-versions.sh`, à lancer depuis la machine de Koncierge. Même refus : le compte, le certificat ou le réseau est en
  cause, et l'écran dit lequel quand il le peut. S'il passe, c'est la configuration de Koncierge.
- **Droits**, quand il en manque : les commandes `kafka-acls.sh` qui les donnent, et eux seuls. Un compte tout neuf ne voit ni topic ni
  consumer group : Kafka répond une liste vide, pas un refus. Ces droits **non prouvés** ont donc leur commande aussi, sauf si
  rien n'indique qu'il en manque (un super-utilisateur, un cluster sans autorisateur). Lire le contenu
  des messages y est à part : Koncierge n'en a pas besoin. Attention si vos brokers laissent tout le monde accéder à ce qui n'a pas
  d'ACL (`allow.everyone.if.no.acl.found=true`) : une commande sur tous les topics, ou tous les consumer groups, les ferme aux autres
  comptes.
- **Métriques** : installer le jmx_exporter (port 9404 par défaut) ou Jolokia (8778) sur un broker. Jolokia demande un fichier d'accès
  qui n'autorise que la lecture, depuis la seule machine de Koncierge ; sans lui, qui atteint ce port peut modifier le broker. Jolokia 2
  demande Java 17 ou plus ; avec un Java plus ancien, prenez la 1.7.2.

Un mot de passe n'est jamais écrit dans une commande : elle le lit dans un fichier que vous préparez, à supprimer ensuite.

Voir aussi : [ajouter un cluster](add-a-cluster.md), [connexion](connect.md), [prérequis](requirements.md), [la commande Kafka équivalente d'un changement](../4-use/organization/security.md).
