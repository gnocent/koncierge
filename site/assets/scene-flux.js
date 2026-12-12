"use strict";
/* ================= 1. les flux ================= */
(function(){
  if(ETROIT) return; // the narrow layout is drawn below
  const svg=$('#flux'), H=760, top=44, nw=10, X={p:235,t:610,g:965}, MAXW=110, ROW=36, PAD=17;
  const maxRate=Math.max(...DATA.links.map(l=>l.rate),0)||1;
  // ribbon width is linear in the rate, 2 px at least
  const links=DATA.links.map(l=>({...l,w:Math.max(2,l.rate/maxRate*MAXW)}));
  const cols={p:DATA.producers,t:DATA.topics,g:DATA.groups}, node={};
  const sum=a=>a.reduce((s,l)=>s+l.w,0);
  const compact=r=>r>=1000?new Intl.NumberFormat(LANG,{notation:'compact',maximumFractionDigits:1}).format(r):fr(r);
  const tint=n=>n.state==='bad'?C.bad:n.state==='warn'?C.warn:n.state==='ok'?C.ok:C.idle;
  for(const c in cols) cols[c].forEach(n=>{const inn=links.filter(l=>l.t===n.id),out=links.filter(l=>l.s===n.id);node[n.id]={...n,col:c,inn,out,h:Math.max(6,sum(inn),sum(out))};});
  // topics by decreasing rate, one evenly spaced row each; producers sit on their topic's row
  const tl=cols.t.map(n=>node[n.id]).sort((a,b)=>b.rate-a.rate), rows=tl.map(n=>Math.max(n.h,ROW)+PAD);
  let y=top+(H-top-10-rows.reduce((s,r)=>s+r,0))/2;
  tl.forEach((n,i)=>{n.x=X.t;n.y=y+(rows[i]-PAD-n.h)/2;n.i=i;y+=rows[i];});
  cols.p=cols.p.filter(n=>node[n.id].out.length);
  cols.p.map(n=>node[n.id]).forEach(n=>{const t=node[n.out[0].t];n.x=X.p;n.y=t.y+t.h/2-n.h/2;});
  const gl=cols.g.map(n=>node[n.id]);
  gl.forEach(n=>n.k=Math.min(...n.inn.map(l=>node[l.s].i),99));
  gl.sort((a,b)=>a.k-b.k||b.rate-a.rate);
  const grows=gl.map(n=>Math.max(n.h,ROW)+PAD);
  y=top+(H-top-10-grows.reduce((s,r)=>s+r,0))/2;
  gl.forEach((n,i)=>{n.x=X.g;n.y=y+(grows[i]-PAD-n.h)/2;y+=grows[i];});
  for(const n of Object.values(node)){let o=0;n.out.sort((a,b)=>node[a.t].y-node[b.t].y).forEach(l=>{l.y0=n.y+o;o+=l.w;});o=0;n.inn.sort((a,b)=>node[a.s].y-node[b.s].y).forEach(l=>{l.y1=n.y+o;o+=l.w;});}
  const gR=el('g',{'data-out':'0,0,0,1.5'},svg), defs=el('defs',{},svg), rbs=[];
  links.forEach(l=>{
    const s=node[l.s],t=node[l.t],x0=s.x+nw,x1=t.x,m=(x0+x1)/2;
    const idle=l.rate<=0, hot=l.state==='bad'||(l.kind==='produced'&&t.state==='bad');
    const col=l.kind==='produced'||idle?C.idle:tint(l);
    const g=el('g',{class:'rb'+(hot?' hot':'')},gR), cp=el('clipPath',{id:'fcp'+rbs.length},defs), cr=el('rect',{x:x0,y:0,width:0,height:H},cp);
    g.setAttribute('clip-path',`url(#fcp${rbs.length})`); rbs.push({g,cr,l,x0,w:x1-x0,hot});
    if(idle){el('path',{d:`M${x0} ${l.y0+1}C${m} ${l.y0+1},${m} ${l.y1+1},${x1} ${l.y1+1}`,fill:'none',stroke:col,'stroke-width':1.5,'stroke-dasharray':'3 6'},g);return;}
    el('path',{d:`M${x0} ${l.y0}C${m} ${l.y0},${m} ${l.y1},${x1} ${l.y1}L${x1} ${l.y1+l.w}C${m} ${l.y1+l.w},${m} ${l.y0+l.w},${x0} ${l.y0+l.w}Z`,fill:col,'fill-opacity':l.kind==='produced'?(l.w<8?.6:.28):(l.w<8?.95:.62)},g);
    // a single file of dots on the middle line, faster with the rate
    const ym0=l.y0+l.w/2, ym1=l.y1+l.w/2, big=l.w>=8, p=14, v=14*Math.pow(1+Math.log10(1+l.rate),1.6), d=20*p/v;
    el('path',{class:'lane',d:`M${x0} ${ym0}C${m} ${ym0},${m} ${ym1},${x1} ${ym1}`,stroke:big?(l.kind==='produced'?C.idle:'#fff'):col,'stroke-dasharray':`.1 ${p-.1}`,style:`--p:${p};stroke-width:${big?4:2.6}px;animation-duration:${d.toFixed(2)}s;animation-delay:${(-rnd()*d).toFixed(2)}s`},g);
  });
  const outs={p:'-800,-260,-28,1',t:'0,-950,12,1',g:'800,320,30,1'}, heads={p:L.colProducers,t:L.colTopics,g:L.colGroups};
  const labs=[], nds={p:[],t:[],g:[]};
  for(const c in cols){
    const g=el('g',{'data-out':outs[c]},svg), glab=el('g',{},g); labs.push(glab);
    el('text',{class:'colh',x:c==='p'?X.p+nw:X[c],y:22,'text-anchor':c==='p'?'end':'start'},glab,heads[c]);
    cols[c].map(n=>node[n.id]).forEach(n=>{
      nds[c].push(el('rect',{x:n.x,y:n.y,width:nw,height:n.h,rx:3,fill:c==='p'?C.idle:tint(n)},g));
      const cy=n.y+n.h/2, ax=c==='p'?n.x-9:n.x+nw+9;
      if(c==='p'){el('text',{class:'lab',x:ax,y:cy+4.5,'text-anchor':'end'},glab,L.producers(n.count));return;}
      const sub=c==='t'?L.produced(compact(n.rate)):n.rate>0?L.members(n.members):L.noLongerReads;
      if(c==='t') el('rect',{class:'pill',x:ax-5,y:cy-16,width:Math.max(n.name.length*7.7,sub.length*6.5)+10,height:34,rx:5},glab);
      const t=el('text',{class:'lab',x:ax,y:cy-3},glab,'');
      el('tspan',{'font-weight':700},t,n.name);
      if(c==='g'&&n.lag!=null) el('text',{class:'lab lag'+(n.state==='bad'?' bad':''),x:X.g+nw+9+175,y:cy-3,'text-anchor':'end'},glab,fr(n.lag,0));
      el('text',{class:'lab m',x:ax,y:cy+13},glab,sub);
    });
  }
  // le cas qui explique : le lien en retard qui ne se rattrape pas
  const worst=worstLink(links), wt=node[worst.s], wg=node[worst.t];
  const ring=el('circle',{class:'pulse',cx:wg.x+nw/2,cy:wg.y+wg.h/2,r:26},svg);
  const card=$('#fluxCard');
  card.innerHTML=`<div class="k">${L.fluxCardTitle}</div><div class="big">${fr(worst.lag,0)}</div>
    <div class="sub">${L.fluxCardText(wg.name,fr(wt.rate),wt.name,fr(worst.rate))}</div>`;
  const cardKids=[...card.children];
  // the failing path (hot ribbons + the producer ribbon feeding the worst topic) unrolls first, the others follow one by one, already dimmed
  rbs.forEach(b=>{b.first=b.hot||(b.l.kind==='produced'&&b.l.t===worst.s);if(!b.first)b.g.style.opacity=.45;});
  const sched=(a,A,B,dur)=>a.forEach((x,i)=>{x.s=a.length>1?lerp(A,B-dur,i/(a.length-1)):A;x.e=x.s+dur;});
  const pr=b=>b.l.kind==='produced';
  sched(rbs.filter(b=>b.first&&pr(b)),.02,.08,.05); sched(rbs.filter(b=>b.first&&!pr(b)),.06,.12,.05);
  sched(rbs.filter(b=>!b.first&&pr(b)),.12,.5,.2); sched(rbs.filter(b=>!b.first&&!pr(b)),.3,.75,.2);
  // a pale static copy of the whole drawing sits underneath: the opening scene shows it as a ghost, the live drawing replaces it
  const ghost=el('g',{class:'ghost'},svg); svg.insertBefore(ghost,gR);
  const gc=gR.cloneNode(true); gc.removeAttribute('data-out'); $$('.lane',gc).forEach(e=>e.remove()); $$('[clip-path]',gc).forEach(e=>e.removeAttribute('clip-path')); ghost.appendChild(gc);
  ['p','t','g'].forEach(c=>nds[c].forEach(r=>ghost.appendChild(r.cloneNode())));
  inner.s1=(t,In,Out,stat)=>{
    const p=stat?1:eio(In);
    ghost.style.display=stat?'none':''; ghost.style.opacity=lerp(1,.18,clamp(In/.3))*(1-clamp((t-.6)/.15));
    svg.style.transform=`translate(${lerp(-340,0,p)}px,${lerp(30,0,p)}px) rotate(${lerp(-11,0,p)}deg) scale(${lerp(1.8,1,p)})`;
    svg.style.opacity=lerp(.34,1,p);
    ['p','t','g'].forEach((c,k)=>{
      const n=nds[c], a=k*.035;
      n.forEach((r,i)=>r.style.opacity=clamp((t-a-i/n.length*.02)/.025));
      labs[k].style.opacity=clamp((p-.55)*2.4)*clamp((t-a)/.04);
    });
    rbs.forEach(b=>{const u=eio(clamp((t-b.s)/(b.e-b.s)));b.cr.setAttribute('width',u>=1?1e4:b.w*u);});
    ring.style.display=t>=.12&&Out<.2?'':'none';
    pose(card,(t-.15)/.15,{x:-520,y:120,r:-9}); card.style.opacity=clamp((t-.15)/.1)*(1-clamp(Out*3));
    // the card arrives empty, then its title, figure and sentence fade in one after the other (.30 to .45)
    cardKids.forEach((e,i)=>e.style.opacity=stat?1:clamp((t-.3-i*.05)/.05));
  };
})();

/* ================= 1b. les flux, disposition étroite ================= */
(function(){
  if(!ETROIT) return;
  // portrait viewBox 346 wide: at 390 px one unit is one pixel, so every font stays readable
  const svg=$('#flux'), W=346, top=30, nw=8, X={p:20,t:116,g:250}, MAXW=30, LABH=30, GAP=10;
  const maxRate=Math.max(...DATA.links.map(l=>l.rate),0)||1;
  const links=DATA.links.map(l=>({...l,w:Math.max(2,l.rate/maxRate*MAXW)}));
  const cols={p:DATA.producers,t:DATA.topics,g:DATA.groups}, node={};
  const sum=a=>a.reduce((s,l)=>s+l.w,0);
  const compact=r=>r>=1000?new Intl.NumberFormat(LANG,{notation:'compact',maximumFractionDigits:1}).format(r):fr(r);
  const tint=n=>n.state==='bad'?C.bad:n.state==='warn'?C.warn:n.state==='ok'?C.ok:C.idle;
  for(const c in cols) cols[c].forEach(n=>{const inn=links.filter(l=>l.t===n.id),out=links.filter(l=>l.s===n.id);node[n.id]={...n,col:c,inn,out,h:Math.max(6,sum(inn),sum(out))};});
  // one row per topic family (rate order), its label above the bar; producers sit on their topic's row
  const tl=cols.t.map(n=>node[n.id]).sort((a,b)=>b.rate-a.rate);
  let y=top+6;
  tl.forEach((n,i)=>{n.x=X.t;n.y=y+LABH;n.i=i;y+=LABH+n.h+GAP;});
  const bottomT=y;
  cols.p=cols.p.filter(n=>node[n.id].out.length);
  cols.p.map(n=>node[n.id]).forEach(n=>{const t=node[n.out[0].t];n.x=X.p;n.y=t.y+t.h/2-n.h/2;});
  const gl=cols.g.map(n=>node[n.id]);
  gl.forEach(n=>n.k=Math.min(...n.inn.map(l=>node[l.s].i),99));
  gl.sort((a,b)=>a.k-b.k||b.rate-a.rate);
  const GROW=34, rowH=n=>Math.max(n.h,GROW-GAP+(!(n.rate>0)&&n.lag!=null?11:0)), gh=gl.reduce((s,n)=>s+rowH(n)+GAP,0);
  y=top+6+Math.max(0,(bottomT-top-6-gh)/2);
  gl.forEach(n=>{const r=rowH(n);n.x=X.g;n.y=y+(r-n.h)/2;y+=r+GAP;});
  const H=Math.ceil(Math.max(bottomT,y))+6;
  svg.setAttribute('viewBox',`0 0 ${W} ${H}`); svg.classList.add('nar');
  for(const n of Object.values(node)){let o=0;n.out.sort((a,b)=>node[a.t].y-node[b.t].y).forEach(l=>{l.y0=n.y+o;o+=l.w;});o=0;n.inn.sort((a,b)=>node[a.s].y-node[b.s].y).forEach(l=>{l.y1=n.y+o;o+=l.w;});}
  const gR=el('g',{},svg);
  links.forEach(l=>{
    const s=node[l.s],t=node[l.t],x0=s.x+nw,x1=t.x,m=(x0+x1)/2;
    const idle=l.rate<=0, hot=l.state==='bad'||(l.kind==='produced'&&t.state==='bad');
    const col=l.kind==='produced'||idle?C.idle:tint(l);
    const g=el('g',{class:'rb'+(hot?' hot':'')},gR);
    if(idle){el('path',{d:`M${x0} ${l.y0+1}C${m} ${l.y0+1},${m} ${l.y1+1},${x1} ${l.y1+1}`,fill:'none',stroke:col,'stroke-width':1.5,'stroke-dasharray':'3 5'},g);return;}
    el('path',{d:`M${x0} ${l.y0}C${m} ${l.y0},${m} ${l.y1},${x1} ${l.y1}L${x1} ${l.y1+l.w}C${m} ${l.y1+l.w},${m} ${l.y0+l.w},${x0} ${l.y0+l.w}Z`,fill:col,'fill-opacity':l.kind==='produced'?(l.w<6?.6:.28):(l.w<6?.95:.62)},g);
    const ym0=l.y0+l.w/2, ym1=l.y1+l.w/2, big=l.w>=6, p=12, v=14*Math.pow(1+Math.log10(1+l.rate),1.6), d=20*p/v;
    el('path',{class:'lane',d:`M${x0} ${ym0}C${m} ${ym0},${m} ${ym1},${x1} ${ym1}`,stroke:big?(l.kind==='produced'?C.idle:'#fff'):col,'stroke-dasharray':`.1 ${p-.1}`,style:`--p:${p};stroke-width:${big?3:2}px;animation-duration:${d.toFixed(2)}s;animation-delay:${(-rnd()*d).toFixed(2)}s`},g);
  });
  const heads={p:L.colProducers,t:L.colTopics,g:L.colGroupsS};
  const colX={p:0,t:X.t,g:W};
  for(const c in cols){
    const g=el('g',{},svg);
    el('text',{class:'colh',x:colX[c],y:16,'text-anchor':c==='g'?'end':'start'},g,heads[c]);
    cols[c].map(n=>node[n.id]).forEach(n=>{
      el('rect',{x:n.x,y:n.y,width:nw,height:n.h,rx:2.5,fill:c==='p'?C.idle:tint(n)},g);
      const cy=n.y+n.h/2;
      if(c==='p'){el('text',{class:'lab',x:n.x-5,y:cy+4,'text-anchor':'end'},g,n.count);return;}
      if(c==='t'){
        el('text',{class:'lab',x:n.x,y:n.y-16,style:'font-weight:700'},g,n.name);
        el('text',{class:'lab m',x:n.x,y:n.y-4},g,L.produced(compact(n.rate)));
        return;
      }
      const ax=n.x+nw+6;
      el('text',{class:'lab',x:ax,y:cy-(!(n.rate>0)&&n.lag!=null?6:1),style:'font-weight:700'},g,n.name);
      // same rule as the wide layout: a group with no read rate says so, its lag on a line of its own
      const stopped=!(n.rate>0), three=stopped&&n.lag!=null, lagC='lab m lag'+(n.state==='bad'?' bad':'');
      if(stopped) el('text',{class:'lab m',x:ax,y:cy+(three?6:12)},g,L.noLongerReads);
      if(n.lag!=null) el('text',{class:lagC,x:ax,y:cy+(three?18:12)},g,fr(n.lag,0));
      else if(!stopped) el('text',{class:'lab m',x:ax,y:cy+12},g,L.members(n.members));
    });
  }
  const worst=worstLink(links), wt=node[worst.s], wg=node[worst.t];
  const ring=el('circle',{class:'pulse',cx:wg.x+nw/2,cy:wg.y+wg.h/2,r:16},svg);
  const card=$('#fluxCard');
  card.innerHTML=`<div class="k">${L.fluxCardTitle}</div><div class="big">${fr(worst.lag,0)}</div>
    <div class="sub">${L.fluxCardText(wg.name,fr(wt.rate),wt.name,fr(worst.rate))}</div>`;
  // final state only: nothing is dimmed, the ring marks the worst group
  inner.s1=()=>{svg.style.transform='none';svg.style.opacity=1;ring.style.display='';};
})();
