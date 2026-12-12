# Schémas

Les subjects et les versions du Schema Registry du cluster.

Affiché seulement quand le cluster déclare un registre.

## Ce qu'ils montrent

Une bande compte les subjects, les versions, le niveau global et le mode. Les subjects sont dessinés en **Blocs** (groupés par
famille, surface selon les versions) ou en **Tableau**. Un subject s'ouvre avec des sous-vues :

- **Historique** : une frise de ses versions.
- **Version** : le schéma d'une version.
- **Différence** : deux versions comparées (version 1 → version 3).
- **Utilisé par** : un flux du subject vers les topics et les consumer groups qui l'utilisent.

Le niveau de compatibilité est montré pour le subject et pour le global : le niveau du subject, le niveau global, ou le niveau
appliqué.

## Ce que vous pouvez faire

Quand le registre est ouvert aux actions, chacune avec un aperçu (barre d'actions : **Enregistrer**, **Tester un schéma**,
**Niveau**, **Nouveau subject**, **Niveau global**, **Relire**, **Exporter**, **Supprimer…**) :

- Tester un schéma contre un subject avant de l'enregistrer.
- Enregistrer une nouvelle version, ou un nouveau subject.
- Changer le niveau de compatibilité d'un subject, ou le niveau global.
- Supprimer un subject, d'abord en douceur puis définitivement.

Les schémas sont lus dans le registre au présent : la barre de date ne s'applique pas.

Un registre qui ne répond pas est un problème du cluster.

## Raccourcis

Le volet Configuration d'un topic a une vue Schémas ; un subject ouvre les topics qui l'utilisent.

## Voir aussi

- [Un topic](topic.md)
- [Schema Registry](../../3-configure/schema-registry.md)
- [Messages](messages.md)
