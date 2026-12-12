# Réglages

Cette page répond à : que puis-je changer depuis l'interface, et que reste-t-il dans le fichier ?

## Ce qu'elle contient

L'écran est réservé aux super administrateurs. Une liste de **Sections** à gauche, chacune avec l'état de son contenu (vide,
nombre d'éléments) et le moment où un changement s'applique, à chaud ou au redémarrage : **Clusters**, **Équipes**,
**Masquage**, **Alertes**, **Annuaire**, **Assistant**, **Export**. En dessous, **Amorçage (fichier YAML)** est en lecture
seule, et **Accès plateforme** dit s'il est disponible. **Historique** liste les versions enregistrées ; **Export et import**
déplace une configuration entière.

## Comment modifier

Chaque section a un onglet **Formulaire** et un onglet **YAML (expert)**. Un cluster s'ajoute avec **Ajouter un cluster**
(identifiant, brokers d'amorçage, transport ; le reste se règle ensuite) ou se change avec **Modifier**. Les réglages que le
formulaire ne porte pas sont conservés tels quels à l'enregistrement. **Voir le diff** montre ce qui va changer ; **Annuler
les modifications** l'abandonne. Chaque enregistrement crée une nouvelle version.

Où s'arrête le fichier et où commence la base, ce qui s'applique quand, et ce qui demande une confirmation : voir
[YAML et base de données](../3-configure/yaml-and-database.md).

## Voir aussi

- [YAML et base de données](../3-configure/yaml-and-database.md)
- [Équipes et catalogue](../3-configure/teams-and-catalogue.md)
- [Parc des clusters](home.md)
