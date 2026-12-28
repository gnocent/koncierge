"use strict";
/* ================= un film : une fenêtre du produit, où quelqu'un agit ================= */
// film(id, gestures, frame): plays a path through real screens (outils/ecrans.cjs) in the .fen of a scene, over and over. A gesture:
//   e      the screen shown from now on; coupe: a cut, the camera is already in its place
//   pas    the line of the text (.pas li) it belongs to
//   cam    what the camera holds, (E) => [x, y, w, h] in the units of the screen: it moves there, for va seconds
//   vise   the thing the pointer goes to, a name of E.at; clic: it presses it, and the next gesture shows what the click opens
//   montre a thing ringed without a pointer; trace: the drawing appears from left to right; vie(E, g): a staging of its own, called with 0 to 1
//   tient  seconds of rest at the end
// Returns {duree, pose(T)}; the engine of scenes drives it, on a phone it plays while it is in sight, with reduced motion each line shows its screen.
const tout=E=>[0,0,E.w,E.h];
// on a phone the camera holds no more than this, so that the words are read
const SERRE=560, serre=w=>ETROIT?Math.min(w,SERRE):w;
// a box of w units wide around a thing, this one at ax, ay of it
const pres=(nom,large,ax=.5,ay=.5)=>E=>{const w=serre(large),[x,y,l,h]=E.at[nom],H=w*E.h/E.w;return [x+l/2-w*ax,y+h/2-H*ay,w,H];};
const film=(id,gestes,{w=1104,h=690}={})=>{
  const sc=$('#'+id), fen=$('.fen',sc), li=$$('.pas li',sc), div=(c,p=fen)=>{const e=document.createElement('div');e.className=c;p.appendChild(e);return e;};
  const calme=matchMedia('(prefers-reduced-motion: reduce)').matches, toile=div('toile'), anneau=div('anneau'), souris=div('souris');
  souris.innerHTML='<svg viewBox="0 0 26 30" aria-hidden="true"><path d="M2 2v20l5.2-4.6 3.5 8.1 3.9-1.7-3.5-7.9h7z"/></svg><i></i>';
  let W=w,H=h; const mesure=()=>{if(!ETROIT&&!calme)return;W=fen.clientWidth;H=fen.clientHeight;};
  // the screens, each one laid out at the size of the window; written when they are first needed
  const S={}, noms=[...new Set(gestes.map(g=>g.e).filter(Boolean))];
  const pret=n=>{if(S[n])return S[n];const E=ECRANS[n],svg=el('svg',{class:'plan'},toile),g=ecran(svg,n);svg.setAttribute('preserveAspectRatio','xMidYMid');
    const dessin=$('[data-dessin]',g)||g, clip=el('rect',{x:0,y:-20,width:E.w,height:E.h+40},el('clipPath',{id:'voir-'+n},el('defs',{},svg)));
    return S[n]={E,svg,g,dessin,clip};};
  // the base scale of a screen in the window, and what the camera holds once it has the shape of the window
  const base=E=>Math.min(W/E.w,H/E.h);
  // on a phone the whole screen is its drawing, without the column
  const cadre=(E,q)=>{const r=W/H;let [x,y,a,b]=q;const plein=Math.max(E.w,E.h*r);
    if(ETROIT&&a>=E.w){const d=E.dessin||[0,0,E.w,E.h],l=Math.min(E.w,d[2]+16),m=l/r;return [Math.max(0,d[0]-8),m>=E.h?(E.h-m)/2:clamp(d[1]+d[3]/2-m/2,0,E.h-m),l];}
    const cx=x+a/2,cy=y+b/2;let l=Math.max(a,b*r);l=Math.min(serre(l),plein);const m=l/r;
    return [l>=E.w?(E.w-l)/2:clamp(cx-l/2,0,E.w-l),m>=E.h?(E.h-m)/2:clamp(cy-m/2,0,E.h-m),l];};
  // ---- the times: one list of moves per kind, each gesture after the other
  let T=0, vu=null; const cams=[],plans=[],pas=[],mains=[],clics=[],anneaux=[],traces=[],vies=[];
  gestes.forEach((g,i)=>{const t=T;let f=t;
    if(g.e){vu=g.e;plans.push({t,e:vu,coupe:g.coupe});if(g.coupe)cams.push({t,d:0,q:g.cam||tout,e:vu});}
    if(g.pas!=null)pas.push({t,n:g.pas,long:-1});
    if(g.trace){traces.push({t:t+.1,d:g.trace,e:vu});f=Math.max(f,t+.1+g.trace*.7);}
    if(g.vie){vies.push({t:t+(g.apres||0),d:g.dure||2,e:vu,f:g.vie});f=Math.max(f,t+(g.apres||0)+(g.dure||2));}
    if(g.cam&&!g.coupe){const d=g.va||1.1,a=t+(g.e?.08:0);cams.push({t:a,d,q:g.cam,e:vu});f=Math.max(f,a+d);}
    if(g.vise){const a=Math.max(t,f-.75),d=.95;mains.push({t:a,d,n:g.vise,e:vu});f=a+d+.12;anneaux.push({t:a+d*.7,n:g.vise,e:vu,fin:0});if(g.clic){clics.push(f);f+=.32;}}
    if(g.montre)anneaux.push({t:f-.3,n:g.montre,e:vu,fin:0});
    T=f+(g.tient||0); {const q=pas[pas.length-1];if((g.tient||0)>q.long){q.long=g.tient||0;q.arret=T-.06;}} anneaux.forEach(a=>{if(!a.fin&&(g.clic||g.montre||g.vise))a.fin=T;});
  });
  const duree=T, dernier=(l,t)=>{let r=-1;for(let i=0;i<l.length&&l[i].t<=t;i++)r=i;return r;};
  const boite=(nom,n)=>ECRANS[n].at[nom];
  const camera=t=>{const i=dernier(cams,t),c=cams[Math.max(0,i)],E=ECRANS[c.e],b=cadre(E,c.q(E));if(!c.d||t>=c.t+c.d)return b;
    const p=cams[i-1],F=ECRANS[p.e],a=cadre(F,p.q(F)),u=eio(clamp((t-c.t)/c.d));return a.map((v,k)=>lerp(v,b[k],u));};
  let etape=-1;
  // tour: how many times the film has already been played; the first screen of all is there from the start
  const pose=(t,tour=0)=>{
    t=clamp(t,0,duree-.001); const k=dernier(plans,t), p=plans[k], E=pret(p.e).E, fondu=k||tour?clamp((t-p.t)/(p.coupe?.45:.26)):1, avant=fondu<1&&!p.coupe?plans[k-1].e:null;
    noms.forEach(n=>{const s=S[n];if(!s)return;const v=n===p.e||n===avant;s.svg.classList.toggle('vu',v);if(v){s.svg.style.opacity=n===p.e?fondu:1;s.svg.style.zIndex=n===p.e?1:0;}});
    // the camera, in the units of the screen shown; the window shows W x H
    const [x,y,l]=camera(t), s=W/l, b=base(E), ox=(W-E.w*b)/2, oy=(H-E.h*b)/2;
    toile.style.transform=`translate(${(-x*s-ox*s/b).toFixed(2)}px,${(-y*s-oy*s/b).toFixed(2)}px) scale(${(s/b).toFixed(4)})`;
    // the pointer: from the last thing it aimed at to the next one, out of the window at each cut
    const m=dernier(mains,t), c=plans.slice(0,k+1).filter(q=>q.coupe).pop(), vers=q=>{const [a,d,g,h]=boite(q.n,q.e);return [a+g*(g>400?.3:.5),d+h*.62];};
    let main=null; if(m>=0&&mains[m].t>=(c?c.t:0)){const q=mains[m],u=eio(clamp((t-q.t)/q.d)),av=m>0&&mains[m-1].t>=(c?c.t:0)?vers(mains[m-1]):[x+l*.86,y+l*H/W*1.05],ap=vers(q);main=[lerp(av[0],ap[0],u),lerp(av[1],ap[1],u),clamp((t-q.t)/.25)];}
    souris.style.opacity=main?main[2]:0; if(main)souris.style.transform=`translate(${((main[0]-x)*s).toFixed(1)}px,${((main[1]-y)*s).toFixed(1)}px)`;
    const cl=clics.find(q=>t>=q&&t<q+.55); souris.classList.toggle('presse',cl!=null&&t<cl+.2); souris.lastChild.style.cssText=cl!=null?`opacity:${1-(t-cl)/.55};transform:scale(${.3+1.5*(t-cl)/.55})`:'opacity:0';
    const an=anneaux.find(q=>t>=q.t&&t<q.fin); anneau.style.opacity=an?clamp((t-an.t)/.2)*clamp((an.fin-t)/.12):0;
    if(an){const [a,d,g,h]=boite(an.n,an.e),j=5;anneau.style.cssText+=`;left:${(a-x)*s-j}px;top:${(d-y)*s-j}px;width:${g*s+2*j}px;height:${h*s+2*j}px`;}
    traces.forEach(q=>{const z=S[q.e];if(!z)return;const u=clamp((t-q.t)/q.d),ici=q.e===p.e&&u<1&&t>=plans[k].t;z.dessin.toggleAttribute('clip-path',ici);if(ici){z.dessin.setAttribute('clip-path',`url(#voir-${q.e})`);z.clip.setAttribute('width',(1-Math.cos(Math.PI*u))/2*(+z.dessin.getAttribute('width')||z.E.w));}});
    vies.forEach(q=>{const z=S[q.e];if(z&&(q.e===p.e||q.e===avant))q.f(z,clamp((t-q.t)/q.d));});
    const n=dernier(pas,t), fin=n<pas.length-1?pas[n+1].t:duree;
    if(n!==etape){etape=n;li.forEach((e,i)=>e.classList.toggle('on',i===(pas[n]||{}).n));}
    if(li[(pas[n]||{}).n])li[pas[n].n].style.setProperty('--p',clamp((t-pas[n].t)/(fin-pas[n].t)));
  };
  // a line of the text is a way to its step
  const F={id,duree,pose,clics,anneaux,prepare(){noms.forEach(pret);}}; film.tous.push(F);
  li.forEach((e,i)=>{const q=pas.find(v=>v.n===i);if(q)e.addEventListener('click',()=>{F.vers=q.t+.01;});});
  // the clock of the film, from the clock of its scene
  let decal=0; F.joue=vie=>{if(!vie){decal=0;F.vers=null;}if(F.vers!=null){decal=F.vers-vie;F.vers=null;}pose(((vie+decal)%duree+duree)%duree,Math.floor((vie+decal)/duree));};
  // the words the product itself says of these screens
  $$('[data-dit]',sc).forEach(e=>{const [n,i,j]=e.dataset.dit.split('.'),q=ECRANS[n];e.textContent=i==='advice'?q.advice.filter(Boolean)[+j||0].split(/(?<=\.) /).pop():(j?q.tiles[+i][+j]:q.tiles[+i].slice(0,2).join(' ')).replace(/\s*↗/g,'');});
  if(calme||(!ETROIT&&/statique/.test(location.search))){
    // no motion: one image per line, where the camera rests the longest
    fen.remove(); pas.forEach(q=>{const f=div(fen.className.replace(/\bp\b/,'arret'),li[q.n]),fin=q.arret,n=plans[dernier(plans,fin)].e,E=ECRANS[n];W=f.clientWidth||340;H=W*h/w;
      const v=el('svg',{role:'img'},f);ecran(v,n);const [x,y,l]=cadre(E,cams[dernier(cams,fin)].q(E));v.setAttribute('viewBox',`${x} ${y} ${l} ${l*H/W}`);v.setAttribute('width','100%');});
    return F;
  }
  if(ETROIT){
    // a phone: the film plays while it is in sight
    F.prepare(); mesure(); addEventListener('resize',()=>{mesure();pose(vie%duree);}); let vie=0,av=0,raf=0;
    const tic=now=>{vie+=Math.min(.1,(now-av)/1000);av=now;F.joue(vie||.001);raf=requestAnimationFrame(tic);};
    new IntersectionObserver(l=>{const v=l[l.length-1].isIntersecting;if(v&&!raf){av=performance.now();raf=requestAnimationFrame(tic);}else if(!v&&raf){cancelAnimationFrame(raf);raf=0;}},{threshold:.35}).observe(fen);
    pose(0);
  }
  return F;
};
film.tous=[];
