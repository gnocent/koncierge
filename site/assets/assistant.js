"use strict";
/* Real exchange taken from the product demo, copied word for word (first 3 columns and first 3 rows of the table). */
const ASSISTANT={
 fr:{
  question:"Quels consumer groups sont en retard, et pourquoi ?",
  intro:"Cinq consumer groups de kafka-prod-par1 sont en retard et leur lag croît ; le plus critique est audit-archiver-consumer, à la limite de la rétention.",
  head:["Consumer group","Lag","Cause"],
  rows:[
   ["audit-archiver-consumer","38 109 825","Lit 1,5 msg/s pour 115,3 produits sur audit.user-actions.v1 ; le plus ancien message non lu a 6 j 13 h pour une rétention de 7 j : risque de perte imminent"],
   ["legacy-order-importer","1 838 272","Arrêté depuis le 29 nov. (aucun membre) et la rétention a déjà supprimé des messages non lus sur orders.created.v0-legacy"],
   ["fraud-scoring-consumer","432 884","Lit 31 msg/s pour 53,6 produits sur payments.authorized.v1 ; lag croît depuis 3 h"]
  ],
  tools:["list_groups","diagnose_group","diagnose_group","diagnose_group","diagnose_group","diagnose_group"]
 },
 en:{
  question:"Which consumer groups are late, and why?",
  intro:"Five of the nine groups on kafka-prod-par1 are late; the worst is audit-archiver-consumer, which is also at risk of losing messages.",
  head:["Group","Lag","Why"],
  rows:[
   ["audit-archiver-consumer","38.1 M, rising since Dec 5","Reads 1.5 msg/s against 115 produced on audit.user-actions.v1 — verdict retention: the oldest unread message is 6 d 13 h old for a 7 d retention, so messages will be lost soon"],
   ["legacy-order-importer","1.84 M, growing","Stopped: no member since Nov 29 (last advance 12 d ago), and the retention already deleted messages before its position on orders.created.v0-legacy — those are gone"],
   ["fraud-scoring-consumer","435 k, rising since 16:26","Reads 31 msg/s against 54 produced on payments.authorized.v1 — verdict slow"]
  ],
  tools:["list_groups","diagnose_group","diagnose_group","diagnose_group","diagnose_group","diagnose_group"]
 }
};
