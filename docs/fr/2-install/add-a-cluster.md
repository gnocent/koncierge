# Ajouter un cluster

Cette page répond à : comment pointer Koncierge vers mon propre Kafka ?

## L'assistant

Réservé aux super administrateurs. Sans aucun cluster, l'accueil propose deux portes : **Essayer avec un cluster simulé** (un clic, rien à
installer) ou **Brancher mon cluster** (5 étapes, environ 5 minutes). Ensuite, **+ Ajouter** dans Réglages › Clusters ouvre le même
assistant. Chaque étape vérifie depuis le serveur Koncierge, élément par élément, avec la cause quand quelque chose échoue.

1. **Adresses** : une ou deux adresses de brokers (`hôte:port`, celles de vos applications) ; **Tester** dit pour chacune si elle répond.
   Une seule joignable suffit pour continuer.
2. **Sécurité** : Aucune, TLS, TLS + certificat (mTLS) ou SASL. Vous donnez les chemins des fichiers (autorité, certificat, clé, mot de
   passe) ; Koncierge les lit, montre leur validité, puis se connecte et liste les brokers joints, avec leur rack.
3. **Droits** : ce que Koncierge peut lire (topics, groupes et retard, réglages, ACL, tailles sur disque et, en option, les messages).
   L'essai ne lit aucun message. La lecture seule suffit ; un droit manquant éteint un écran, et **Donner les droits qui manquent** dit
   la commande.
4. **Métriques** : facultatif. JMX (jmx_exporter) ou Jolokia, avec le port des agents ; sans eux, les écrans de charge des brokers restent
   vides. **Passer** pour y revenir plus tard.
5. **Nom** : le nom du cluster ; l'identifiant en est tiré (sans accents, unique).

Pour ce qui se fait du côté de Kafka (le compte, ses droits, les agents des métriques, une connexion qui échoue), chaque étape donne la
commande à copier, déjà remplie : [les commandes Kafka à copier](kafka-commands.md).

### Ajouter, puis relancer

**Ajouter et lancer la collecte** écrit la configuration puis relance Koncierge ; la page revient seule (vérification toutes les 2 s, pendant 60 s) et
la collecte démarre. La relance est refusée tant qu'un déplacement ou un rejeu est en cours. Sous Windows, Koncierge ne peut pas se relancer
seul : relancez-le à la main, le cluster est déjà enregistré.

### Dossier des secrets

Koncierge ne lit les fichiers de secrets que dans `server.secrets_dir`, par défaut `<dossier de données>/secrets`, créé en 0700. Déposez-y
vos certificats et votre mot de passe Kafka avant l'assistant : un fichier hors de ce dossier est refusé, et aucun secret ne se colle dans
l'écran. Quand le cluster nomme un fichier de secret nouveau, le récapitulatif demande votre mot de passe Koncierge actuel (utilisé une fois,
jamais stocké).

L'assistant est aussi accessible par MCP : voir [`add_cluster`](../reference/mcp-tools.md).

## Par le fichier YAML

Pour modifier ou supprimer un cluster, ou travailler sans interface, voici l'équivalent à la main.

Copiez `koncierge.example.yaml` en `koncierge.yaml`, retirez le cluster `sim:`, et écrivez le vôtre :

```yaml
clusters:
  - id: prod
    name: Production
    environment: production
    bootstrap: [kafka-1.example:9093, kafka-2.example:9093, kafka-3.example:9093]
    sasl: {mechanism: SCRAM-SHA-512, username: koncierge, password_file: kafka.pw}
    tls: {enabled: true, ca_file: ca.pem}
```

`id` est le nom stable dans les adresses ; `environment` (production, backup, preproduction, qualification, integration, development) ordonne
les écrans pour que ce qui demande de l'attention vienne en premier. La façon de s'authentifier est dans la [connexion](connect.md).

## Aucun secret dans le fichier

Tout secret vient d'un fichier nommé par une clé `*_file` (`kafka.pw`, `registry.pw`, `ldap-bind.pw`, `smtp.pw`…), lisible par Koncierge
seul. Git ignore `koncierge.yaml` et les fichiers de secrets usuels.

## Autres clés d'un cluster

Le même bloc peut déclarer, si vous les avez : `hosts` (la correspondance entre brokers et machines), `controller`, `schema_registry`, `connect`,
`metrics` (agents), `families` de topics, intervalles `collect`, `retention`, `access` (rôles par cluster) et `actions`
(ce qui peut être écrit). Le fichier de référence les liste toutes : [configuration](../reference/configuration.md).

## Avant de commencer

```bash
koncierge check -config koncierge.yaml
```

Puis `koncierge serve`. Un cluster ajouté plus tard passe par l'écran Réglages (Clusters, « Ajouter un cluster ») et est lu au prochain redémarrage
([YAML et base](../3-configure/yaml-and-database.md)).

Voir aussi : [connexion](connect.md), [contrôle](check.md), [prérequis](requirements.md).
