# Réglages

Cette page répond à : que puis-je changer depuis l'interface, et que reste-t-il dans le fichier ?

## Ce qu'elle contient

L'écran est réservé aux super administrateurs. En haut, l'état (ce qui est appliqué, ce qui attend) et cinq chiffres. À
gauche, les rubriques en trois groupes : ce qui est **réglé**, ce qui est **encore au défaut**, ce qui est **dans le
fichier** ; chacune dit quand un changement s'applique, tout de suite ou au redémarrage. Les rubriques : **Clusters**,
**Équipes**, **Alertes**, **Masquage**, **Annuaire**, **Assistant**, **Export**, puis **Amorçage** (le fichier de
configuration, en lecture seule) et **Accès plateforme**. La colonne de droite dit que faire, détaille ce qui est
choisi, et porte **Photo** et **Exporter**.

**Historique** range les versions enregistrées côte à côte, avec ce que chacune a changé, et permet de revenir à l'une
d'elles. **Export et import** déplace une configuration entière ; un import s'essaie avant d'être enregistré.

## Comment modifier

Chaque rubrique s'ouvre sur son **Dessin** ; l'onglet **YAML** donne son texte. Un cluster s'ajoute avec **Ajouter un
cluster**, qui ouvre l'[assistant](../2-install/add-a-cluster.md), ou se change avec **Modifier**. Une rubrique encore au
défaut se règle avec **Commencer**. Les réglages que le formulaire ne porte pas sont conservés tels quels à
l'enregistrement. **Voir les différences** montre ce qui va changer, et il faut l'avoir vu pour enregistrer ;
**Annuler les modifications** abandonne le brouillon. Chaque enregistrement crée une nouvelle version.

Où s'arrête le fichier et où commence la base, ce qui s'applique quand, et ce qui demande une confirmation : voir
[YAML et base de données](../3-configure/yaml-and-database.md).

## Voir aussi

- [YAML et base de données](../3-configure/yaml-and-database.md)
- [Équipes et catalogue](../3-configure/teams-and-catalogue.md)
- [Parc des clusters](home.md)
