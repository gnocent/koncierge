# Premier démarrage

Cette page répond à : comment démarrer Koncierge avec la configuration d'exemple et me connecter ?

`koncierge.example.yaml` démarre tel quel, sur un cluster simulé, sans Kafka.

```bash
koncierge check -config koncierge.example.yaml
koncierge serve -config koncierge.example.yaml
```

Il écoute sur `127.0.0.1:8090` en mode `local`. Le premier opérateur est `admin` ; son mot de passe vient de la variable d'environnement
`KONCIERGE_BOOTSTRAP_PASSWORD` au premier démarrage. Ouvrez l'adresse et connectez-vous. Sans cluster configuré, l'accueil propose l'assistant [ajouter un cluster](add-a-cluster.md) : un cluster simulé en un clic, ou le vôtre.

## Les commandes

| Commande | Ce qu'elle fait |
|---|---|
| `koncierge serve` | démarre l'API et l'interface |
| `koncierge check` | dit ce que permet chaque cluster, n'écrit rien |
| `koncierge backup <folder>` | copie la base pendant qu'elle tourne |
| `koncierge user add\|role\|passwd\|revoke\|list` | gère les comptes locaux |
| `koncierge version` | affiche la version |

Ajoutez un compte local avec son mot de passe dans `KONCIERGE_PASSWORD` (ou sur l'entrée standard) :

```bash
koncierge user add alice -role reader -cluster prod=operator
```

## Modes d'authentification

- `none` : pour un essai ; tout le monde est opérateur, et super administrateur quand Koncierge écoute sur une adresse locale. Koncierge refuse de démarrer quand l'adresse d'écoute n'est pas locale (`127.0.0.1`, `::1`,
  `localhost`), sauf avec `auth.allow_unauthenticated_network: true`, qui démarre avec un avertissement.
- `local` : des comptes dans la base de Koncierge.
- `ldap` : un annuaire ; les groupes donnent les rôles.

Il y a deux rôles, lecteur et opérateur. Au-dessus, le super administrateur, nommé dans `auth.super_admins`, est seul à accéder aux
réglages. Pour toute adresse autre que de bouclage, renseignez `server.tls` : sans lui, les mots de passe circulent en clair.

## Le fichier sert d'amorce

Seules `server` et `auth` sont toujours lues dans le fichier. Les autres sections (clusters, équipes, masquage, alertes, assistant, export) sont
importées une fois au premier démarrage, puis vivent en base et se modifient sur l'écran Réglages
([YAML et base](../3-configure/yaml-and-database.md)).

Voir aussi : [ajouter un cluster](add-a-cluster.md), [contrôle](check.md), [déploiement](deploy.md).
