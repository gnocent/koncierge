# Schémas

Les sujets du Schema Registry : qu'est-ce qui a changé, et qui ne peut plus relire quoi ?

Affiché seulement quand le cluster déclare un registre.

## Ce que l'écran montre

Un verdict sur les 7 derniers jours et les chiffres du registre : sujets et versions, niveau global et sujets qui en héritent,
sujets sans topic, mode. Puis une case par sujet (quand ils sont nombreux, un carré par sujet, groupés par famille), triés par
**Dernier changement**, famille ou nombre de versions. **Tableau** montre les mêmes sujets en lignes. Un clic choisit un sujet,
un second l'ouvre.

Un sujet ouvert montre ses versions à la suite (un clic prend une version comme neuve, Maj et clic comme ancienne), en trois
vues :

- **Différence** : les deux versions face à face, champ par champ, et **Qui relit quoi** : les deux sens, puis l'ordre dans
  lequel passer les producteurs et les consumer groups à la nouvelle version.
- **Schéma entier** : les champs dans l'ordre du schéma, ce qu'il importe, les topics et les consumer groups qui l'utilisent.
- **Texte** : le texte d'une version, à copier, ou la différence ligne à ligne.

**Son historique** montre les versions et les gestes dans le temps. La relecture n'est jugée champ par champ que pour Avro ; pour
JSON Schema et Protobuf, le test du registre en juge.

## Ce que tu peux faire

- Filtrer par nom, niveau, type, topic absent ou version illisible.
- Exporter la liste en CSV ou en JSON.
- Quand le registre est ouvert aux actions, chacune avec un aperçu : tester un schéma contre un sujet, enregistrer une version,
  un **Nouveau sujet**, changer le **Niveau global** ou le niveau d'un sujet, supprimer un sujet ou une version (d'abord en
  douceur, puis définitivement).

Les schémas sont lus au présent : à une date passée, les écritures sont fermées. Si le registre ne répond plus, l'écran montre ce
qui a été relevé, dit depuis quand, et permet de **Relire**.

## Raccourcis

Un sujet ouvre son topic ; la configuration d'un topic a une vue Schémas.

## Voir aussi

- [Un topic](topic.md)
- [Schema Registry](../../3-configure/schema-registry.md)
- [Messages](messages.md)
