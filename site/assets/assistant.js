"use strict";
/* Real exchange taken from the product demo, copied word for word (three columns and three rows of its table). */
const ASSISTANT={
 fr:{
  by:"Qwen 4 35B A3B",
  question:"Quels consumer groups sont en retard, et pourquoi ?",
  intro:"Cinq consumer groups de kafka-prod-par1 sont en retard : un est arrêté depuis 12 jours avec des messages déjà perdus, un lit 50 fois moins vite que la production (risque de perte sous la rétention de 7 jours), et trois lisent légèrement moins vite que les producteurs.",
  head:["Consumer group", "Âge du plus ancien non lu", "Cause"],
  rows:[
   ["legacy-order-importer", "12 j 22 h", "Arrêté (aucun membre depuis 12 j 13 h) ; 853 214 messages déjà supprimés par la rétention avant d'être lus"],
   ["audit-archiver-consumer", "6 j 13 h", "Lit 1,5 msg/s pour 76,9 produits : ne rattrapera jamais ; marge de ~7 h avant la rétention (7 j)"],
   ["fraud-scoring-consumer", "18 min", "Lit 34,5 msg/s pour 36,5 produits depuis 76 min"]
  ],
  tools:["groups_board", "diagnose_group", "diagnose_group", "diagnose_group", "diagnose_group", "diagnose_group"]
 },
 en:{
  by:"Qwen 4 35B A3B",
  question:"Which consumer groups are late, and why?",
  intro:"Five of the 11 groups on kafka-prod-par1 are late (40.2 M messages waiting in all); two are losing messages to retention, three read slower than they are produced.",
  head:["Group", "Oldest unread", "Why"],
  rows:[
   ["legacy-order-importer", "~12 d 22 h", "Stopped: no member since 14 Dec, and the retention already deleted 853 270 unread messages on orders.created.v0-legacy — those are gone"],
   ["audit-archiver-consumer", "6 d 13 h", "Reads 1.5 msg/s against 76.8 produced; lag growing for 6 d 20 h; retention is 7 d, so little margin before more loss"],
   ["fraud-scoring-consumer", "~18 min", "Reads 34.5 msg/s against 36.5 produced, lag growing since 18:55"]
  ],
  tools:["groups_board", "diagnose_group", "diagnose_group", "diagnose_group", "diagnose_group", "diagnose_group"]
 }
};
