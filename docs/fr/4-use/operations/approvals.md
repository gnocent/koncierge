# Approbations

Cette page répond à : quelles actions attendent un second opérateur, et qu'a-t-on décidé ?

## Ce que l'écran montre

Sur un cluster configuré pour cela, certaines familles d'actions ne sont pas exécutées par celui qui les lance : elles
deviennent une demande. Le compteur du menu montre les demandes en attente que tu peux trancher. Vues : **Échéances**,
**Par genre et par demandeur**, **Table**. Filtres : genre, demandeur, nature, destructive.

États : En attente, En cours, Exécutées, Échouées, Refusées, Retirées, Expirées (24 h sans décision).

## Comment lire

Une demande montre deux aperçus : celui fait au moment de la demande, et celui recalculé maintenant sur une lecture fraîche.
Un bandeau dit quand ils diffèrent. Ce qu'on approuve, c'est l'aperçu d'à présent : si le cluster a bougé, Koncierge refuse
et le dit. Le plan d'une demande reste retrouvé par son empreinte pendant 24 h, même après d'autres aperçus.

## Ce que tu peux faire

- **Approuver et exécuter** (l'action s'exécute sous ton nom ; une action destructive te demande de retaper le nom) ou
  **Refuser** avec un motif que l'auteur lit. Tu ne peux pas approuver ta propre demande.
- **Retirer ma demande**.

Rien ne notifie une demande : l'approbateur la voit ici. Sans mode d'authentification, personne ne peut approuver.

## Voir aussi

- [Sécurité et approbations](../../3-configure/security-and-approvals.md)
- [Rejeux](replays.md)
- [Sécurité](../organization/security.md)
