"use strict";
/* ================= moteur de scènes ================= */
(function(){
  const root=document.documentElement, mq=matchMedia('(prefers-reduced-motion: reduce)');
  const scenes=$$('.scene').map((s,i)=>({el:s,i,name:s.dataset.name,hold:+s.dataset.hold,beat:+(s.dataset.beat||0),fn:inner[s.id]}));
  if(mq.matches||ETROIT||/statique/.test(location.search)){scenes.forEach(s=>s.fn&&s.fn(1,1,0,true,0));return;}
  root.classList.replace('statique','theatre');
  const W=.7, D=.45; let a=0; scenes.forEach(s=>{s.a=a;s.b=a+s.hold;a=s.b+W;}); const last=scenes.length-1, total=scenes[last].b;
  $('#track').style.height=(total+1)*100+'vh';
  scenes.forEach(s=>s.els=$$('[data-in],[data-out]',s.el).map(e=>{const p=k=>(e.dataset[k]||'0,0,0,1').split(',').map(Number),d=+(e.dataset.d||0);return {e,i:p('in'),o:p('out'),hasIn:'in' in e.dataset,d,od:d*.5};}));
  const dots=$('#dots'), count=$('#count'), bar=$('#bar'), box=$('#box');
  root.style.overscrollBehavior='none';
  const stopY=k=>Math.ceil(scenes[k].a*innerHeight), nearest=()=>scenes.reduce((r,s)=>Math.abs(stopY(s.i)-scrollY)<Math.abs(stopY(r)-scrollY)?s.i:r,0);
  let anim=null, lockUntil=0, settle=0, arrived=0, pending=0;
  const busy=()=>anim||performance.now()<lockUntil;
  const go=k=>{
    k=Math.max(0,Math.min(last,k)); const from=scrollY, to=stopY(k); if(Math.abs(to-from)<1)return;
    const t0=performance.now(), D2=700; anim=true;
    const step=now=>{const u=Math.min(1,(now-t0)/D2), e=u<.5?4*u*u*u:1-Math.pow(-2*u+2,3)/2;
      scrollTo({top:from+(to-from)*e,behavior:'instant'});
      if(u<1)requestAnimationFrame(step); else {anim=null; arrived=performance.now(); lockUntil=arrived+80; if(pending){const d=pending;pending=0;setTimeout(()=>go(nearest()+d),90);}}};
    requestAnimationFrame(step);
  };
  const step1=d=>{if(!busy())go(nearest()+d);};
  scenes.forEach((s,k)=>{const b=document.createElement('button');b.title=s.name;b.setAttribute('aria-label',s.name);b.onclick=()=>go(k);dots.appendChild(b);});
  let cur=-1;
  // ?fige=<t> holds every staged scene at t (captures and checks that do not depend on the clock)
  const fige=(location.search.match(/[?&]fige=([\d.]+)/)||[])[1];
  scenes.forEach(s=>{s.t=0;s.vie=0;s.live='vie' in s.el.dataset;});
  let lastNow=0;
  function frame(now){
    const dt=lastNow?Math.min(100,(now||performance.now())-lastNow):0; lastNow=now||performance.now(); let more=false;
    const y=scrollY/innerHeight;
    scenes.forEach(s=>{
      const In=s.i?clamp((y-(s.a-W))/W):1, Out=s.i===last?0:clamp((y-s.b)/W); let t=s.beat?s.t:clamp((y-s.a)/s.hold);
      // the staging starts while the scene is still arriving, and its life clock (seconds) never stops while the scene is on screen
      if(s.beat){if(In<=0||Out>=1){s.t=0;s.vie=0;} else if(fige!=null){s.t=clamp(+fige);s.vie=0;} else if(In>=.25){if(Out<.6&&s.t<1){s.t=Math.min(1,s.t+dt/(s.beat*1000));more=true;} s.vie+=dt/1000; if(s.live)more=true;} t=s.t;}
      const vis=(In>0||s.i===1)&&Out<1; s.el.style.visibility=vis?'visible':'hidden'; if(!vis)return;
      s.els.forEach(m=>{
        const li=m.hasIn?eo(clamp((In-.3-m.d*.6)/.45)):1, lo=clamp(Out*1.7-m.od)**2, q=1-li;
        m.e.style.transform=`translate(${m.i[0]*q+m.o[0]*lo}px,${m.i[1]*q+m.o[1]*lo}px) rotate(${m.i[2]*q+m.o[2]*lo}deg) scale(${lerp(m.i[3],1,li)*lerp(1,m.o[3],lo)})`;
        m.e.style.opacity=clamp(li*1.5)*(1-clamp(lo*1.15));
      });
      s.fn&&s.fn(t,In,Out,false,s.vie||0);
    });
    {const i=Math.min(last-1,scenes.reduce((r,s)=>y>=s.a?s.i:r,0)); FOND.peindre(i+clamp((y-scenes[i].a)/(scenes[i+1].a-scenes[i].a)));}
    bar.style.transform=`scaleX(${clamp(y/total)})`;
    if(!more)lastNow=0; else ask();
    const k=scenes.reduce((r,s)=>y>=s.a-W/2?s.i:r,0);
    if(k!==cur){cur=k;[...dots.children].forEach((b,i)=>b.classList.toggle('on',i===k));count.innerHTML=`<b>${String(k+1).padStart(2,'0')}</b> / ${String(scenes.length).padStart(2,'0')} · ${scenes[k].name}`;}
  }
  let raf=0; const ask=()=>{if(!raf)raf=requestAnimationFrame(()=>{raf=0;frame();});};
  const fit=()=>{box.style.setProperty('--k',Math.min(innerWidth/1600,innerHeight/900));ask();};
  addEventListener('scroll',()=>{ask();if(anim)return;clearTimeout(settle);settle=setTimeout(()=>{if(!busy())go(nearest());},180);},{passive:true}); addEventListener('resize',()=>{fit();clearTimeout(settle);settle=setTimeout(()=>{if(!busy())go(nearest());},180);});
  // one notch of a mouse wheel is enough, and a wheel kept turning goes on to the next scene as soon as the move ends;
  // (after a short pause on the scene); the fading tail of a trackpad gesture (smaller and smaller deltas) never starts a move
  let lastWheel=0, lastAbs=0;
  addEventListener('wheel',e=>{if(e.ctrlKey)return;e.preventDefault();if(!e.deltaY)return;
    const now=performance.now(), a=Math.abs(e.deltaY), gap=now-lastWheel, fresh=gap>160, d=e.deltaY>0?1:-1;
    // a push: a line-mode wheel, a growing delta, or the same delta again after the time of a notch (the tail of a trackpad repeats faster)
    const push=e.deltaMode===1||(a>=50&&(a>lastAbs||(a===lastAbs&&gap>=40)));
    lastWheel=now;lastAbs=a;
    if(busy()){if(fresh)pending=d;}else if(fresh||(push&&now-arrived>250))go(nearest()+d);},{passive:false});
  let ty=0,tx=0;
  addEventListener('touchstart',e=>{if(e.touches.length===1){ty=e.touches[0].clientY;tx=e.touches[0].clientX;}else ty=null;},{passive:true});
  addEventListener('touchmove',e=>{if(e.touches.length===1)e.preventDefault();},{passive:false});
  addEventListener('touchend',e=>{if(ty===null)return;const c=e.changedTouches[0],dy=ty-c.clientY,dx=tx-c.clientX;ty=null;if(Math.abs(dy)>=40&&Math.abs(dy)>Math.abs(dx))step1(dy>0?1:-1);},{passive:true});
  addEventListener('keydown',e=>{
    if(e.ctrlKey||e.altKey||e.metaKey||/^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName))return;
    const nx=['ArrowDown','PageDown',' '].includes(e.key)&&!e.shiftKey, pv=['ArrowUp','PageUp'].includes(e.key)||(e.key===' '&&e.shiftKey);
    if(nx||pv){e.preventDefault();step1(nx?1:-1);}
    else if(e.key==='Home'){e.preventDefault();if(!busy())go(0);}
    else if(e.key==='End'){e.preventDefault();if(!busy())go(last);}});
  fit(); frame();
})();
