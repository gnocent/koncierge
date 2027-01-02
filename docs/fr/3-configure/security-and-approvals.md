# Sécurité et approbations

Cette page répond à : comment ouvrir les changements d'ACL, de comptes et de quotas, et demander l'accord d'un second opérateur ?

## La lecture est ouverte

L'écran [Sécurité](../4-use/organization/security.md) d'un cluster a trois onglets : **ACL** (par ressource, par compte ou par équipe), **Comptes** (mots de passe SCRAM et certificats, jamais un secret) et **Quotas**. Les droits sont calculés comme le fait l'autorisateur standard de Kafka : un refus l'emporte, `*` et les préfixes couvrent des ressources. Ce que Koncierge ne peut pas savoir (`super.users`, `allow.everyone.if.no.acl.found`), il le dit, sans deviner ; un super administrateur peut le lui déclarer. Les changements d'ACL sont suivis et apparaissent dans le journal (`acl_added`, `acl_removed`), « par Koncierge » ou « hors Koncierge ».

## Les changements sont fermés par défaut

```yaml
clusters:
  - id: prod
    actions:
      enabled: true
      security: true
      approval: [destructive, security]
```

Sans `actions.security: true`, l'aperçu et l'exécution répondent 403 `security_actions_disabled`. Les changements suivent le chemin de toute action : un aperçu qui n'écrit rien, une confirmation qui exécute ce que l'aperçu montrait, le journal.

- **ACL** : des entrées exactes, la recette d'un producteur ou d'un consommateur, ou la copie des droits d'un autre compte. L'aperçu liste ce qui sera écrit et ce que chaque principal gagne et perd.
- **Comptes SCRAM** : créer, nouveau mot de passe, supprimer. Koncierge fabrique le mot de passe et l'exécution le donne une fois ; il n'est gardé nulle part et l'assistant ne le voit jamais.
- **Quotas** : `producer_byte_rate`, `consumer_byte_rate`, `request_percentage`, `controller_mutation_rate`, et `connection_creation_rate` pour une adresse.

Un changement qui retire un droit au compte avec lequel Koncierge se connecte est refusé. Pour un cluster atteint par certificat client, renseignez `principal` sur le cluster : sans lui, la garde ne voit que les pertes larges.

## ACL pour Koncierge

| Pour | ACL |
|---|---|
| Lister les ACL, les comptes SCRAM | `Describe` sur le cluster |
| Créer ou supprimer des ACL, changer des comptes | `Alter` sur le cluster |
| Lister les quotas / en poser ou retirer un | `DescribeConfigs` / `AlterConfigs` sur le cluster |
| Dire quel nom un listener donne à un certificat | `DescribeConfigs` sur le cluster |
| Purger / copier un topic | `Delete` / `Create` sur le topic |
| Rejeu : lire la source / écrire la cible | `Read` / `Write` sur le topic |

## Approbations

`actions.approval` liste des familles (`all` pour toutes) et demande `actions.enabled: true`. Une action d'une famille listée n'est pas exécutée par son auteur : le bouton devient « Soumettre pour approbation » (motif facultatif de 200 caractères), et un autre opérateur approuve ou refuse.

| Famille | Actions |
|---|---|
| `topics` | créer, configurer, ajouter des partitions, supprimer, purger, copier |
| `messages` | produire, rejouer |
| `offsets` | réinitialiser, aligner, supprimer, nettoyer, restaurer, transférer |
| `placement` | réassigner, vider un broker, facteur de réplication, leaders, rééquilibrer |
| `security` | ACL, comptes SCRAM, quotas |
| `ecosystem` | schémas, connecteurs, tâches |
| `destructive` | actions qui demandent de retaper un nom |

- L'approbateur est un opérateur du cluster et pas l'auteur (403 `approval_own`). Une demande est tranchée une seule fois.
- L'approbateur voit l'aperçu recalculé maintenant ; ce qui est approuvé, c'est cet aperçu (409 `plan_stale` si le cluster a bougé).
- États : En attente, En cours, Exécutées, Échouées ou à vérifier, Refusées, Retirées, Expirées (24 h sans décision).
- Une demande SCRAM ne garde que le dérivé, effacé dès que la demande quitte l'état En attente. Un cluster avec un seul opérateur laisse les demandes expirer ; avec `auth.mode: none`, aucune ne peut être approuvée.

## Connexion OIDC

Avec `auth.mode: oidc`, on se connecte par un fournisseur d'identité et les rôles viennent de ses groupes : réglages, exemple Keycloak, compte de secours et limites sont dans [Connexion OIDC](oidc-sign-in.md).

## Redirections

Les clients qui portent des identifiants (Kafka Connect, Schema Registry, Elasticsearch, serveurs MCP, commentaires d'alerte, transcription, modèle de l'assistant, lecture Prometheus) ne suivent une redirection que vers la même origine (de http à https sur le même hôte permis, jamais de https à http), 5 sauts au plus.

## Voir aussi

- [YAML et base de données](yaml-and-database.md)
- [Masquage](masking.md)
- [Référence : API REST](../reference/rest-api.md)
