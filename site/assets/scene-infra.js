"use strict";
/* ================= 2. l'infrastructure ================= */
(function(){
  const svg=$('#infra'), RW=336, RX=[0,362,724], Y0=64, RH=442, CW=146, CH=176, PAD=126;
  const ins=['0,-950,-12,1','0,950,9,1','900,-260,20,1'], outs=['-950,0,-24,1','0,950,0,.6','700,800,46,1'];
  const all=DATA.racks.flatMap(r=>r.machines.flatMap(m=>m.brokers)), n=all.length, sim=DATA.sim;
  const mx=k=>Math.max(...all.map(b=>b[k])), mean=k=>all.reduce((s,b)=>s+b[k],0)/n;
  const maxRep=mx('replicas'), maxIn=mx('bytes_in'), maxOut=mx('bytes_out');
  const hot=b=>['bytes_in','bytes_out','replicas'].some(k=>b[k]>=1.5*mean(k));
  const lostI=Math.max(0,DATA.racks.findIndex(r=>r.name===sim.target)), lostIds=new Set(sim.brokers);
  const TRACK='#e6e9f2', MUTE='#5b6478', LEAD='#2e9468', FOLL='#b9bfcf', PROD='#0ea5c6', READ='#b0238c';
  const fall=[], rks=[], cd=[], fills=[], live=[], gone=[], fly=[], targets=[];
  const defs=el('defs',{},svg), pat=el('pattern',{id:'hatch',width:8,height:8,patternUnits:'userSpaceOnUse',patternTransform:'rotate(45)'},defs);
  el('rect',{width:8,height:8,fill:'#f1f2f6'},pat); el('rect',{width:3,height:8,fill:'#d3d7e2'},pat);
  const txt=(g,x,y,s,o={})=>el('text',Object.assign({x,y,'font-size':10,fill:MUTE},o),g,s);
  const bar=(g,x,y,parts,k)=>{el('rect',{x,y,width:PAD,height:6,rx:3,fill:TRACK},g);let o=0;parts.forEach(([w,c])=>{if(w>0)fills.push({k,e:el('rect',{x:x+o,y,width:w,height:6,rx:3,fill:c},g),x,o,w});o+=w;});};
  const arc=(g,cx,cy,r,pct,col,k)=>{
    el('path',{d:`M${cx-r} ${cy}A${r} ${r} 0 0 1 ${cx+r} ${cy}`,fill:'none',stroke:TRACK,'stroke-width':6,'stroke-linecap':'round'},g);
    // drawn full at once (the narrow layout and the static state never animate it); only a staged arc (k given) is refilled by inner.s2
    if(pct>0){const e=el('path',{d:`M${cx-r} ${cy}A${r} ${r} 0 0 1 ${cx-r*Math.cos(Math.PI*pct)} ${cy-r*Math.sin(Math.PI*pct)}`,fill:'none',stroke:col,'stroke-width':6,'stroke-linecap':'round'},g);if(k!=null)fills.push({k,e,cx,cy,r,pct});}
  };
  const title=(g,x,y,id)=>{txt(g,x+10,y+22,L.broker);txt(g,x+50,y+24,id,{'font-size':24,'font-weight':700,fill:C.ink,'letter-spacing':'-1'});};
  if(ETROIT){narrow();return;}
  DATA.racks.forEach((rk,ri)=>{
    const g=el('g',{'data-out':outs[ri]},svg), f=el('g',{},g), fr=el('g',{},f), bs=rk.machines.flatMap(m=>m.brokers);
    if(ri===lostI) fall.push(f);
    rks.push({e:fr,s:ri*.05});
    el('rect',{x:RX[ri],y:Y0,width:RW,height:RH,rx:18,fill:'#f7f8fc',stroke:'#98a1bd','stroke-width':1.5,'stroke-dasharray':'7 5'},fr);
    txt(fr,RX[ri]+16,Y0+24,L.rack,{'font-size':11}); txt(fr,RX[ri]+46,Y0+25,rk.name,{'font-size':17,'font-weight':700,fill:C.ink});
    txt(fr,RX[ri]+118,Y0+25,L.brokersCount(bs.length),{'font-size':12});
    el('rect',{x:RX[ri]+10,y:Y0+34,width:RW-20,height:RH-44,rx:12,fill:'#fff',stroke:'#dfe3ee'},fr);
    txt(fr,RX[ri]+22,Y0+55,L.host,{'font-size':10}); txt(fr,RX[ri]+52,Y0+56,rk.machines.map(m=>m.name).join(', '),{'font-size':12,'font-weight':700,fill:C.ink});
    bs.forEach((b,bi)=>{
      const x=RX[ri]+18+(bi%2)*(CW+8), y=Y0+64+Math.floor(bi/2)*(CH+8), bx=x+10, isLost=lostIds.has(b.id), h=hot(b);
      const cc=el('g',{},f), k=cd.length, lv=el('g',{},cc), pct=b.bytes/b.disk_total;
      el('rect',{x,y,width:CW,height:CH,rx:10,fill:'#fff',stroke:h?C.warn:'#dfe3ee','stroke-width':h?1.8:1},lv);
      title(lv,x,y,b.id);
      cd.push({e:cc,k});
      arc(lv,x+34,y+70,22,pct,LEAD,k);
      txt(lv,x+34,y+68,L.percent(Math.round(pct*100)),{'text-anchor':'middle','font-size':11,'font-weight':700,fill:C.ink});
      txt(lv,x+34,y+86,L.disk,{'text-anchor':'middle','font-size':9});
      if(h) txt(lv,x+66,y+66,L.hot,{'font-size':10,'font-weight':700,fill:C.warn});
      const rowY=[102,128,154];
      [[L.replicas,L.replicasLeaders(b.leaders,b.replicas-b.leaders),[[PAD*b.leaders/maxRep,LEAD],[PAD*(b.replicas-b.leaders)/maxRep,FOLL]]],
       [L.produce,L.rate(b.bytes_in),[[PAD*b.bytes_in/maxIn,PROD]]],
       [L.read,L.rate(b.bytes_out),[[PAD*b.bytes_out/maxOut,READ]]]].forEach(([lab,val,parts],kk)=>{
        txt(lv,bx,y+rowY[kk],lab); txt(lv,bx+PAD,y+rowY[kk],val,{'text-anchor':'end','font-weight':700,fill:C.ink});
        bar(lv,bx,y+rowY[kk]+5,parts,k);});
      live.push({g:lv,lost:isLost});
      if(isLost){
        const gg=el('g',{},cc);
        el('rect',{x,y,width:CW,height:CH,rx:10,fill:'url(#hatch)',stroke:'#aab0c2','stroke-width':1.2},gg);
        title(gg,x,y,b.id); txt(gg,bx,y+44,L.lostBroker,{'font-weight':700});
        arc(gg,x+34,y+72,22,0,LEAD); txt(gg,x+34,y+70,L.dash,{'text-anchor':'middle','font-size':11}); txt(gg,x+34,y+88,L.disk,{'text-anchor':'middle','font-size':9});
        [L.replicas,L.produce,L.read].forEach((lab,k)=>{txt(gg,bx,y+rowY[k]+8,lab);txt(gg,bx+PAD,y+rowY[k]+8,L.dash,{'text-anchor':'end','font-weight':700,fill:C.ink});});
        gone.push(gg);
        for(let j=0;j<b.leaders;j++) fly.push({from:{x:bx+8+(j%12)*9,y:y+rowY[0]+8}});
      } else targets.push({x:bx,y:y+rowY[0]+8,n:0});
    });
  });
  // banner of the simulation, above the racks
  const tagG=el('g',{},svg);
  el('rect',{x:RX[0]+1,y:1,width:RX[2]+RW-2,height:50,rx:14,fill:'rgb(255 255 255 / 80%)',stroke:C.accent,'stroke-width':1.8,'stroke-dasharray':'7 5'},tagG);
  txt(tagG,24,24,L.simTitle,{'font-size':15,'font-weight':700,fill:C.ink}); txt(tagG,24,42,L.simIf(sim.target),{'font-size':12});
  // flying leaders: as many as leaders_moved, from the lost cards to the Réplicas bars of the others
  const gF=el('g',{},svg), moved=sim.leaders_moved;
  fly.length=Math.min(fly.length,moved); for(let j=fly.length;fly.length&&j<moved;j++) fly.push({from:{...fly[j%fly.length].from}});
  const lag=Math.min(.009,.1/Math.max(1,fly.length));
  if(targets.length) fly.forEach((d,j)=>{const t=targets[j%targets.length];d.to={x:t.x+6+(t.n++%12)*10,y:t.y};d.c=el('circle',{r:3.6,fill:LEAD},gF);});
  const card=$('#infraCard'), cnt=(v,k,id)=>`<div><div class="big"${id?` id="${id}"`:''}>${v}</div><div class="sub">${k}</div></div>`;
  card.innerHTML=`<div class="k">${L.infraCardTitle(sim.target)}</div>`+cnt(sim.offline,L.cntOffline)+cnt(sim.under_min_isr,L.cntUnderMinIsr)+cnt(sim.under_replicated,L.cntUnderRep)+cnt(0,L.cntLeadersMoved,'nLead');
  tagG.style.transformOrigin=`${RX[0]+1+(RX[2]+RW-2)/2}px 26px`;
  const cardKids=[...card.children], nLead=$('#nLead'), ox=RX[lostI]+RW/2, oy=Y0+RH/2;
  inner.s2=(t,In,Out,stat)=>{
    const f=eio(clamp((t-.48)/.18)), nc=Math.max(1,cd.length-1);
    // set-up: rack frames one by one, then the cards in cascade, then the gauges and bars fill
    rks.forEach(o=>{const u=eo(clamp((t-o.s)/.12));o.e.setAttribute('transform',`translate(0 ${-26*(1-u)})`);o.e.style.opacity=u;});
    cd.forEach(o=>{const u=eo(clamp((t-.05-.15*o.k/nc)/.1));o.e.setAttribute('transform',`translate(0 ${18*(1-u)})`);o.e.style.opacity=u;});
    fills.forEach(o=>{const u=eo(clamp((t-.15-.15*o.k/nc)/.1)),pc=o.pct*u;
      if(o.w!=null){o.e.setAttribute('x',o.x+o.o*u);o.e.setAttribute('width',o.w*u);}
      else o.e.setAttribute('d',`M${o.cx-o.r} ${o.cy}A${o.r} ${o.r} 0 0 1 ${o.cx-o.r*Math.cos(Math.PI*pc)} ${o.cy-o.r*Math.sin(Math.PI*pc)}`);});
    fall.forEach(g=>{g.setAttribute('transform',`translate(${34*f} ${74*f}) rotate(${9*f} ${ox} ${oy})`);g.style.opacity=1-.3*f;});
    live.forEach(o=>{if(o.lost)o.g.style.opacity=1-f;}); gone.forEach(g=>g.style.opacity=f);
    tagG.style.opacity=clamp((t-.42)/.08)*(1-clamp(Out*4)); tagG.style.transform=`scale(${lerp(.9,1,eo(clamp((t-.42)/.1)))})`;
    gF.style.opacity=stat?1:clamp((In-.9)/.1)*(1-clamp(Out*5));
    let arrived=0;
    const an=9*f*Math.PI/180, co=Math.cos(an), si=Math.sin(an);
    fly.forEach((d,j)=>{const p=eio(clamp((t-.55-j*lag)/.2)), q=1-p; if(p>=1)arrived++;
      const fx=ox+(d.from.x-ox)*co-(d.from.y-oy)*si+34*f, fy=oy+(d.from.x-ox)*si+(d.from.y-oy)*co+74*f;
      const mx=(fx+d.to.x)/2,my=Math.min(fy,d.to.y)-120-(j%5)*22;
      d.c.setAttribute('transform',`translate(${q*q*fx+2*q*p*mx+p*p*d.to.x} ${q*q*fy+2*q*p*my+p*p*d.to.y})`);
      d.c.setAttribute('fill',p>0&&p<1?C.bad:LEAD); d.c.style.opacity=p>0?1:0; d.c.setAttribute('r',p>0&&p<1?5:3.6);});
    nLead.textContent=fly.length&&targets.length?Math.round(arrived/fly.length*moved):Math.round(moved*clamp((t-.55)/.3));
    // the card arrives empty (.5 to .65); title then the four counters fade in (.62 to .77); the leaders counter starts once shown
    cardKids.forEach((e,i)=>e.style.opacity=stat?1:clamp((t-.62-i*.03)/.03));
    if(!stat&&t<.74)nLead.textContent=0;
    pose(card,(t-.5)/.15,{x:-520,y:-80,r:8}); card.style.opacity=clamp((t-.5)/.1)*(1-clamp(Out*3));
  };
  // narrow layout (phone): one 346-wide portrait viewBox, racks stacked, final state only
  function narrow(){
    const W=346, NW=140, CWn=160, CHn=146, RHn=364, GAP=12, TOP=62, rowN=[80,104,128], dots=[];
    const tx=(g,x,y,s,o={})=>el('text',Object.assign({x,y,'font-size':10,fill:MUTE},o),g,s);
    const barN=(g,x,y,parts)=>{el('rect',{x,y,width:NW,height:6,rx:3,fill:TRACK},g);let o=0;parts.forEach(([w,c])=>{if(w>0)el('rect',{x:x+o,y,width:w,height:6,rx:3,fill:c},g);o+=w;});};
    const idN=(g,x,y,id)=>{tx(g,x+10,y+18,L.broker);tx(g,x+10,y+43,id,{'font-size':26,'font-weight':700,fill:C.ink,'letter-spacing':'-1'});};
    svg.setAttribute('viewBox',`0 0 ${W} ${TOP+DATA.racks.length*(RHn+GAP)-GAP+2}`);
    const tagN=el('g',{},svg);
    el('rect',{x:1,y:1,width:W-2,height:50,rx:14,fill:'rgb(255 255 255 / 80%)',stroke:C.accent,'stroke-width':1.8,'stroke-dasharray':'7 5'},tagN);
    tx(tagN,14,23,L.simTitle,{'font-size':12,'font-weight':700,fill:C.ink}); tx(tagN,14,41,L.simIf(sim.target),{'font-size':11});
    DATA.racks.forEach((rk,ri)=>{
      const y0=TOP+ri*(RHn+GAP), bs=rk.machines.flatMap(m=>m.brokers), g=el('g',{},svg);
      el('rect',{x:1,y:y0,width:W-2,height:RHn,rx:18,fill:'#f7f8fc',stroke:'#98a1bd','stroke-width':1.5,'stroke-dasharray':'7 5'},g);
      tx(g,14,y0+25,L.rack,{'font-size':11}); tx(g,44,y0+26,rk.name,{'font-size':17,'font-weight':700,fill:C.ink}); tx(g,118,y0+26,L.brokersCount(bs.length),{'font-size':12});
      tx(g,14,y0+45,L.host); tx(g,44,y0+45,rk.machines.map(m=>m.name).join(', '),{'font-size':12,'font-weight':700,fill:C.ink});
      bs.forEach((b,bi)=>{
        const x=9+(bi%2)*(CWn+8), y=y0+54+Math.floor(bi/2)*(CHn+8), bx=x+10, h=hot(b), pct=b.bytes/b.disk_total;
        if(lostIds.has(b.id)){
          el('rect',{x,y,width:CWn,height:CHn,rx:10,fill:'url(#hatch)',stroke:'#aab0c2','stroke-width':1.2},g);
          idN(g,x,y,b.id); tx(g,x+10,y+62,L.lostBroker,{'font-weight':700});
          arc(g,x+CWn-38,y+46,24,0,LEAD); tx(g,x+CWn-38,y+44,L.dash,{'text-anchor':'middle','font-size':11}); tx(g,x+CWn-38,y+62,L.disk,{'text-anchor':'middle'});
          [L.replicas,L.produce,L.read].forEach((lab,k)=>{tx(g,bx,y+rowN[k]+8,lab);tx(g,bx+NW,y+rowN[k]+8,L.dash,{'text-anchor':'end','font-weight':700,fill:C.ink});});
          return;
        }
        el('rect',{x,y,width:CWn,height:CHn,rx:10,fill:'#fff',stroke:h?C.warn:'#dfe3ee','stroke-width':h?1.8:1},g);
        idN(g,x,y,b.id);
        arc(g,x+CWn-38,y+46,24,pct,LEAD);
        tx(g,x+CWn-38,y+44,L.percent(Math.round(pct*100)),{'text-anchor':'middle','font-size':11,'font-weight':700,fill:C.ink});
        tx(g,x+CWn-38,y+62,L.disk,{'text-anchor':'middle'});
        if(h) tx(g,x+10,y+62,L.hot,{'font-weight':700,fill:C.warn});
        [[L.replicas,L.replicasLeaders(b.leaders,b.replicas-b.leaders),[[NW*b.leaders/maxRep,LEAD],[NW*(b.replicas-b.leaders)/maxRep,FOLL]]],
         [L.produce,L.rate(b.bytes_in),[[NW*b.bytes_in/maxIn,PROD]]],
         [L.read,L.rate(b.bytes_out),[[NW*b.bytes_out/maxOut,READ]]]].forEach(([lab,val,parts],k)=>{
          tx(g,bx,y+rowN[k],lab); tx(g,bx+NW,y+rowN[k],val,{'text-anchor':'end','font-weight':700,fill:C.ink});
          barN(g,bx,y+rowN[k]+5,parts);});
        dots.push({x:bx,y:y+rowN[0]+8,n:0});
      });
    });
    // moved leaders: as many dots as leaders_moved, laid on the Réplicas bars of the surviving brokers
    const gD=el('g',{},svg);
    for(let j=0;dots.length&&j<sim.leaders_moved;j++){const t=dots[j%dots.length];el('circle',{cx:t.x+5+(t.n++%13)*10,cy:t.y,r:3.4,fill:LEAD,stroke:'#fff','stroke-width':.8},gD);}
    const card=$('#infraCard'), cnt=(v,k)=>`<div><div class="big">${v}</div><div class="sub">${k}</div></div>`;
    card.innerHTML=`<div class="k">${L.infraCardTitle(sim.target)}</div>`+cnt(sim.offline,L.cntOffline)+cnt(sim.under_min_isr,L.cntUnderMinIsr)+cnt(sim.under_replicated,L.cntUnderRep)+cnt(sim.leaders_moved,L.cntLeadersMoved);
    inner.s2=()=>{};
  }
})();
