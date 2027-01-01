# Approbations

Cette page répond à : que va changer cette demande, et puis-je l'accepter ?

## Ce que l'écran montre

Sur un cluster configuré pour cela, certaines familles d'actions ne sont pas exécutées par celui qui les lance : elles
deviennent une demande. Le compteur du menu montre les demandes que tu peux trancher. En haut, ce qui attend ta décision ;
les demandes sont rangées **Par échéance**, **Par genre** ou **Par demandeur**, ou en **Tableau**, et se retrouvent aussi par
état : en attente, en cours, exécutées, échouées ou à vérifier, refusées, retirées, expirées (24 h sans décision).

La demande choisie montre l'aperçu recalculé sur une lecture fraîche, et dit quand il a changé depuis la demande. On approuve
l'aperçu d'à présent : si le cluster a encore bougé, Koncierge refuse et le dit.

## Ce que tu peux faire

- **Approuver et exécuter** (une action destructive te demande de retaper le nom) ou **Refuser** avec un motif que l'auteur
  lit. Tu ne peux pas approuver ta propre demande.
- **Retirer ma demande**.

Avec un canal d'alerte, la demande et sa décision y sont envoyées ; sans canal, l'approbateur ne la voit qu'ici. Une demande
approuvée à laquelle Kafka n'a pas répondu est rangée avec les échouées, marquée à vérifier : elle a pu s'exécuter. Sans mode d'authentification, personne ne peut approuver.

## Voir aussi

- [Sécurité et approbations](../../3-configure/security-and-approvals.md)
- [Rejeux](replays.md)
- [Sécurité](../organization/security.md)
