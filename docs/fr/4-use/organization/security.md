# Sécurité

Cette page répond à : qui peut lire et écrire quoi, avec quels comptes et quelles limites ?

## Ce que l'écran montre

![Les droits par équipe : qui entre dans les topics de l'équipe Catalogue](../../../assets/security-fr.png)

Le cluster tel que Kafka le dit maintenant, sans historique. Trois onglets :

- **ACL** : qui peut écrire et lire chaque ressource, **Par ressource**, **Par compte** ou **Par équipe** (les comptes d'une équipe
  face aux topics d'une autre), avec les droits donnés à tout compte, les refus et les super.users.
- **Comptes** : ce que chaque compte lit et écrit, ceux à revoir d'abord, en trois blocs selon leur origine : **Mots de passe** (les
  comptes SCRAM, leur mécanisme et leurs itérations), **Certificats** ([leur page](accounts-by-certificate.md)) et **Origine
  inconnue**. Jamais un secret.
- **Quotas** : les limites par broker, la règle la plus précise d'abord, et celles sans effet.

Chaque onglet se lit en **Dessin** ou en **Tableau**. Les droits sont calculés comme le fait l'autorizer standard de Kafka : un
refus l'emporte ; Read, Write, Delete et Alter autorisent Describe. Ce qui ne peut pas être lu (pas d'autorizer, droit
manquant, super.users non dits par les brokers) est annoncé, pas deviné.

## Filtrer les ACL par machine

En **Tableau**, les filtres de l'onglet **ACL** comprennent la machine à laquelle une ACL est limitée (son hôte), entre Opération et
Équipe. Chaque bloc porte son nombre : les machines qui ont le plus d'ACL, et **sans limite** pour `*`. Au-delà de huit machines,
les six premières restent et un champ, « Une autre des n machines… », trouve les autres par un bout d'adresse. Le bloc n'apparaît
pas quand aucune ACL n'est limitée à une machine.

- Un bloc choisit une adresse à la lettre (10.1.2.3 ne ramène pas 10.1.2.30) ; le champ garde les ACL dont l'hôte contient le texte.
- Kafka compare des adresses, pas des noms : une ACL écrite avec un nom de machine se filtre comme elle est écrite.
- Le filtre choisit des lignes, jamais des droits : les droits calculés restent ceux du cluster, comme avec les autres filtres.
- Le dessin garde le filtre, et l'export aussi ; les outils MCP `acls` et `open_screen` prennent `host` (`*` pour sans limite) et `host_text`.

## Déclarer les super-utilisateurs

Les brokers cachent d'ordinaire `super.users` et `allow.everyone.if.no.acl.found`. Un super administrateur peut les **déclarer** à
Koncierge, cluster par cluster, dans la fiche **Autorisateur** (**Déclarer…**, puis **Changer…**) : une liste de comptes, et un
défaut « fermée », « ouverte » ou « non dit ». Rien n'est écrit sur Kafka ; la déclaration est enregistrée dans Koncierge et au
Journal (`security.declare`).

- Partout, l'écran dit « déclarés par… le… », jamais « lus ». Les autres rôles voient qui a déclaré et quand.
- Un broker qui répond l'emporte : sa réponse est montrée, la déclaration reste enregistrée sans être citée.
- Une liste vide veut dire « non dit », pas « il n'y en a aucun ».
- Les garde-fous (retirer un droit dont Koncierge a besoin), les aperçus et les nettoyages gardent ce que disent les brokers :
  une déclaration ne lève jamais un refus.
- L'assistant et les outils MCP `access`, `accounts` et `acls` disent aussi « déclarés ». L'assistant ne déclare pas : il donne le lien.

## La commande Kafka équivalente

L'aperçu d'une ACL, d'une copie de droits, d'un compte ou d'un quota porte une **Commande équivalente** en deux onglets : **API de
Koncierge**, et **Kafka**, la commande à lancer avec les outils de Kafka (`kafka-acls.sh`, `kafka-configs.sh`) sous le compte d'un
administrateur.

- Lancée à la main, elle se passe du second accord que le cluster demande peut-être. Le Journal montre une ACL sans dire qui l'a
  écrite, et rien pour un compte ou un quota : l'onglet le rappelle.
- Un mot de passe n'y est jamais écrit : la commande le lit dans un fichier à préparer, puis à supprimer.
- Aucune commande n'est donnée quand l'aperçu est bloqué.

## Ce que tu peux faire

- Chercher un compte ou un topic ; poser la question **Qui peut ?**.
- Sur un cluster ouvert aux actions de sécurité : **Nouvelle ACL…**, **Retirer des ACL…**, **Nouveau compte…**,
  **Changer son secret…**, **Retirer le compte…**, **Nouveau quota…**, **Changer la limite…**, **Retirer un quota…**. L'aperçu
  dit qui gagne et perd des droits ; un changement qui verrouillerait Koncierge est refusé, et l'aperçu prévient de la première
  ACL sur le cluster : si ce qui n'a pas d'ACL est ouvert à tous, elle peut arrêter les brokers absents de `super.users`. Un mot de passe n'est montré qu'une fois.
- [Copier les droits](copy-rights.md) d'un compte vers un autre, [essayer un certificat](accounts-by-certificate.md).
- L'assistant peut préparer une ACL ou une copie de droits, jamais l'exécuter.

## Raccourcis

La colonne de droite ouvre **Ses droits, un par un**, les topics, les consumer groups, les fiches et le journal.

## Voir aussi

- [Sécurité et approbations](../../3-configure/security-and-approvals.md)
- [Approbations](../operations/approvals.md)
- [Événements](../operations/events.md)
