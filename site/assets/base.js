"use strict";
const $=(s,r=document)=>r.querySelector(s), $$=(s,r=document)=>[...r.querySelectorAll(s)];
// narrow layout flag, read once at load
const ETROIT=innerWidth<900;
const NS='http://www.w3.org/2000/svg';
const el=(tag,a={},parent,text)=>{const e=document.createElementNS(NS,tag);for(const k in a)e.setAttribute(k,a[k]);if(text!=null)e.textContent=text;parent&&parent.appendChild(e);return e;};
const clamp=(v,a=0,b=1)=>Math.min(b,Math.max(a,v)), lerp=(a,b,t)=>a+(b-a)*t;
const eo=t=>1-Math.pow(1-t,3), ei=t=>t*t*t, eio=t=>t<.5?4*t*t*t:1-Math.pow(-2*t+2,3)/2;
const LANG=document.documentElement.lang||'fr', L=T[LANG]||T.fr;
const fr=(n,d=1)=>n.toLocaleString(LANG,{maximumFractionDigits:d});
const C={ok:'#2e9468',bad:'#d43b3b',idle:'#8b95b5',accent:'#4655d4',ink:'#131a2b',warn:'#d98a12'};
let seed=7; const rnd=()=>(seed=(seed*16807)%2147483647)/2147483647;
const pose=(e,p,f)=>{const q=1-eo(clamp(p));e.style.transform=`translate(${f.x*q}px,${f.y*q}px) rotate(${(f.r||0)*q}deg)`;e.style.opacity=clamp(p*1.6);};
const inner={};
// the scenes are staged, one after the other (moteur.js); else the page scrolls, and each film plays by itself
inner.anime=!(matchMedia('(prefers-reduced-motion: reduce)').matches||ETROIT||/statique/.test(location.search));
// One screen of the product, as written by outils/ecrans.cjs: its classes and ids are its own. Returns its group; part() finds the
// pieces the product names (data-k), at() gives the middle of a piece in the units of the drawing.
const ecran=(svg,nom)=>{const E=ECRANS[nom],s=document.createElement('style');s.textContent=E.css;document.head.appendChild(s);
  svg.setAttribute('viewBox',`0 0 ${E.w} ${E.h}`);svg.setAttribute('preserveAspectRatio','xMidYMin');const g=el('g',{class:'ecran'},svg);g.innerHTML=E.corps;return g;};
const part=(g,k)=>$$(`[data-k${k}]`,g), at=e=>{const b=e.getBBox();return {x:b.x+b.width/2,y:b.y+b.height/2,w:b.width,h:b.height,g:b.x};};
// typewriter: pose(p) shows the first p x total characters of the text under root, in document order; the text to come stays
// in place, invisible, so the layout never jumps. debut(e): the p at which the first character of element e is written;
// tete(): the span holding the last written character (where a cursor sits)
const ecrire=root=>{const w=document.createTreeWalker(root,NodeFilter.SHOW_TEXT),ns=[];let n,total=0,last=-1,head=null;
  while((n=w.nextNode()))if(n.nodeValue.trim())ns.push(n);
  const its=ns.map(n=>{const txt=n.nodeValue,a=document.createElement('span'),b=document.createElement('span');b.style.visibility='hidden';b.textContent=txt;n.replaceWith(a,b);const it={a,b,txt,from:total,k:0};total+=txt.length;return it;});
  return {total,
    pose(p){const c=Math.round(clamp(p)*total);if(c===last)return;last=c;head=null;
      its.forEach(it=>{const k=clamp(c-it.from,0,it.txt.length);if(k)head=it.a;if(k!==it.k){it.k=k;it.a.textContent=it.txt.slice(0,k);it.b.textContent=it.txt.slice(k);}});},
    debut(e){const it=its.find(i=>e.contains(i.a));return it&&total?it.from/total:1;},
    tete(){return head;}};};
