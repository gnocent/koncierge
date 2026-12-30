"use strict";
/* ================= 1. suivre un retard, 2. un broker travaille trop, 3. trois dessins qui se resserrent, 4. tout le parc, puis un cluster ================= */
(function(){
  // the drawings of a page of the product, and the bars of its partitions
  const lignes=(a,b,g,d)=>E=>{const [x,y]=E.at[a],[,v,,k]=E.at[b];return [x-g,y-46,serre(d),v+k-y+70];};
  const F1=film('s1',[
    {e:'flux',pas:0,coupe:1,cam:tout,tient:2.2},
    {cam:pres('topic',1120,.34,.55),vise:'topic',clic:1},
    {e:'fluxTopic',pas:1,cam:pres('topic',760,.42,.5),tient:.5},
    {cam:pres('group',760,.7,.5),va:1.9,tient:1.3},
    {cam:pres('link',680,.72,.55),vise:'link',clic:1},
    {e:'partitions',pas:2,cam:tout,tient:.5},
    {cam:lignes('first','last',20,700),tient:1.7},
    {cam:pres('link',720,.72,.36),vise:'link',clic:1},
    {e:'members',pas:3,cam:tout,tient:.6},
    {cam:lignes('first','last',12,900),tient:1.6},
    {cam:pres('advice',620,.7,.36),montre:'advice',tient:3.4},
  ]);
  const F2=film('s2',[
    {e:'racks',pas:0,coupe:1,cam:tout,trace:1.2,tient:1},
    {cam:pres('broker',1000,.25,.62),vise:'broker',clic:1},
    {e:'racksBroker',pas:1,cam:pres('broker',560,.36,.52),tient:1.6},
    {cam:pres('link',620,.7,.55),vise:'link',clic:1},
    {e:'broker',pas:2,cam:tout,tient:.7},
    {cam:pres('topic',760,.33,.42),tient:2.4},
    {cam:pres('advice',640,.7,.4),vise:'link',tient:3},
  ]);
  // a rack stops: its leaders (its dark squares) fly to the copies the two other racks hold
  const envol=(z,u)=>{
    if(!z.vol){const R=part(z.g,'^="board-rack-"'), net=e=>+getComputedStyle(e).opacity, carres=k=>$$('rect',k).filter(e=>e.getAttribute('width')==='7'&&e.getAttribute('height')==='7');
      const trie=k=>{const l=carres(k),m=Math.max(...l.map(net));return [l.filter(e=>net(e)===m),l.filter(e=>net(e)<m)];}, places=[R[0],R[1]].flatMap(k=>part(k,'^="board-broker-"').map(b=>trie(b)[1].slice(0,6)));
      const vers=[0,1,2,3,4,5].flatMap(i=>places.map(l=>l[i]).filter(Boolean)), g=el('g',{},z.svg), xy=e=>[+e.getAttribute('x'),+e.getAttribute('y'),getComputedStyle(e).fill];
      z.vol=trie(R[2])[0].slice(0,vers.length).map((e,i)=>({a:xy(e),b:xy(vers[i]),i,u:el('rect',{width:7,height:7,rx:1.5,opacity:0},g)}));}
    z.vol.forEach(v=>{const p=eio(clamp((u-.08-v.i/z.vol.length*.42)/.42)),q=1-p,[x0,y0,c0]=v.a,[x1,y1,c1]=v.b,mx=(x0+x1)/2,my=Math.min(y0,y1)-70-(v.i%6)*16;
      v.u.setAttribute('x',q*q*x0+2*q*p*mx+p*p*x1);v.u.setAttribute('y',q*q*y0+2*q*p*my+p*p*y1);v.u.setAttribute('fill',p<.6?c0:c1);
      const s=1+.9*Math.sin(Math.PI*p);v.u.setAttribute('width',7*s);v.u.setAttribute('height',7*s);v.u.setAttribute('opacity',p<=0||u>=1?0:p<1?.9:.9*(1-clamp((u-.86)/.14)));});
  };
  // on a phone the camera comes closer before the click, and steps back to show what it opened
  const tel=cam=>ETROIT?{cam}:{};
  const F3=film('s3',[
    {e:'group',pas:0,coupe:1,cam:tout,trace:1.3,tient:.9},
    {...tel(pres('member',560,.6,.4)),vise:'member',clic:1},
    {e:'groupMember',tient:.8},
    {cam:pres('member',780,.68,.36),tient:2.4},
    {e:'exchanges',pas:1,coupe:1,cam:tout,trace:1.3,tient:.9},
    {...tel(pres('family',560,.2,.5)),vise:'family',clic:1},
    {e:'exchangesFamily',...tel(tout),tient:3.4},
    {e:'leaders',pas:2,coupe:1,cam:tout,trace:1.1,tient:.9},
    {...tel(pres('rack',560,.5,.1)),vise:'rack',clic:1},
    {e:'lost',...tel(tout),vie:envol,apres:.3,dure:3,tient:1.4},
  ],{h:574});
  const F4=film('s4',[
    {e:'parc',pas:0,coupe:1,cam:tout,tient:2.4},
    {cam:pres('cluster',760,.5,.42),vise:'cluster',clic:1},
    {e:'parcCluster',pas:1,cam:pres('cluster',620,.42,.4),tient:1.1},
    {cam:pres('link',560,.66,.3),vise:'link',clic:1},
    {e:'disques',pas:2,cam:tout,tient:.7},
    {cam:pres('broker',760,.3,.5),tient:1.3},
    {cam:pres('advice',600,.68,.34),vise:'link',tient:3},
  ]);
  if(!inner.anime)return;
  const f1=$('#s1 .fen'), f2=$('#s2 .fen'), f3=$('#s3 .fen'), f4=$('#s4 .fen');
  // behind the opening title: the drawing alone, without its words, large and tilted; it straightens and becomes the window
  inner.s1=(t,In,Out,stat,vie)=>{
    const p=eio(In);
    f1.classList.toggle('fantome',p<.5);
    f1.style.transform=Out>0?`translate(${Out*900}px,${Out*-160}px) rotate(${Out*12}deg)`:`translate(${lerp(60,0,p)}px,${lerp(-10,0,p)}px) rotate(${lerp(-9,0,p)}deg) scale(${lerp(1.75,1,p)})`;
    f1.style.opacity=(p<.5?.34:clamp((p-.5)/.25,.34,1))*(1-clamp(Out*1.6));
    F1.joue(vie);
  };
  inner.s1.duree=F1.duree;
  inner.s2=(t,In,Out,stat,vie)=>{
    const q=1-eo(clamp((In-.15)/.7));
    f2.style.transform=`perspective(1800px) translate(${-900*q-Out*Out*700}px,${120*q-Out*Out*300}px) rotateY(${30*q}deg) rotate(${-7*q-8*Out}deg)`; f2.style.opacity=clamp((1-q)*1.5)*(1-clamp(Out*1.5));
    F2.joue(vie);
  };
  inner.s2.duree=F2.duree;
  inner.s3=(t,In,Out,stat,vie)=>{
    const q=1-eo(clamp((In-.15)/.7));
    f3.style.transform=`translate(${300*q+Out*Out*900}px,${760*q-Out*Out*200}px) rotate(${9*q+9*Out}deg)`; f3.style.opacity=clamp((1-q)*1.5)*(1-clamp(Out*1.5));
    F3.joue(vie);
  };
  inner.s3.duree=F3.duree;
  inner.s4=(t,In,Out,stat,vie)=>{
    const q=1-eo(clamp((In-.15)/.7));
    f4.style.transform=`translate(${-300*q-Out*Out*900}px,${760*q-Out*Out*200}px) rotate(${-9*q-9*Out}deg)`; f4.style.opacity=clamp((1-q)*1.5)*(1-clamp(Out*1.5));
    F4.joue(vie);
  };
  inner.s4.duree=F4.duree;
  // the screens of the later scenes are written while the reader reads the first one
  const suite=[F1,F2,F3,F4], ecrire=()=>{const f=suite.shift();if(f){f.prepare();(window.requestIdleCallback||setTimeout)(ecrire);}};
  F1.prepare(); suite.shift(); (window.requestIdleCallback||(f=>setTimeout(f,300)))(ecrire);
})();
