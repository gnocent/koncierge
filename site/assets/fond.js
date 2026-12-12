"use strict";
/* fond : maillage de polygones dont les foyers de couleur glissent avec la position en scènes (0 à 5) */
const FOND=(function(){
  const NS='http://www.w3.org/2000/svg', svg=document.createElementNS(NS,'svg'), BASE=[244,247,252], ALPHA=.078, FACET=.024, C=65;
  svg.id='maille'; svg.setAttribute('viewBox','0 0 1600 900'); svg.setAttribute('preserveAspectRatio','xMidYMid slice'); svg.setAttribute('aria-hidden','true'); document.body.insertBefore(svg,document.body.firstChild);
  const TEINTES=[[70,85,212],[14,165,198],[46,148,104]], tris=[]; 
  const nx=Math.ceil(1600/C)+2, ny=Math.ceil(900/C)+2; let s=11; const r=()=>(s=(s*16807)%2147483647)/2147483647;
  const P=[]; for(let j=0;j<=ny;j++)for(let i=0;i<=nx;i++)P.push([(i-1)*C+(r()-.5)*C*.7,(j-1)*C+(r()-.5)*C*.7]);
  for(let j=0;j<ny;j++)for(let i=0;i<nx;i++){const a=P[j*(nx+1)+i],b=P[j*(nx+1)+i+1],d=P[(j+1)*(nx+1)+i],e=P[(j+1)*(nx+1)+i+1];
    (r()<.5?[[a,b,e],[a,e,d]]:[[a,b,d],[b,e,d]]).forEach(t=>{const p=document.createElementNS(NS,'polygon');p.setAttribute('points',t.map(q=>q[0].toFixed(1)+','+q[1].toFixed(1)).join(' '));p.setAttribute('stroke','rgba(255,255,255,.8)');p.setAttribute('stroke-width',.4);svg.appendChild(p);
      tris.push({p,x:(t[0][0]+t[1][0]+t[2][0])/3,y:(t[0][1]+t[1][1]+t[2][1])/3,f:r()});});}
  const fige=/[?&]fige=/.test(location.search)||matchMedia('(prefers-reduced-motion: reduce)').matches; let K=0, drawn=-1;
  function dessiner(k,T){
    const S=430, w0=6.283/36, w1=6.283/6;
    const foyers=TEINTES.map((c,m)=>{const a=k*.95+m*2.094+T*w0, R=560+90*Math.sin(k*.7+m+T*w0);return {c,x:800+R*Math.cos(a),y:450+R*.6*Math.sin(a)};});
    tris.forEach(t=>{let col=BASE.slice();
      foyers.forEach(f=>{const w=ALPHA*Math.exp(-((t.x-f.x)**2+(t.y-f.y)**2)/(2*S*S));col=col.map((u,i)=>u*(1-w)+f.c[i]*w);});
      const l=1+FACET*((t.f-.5)*1.2+1.1*Math.sin(T*w1+t.x*.0045+t.y*.0035+t.f*6.28)), v='rgb('+col.map(u=>Math.round(Math.min(255,u*l))).join(',')+')';
      if(v!==t.v){t.v=v;t.p.setAttribute('fill',v);}});
  }
  let raf=0, t0=performance.now(), tp=0;
  const stat=()=>document.documentElement.classList.contains('statique');
  function boucle(now){raf=requestAnimationFrame(boucle); if(stat()||now-tp<48)return; tp=now; dessiner(K,(now-t0)/1000);}
  function marche(){if(!fige&&!document.hidden&&!raf)raf=requestAnimationFrame(boucle); else if(document.hidden&&raf){cancelAnimationFrame(raf);raf=0;}}
  function peindre(k){K=k; if((fige||stat())&&Math.abs(k-drawn)>.004){drawn=k;dessiner(k,0);}}
  dessiner(0,0); marche(); document.addEventListener('visibilitychange',marche);
  let rs=0; addEventListener('scroll',()=>{if(!stat()||rs)return;rs=requestAnimationFrame(()=>{rs=0;const h=document.documentElement.scrollHeight-innerHeight;peindre(h>0?5*scrollY/h:0);});},{passive:true});
  return {peindre};
})();
