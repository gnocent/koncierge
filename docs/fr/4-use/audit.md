# Audit

Qui a fait quoi, sur tous les clusters du serveur, et est-ce normal ?

## Ce que l'écran montre

En haut, le verdict (rien d'inhabituel, une connexion ou des heures inhabituelles, ou **Heures pas jugées**), puis les gestes,
les droits donnés, les connexions et les refus de la période. **Est-ce normal ?** choisit l'axe : **Compte**, **Objet** ou
**Cluster**, sur **24 h**, **7 jours** ou **30 jours** ; au-delà, seul le Tableau lit.

- **Dessin** : une frise avec les alertes, les événements, les opérations et les gestes, une ligne par compte, objet ou cluster.
- **Tableau** : les lignes une à une.

Une heure est habituelle pour un compte s'il l'a servie au moins 3 jours distincts. Personne n'est jugé sous 14 jours d'audit
connus, ni un compte sans 5 jours d'activité. Des refus répétés suivis d'une entrée, ou un compte jamais servi qui entre, sont
signalés.

Ces mêmes 365 jours (`AuditKept`) décident de ce qui quitte la base parmi le travail terminé : moves, rejeux, opérations et journaux Kafka Connect finis, approbations décidées ou expirées, silences finis et anciennes versions des réglages. Ce qui tourne reste toujours, comme les 5 derniers moves terminés de chaque cluster et genre et, pour les réglages, les 50 dernières versions, les 10 dernières confirmées et le parent de la version courante.

## Ce que tu peux faire

- Cliquer sur un geste : à droite, qui, sur quoi, sur quel cluster et avec quelle issue, puis tous ses gestes ou le
  [journal](operations/journal.md) du cluster.
- **Mes gestes** ne garde que tes lignes. **Exporter** enregistre la liste.

L'audit de tous les comptes est ouvert aux opérateurs et aux super administrateurs, sur les clusters qu'ils opèrent. Les
secrets et le contenu des messages ne sont jamais écrits.

## Voir aussi

- [Journal](operations/journal.md)
- [Approbations](operations/approvals.md)
- [Sécurité et approbations](../3-configure/security-and-approvals.md)
