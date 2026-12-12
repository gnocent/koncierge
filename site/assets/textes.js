"use strict";
/* Labels drawn by the scene scripts. One section per scene; Each section has its French block, then its English one. */
const T={fr:{},en:{}};

/* ---------- flux ---------- */
Object.assign(T.fr,{
  colProducers:'Producteurs', colTopics:'Familles de topics', colGroups:'Familles de consumer groups', colGroupsS:'Consumer groups',
  producers:n=>`${n} producteur${n>1?'s':''}`, produced:r=>`${r} msg/s produits`,
  members:n=>`${n} membre${n>1?'s':''}`, noLongerReads:'ne lit plus',
  fluxCardTitle:"Ce qui ne va pas, d'abord",
  fluxCardText:(group,prodRate,topic,readRate)=>`messages de retard pour le consumer group <b>${group}</b> : ${prodRate} msg/s produits sur ${topic}, ${readRate} lus. Le retard ne se rattrape pas.`
});

Object.assign(T.en,{
  colProducers:'Producers', colTopics:'Topic families', colGroups:'Consumer group families', colGroupsS:'Consumer groups',
  producers:n=>`${n} producer${n>1?'s':''}`, produced:r=>`${r} msg/s produced`,
  members:n=>`${n} member${n>1?'s':''}`, noLongerReads:'no longer reads',
  fluxCardTitle:'What is wrong, first',
  fluxCardText:(group,prodRate,topic,readRate)=>`messages of lag for consumer group <b>${group}</b>: ${prodRate} msg/s produced on ${topic}, ${readRate} read. The group never catches up.`
});


/* ---------- infrastructure ---------- */
Object.assign(T.fr,{
  rack:'Rack', host:'Host', brokersCount:n=>`· ${n} brokers`, broker:'Broker', disk:'Disque',
  replicas:'Réplicas', produce:'Produit', read:'Lu', hot:'point chaud', lostBroker:'perte simulée', dash:'—',
  replicasLeaders:(l,s)=>`${l} L · ${s} S`,
  rate:v=>v===0?'0 B/s':v>=1048576?`${(v/1048576).toLocaleString('fr',{maximumFractionDigits:1})} MiB/s`:`${Math.round(v/1024).toLocaleString('fr')} KiB/s`,
  percent:p=>`${p} %`,
  simTitle:"Simulation : rien n'est modifié sur le cluster",
  simIf:name=>`Si le rack ${name} tombe`,
  infraCardTitle:name=>`Si le rack ${name} tombe`,
  cntOffline:'hors ligne', cntUnderMinIsr:'sous min ISR', cntUnderRep:'sous-répliquées', cntLeadersMoved:'leaders déplacés'
});

Object.assign(T.en,{
  rack:'Rack', host:'Host', brokersCount:n=>`· ${n} brokers`, broker:'Broker', disk:'Disk',
  replicas:'Replicas', produce:'Produced', read:'Read', hot:'hot point', lostBroker:'simulated loss', dash:'—',
  replicasLeaders:(l,s)=>`${l} L · ${s} F`,
  rate:v=>v===0?'0 B/s':v>=1048576?`${(v/1048576).toLocaleString('en',{maximumFractionDigits:1})} MiB/s`:`${Math.round(v/1024).toLocaleString('en')} KiB/s`,
  percent:p=>`${p}%`,
  simTitle:'Simulation: nothing is changed on the cluster',
  simIf:name=>`If rack ${name} goes down`,
  infraCardTitle:name=>`If rack ${name} goes down`,
  cntOffline:'offline', cntUnderMinIsr:'under min ISR', cntUnderRep:'under-replicated', cntLeadersMoved:'leaders moved'
});


/* ---------- vues ---------- */
Object.assign(T.fr,{
  frameTitle:(g,t)=>`${g} · ${t}`,
  delayText:s=>s==null?'sans débit':s<5?'à jour':s<60?`${Math.round(s)} s`:s<900?`${Math.round(s/60)} min`:'15 min et plus',
  partN:p=>`p${p}`, tileRate:v=>`${v} msg/s`, noFlow:'sans débit',
  colourDelay:'Couleur : retard en temps', delayStops:['0','1 min','5 min','15 min et plus'], areaRead:'Aire : msg/s lus',
  rackN:name=>`Rack ${name}`, brokerN:id=>`Broker ${id}`, msgPerS:v=>`${fr(v,0)} msg/s`, msgUnit:'msg/s',
  hoursAgo:h=>`−${h} h`, now:'maint.',
  heatLegendTitle:['Légende : produit de chaque','broker, sur la période de la frise'],
  plus100:['+100 % et plus'], plus50:['+50 %'], minus50:['−50 % et moins'],
  medianLegend:m=>['médiane des brokers :',`${m} msg/s`],
  sparkHead:(id,rack)=>`Broker ${id} · ${rack}`
});

Object.assign(T.en,{
  frameTitle:(g,t)=>`${g} · ${t}`,
  delayText:s=>s==null?'no read rate':s<5?'up to date':s<60?`${Math.round(s)} s`:s<900?`${Math.round(s/60)} min`:'15 min and more',
  partN:p=>`p${p}`, tileRate:v=>`${v} msg/s`, noFlow:'no read rate',
  colourDelay:'Colour: lag in time', delayStops:['0','1 min','5 min','15 min and more'], areaRead:'Area: msg/s read',
  rackN:name=>`Rack ${name}`, brokerN:id=>`Broker ${id}`, msgPerS:v=>`${fr(v,0)} msg/s`, msgUnit:'msg/s',
  hoursAgo:h=>`−${h} h`, now:'now',
  heatLegendTitle:['Legend: produce rate of each','broker, over the timeline period'],
  plus100:['+100% and more'], plus50:['+50%'], minus50:['−50% and less'],
  medianLegend:m=>['median of brokers:',`${m} msg/s`],
  sparkHead:(id,rack)=>`Broker ${id} · ${rack}`
});


/* ---------- assistant ---------- */
Object.assign(T.fr,{
  apiRest:'API REST', webUi:'Interface web', mcpAccess:'Accès MCP', oneBinary:'un seul binaire',
  assistant:'Assistant',
  chatMore:'…'
});

Object.assign(T.en,{
  apiRest:'REST API', webUi:'Web interface', mcpAccess:'MCP access', oneBinary:'a single binary',
  assistant:'Assistant',
  chatMore:'…'
});

