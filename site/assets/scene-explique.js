"use strict";
/* ================= 5. il s'explique : l'écran, le voile, la zone, la voix ================= */
(function(){
  const svg=$('#page'), appli=$('#appli'), bulle=$('#bulle'), E=ECRANS.topic, Z=E.zones, PAS=5.4, TOUT=ETROIT?[0,0,E.h,E.h]:[0,0,E.w,E.h], PRES=ETROIT?600:1165, LARGE=1104, FORME=ETROIT?1:E.h/E.w;
  ecran(svg,'topic');
  const voile=el('path',{class:'voile','fill-rule':'evenodd'},svg), cadre=el('rect',{class:'cadre',rx:10},svg), souris=el('path',{class:'souris',d:'M0 0L0 25L6.4 19.4L10.6 29L15 27L10.9 17.8L19 17.2Z'},svg);
  const trou=(x,y,w,h)=>`M0 0H${E.w}V${E.h}H0ZM${x+10} ${y}H${x+w-10}Q${x+w} ${y} ${x+w} ${y+10}V${y+h-10}Q${x+w} ${y+h} ${x+w-10} ${y+h}H${x+10}Q${x} ${y+h} ${x} ${y+h-10}V${y+10}Q${x} ${y} ${x+10} ${y}Z`;
  const onde='<span class="onde" aria-hidden="true"><i></i><i></i><i></i><i></i><i></i></span>', esc=s=>s.replace(/&/g,'&amp;').replace(/</g,'&lt;');
  const oeil='<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M1.5 10C4 5.8 7 4 10 4s6 1.8 8.5 6C16 14.2 13 16 10 16S4 14.2 1.5 10Z" fill="none" stroke="#2e9468" stroke-width="1.8"/><circle cx="10" cy="10" r="2.6" fill="#2e9468"/></svg>', rond='<svg viewBox="0 0 20 20" aria-hidden="true"><circle cx="10" cy="10" r="4.5" fill="#4655d4"/></svg>';
  const bouton=part(svg,'="aide-bouton"')[0], b0=bouton?at(bouton):{x:330,y:104};
  let etape=-1;
  const dire=i=>{if(i===etape)return;etape=i;const z=Z[i];
    bulle.innerHTML=`<header><h3>${esc(z.titre)}</h3><small>${i+1} / ${Z.length}</small>${onde}</header><ul>${z.textes.map((x,j)=>`<li>${j?oeil:rond}<span>${esc(x)}</span></li>`).join('')}</ul><footer><span class="nav">${L.prev}</span><span class="pts">${Z.map((_,j)=>`<i${j===i?' class="on"':''}></i>`).join('')}</span><span class="nav primaire">${L.next}</span></footer>`;
    // the bubble stands where the product puts it, beside its zone
    const c=camera(i), k=LARGE/c[2], h=bulle.offsetHeight||190, w=bulle.offsetWidth||350;
    bulle.style.left=clamp((z.bulle[0]-c[0])*k,8,LARGE-w-8)+'px'; bulle.style.top=clamp((z.bulle[1]-c[1])*k,8,c[3]*k-h-8)+'px';};
  // the camera comes closer to the zone being explained, the zone and its bubble in the middle
  const camera=i=>{const [x,y,l,h]=Z[i].zone,b=Z[i].bulle,ph=PRES*FORME;
    // on a phone the bubble is under the drawing: the zone alone, from its left edge when it is wider than the screen
    if(ETROIT)return [clamp(l>PRES-24?x-12:x+l/2-PRES/2,0,E.w-PRES),clamp(h>ph-24?y-12:y+h/2-ph/2,0,E.h-ph),PRES,ph];
    const g=Math.min(x,b[0]),d=Math.max(x+l,b[0]+b[2]);return [clamp((g+d-PRES)/2,0,E.w-PRES),clamp(Math.min(y+h/2-ph*.42,Math.min(y,b[1])-18),0,E.h-ph),PRES,ph];};
  const cadrer=c=>svg.setAttribute('viewBox',c.map(v=>v.toFixed(1)).join(' '));
  const vise=(a,b,u)=>a.map((v,i)=>lerp(v,b[i],u));
  const montre=q=>{voile.setAttribute('d',trou(...q));['x','y','width','height'].forEach((k,i)=>cadre.setAttribute(k,q[i]));};
  if(!inner.anime&&!ETROIT||matchMedia('(prefers-reduced-motion: reduce)').matches){souris.remove();inner.s5=()=>{dire(1);montre(Z[1].zone);cadrer(camera(1));};return;}
  const joue=(t,In,Out,stat,vie)=>{
    const p=stat?1:eo(clamp((In-.15)/.7)), q=1-p;
    if(!ETROIT)appli.style.transform=`perspective(1800px) translate(${900*q+Out*Out*700}px,${120*q-Out*Out*500}px) rotateY(${-32*q}deg) rotate(${8*q-10*Out}deg)`; appli.style.opacity=clamp(p*1.5)*(1-clamp(Out*1.5));
    // the pointer goes to the button (0 to .3), clicks, the veil falls (.3 to .45), then one zone after the other
    const c=stat?1:eio(clamp(t/.3)), v=stat?1:clamp((t-.34)/.12);
    souris.setAttribute('transform',`translate(${lerp(980,b0.x,c)} ${lerp(720,b0.y+4,c)}) scale(${t>.3&&t<.36?1.25:1.5})`); souris.style.opacity=stat?0:clamp(t/.05)*(1-clamp((t-.4)/.08));
    const s=stat?2*PAS+1:Math.max(0,vie*(t>=1?1:0)-0), brut=t<1&&!stat?0:Math.max(0,vie-VIE0(vie,t))/PAS, i=stat?2:Math.floor(brut)%Z.length, u=stat?1:eio(clamp((brut%1)*PAS/.7)), prec=(i+Z.length-1)%Z.length;
    dire(i); montre(brut<1&&!stat?vise([0,0,E.w,E.h],Z[0].zone,eio(v)):vise(Z[prec].zone,Z[i].zone,u));
    cadrer(brut<1&&!stat?vise(TOUT,camera(0),eio(clamp((t-.44)/.5))):vise(camera(prec),camera(i),u));
    voile.style.opacity=cadre.style.opacity=v; bulle.style.opacity=v*(brut<1?1:clamp(u*2-1)); bulle.style.transform=`translateY(${(1-(brut<1?v:u))*14}px)`;
    const dit=stat?1:(brut%1)*PAS; [...$$('li',bulle)].forEach((e,j,a)=>e.classList.toggle('lue',v===1&&(stat?j===1:dit>1+j*2&&(j===a.length-1||dit<=1+(j+1)*2))));
  };
  inner.s5=joue;
  // a phone: it plays while it is in sight, as the films do
  if(ETROIT){inner.s5=()=>{};let v=0,av=0,raf=0;const tic=now=>{v+=Math.min(.1,(now-av)/1000);av=now;joue(clamp(v/5),1,0,false,v);raf=requestAnimationFrame(tic);};
    new IntersectionObserver(l=>{const k=l[l.length-1].isIntersecting;if(k&&!raf){av=performance.now();raf=requestAnimationFrame(tic);}else if(!k&&raf){cancelAnimationFrame(raf);raf=0;}},{threshold:.35}).observe(svg);joue(0,1,0,false,0);}
  // the life clock starts with the scene; the zones only start once the staging is over
  let fin=0; const VIE0=(vie,t)=>{if(t<1)fin=vie;return Math.min(fin,vie);};
})();
