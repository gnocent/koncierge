"use strict";
/* ================= 6. un seul binaire, l'assistant ================= */
(function(){
  const svg=$('#orbit'), cx=ETROIT?173:350, cy=cx;
  // narrow layout: square 346 viewBox (1 unit = 1 px at 390 px), geometry and fonts set apart
  const P=ETROIT?{R:[74,116,156],dash:['2 5','4 4','2 8'],dot:[3.5,2],sq:8,pf:12,py:4,lw:1.5,d:4,bob:2}
    :{R:[150,235,315],dash:['2 10','8 8','2 16'],dot:[7,4],sq:14,pf:17,py:6,lw:2,d:7,bob:3};
  if(ETROIT) svg.setAttribute('viewBox','0 0 346 346');
  P.R.forEach((r,i)=>el('circle',{cx,cy,r,fill:'none',stroke:C.accent,'stroke-opacity':.25,'stroke-width':1.5,'stroke-dasharray':P.dash[i]},svg));
  const inG=el('g',{},svg), outG=el('g',{},svg), ring=el('g',{},svg), gl=[];
  for(let i=0;i<10;i++){const a=i/10*2*Math.PI,e=el('circle',{cx:cx+P.R[0]*Math.cos(a),cy:cy+P.R[0]*Math.sin(a),r:i%2?P.dot[1]:P.dot[0],fill:i%3?C.accent:'#0ea5c6','fill-opacity':.75},inG);gl.push({e,c:i%3?C.accent:'#0ea5c6',k:-1});}
  for(let i=0;i<7;i++){const a=i/7*2*Math.PI,e=el('rect',{x:cx+P.R[2]*Math.cos(a)-P.sq/2,y:cy+P.R[2]*Math.sin(a)-P.sq/2,width:P.sq,height:P.sq,rx:3,fill:[C.ok,C.warn,C.accent][i%3],'fill-opacity':.7,transform:`rotate(${i*51} ${cx+P.R[2]*Math.cos(a)} ${cy+P.R[2]*Math.sin(a)})`},outG);gl.push({e,c:[C.ok,C.warn,C.accent][i%3],k:-1});}
  // rollers: horizontal octagonal prisms turning on their axis, seen at a slant; the label stays fixed in front
  const defs=el('defs',{},svg), rp=ETROIT?{r:17,len:94}:{r:30,len:156};
  el('filter',{id:'kgB',x:'-30%',y:'-60%',width:'160%',height:'260%'},defs).appendChild(el('feGaussianBlur',{stdDeviation:ETROIT?3:5}));
  const sats=[L.apiRest,L.webUi,L.mcpAccess].map((s,i)=>{const a=(-90+i*120)*Math.PI/180,x=cx+P.R[1]*Math.cos(a),y=cy+P.R[1]*Math.sin(a);
    el('path',{d:`M${cx} ${cy}L${x} ${y}`,stroke:C.accent,'stroke-opacity':.35,'stroke-width':P.lw,'stroke-dasharray':'4 6'},ring);
    const g=el('g',{},ring);el('ellipse',{cx:x,cy:y+rp.r+P.d+3,rx:rp.len*.42,ry:rp.r*.28,fill:C.ink,'fill-opacity':.3,filter:'url(#kgB)'},g);
    const bob=el('g',{},g), vol=volume(el('g',{},bob),prisme(8,rp.len/rp.r,1),{cx:x,cy:y,r:rp.r,d:8,sombre:'#c9d1f6',clair:'#ffffff',sombreB:'#a9b4ee',clairB:'#dde2fa',arete:'#c3caf3',aw:ETROIT?.6:.7});
    el('text',{x,y:y+P.py,'text-anchor':'middle','font-size':P.pf,'font-weight':700,fill:C.ink,stroke:'#fff','stroke-width':ETROIT?3:4,'stroke-linejoin':'round','paint-order':'stroke'},bob,s);return {g,bob,x,y,i,vol,w:2*Math.PI/[9,11,10][i]*[1,-1,1][i]};});
  // centre: a dark angular polyhedron (60 equal kites) turning in 3D; the logo and the name stay in front, fixed
  const core=el('g',{},svg), K=ETROIT?{r:64,lg:.9,ly:-33,kf:16,ky:6,sf:10,sy:24,vw:50,vh:37}:{r:124,lg:1.45,ly:-64,kf:26,ky:11,sf:13,sy:39,vw:92,vh:68};
  el('ellipse',{cx,cy:cy+K.r*1.12,rx:K.r*.95,ry:K.r*.18,fill:C.ink,'fill-opacity':.3,filter:'url(#kgB)'},core);
  const vol=volume(el('g',{},core),polyedre(cerfsVolants()),{cx,cy,r:K.r,sombre:'#131a2b',clair:'#38449a',arete:'#5865b8',aw:ETROIT?.6:.9});
  el('ellipse',{cx,cy:cy+(K.sy+K.ky)/2-K.lg*13+4,rx:K.vw,ry:K.vh,fill:'#0a0f1e','fill-opacity':.6,filter:'url(#kgB)'},core);
  const mark=$('.mark svg'), lg=el('g',{transform:`translate(${cx-13*K.lg} ${cy+K.ly}) scale(${K.lg})`},core);
  if(mark)$$('path',mark).forEach(q=>lg.appendChild(q.cloneNode()));
  el('text',{x:cx,y:cy+K.ky,'text-anchor':'middle','font-size':K.kf,'font-weight':700,fill:'#fff','letter-spacing':'-.5'},core,'koncierge');
  el('text',{x:cx,y:cy+K.sy,'text-anchor':'middle','font-size':K.sf,fill:'#c9d1ea'},core,L.oneBinary);
  const A=ASSISTANT[LANG]||ASSISTANT.fr, chat=$('#chat');
  const esc=s=>s.replace(/&/g,'&amp;').replace(/</g,'&lt;');
  chat.innerHTML=`<header><i>✦</i>${L.assistant}<span class="onde" aria-hidden="true"><i></i><i></i><i></i><i></i><i></i></span></header>
    <div class="bub q">${esc(A.question)}</div>
    <div class="bub a"><small>${esc(A.by)}</small><p><b>${esc(A.intro)}</b></p>
    <div class="tw"><table><thead><tr>${A.head.map(h=>`<th>${esc(h)}</th>`).join('')}</tr></thead><tbody>${A.rows.map(r=>`<tr>${r.map((c,i)=>`<td>${i?esc(c):`<span class="lien">${esc(c)}</span>`}</td>`).join('')}</tr>`).join('')}</tbody></table></div>
    <p class="more">${L.chatMore}</p>
    <div class="tools">${A.tools.map(x=>`<code>${esc(x)}</code>`).join('')}</div></div>`;
  const bq=$('.bub.q',chat), ba=$('.bub.a',chat), wq=ecrire(bq), wa=ecrire(ba);
  // characters are typed in document order; knots map time to that progress (intro, then table, then "…" and tools)
  const cells=[...$$('th,td,code',ba)].map(e=>({e,d:wa.debut(e)})), k1=wa.debut($('thead',ba)), k2=wa.debut($('.more',ba));
  const prog=t=>t<.16?0:t<.4?lerp(0,k1,(t-.16)/.24):t<.88?lerp(k1,k2,(t-.4)/.48):lerp(k2,1,clamp((t-.88)/.12));
  inner.s6=(t,In,Out,stat,vie)=>{
    const v=stat?0:vie, th=stat?35:In*150+Out*140+10*v+90*(1-Math.exp(-v/1.5));
    ring.setAttribute('transform',`rotate(${th} ${cx} ${cy})`);
    sats.forEach(s=>{s.g.setAttribute('transform',`rotate(${-th} ${s.x} ${s.y})`);s.bob.setAttribute('transform',stat?'':`translate(0 ${Math.sin(v*1.4+s.i*2.1)*P.bob})`);s.vol.pose(Math.PI/2+(stat?0:s.w*v),.42,0);});
    gl.forEach((q,i)=>{const T=4+i%3*1.3,u=(v+i*1.7)%T,k=stat||u>.4?0:Math.round(Math.sin(Math.PI*u/.4)*8)/8;if(k!==q.k){q.k=k;const m=[1,3,5].map(j=>Math.round(parseInt(q.c.slice(j,j+2),16)*(1-k*.85)+255*k*.85));q.e.setAttribute('fill','rgb('+m+')');q.e.setAttribute('fill-opacity',.75+.25*k);}});
    inG.setAttribute('transform',`rotate(${-th*1.7} ${cx} ${cy})`); outG.setAttribute('transform',`rotate(${th*.45} ${cx} ${cy})`);
    vol.pose(...(stat?[.16,-.2,.04]:[.4+.5*Math.sin(.17*v),.1*v+.9*Math.sin(.27*v),.2+.3*Math.sin(.11*v)]));
    if(stat){chat.style.transform='';chat.style.opacity=1;[bq,ba].forEach(e=>{e.style.transform='';e.style.opacity=1;});wq.pose(1);wa.pose(1);cells.forEach(c=>c.e.style.opacity=1);return;}
    pose(chat,(In-.35)/.6,{x:700,y:-120,r:16}); chat.style.opacity=clamp((In-.35)*3)*(1-clamp(Out*2.5));
    if(Out>0) chat.style.transform=`translate(${Out*700}px,${Out*260}px) rotate(${Out*-18}deg)`;
    pose(bq,(t-.02)/.05,{x:160,y:30,r:6}); wq.pose((t-.05)/.09);
    ba.style.opacity=clamp((t-.15)/.03); wa.pose(prog(t));
    const p=t<.16?0:prog(t); cells.forEach(c=>c.e.style.opacity=p>=c.d&&t>=.16?1:0);
  };
})();
