# Masquage

Cette page répond à : comment masquer des champs de messages quand ils sont lus dans Koncierge ?

Les champs sont masqués pour tous les comptes, opérateurs compris, sauf ceux que les règles exemptent. Les messages dans Kafka ne changent pas. Sans section `masking:`, rien n'est masqué. Les règles sont globales et vivent dans la section `masking` des [réglages](yaml-and-database.md) ; un changement enregistré s'applique à chaud, coupe les suivis en direct et refuse les exports en cours. Chaque changement demande une confirmation, car une règle ajoutée avec `method: none`, une plus étroite ou un autre ordre démasquerait un champ pour tout le monde.

```yaml
masking:
  rules:
    - name: pci-cards
      topics: ["payments.*", "billing"]
      fields: [value.card.number, value.customer.email]
      method: last-4
      category: pci
  exempt:
    groups: ["cn=auditors,ou=groups,dc=example,dc=org"]
    users: [alice]
```

## Règles

- `name` est unique. `topics` : des noms, `*` pour toute suite de caractères. `category` est une étiquette libre.
- `fields` : `key`, `value`, `value.<chemin>` (points ; `*` pour un segment entier ; les tableaux sont traversés élément par élément) ou `headers.<nom>` (le nom d'en-tête est comparé sans tenir compte de la casse).
- Quand des règles se recouvrent : un topic exact l'emporte sur un motif, puis le motif le plus long, puis le premier ; le chemin le plus long gagne.

## Méthodes

| Méthode | Résultat |
|---|---|
| `all` | `••••••`, toujours de même longueur |
| `email` | `j•••@example.com` |
| `first-1` à `first-4`, `last-1` à `last-4` | garde n caractères, le reste devient `•` |
| `initials` | `J. D.` |
| `number-to-zero`, `number-to-negative-one`, `number-to-null` | un nombre devient 0, -1 ou null |
| `hash` | `h:` et 16 caractères hexadécimaux (HMAC-SHA256), stable entre topics et redémarrages |
| `none` | ne masque rien |

`hash` demande `masking.hash_key_file`, un fichier de 32 octets au moins. Il n'y a pas de clé dans le YAML. Changer la clé change toutes les empreintes, sans rotation qui garderait les anciennes.

## Exemptions

`exempt.users` nomme des comptes, `exempt.groups` des groupes d'annuaire (seulement avec `auth.mode: ldap`). Avec `auth.mode: none`, personne n'est exempté. L'appartenance aux groupes suit la dernière lecture de l'annuaire (5 minutes au plus).

## Où il s'applique

Après le décodage (JSON, Avro, Protobuf, JSON Schema), partout où le contenu d'un message sort de Koncierge : lecture, export, suivi en direct, aperçu du rejeu et API. Chaque message liste les champs masqués, et le topic a un onglet Masquage.

- Les filtres d'un compte non exempté jugent la valeur masquée : chercher le texte en clair d'un champ masqué ne trouve rien.
- Une valeur qui ne peut pas être décodée, sous une règle qui vise à l'intérieur, est masquée en entier.
- Un rejeu copie les octets d'origine : le masque protège la lecture seulement. Un compte qui lit un topic masqué (ou une approbation dont l'auteur ou l'approbateur lit masqué) ne peut copier ces messages que vers un topic cible couvert par les mêmes règles de masquage (même champ, même méthode ; `none` ne compte pas) ; sinon le plan est bloqué (`replay_target_not_masked`). Un compte exempté copie librement.
- L'audit enregistre chaque lecture et chaque export avec les champs masqués.

## Limites

Le masque est dans Koncierge, pas dans Kafka. Pas d'exemption par cluster. L'assistant ne lit jamais le contenu des messages.

## Voir aussi

- [Sécurité et approbations](security-and-approvals.md)
- [Équipes et catalogue](teams-and-catalogue.md)
- [Lire des messages](../4-use/consumption/README.md)
